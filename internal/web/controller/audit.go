package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

const (
	maxAuditBodyBytes     = 1 << 20
	maxAuditResponseBytes = 1 << 10
	maxAuditTargetEmails  = 20
)

// auditReadOnlyRoutes are the POST routes that change nothing an operator owns: queries,
// key generators, tests, and the telemetry nodes and the MCP endpoint exchange.
var auditReadOnlyRoutes = map[string]struct{}{
	"/mcp":                             {},
	"/setting/all":                     {},
	"/setting/defaultSettings":         {},
	"/setting/factoryDefaults":         {},
	"/setting/validateRegex":           {},
	"/setting/testSmtp":                {},
	"/setting/testTgBot":               {},
	"/setting/tgBotCapabilities":       {},
	"/setting/testDiscord":             {},
	"/setting/testWechat":              {},
	"/clients/renewalPreview":          {},
	"/clients/subLinks/lookup":         {},
	"/clients/happLink/:id":            {},
	"/clients/ips/:email":              {},
	"/clients/hwids/:email":            {},
	"/clients/onlines":                 {},
	"/clients/onlinesByGuid":           {},
	"/clients/clientIpsByGuid":         {},
	"/clients/activeInbounds":          {},
	"/clients/lastOnline":              {},
	"/clients/detachCandidates/freeze": {},
	"/inbounds/checkTag":               {},
	"/inbounds/move/:id/preview":       {},
	"/inbounds/pushClientTraffics":     {},
	"/server/clientIps":                {},
	"/server/logs/:count":              {},
	"/server/xraylogs/:count":          {},
	"/server/amneziawglogs/:count":     {},
	"/server/getNewEchCert":            {},
	"/server/getCertHash":              {},
	"/server/getRemoteCertHash":        {},
	"/server/scanRealityTarget":        {},
	"/server/scanRealityTargets":       {},
	"/nodes/test":                      {},
	"/nodes/certFingerprint":           {},
	"/nodes/inbounds":                  {},
	"/nodes/probe/:id":                 {},
	"/realityWatch/test":               {},
	"/xray/":                           {},
	"/xray/openvpnPreflight":           {},
	"/xray/parseOutboundLink":          {},
	"/xray/testOutbound":               {},
	"/xray/testOutbounds":              {},
	"/xray/balancerStatus":             {},
	"/xray/routeTest":                  {},
	"/xray/geodata/validate":           {},
	"/xray/outbound-subs/parse":        {},
}

// AuditSkippedRoutes lists the POST routes the log leaves out.
func AuditSkippedRoutes() []string { return slices.Collect(maps.Keys(auditReadOnlyRoutes)) }

type AuditController struct {
	auditService service.AuditLogService
}

func NewAuditController(g *gin.RouterGroup) *AuditController {
	a := &AuditController{}
	g.GET("/list", a.list)
	return a
}

// list shows a restricted admin only its own entries.
func (a *AuditController) list(c *gin.Context) {
	var params service.AuditLogParams
	if err := c.ShouldBindQuery(&params); err != nil {
		jsonObj(c, nil, err)
		return
	}
	if userID := restrictedUserID(c); userID != 0 {
		params.UserId = userID
	}
	page, err := a.auditService.List(params)
	jsonObj(c, page, err)
}

// auditResponse keeps the start of the answer, where the success flag and message are.
type auditResponse struct {
	gin.ResponseWriter
	head bytes.Buffer
}

func (w *auditResponse) Write(p []byte) (int, error) {
	if room := maxAuditResponseBytes - w.head.Len(); room > 0 {
		w.head.Write(p[:min(room, len(p))])
	}
	return w.ResponseWriter.Write(p)
}

func (w *auditResponse) outcome() (bool, string) {
	if w.Status() >= http.StatusBadRequest {
		return false, w.message()
	}
	// A handler reports failure with status 200 and success=false.
	return !bytes.Contains(w.head.Bytes(), []byte(`"success":false`)), w.message()
}

func (w *auditResponse) message() string {
	var msg string
	dec := json.NewDecoder(bytes.NewReader(w.head.Bytes()))
	for {
		token, err := dec.Token()
		if err != nil {
			return msg
		}
		if name, ok := token.(string); ok && name == "msg" {
			if value, err := dec.Token(); err == nil {
				msg, _ = value.(string)
			}
			return msg
		}
	}
}

