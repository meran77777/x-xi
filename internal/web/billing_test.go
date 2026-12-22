package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

const (
	testGB  = int64(1) << 30
	testDay = int64(24 * time.Hour / time.Millisecond)
)

func soldClient(email string, gb, days int64, inbounds ...int) map[string]any {
	payload := newClient(email, inbounds...)
	client := payload["client"].(map[string]any)
	// A first-use expiry is an exact duration, so the price does not depend on the clock.
	client["totalGB"], client["expiryTime"] = gb*testGB, -days*testDay
	return payload
}

func (u *panelUser) account() service.BillingAccountView {
	u.t.Helper()
	var account service.BillingAccountView
	if err := json.Unmarshal(u.must(http.MethodGet, "/billing/account", nil).Obj, &account); err != nil {
		u.t.Fatal(err)
	}
	return account
}

// ledger returns "kind amount balance email plan", oldest first.
func (u *panelUser) ledger(query string) []string {
	u.t.Helper()
	var page service.BillingTransactionPage
	if err := json.Unmarshal(u.must(http.MethodGet, "/billing/transactions?pageSize=100"+query, nil).Obj, &page); err != nil {
		u.t.Fatal(err)
	}
	out := []string{}
	for _, row := range page.Items {
		out = append(out, strings.TrimSpace(fmt.Sprintln(row.Kind, row.Amount, row.Balance, row.Email, row.Plan)))
	}
	slices.Reverse(out)
	return out
}

func (f *adminFixture) price(id int, req service.BillingAccountRequest) {
	f.owner.t.Helper()
	req.Billed = true
	f.owner.must(http.MethodPost, fmt.Sprintf("/billing/accounts/%d", id), req)
}

func (f *adminFixture) pay(id int, amount int64) {
	f.owner.t.Helper()
	f.owner.must(http.MethodPost, fmt.Sprintf("/billing/accounts/%d/entry", id), service.BillingEntryRequest{Kind: "payment", Amount: amount})
}

func storedClient(t *testing.T, email string) *model.ClientRecord {
	t.Helper()
	var rec model.ClientRecord
	if err := database.GetDB().Where("email = ?", email).Limit(1).Find(&rec).Error; err != nil {
		t.Fatal(err)
	}
	if rec.Id == 0 {
		return nil
	}
	return &rec
}

func assertRefused(t *testing.T, what string, reply apiReply, want error) {
	t.Helper()
	if reply.Success || !strings.Contains(reply.Msg, want.Error()) {
		t.Errorf("%s: %+v, want %q", what, reply, want)
	}
}

func TestSalesAreChargedToTheAdminsOwnAccount(t *testing.T) {
	f := newAdminFixture(t)
	second := &model.Inbound{UserId: 1, Enable: true, Port: 21009, Tag: "in-9", Protocol: model.Trojan, Settings: `{"clients":[]}`, StreamSettings: `{"network":"tcp","security":"none"}`}
	if err := database.GetDB().Create(second).Error; err != nil {
		t.Fatal(err)
	}
	if err := database.GetDB().Model(&model.User{Id: f.aliceID}).Select("InboundIds").Updates(&model.User{InboundIds: []int{f.shared, second.Id}}).Error; err != nil {
		t.Fatal(err)
	}
	f.price(f.aliceID, service.BillingAccountRequest{CustomSales: true, PricePerGB: 1000, PricePerDay: 100})
	f.pay(f.aliceID, 50_000)

	// 10 GB and 30 days on two inbounds is one sale: 10*1000 + 30*100.
	f.alice.must(http.MethodPost, "/clients/add", soldClient("a-1", 10, 30, f.shared, second.Id))
	f.alice.must(http.MethodPost, "/clients/bulkCreate", []any{soldClient("a-2", 1, 10, f.shared), soldClient("a-3", 2, 10, f.shared)})
	f.alice.must(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "totalGB": 12 * testGB})
	f.alice.must(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "comment": "no sale", "totalGB": 5 * testGB})
	f.alice.must(http.MethodPost, "/clients/bulkAdjust", map[string]any{"emails": []string{"a-1", "a-2"}, "addDays": 5})
	f.alice.must(http.MethodPost, "/clients/renew", map[string]any{"emails": []string{"a-3"}, "addDays": 10, "addGB": 3})
	f.alice.must(http.MethodPost, "/clients/del/a-3", nil)
	f.owner.must(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "totalGB": 100 * testGB})
	f.bob.must(http.MethodPost, "/clients/add", soldClient("b-1", 7, 7, f.shared))

	want := []string{
		"payment 50000 50000", "create -13000 37000 a-1", "create -2000 35000 a-2", "create -3000 32000 a-3",
		"renew -2000 30000 a-1", "renew -500 29500 a-1", "renew -500 29000 a-2", "renew -4000 25000 a-3",
	}
	got := f.alice.ledger(fmt.Sprintf("&userId=%d", f.bobID))
	if !slices.Equal(got, want) {
		t.Errorf("alice's account:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if a := f.alice.account(); a.Balance != 25_000 || a.Sales != 25_000 || a.Payments != 50_000 {
		t.Errorf("alice's totals: %+v", a)
	}
	// Bob has no prices yet: his sale is recorded and free.
	if got := f.bob.ledger(""); !slices.Equal(got, []string{"create 0 0 b-1"}) {
		t.Errorf("bob's account: %v", got)
	}
	if got := f.owner.ledger(""); len(got) != len(want)+1 {
		t.Errorf("the main admin sees %d lines, want %d", len(got), len(want)+1)
	}
}

