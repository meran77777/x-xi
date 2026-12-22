package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/wirecodec"
	"github.com/mhsanaei/3x-ui/v3/internal/web/controller"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

type panelUser struct {
	t    *testing.T
	hc   *http.Client
	base string
	csrf string
}

type apiReply struct {
	status  int
	Success bool            `json:"success"`
	Msg     string          `json:"msg"`
	Obj     json.RawMessage `json:"obj"`
}

func tryLogin(t *testing.T, base, username, password string) (*panelUser, apiReply) {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	u := &panelUser{t: t, hc: &http.Client{Jar: jar}, base: base}
	u.csrf = fetchCSRFToken(t, u.hc, base)
	form := url.Values{"username": {username}, "password": {password}}
	reply := u.send(http.MethodPost, "/login", "application/x-www-form-urlencoded", form.Encode(), nil)
	if reply.Success {
		u.csrf = fetchCSRFToken(t, u.hc, base)
	}
	return u, reply
}

func login(t *testing.T, base, username, password string) *panelUser {
	t.Helper()
	u, reply := tryLogin(t, base, username, password)
	if !reply.Success {
		t.Fatalf("login %s: %+v", username, reply)
	}
	return u
}

func (u *panelUser) send(method, path, contentType, body string, header http.Header) apiReply {
	u.t.Helper()
	req, err := http.NewRequest(method, u.base+path, strings.NewReader(body))
	if err != nil {
		u.t.Fatal(err)
	}
	for k, v := range header {
		req.Header[k] = v
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set(session.CSRFHeaderName, u.csrf)
	resp, err := u.hc.Do(req)
	if err != nil {
		u.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var raw bytes.Buffer
	_, _ = raw.ReadFrom(resp.Body)
	reply := apiReply{status: resp.StatusCode}
	_ = json.Unmarshal(raw.Bytes(), &reply)
	return reply
}

func (u *panelUser) api(method, path string, body any) apiReply {
	u.t.Helper()
	raw := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			u.t.Fatal(err)
		}
		raw = string(encoded)
	}
	return u.send(method, "/panel/api"+path, "application/json", raw, nil)
}

func (u *panelUser) must(method, path string, body any) apiReply {
	u.t.Helper()
	reply := u.api(method, path, body)
	if !reply.Success {
		u.t.Fatalf("%s %s: %+v", method, path, reply)
	}
	return reply
}

func (u *panelUser) emails() []string {
	u.t.Helper()
	var page service.ClientPageResponse
	if err := json.Unmarshal(u.must(http.MethodGet, "/clients/list/paged?pageSize=100", nil).Obj, &page); err != nil {
		u.t.Fatal(err)
	}
	out := []string{}
	for _, c := range page.Items {
		out = append(out, c.Email)
	}
	slices.Sort(out)
	if page.Total != len(out) || page.Summary.Total != len(out) {
		u.t.Fatalf("total %d and summary %d count more than the %d visible clients", page.Total, page.Summary.Total, len(out))
	}
	return out
}

func newClient(email string, inbounds ...int) map[string]any {
	return map[string]any{
		"client":     map[string]any{"email": email, "id": fmt.Sprintf("%08x-1111-4111-8111-%012x", len(email), []byte(email)[:6]), "subId": "sub-" + email, "enable": true},
		"inboundIds": inbounds,
	}
}

type adminFixture struct {
	owner, alice, bob *panelUser
	aliceID, bobID    int
	shared, private   int
	base              string
}

func newAdminFixture(t *testing.T) *adminFixture {
	t.Helper()
	srv := newMCPTestServer(t)
	if err := (&panel.UserService{}).UpdateFirstUser("owner", "owner-pass-1"); err != nil {
		t.Fatal(err)
	}
	f := &adminFixture{base: srv.URL}
	f.owner = login(t, srv.URL, "owner", "owner-pass-1")
	for i, id := range []*int{&f.shared, &f.private} {
		in := &model.Inbound{UserId: 1, Enable: true, Port: 21001 + i, Tag: fmt.Sprintf("in-%d", i), Remark: fmt.Sprintf("in-%d", i), Protocol: model.VLESS, Settings: `{"clients":[],"decryption":"none"}`, StreamSettings: `{"network":"tcp","security":"none"}`}
		if err := database.GetDB().Create(in).Error; err != nil {
			t.Fatal(err)
		}
		*id = in.Id
	}
	for name, id := range map[string]*int{"alice": &f.aliceID, "bob": &f.bobID} {
		var created struct{ Id int }
		reply := f.owner.must(http.MethodPost, "/admins/add", panel.AdminRequest{Username: name, Password: name + "-password", Permissions: model.AdminPermissions(), InboundIds: []int{f.shared}})
		if err := json.Unmarshal(reply.Obj, &created); err != nil {
			t.Fatal(err)
		}
		*id = created.Id
	}
	f.alice = login(t, srv.URL, "alice", "alice-password")
	f.bob = login(t, srv.URL, "bob", "bob-password")
	return f
}