// auditMutations logs who changed what, from where, and the values before and after.
func (a *APIController) auditMutations(c *gin.Context) {
	route := relAPIPath(c.FullPath())
	_, readOnly := auditReadOnlyRoutes[route]
	safe := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
	// A master panel replays its operator's change, which the master already logged.
	scope := c.GetString("api_token_scope")
	if safe || (readOnly && c.Request.Method == http.MethodPost) || model.IsNodeSyncApiScope(scope) {
		c.Next()
		return
	}

	body := auditBody(c)
	target, state := auditTarget(c, route, body)
	before := a.auditService.Snapshot(state)
	row := &model.AuditLog{Ip: getRemoteIp(c), Action: c.Request.Method + " " + route, Target: target, Request: service.AuditRequest(body), Via: "panel"}
	// Read before the handler: it may delete or rename this very account.
	if user := session.GetLoginUser(c); user != nil {
		row.UserId, row.Username = user.Id, user.Username
	}
	if scope != "" {
		row.Via, row.Token = "token", c.GetString("api_token_name")
	}
	writer := &auditResponse{ResponseWriter: c.Writer}
	c.Writer = writer

	c.Next()

	row.Success, row.Message = writer.outcome()
	if row.Success {
		row.Message = ""
	}
	if changes := service.AuditDiff(before, a.auditService.Snapshot(state)); len(changes) > 0 {
		if raw, err := json.Marshal(changes); err == nil {
			row.Changes = string(raw)
		}
	}
	if err := a.auditService.Record(row); err != nil {
		logger.Errorf("audit log: %s by %q was not recorded: %v", row.Action, row.Username, err)
	}
}

func auditBody(c *gin.Context) any {
	contentType := c.ContentType()
	if c.Request.Body == nil || strings.HasPrefix(contentType, "multipart/") {
		return nil
	}
	head, err := io.ReadAll(io.LimitReader(c.Request.Body, maxAuditBodyBytes+1))
	rest := c.Request.Body
	c.Request.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(head), rest), rest}
	if err != nil || len(head) == 0 {
		return nil
	}
	if len(head) > maxAuditBodyBytes {
		return fmt.Sprintf("body larger than %d bytes", maxAuditBodyBytes)
	}
	if contentType == gin.MIMEPOSTForm {
		values, err := url.ParseQuery(string(head))
		if err != nil {
			return nil
		}
		form := make(map[string]any, len(values))
		for key, value := range values {
			form[key] = strings.Join(value, ",")
		}
		return form
	}
	var body any
	if json.NewDecoder(bytes.NewReader(head)).Decode(&body) != nil {
		return nil
	}
	return body
}

func auditTarget(c *gin.Context, route string, body any) (string, *service.AuditScope) {
	scope := &service.AuditScope{}
	id, _ := strconv.Atoi(c.Param("id"))
	switch {
	case strings.HasPrefix(route, "/clients/"):
		scope.Emails = auditEmails(c, body)
	case strings.HasPrefix(route, "/inbounds/"):
		scope.InboundID = id
	case strings.HasPrefix(route, "/nodes/"):
		scope.NodeID = id
	case strings.HasPrefix(route, "/admins/"):
		scope.AdminID = id
	case strings.HasPrefix(route, "/billing/accounts/"):
		scope.BillingUserID = id
	case strings.HasPrefix(route, "/billing/plans/"):
		scope.PlanID = id
	case strings.HasPrefix(route, "/shop/bots/"):
		scope.ShopBotID = id
		if item, err := strconv.Atoi(c.Param("item")); err == nil {
			scope.ShopItem, scope.ShopItemID = strings.Split(route, "/")[4], item
		}
	case strings.HasPrefix(route, "/hosts/"):
		scope.HostGroup = c.Param("groupId")
	case strings.HasPrefix(route, "/setting/"):
		scope.Settings = true
	case strings.HasPrefix(route, "/xray/"):
		scope.Xray, scope.Settings = true, true
	}
	if n := len(scope.Emails); n > 0 {
		target := strings.Join(scope.Emails[:min(n, maxAuditTargetEmails)], ", ")
		if n > maxAuditTargetEmails {
			target += fmt.Sprintf(" (+%d)", n-maxAuditTargetEmails)
		}
		return target, scope
	}
	parts := make([]string, 0, len(c.Params))
	for _, p := range c.Params {
		parts = append(parts, p.Value)
	}
	if fields, ok := body.(map[string]any); ok && len(parts) == 0 {
		for _, name := range []string{"remark", "username", "name"} {
			if text, ok := fields[name].(string); ok && text != "" {
				return text, scope
			}
		}
	}
	return strings.Join(parts, "/"), scope
}

func auditEmails(c *gin.Context, body any) []string {
	var out []string
	add := func(value any) {
		if text, ok := value.(string); ok && text != "" {
			out = append(out, text)
		}
	}
	add(c.Param("email"))
	add(c.Query("email"))
	fromFields := func(fields map[string]any) {
		if list, ok := fields["emails"].([]any); ok {
			for _, item := range list {
				add(item)
			}
		}
		if client, ok := fields["client"].(map[string]any); ok {
			add(client["email"])
		}
	}
	switch v := body.(type) {
	case map[string]any:
		fromFields(v)
	case []any:
		for _, item := range v {
			if fields, ok := item.(map[string]any); ok {
				fromFields(fields)
			}
		}
	}
	return out
}

// auditSignIn records a successful login; failed ones stay in the panel log, which cannot be flooded.
func auditSignIn(c *gin.Context, user *model.User) {
	row := &model.AuditLog{UserId: user.Id, Username: user.Username, Via: "panel", Ip: getRemoteIp(c), Action: "POST /login", Success: true}
	if err := (&service.AuditLogService{}).Record(row); err != nil {
		logger.Errorf("audit log: login of %q was not recorded: %v", user.Username, err)
	}
}