func TestSalesStopAtTheDebtLimit(t *testing.T) {
	f := newAdminFixture(t)
	f.price(f.aliceID, service.BillingAccountRequest{CustomSales: true, PricePerGB: 1000, DebtLimit: 5000})
	f.alice.must(http.MethodPost, "/clients/add", soldClient("a-1", 4, 30, f.shared))

	assertRefused(t, "create over the limit", f.alice.api(http.MethodPost, "/clients/add", soldClient("a-2", 2, 30, f.shared)), service.ErrInsufficientCredit)
	assertRefused(t, "bulk create over the limit", f.alice.api(http.MethodPost, "/clients/bulkCreate", []any{soldClient("a-3", 1, 1, f.shared), soldClient("a-4", 1, 1, f.shared)}), service.ErrInsufficientCredit)
	assertRefused(t, "edit over the limit", f.alice.api(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "totalGB": 6 * testGB}), service.ErrInsufficientCredit)
	assertRefused(t, "renew over the limit", f.alice.api(http.MethodPost, "/clients/renew", map[string]any{"emails": []string{"a-1"}, "addGB": 2}), service.ErrInsufficientCredit)
	if got := f.alice.emails(); !slices.Equal(got, []string{"a-1"}) {
		t.Errorf("refused sales left the clients %v", got)
	}
	if rec := storedClient(t, "a-1"); rec.TotalGB != 4*testGB {
		t.Errorf("a refused sale changed the quota to %d", rec.TotalGB)
	}
	if got := f.alice.ledger(""); !slices.Equal(got, []string{"create -4000 -4000 a-1"}) {
		t.Errorf("account: %v", got)
	}
	f.alice.must(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "totalGB": 5 * testGB})
}

func TestBilledAdminHasNoFreeWayToSell(t *testing.T) {
	f := newAdminFixture(t)
	f.price(f.aliceID, service.BillingAccountRequest{CustomSales: true, PricePerGB: 1000, PricePerDay: 100, DebtLimit: 1_000_000})
	f.alice.must(http.MethodPost, "/clients/add", soldClient("a-1", 1, 1, f.shared))

	assertRefused(t, "unlimited traffic", f.alice.api(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "totalGB": 0}), service.ErrUnlimitedNotPriced)
	assertRefused(t, "unlimited time", f.alice.api(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "expiryTime": 0}), service.ErrUnlimitedNotPriced)
	assertRefused(t, "auto renewal", f.alice.api(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "reset": 30}), service.ErrBilledSchedule)
	assertRefused(t, "periodic reset", f.alice.api(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "trafficReset": "daily"}), service.ErrBilledSchedule)
	assertRefused(t, "traffic reset", f.alice.api(http.MethodPost, "/clients/resetTraffic/a-1", nil), service.ErrBilledReset)
	assertRefused(t, "bulk traffic reset", f.alice.api(http.MethodPost, "/clients/bulkResetTraffic", map[string]any{"emails": []string{"a-1"}}), service.ErrBilledReset)

	f.alice.must(http.MethodPost, "/clients/a-1/detach", map[string]any{"inboundIds": []int{f.shared}})
	f.alice.must(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "totalGB": 3 * testGB})
	if got := f.alice.ledger(""); !slices.Equal(got, []string{"create -1100 -1100 a-1", "renew -2000 -3100 a-1"}) {
		t.Errorf("account after an edit without an inbound: %v", got)
	}
}