func assertDenied(t *testing.T, what string, reply apiReply) {
	t.Helper()
	if reply.status != http.StatusForbidden || reply.Success {
		t.Errorf("%s: %+v, want a 403", what, reply)
	}
}

// Every client route answers for another admin's client with a refusal, and the client is untouched.
func TestAdminsCannotReachEachOthersClients(t *testing.T) {
	routes := restrictedClientRoutes(t)
	f := newAdminFixture(t)
	f.alice.must(http.MethodPost, "/clients/add", newClient("alice-1", f.shared))
	f.bob.must(http.MethodPost, "/clients/bulkCreate", []any{newClient("bobby-1", f.shared), newClient("bobby-2", f.shared)})
	f.owner.must(http.MethodPost, "/clients/add", newClient("owner-1", f.shared))

	if got := f.alice.emails(); !slices.Equal(got, []string{"alice-1"}) {
		t.Errorf("alice sees %v", got)
	}
	if got := f.bob.emails(); !slices.Equal(got, []string{"bobby-1", "bobby-2"}) {
		t.Errorf("bob sees %v", got)
	}
	if got := f.owner.emails(); len(got) != 4 {
		t.Errorf("the main admin sees %v, want all four", got)
	}

	var before model.ClientRecord
	if err := database.GetDB().Where("email = ?", "bobby-1").Take(&before).Error; err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		email, subID string
		id           int
	}{{"bobby-1", "sub-bobby-1", before.Id}, {"owner-1", "sub-owner-1", 0}} {
		body := map[string]any{"emails": []string{"alice-1", target.email}, "inboundIds": []int{f.shared}, "addDays": 5, "email": target.email, "enable": false, "totalGB": 1}
		for _, route := range routes {
			path := strings.NewReplacer(":email", target.email, ":subId", target.subID, ":id", fmt.Sprint(target.id), ":deviceId", "x").Replace(route.Path)
			if !strings.Contains(route.Path, ":email") {
				path += "?email=" + target.email
			}
			payload := any(body)
			switch route.Path {
			case "/clients/add":
				payload = newClient(target.email, f.shared)
			case "/clients/bulkCreate":
				payload = []any{newClient("alice-9", f.shared), newClient(target.email, f.shared)}
			}
			assertDenied(t, route.Method+" "+path, f.alice.api(route.Method, path, payload))
		}
	}
	var after model.ClientRecord
	if err := database.GetDB().Where("email = ?", "bobby-1").Take(&after).Error; err != nil {
		t.Fatal(err)
	}
	if fmt.Sprintf("%+v", after) != fmt.Sprintf("%+v", before) {
		t.Errorf("bob's client changed:\n%+v\n%+v", before, after)
	}
}

type apiRoute struct{ Method, Path string }

// restrictedClientRoutes returns the routes under /clients that name a client and that a
// restricted admin can call for its own ones.
func restrictedClientRoutes(t *testing.T) []apiRoute {
	t.Helper()
	noTarget := []string{"/clients/list/paged", "/clients/onlines", "/clients/renewalPreview"}
	var out []apiRoute
	for _, r := range apiRoutes(t) {
		if strings.HasPrefix(r.Path, "/clients/") && allowedForAdmins(r) && !slices.Contains(noTarget, r.Path) {
			out = append(out, r)
		}
	}
	if len(out) < 30 {
		t.Fatalf("only %d client routes found", len(out))
	}
	return out
}

func apiRoutes(t *testing.T) []apiRoute {
	t.Helper()
	var out []apiRoute
	for _, r := range newTestEngine(t).Routes() {
		if path, ok := strings.CutPrefix(r.Path, "/panel/api/"); ok {
			out = append(out, apiRoute{r.Method, "/" + path})
		}
	}
	return out
}

// adminRoutes pins the reach of a restricted admin: widening it must be a visible decision.
var adminRoutes = regexp.MustCompile(`^(POST /account/password|GET /audit/list|GET /billing/(account|plans|transactions)|GET /inbounds/options|GET /hosts/list|POST /setting/defaultSettings|` +
	`GET /shop/bots(/:id/(plans|discounts|orders|payments|payments/receipt/:item|customers|wallet|report))?|` +
	`POST /shop/bots/(add|update/:id|del/:id|:id/(plans|discounts)/(add|update/:item|del/:item)|:id/orders/resolve/:item|:id/payments/(approve|reject)/:item|:id/customers/(wallet|block)/:item|:id/broadcast)|` +
	`GET /clients/(list/paged|get|get/:email|traffic/:email|usageHistory/:email|links/:email|wireguardDevices|subLinks/:subId)|` +
	`POST /clients/(onlines|renewalPreview|ips/:email|hwids/:email|subLinks/lookup|happLink/:id|add|bulkCreate|update|update/:email|:email/attach|:email/detach|:email/externalLinks|` +
	`renew|bulkAdjust|bulkEnable|bulkDisable|bulkAttach|bulkDetach|clearIps/:email|hwids/:email/:id/block|wireguardDevices|resetTraffic/:email|bulkResetTraffic|del|del/:email|bulkDel)|` +
	`DELETE /clients/(hwids/:email|hwids/:email/:id|wireguardDevices/:deviceId)|PUT /clients/wireguardDevices/limit|PATCH /clients/wireguardDevices/:deviceId)$`)

func allowedForAdmins(r apiRoute) bool { return adminRoutes.MatchString(r.Method + " " + r.Path) }

func TestAdminReachesNothingElse(t *testing.T) {
	routes := apiRoutes(t)
	f := newAdminFixture(t)
	params := regexp.MustCompile(`[:*][A-Za-z]+`)
	denied := 0
	for _, r := range routes {
		if allowedForAdmins(r) {
			continue
		}
		reply := f.alice.api(r.Method, params.ReplaceAllString(r.Path, "1"), map[string]any{})
		assertDenied(t, r.Method+" "+r.Path, reply)
		denied++
	}
	if denied < 150 {
		t.Fatalf("only %d routes were tried", denied)
	}
}

func TestAdminStaysInsideItsInboundsAndPermissions(t *testing.T) {
	f := newAdminFixture(t)
	f.alice.must(http.MethodPost, "/clients/add", newClient("alice-1", f.shared))

	assertDenied(t, "create on an inbound that is not lent", f.alice.api(http.MethodPost, "/clients/add", newClient("alice-2", f.shared, f.private)))
	assertDenied(t, "attach to it", f.alice.api(http.MethodPost, "/clients/alice-1/attach", map[string]any{"inboundIds": []int{f.private}}))
	assertDenied(t, "bulk attach to it", f.alice.api(http.MethodPost, "/clients/bulkAttach", map[string]any{"emails": []string{"alice-1"}, "inboundIds": []int{f.private}}))
	assertDenied(t, "bulk delete by group", f.alice.api(http.MethodPost, "/clients/bulkDel", map[string]any{"emails": []string{"alice-1"}, "group": "vip"}))
	assertDenied(t, "set a group", f.alice.api(http.MethodPost, "/clients/update/alice-1", map[string]any{"email": "alice-1", "Group": "vip"}))
	assertDenied(t, "add a remote subscription", f.alice.api(http.MethodPost, "/clients/alice-1/externalLinks", map[string]any{"externalLinks": []any{map[string]any{"kind": "subscription", "value": "http://127.0.0.1/x"}}}))

	push := http.Header{wirecodec.MasterPushHeader: {"1"}}
	reply := f.alice.send(http.MethodGet, "/panel/api/clients/get?email=alice-1&deleteBinding=x", "application/json", "", push)
	if !reply.Success || !strings.Contains(string(reply.Obj), "alice-1") {
		t.Errorf("a forged master header changed the answer: %+v", reply)
	}

	var options []service.InboundOption
	if err := json.Unmarshal(f.alice.must(http.MethodGet, "/inbounds/options", nil).Obj, &options); err != nil {
		t.Fatal(err)
	}
	if len(options) != 1 || options[0].Id != f.shared {
		t.Errorf("alice gets the inbounds %+v, want only %d", options, f.shared)
	}

	f.owner.must(http.MethodPost, fmt.Sprintf("/admins/update/%d", f.aliceID), panel.AdminRequest{Username: "alice", InboundIds: []int{f.shared}, Permissions: []string{model.AdminPermClientEdit}})
	if reply := f.alice.api(http.MethodGet, "/clients/list/paged", nil); reply.Success {
		t.Error("alice's session survived the change of the account")
	}
	alice := login(t, f.base, "alice", "alice-password")
	assertDenied(t, "delete without the permission", alice.api(http.MethodPost, "/clients/del/alice-1", nil))
	assertDenied(t, "create without the permission", alice.api(http.MethodPost, "/clients/add", newClient("alice-4", f.shared)))
	alice.must(http.MethodPost, "/clients/bulkAdjust", map[string]any{"emails": []string{"alice-1"}, "limitHwid": 3})

	f.owner.must(http.MethodPost, fmt.Sprintf("/admins/update/%d", f.aliceID), panel.AdminRequest{Username: "alice", Disabled: true})
	if _, reply := tryLogin(t, f.base, "alice", "alice-password"); reply.Success {
		t.Error("a disabled admin signed in")
	}
}