func TestPlanSetsTheLimitsAndThePrice(t *testing.T) {
	f := newAdminFixture(t)
	f.price(f.aliceID, service.BillingAccountRequest{PricePerGB: 1, DebtLimit: 1_000_000})
	var plan struct{ Id int }
	reply := f.owner.must(http.MethodPost, "/billing/plans/add", model.BillingPlan{Name: "month", Days: 30, TotalGB: 50, Price: 150_000, Enabled: true})
	if err := json.Unmarshal(reply.Obj, &plan); err != nil {
		t.Fatal(err)
	}

	assertRefused(t, "a sale without a plan", f.alice.api(http.MethodPost, "/clients/add", soldClient("a-1", 1, 1, f.shared)), service.ErrPlanRequired)
	payload := soldClient("a-1", 900, 900, f.shared)
	payload["planId"] = plan.Id
	f.alice.must(http.MethodPost, "/clients/add", payload)
	if rec := storedClient(t, "a-1"); rec.TotalGB != 50*testGB || rec.ExpiryTime != -30*testDay {
		t.Fatalf("the plan gave %d bytes and expiry %d", rec.TotalGB, rec.ExpiryTime)
	}

	// The client ran out: it used 51 GB, expired yesterday and was switched off.
	yesterday := time.Now().UnixMilli() - testDay
	db := database.GetDB()
	f.owner.must(http.MethodPost, "/clients/update/a-1", map[string]any{"email": "a-1", "expiryTime": yesterday, "enable": false})
	if err := db.Model(&xray.ClientTraffic{}).Where("email = ?", "a-1").Updates(map[string]any{"up": 51 * testGB, "enable": false}).Error; err != nil {
		t.Fatal(err)
	}
	f.alice.must(http.MethodPost, "/clients/renew", map[string]any{"emails": []string{"a-1"}, "planId": plan.Id})
	rec := storedClient(t, "a-1")
	if left := rec.ExpiryTime - time.Now().UnixMilli(); left < 30*testDay-60_000 || left > 30*testDay {
		t.Errorf("the renewed client has %d ms, want 30 days from now", left)
	}
	if rec.TotalGB != 101*testGB || !rec.Enable {
		t.Errorf("the renewed client has quota %d GB, enabled %v; want 50 GB over the used 51", rec.TotalGB/testGB, rec.Enable)
	}
	if got := f.alice.ledger(""); !slices.Equal(got, []string{"create -150000 -150000 a-1 month", "renew -150000 -300000 a-1 month"}) {
		t.Errorf("account: %v", got)
	}

	f.owner.must(http.MethodPost, fmt.Sprintf("/billing/plans/update/%d", plan.Id), model.BillingPlan{Name: "month", Days: 30, TotalGB: 50, Price: 150_000})
	if reply := f.alice.api(http.MethodPost, "/clients/renew", map[string]any{"emails": []string{"a-1"}, "planId": plan.Id}); reply.Success {
		t.Error("a plan that is off sale was sold")
	}
	if got := string(f.alice.must(http.MethodGet, "/billing/plans", nil).Obj); got != "[]" {
		t.Errorf("alice sees plans off sale: %s", got)
	}
}

// Requests that pass the first check together still share one credit.
func TestConcurrentSalesCannotOverdraw(t *testing.T) {
	f := newAdminFixture(t)
	f.price(f.aliceID, service.BillingAccountRequest{CustomSales: true, PricePerGB: 1000, DebtLimit: 3000})
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			f.alice.api(http.MethodPost, "/clients/add", soldClient(fmt.Sprintf("race-%d", i), 1, 1, f.shared))
		})
	}
	wg.Wait()
	if a := f.alice.account(); a.Balance != -3000 || len(f.alice.emails()) != 3 || len(f.alice.ledger("")) != 3 {
		t.Errorf("balance %d, clients %v, account %v; want three sales", a.Balance, f.alice.emails(), f.alice.ledger(""))
	}
}