func TestAdminLifecycle(t *testing.T) {
	f := newAdminFixture(t)
	if reply := f.owner.api(http.MethodPost, "/admins/add", panel.AdminRequest{Username: "Owner", Password: "another-pass"}); reply.Success {
		t.Error("an admin took the main admin's username")
	}
	f.owner.must(http.MethodPost, "/clients/add", newClient("owner-1", f.shared))
	f.owner.must(http.MethodPost, fmt.Sprintf("/admins/assignClients/%d", f.aliceID), map[string]any{"emails": []string{"owner-1"}})
	if got := f.alice.emails(); !slices.Equal(got, []string{"owner-1"}) {
		t.Errorf("alice sees %v after the assignment", got)
	}
	if reply := f.owner.api(http.MethodPost, "/admins/del/1", nil); reply.Success {
		t.Error("the main admin was deleted")
	}

	if reply := f.alice.api(http.MethodPost, "/account/password", map[string]string{"oldPassword": "wrong", "newPassword": "alice-new-pass"}); reply.Success {
		t.Error("the password changed without the current one")
	}
	other := login(t, f.base, "alice", "alice-password")
	f.alice.must(http.MethodPost, "/account/password", map[string]string{"oldPassword": "alice-password", "newPassword": "alice-new-pass"})
	f.alice.emails()
	if reply := other.api(http.MethodGet, "/clients/list/paged", nil); reply.Success {
		t.Error("another session survived the password change")
	}

	f.owner.must(http.MethodPost, fmt.Sprintf("/admins/del/%d", f.aliceID), nil)
	if reply := f.alice.api(http.MethodGet, "/clients/list/paged", nil); reply.Success {
		t.Error("a deleted admin still reads clients")
	}
	if got := f.owner.emails(); !slices.Equal(got, []string{"owner-1"}) {
		t.Errorf("the clients of a deleted admin: %v", got)
	}
}

func TestAuditLogRecordsWhoChangedWhat(t *testing.T) {
	f := newAdminFixture(t)
	f.alice.must(http.MethodPost, "/clients/add", newClient("alice-1", f.shared))
	f.alice.must(http.MethodPost, "/clients/bulkAdjust", map[string]any{"emails": []string{"alice-1"}, "limitHwid": 3})
	f.bob.api(http.MethodPost, "/clients/del/alice-1", nil)
	f.alice.must(http.MethodPost, "/clients/onlines", nil)

	list := func(u *panelUser, query string) []service.AuditLogView {
		t.Helper()
		var page service.AuditLogPage
		if err := json.Unmarshal(u.must(http.MethodGet, "/audit/list?"+query, nil).Obj, &page); err != nil {
			t.Fatal(err)
		}
		return page.Items
	}
	actions := func(rows []service.AuditLogView) []string {
		out := []string{}
		for _, r := range rows {
			out = append(out, fmt.Sprintf("%s %s %s %t", r.Username, r.Action, r.Target, r.Success))
		}
		return out
	}

	want := []string{"alice POST /clients/bulkAdjust alice-1 true", "alice POST /clients/add alice-1 true", "alice POST /login  true"}
	own := list(f.alice, fmt.Sprintf("userId=%d", f.bobID))
	if got := actions(own); !slices.Equal(got, want) {
		t.Errorf("alice's log:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !slices.Contains(own[0].Changes, service.AuditChange{Path: fmt.Sprintf("client#%d.limitHwid", 1), Old: "0", New: "3"}) {
		t.Errorf("the change of limitHwid is missing: %+v", own[0].Changes)
	}
	if got := actions(list(f.owner, "failed=true")); !slices.Equal(got, []string{"bob POST /clients/del/:email alice-1 false"}) {
		t.Errorf("refused requests: %v", got)
	}
	if got := len(list(f.owner, "pageSize=100")); got != 8 {
		t.Errorf("the main admin sees %d entries, want 8", got)
	}

	var stored []model.AuditLog
	if err := database.GetDB().Find(&stored).Error; err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf("%+v", stored)
	for _, secret := range []string{"alice-password", "owner-pass-1", "-4111-", "sub-alice-1", "$2a$"} {
		if strings.Contains(raw, secret) {
			t.Errorf("the log holds the secret %q", secret)
		}
	}
}

// A route that was renamed must not leave a stale entry behind: the new one would be logged
// as a change, and a later reuse of the old path would escape the log.
func TestAuditSkipsOnlyRealRoutes(t *testing.T) {
	registered := map[string]bool{}
	for _, r := range apiRoutes(t) {
		registered[r.Method+" "+r.Path] = true
	}
	for _, path := range controller.AuditSkippedRoutes() {
		if !registered[http.MethodPost+" "+path] {
			t.Errorf("POST %s is skipped but not registered", path)
		}
	}
}
