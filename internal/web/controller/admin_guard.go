package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/wirecodec"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/shop"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

const maxRestrictedBodyBytes = 4 << 20

var (
	errAdminForbidden  = errors.New("your account is not permitted to do this")
	errInboundNotGiven = errors.New("this inbound is not available to your account")
)

// restrictedUser returns the signed-in admin when it is not the main admin.
func restrictedUser(c *gin.Context) *model.User {
	user := session.GetLoginUser(c)
	if user == nil || user.IsOwner() {
		return nil
	}
	return user
}

func restrictedUserID(c *gin.Context) int {
	if user := restrictedUser(c); user != nil {
		return user.Id
	}
	return 0
}

// adminRequest is one request of a restricted admin, with its body already read.
type adminRequest struct {
	c       *gin.Context
	user    *model.User
	body    []byte
	clients service.ClientService
}

func (r *adminRequest) bind(dst any) error {
	// Decode like the handlers do: the first JSON value, into the handler's own type.
	if err := json.NewDecoder(bytes.NewReader(r.body)).Decode(dst); err != nil {
		return err
	}
	return nil
}

func (r *adminRequest) ownsEmails(emails []string) error {
	if len(emails) == 0 {
		return errAdminForbidden
	}
	owned, err := r.clients.OwnedEmails(r.user.Id, emails)
	if err != nil {
		return err
	}
	if len(owned) != len(emails) {
		return service.ErrClientNotOwned
	}
	return nil
}

func (r *adminRequest) ownsColumn(column string, value any) error {
	ok, err := r.clients.OwnsClient(r.user.Id, column, value)
	if err != nil {
		return err
	}
	if !ok {
		return service.ErrClientNotOwned
	}
	return nil
}

func (r *adminRequest) hasInbounds(ids []int) error {
	for _, id := range ids {
		if !slices.Contains(r.user.InboundIds, id) {
			return errInboundNotGiven
		}
	}
	return nil
}

func adminAnyone(*adminRequest) error { return nil }

func adminOwnClient(r *adminRequest) error {
	email := r.c.Param("email")
	if email == "" {
		email = r.c.Query("email")
	}
	return r.ownsEmails([]string{email})
}

func adminOwnSubID(r *adminRequest) error { return r.ownsColumn("sub_id", r.c.Param("subId")) }

func adminOwnClientID(r *adminRequest) error {
	id, err := strconv.Atoi(r.c.Param("id"))
	if err != nil {
		return errAdminForbidden
	}
	return r.ownsColumn("id", id)
}

// adminOwnBulk covers every bulk body; group and selection scopes reach past the caller's clients.
func adminOwnBulk(r *adminRequest) error {
	var body struct {
		Emails        []string                    `json:"emails"`
		InboundIds    []int                       `json:"inboundIds"`
		Group         string                      `json:"group"`
		ScopeToken    string                      `json:"scopeToken"`
		Selection     json.RawMessage             `json:"selection"`
		ExternalLinks []service.ExternalLinkInput `json:"externalLinks"`
	}
	if err := r.bind(&body); err != nil {
		return err
	}
	if body.Group != "" || body.ScopeToken != "" || (len(body.Selection) > 0 && string(body.Selection) != "null") {
		return errAdminForbidden
	}
	if err := r.hasInbounds(body.InboundIds); err != nil {
		return err
	}
	if err := r.externalLinksAllowed(body.ExternalLinks, ""); err != nil {
		return err
	}
	return r.ownsEmails(body.Emails)
}

// externalLinksAllowed refuses new remote subscriptions: the server itself fetches those URLs.
func (r *adminRequest) externalLinksAllowed(links []service.ExternalLinkInput, email string) error {
	var stored []string
	for _, link := range links {
		if link.Kind != model.ExternalLinkKindSubscription {
			continue
		}
		if stored == nil && email != "" {
			var err error
			if stored, err = r.clients.ExternalSubscriptionURLs(email); err != nil {
				return err
			}
		}
		if !slices.Contains(stored, strings.TrimSpace(link.Value)) {
			return errors.New("your account cannot add an external subscription")
		}
	}
	return nil
}

func adminOwnExternalLinks(r *adminRequest) error {
	var body externalLinksBody
	if err := r.bind(&body); err != nil {
		return err
	}
	if err := adminOwnClient(r); err != nil {
		return err
	}
	return r.externalLinksAllowed(body.ExternalLinks, r.c.Param("email"))
}

// adminFreeReset refuses a billed admin: a reset would hand the sold quota out again.
func adminFreeReset(owns func(*adminRequest) error) func(*adminRequest) error {
	return func(r *adminRequest) error {
		if err := owns(r); err != nil {
			return err
		}
		account, err := (&service.BillingService{}).Account(r.user.Id)
		if err != nil {
			return err
		}
		if account.Billed {
			return service.ErrBilledReset
		}
		return nil
	}
}

func adminOwnAttachment(r *adminRequest) error {
	var body attachDetachBody
	if err := r.bind(&body); err != nil {
		return err
	}
	if err := r.hasInbounds(body.InboundIds); err != nil {
		return err
	}
	return adminOwnClient(r)
}

func (r *adminRequest) createAllowed(payload service.ClientCreatePayload) error {
	if len(payload.InboundIds) == 0 {
		return errInboundNotGiven
	}
	if err := r.hasInbounds(payload.InboundIds); err != nil {
		return err
	}
	taken, err := r.clients.EmailExists(payload.Client.Email)
	if err != nil {
		return err
	}
	if taken {
		if err := r.ownsEmails([]string{strings.TrimSpace(payload.Client.Email)}); err != nil {
			return err
		}
	}
	return serverWideFieldsUnchanged(payload.Client, model.Client{}, func(string) bool { return true })
}

// serverWideFieldsUnchanged guards the client fields that act outside the client itself:
// shared groups, host rules, reverse tunnels and ports opened on the server.
func serverWideFieldsUnchanged(client, stored model.Client, sent func(string) bool) error {
	reverseTag := func(r *model.ClientReverse) string {
		if r == nil {
			return ""
		}
		return r.Tag
	}
	same := map[string]bool{
		"group":             strings.TrimSpace(client.Group) == strings.TrimSpace(stored.Group),
		"clientHostRuleIds": slices.Equal(client.ClientHostRuleIds, stored.ClientHostRuleIds),
		"reverse":           reverseTag(client.Reverse) == reverseTag(stored.Reverse),
		"forwardedPorts":    client.ForwardedPortsSpec() == stored.ForwardedPortsSpec(),
	}
	for field, unchanged := range same {
		if sent(field) && !unchanged {
			return errors.New("your account cannot change " + field)
		}
	}
	return nil
}

func adminCreateClient(r *adminRequest) error {
	var payload service.ClientCreatePayload
	if err := r.bind(&payload); err != nil {
		return err
	}
	return r.createAllowed(payload)
}

func adminBulkCreateClients(r *adminRequest) error {
	var payloads []service.ClientCreatePayload
	if err := r.bind(&payloads); err != nil {
		return err
	}
	for _, payload := range payloads {
		if err := r.createAllowed(payload); err != nil {
			return err
		}
	}
	return nil
}

func adminUpdateClient(r *adminRequest) error {
	if err := adminOwnClient(r); err != nil {
		return err
	}
	if err := r.hasInbounds(parseInboundIdsQuery(r.c.Query("inboundIds"))); err != nil {
		return err
	}
	email := r.c.Param("email")
	if email == "" {
		email = r.c.Query("email")
	}
	record, err := r.clients.GetRecordByEmail(nil, email)
	if err != nil {
		return err
	}
	var client model.Client
	var sent map[string]json.RawMessage
	if err := json.Unmarshal(r.body, &client); err != nil {
		return err
	}
	if err := json.Unmarshal(r.body, &sent); err != nil {
		return err
	}
	return serverWideFieldsUnchanged(client, *record.ToClient(), func(field string) bool {
		for name := range sent {
			if strings.EqualFold(name, field) {
				return true
			}
		}
		return false
	})
}

func adminOwnInbounds(r *adminRequest) error {
	var body struct {
		InboundIds []int `json:"inboundIds"`
	}
	if err := r.bind(&body); err != nil {
		return err
	}
	return r.hasInbounds(body.InboundIds)
}

// adminOwnBot covers everything under a bot: each of its handlers looks up by the bot id too.
func adminOwnBot(r *adminRequest) error {
	id, err := strconv.Atoi(r.c.Param("id"))
	if err != nil {
		return errAdminForbidden
	}
	ok, err := (&shop.Service{}).OwnsBot(r.user.Id, id)
	if err != nil {
		return err
	}
	if !ok {
		return shop.ErrBotNotFound
	}
	return nil
}

func adminUpdateBot(r *adminRequest) error {
	if err := adminOwnBot(r); err != nil {
		return err
	}
	return adminOwnInbounds(r)
}

type adminRule struct {
	permission string
	check      func(*adminRequest) error
}

// restrictedAdminRules is the whole API of a restricted admin: a route that is missing
// here is refused, so a new route stays closed until someone decides otherwise.
var restrictedAdminRules = map[string]adminRule{
	"POST /account/password":        {"", adminAnyone},
	"GET /audit/list":               {"", adminAnyone},
	"GET /billing/account":          {"", adminAnyone},
	"GET /billing/plans":            {"", adminAnyone},
	"GET /billing/transactions":     {"", adminAnyone},
	"GET /inbounds/options":         {"", adminAnyone},
	"GET /hosts/list":               {"", adminAnyone},
	"POST /setting/defaultSettings": {"", adminAnyone},

	"GET /clients/list/paged":          {"", adminAnyone},
	"POST /clients/onlines":            {"", adminAnyone},
	"POST /clients/renewalPreview":     {"", adminAnyone},
	"GET /clients/get":                 {"", adminOwnClient},
	"GET /clients/get/:email":          {"", adminOwnClient},
	"GET /clients/traffic/:email":      {"", adminOwnClient},
	"GET /clients/usageHistory/:email": {"", adminOwnClient},
	"GET /clients/links/:email":        {"", adminOwnClient},
	"POST /clients/ips/:email":         {"", adminOwnClient},
	"POST /clients/hwids/:email":       {"", adminOwnClient},
	"GET /clients/wireguardDevices":    {"", adminOwnClient},
	"GET /clients/subLinks/:subId":     {"", adminOwnSubID},
	"POST /clients/subLinks/lookup":    {"", adminOwnBulk},
	"POST /clients/happLink/:id":       {"", adminOwnClientID},

	"POST /clients/add":        {model.AdminPermClientCreate, adminCreateClient},
	"POST /clients/bulkCreate": {model.AdminPermClientCreate, adminBulkCreateClients},

	"POST /clients/update":                       {model.AdminPermClientEdit, adminUpdateClient},
	"POST /clients/update/:email":                {model.AdminPermClientEdit, adminUpdateClient},
	"POST /clients/:email/attach":                {model.AdminPermClientEdit, adminOwnAttachment},
	"POST /clients/:email/detach":                {model.AdminPermClientEdit, adminOwnAttachment},
	"POST /clients/:email/externalLinks":         {model.AdminPermClientEdit, adminOwnExternalLinks},
	"POST /clients/renew":                        {model.AdminPermClientEdit, adminOwnBulk},
	"POST /clients/bulkAdjust":                   {model.AdminPermClientEdit, adminOwnBulk},
	"POST /clients/bulkEnable":                   {model.AdminPermClientEdit, adminOwnBulk},
	"POST /clients/bulkDisable":                  {model.AdminPermClientEdit, adminOwnBulk},
	"POST /clients/bulkAttach":                   {model.AdminPermClientEdit, adminOwnBulk},
	"POST /clients/bulkDetach":                   {model.AdminPermClientEdit, adminOwnBulk},
	"POST /clients/clearIps/:email":              {model.AdminPermClientEdit, adminOwnClient},
	"DELETE /clients/hwids/:email":               {model.AdminPermClientEdit, adminOwnClient},
	"DELETE /clients/hwids/:email/:id":           {model.AdminPermClientEdit, adminOwnClient},
	"POST /clients/hwids/:email/:id/block":       {model.AdminPermClientEdit, adminOwnClient},
	"POST /clients/wireguardDevices":             {model.AdminPermClientEdit, adminOwnClient},
	"PUT /clients/wireguardDevices/limit":        {model.AdminPermClientEdit, adminOwnClient},
	"PATCH /clients/wireguardDevices/:deviceId":  {model.AdminPermClientEdit, adminOwnClient},
	"DELETE /clients/wireguardDevices/:deviceId": {model.AdminPermClientEdit, adminOwnClient},

	"POST /clients/resetTraffic/:email": {model.AdminPermClientReset, adminFreeReset(adminOwnClient)},
	"POST /clients/bulkResetTraffic":    {model.AdminPermClientReset, adminFreeReset(adminOwnBulk)},

	"POST /clients/del":        {model.AdminPermClientDelete, adminOwnClient},
	"POST /clients/del/:email": {model.AdminPermClientDelete, adminOwnClient},
	"POST /clients/bulkDel":    {model.AdminPermClientDelete, adminOwnBulk},

	"GET /shop/bots":                             {model.AdminPermShopBots, adminAnyone},
	"POST /shop/bots/add":                        {model.AdminPermShopBots, adminOwnInbounds},
	"POST /shop/bots/update/:id":                 {model.AdminPermShopBots, adminUpdateBot},
	"POST /shop/bots/del/:id":                    {model.AdminPermShopBots, adminOwnBot},
	"GET /shop/bots/:id/plans":                   {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/plans/add":              {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/plans/update/:item":     {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/plans/del/:item":        {model.AdminPermShopBots, adminOwnBot},
	"GET /shop/bots/:id/discounts":               {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/discounts/add":          {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/discounts/update/:item": {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/discounts/del/:item":    {model.AdminPermShopBots, adminOwnBot},
	"GET /shop/bots/:id/orders":                  {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/orders/resolve/:item":   {model.AdminPermShopBots, adminOwnBot},
	"GET /shop/bots/:id/payments":                {model.AdminPermShopBots, adminOwnBot},
	"GET /shop/bots/:id/payments/receipt/:item":  {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/payments/approve/:item": {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/payments/reject/:item":  {model.AdminPermShopBots, adminOwnBot},
	"GET /shop/bots/:id/customers":               {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/customers/wallet/:item": {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/customers/block/:item":  {model.AdminPermShopBots, adminOwnBot},
	"GET /shop/bots/:id/wallet":                  {model.AdminPermShopBots, adminOwnBot},
	"GET /shop/bots/:id/report":                  {model.AdminPermShopBots, adminOwnBot},
	"POST /shop/bots/:id/broadcast":              {model.AdminPermShopBots, adminOwnBot},
}

func denyAdminRequest(c *gin.Context, status int, err error) {
	c.AbortWithStatusJSON(status, gin.H{"success": false, "msg": err.Error()})
}

// enforceAdminAccess confines a restricted admin to its rules and its own clients.
func (a *APIController) enforceAdminAccess(c *gin.Context) {
	user := restrictedUser(c)
	if user == nil {
		c.Next()
		return
	}
	rule, ok := restrictedAdminRules[c.Request.Method+" "+relAPIPath(c.FullPath())]
	if !ok || (rule.permission != "" && !user.Can(rule.permission)) {
		denyAdminRequest(c, http.StatusForbidden, errAdminForbidden)
		return
	}
	// These headers make a handler trust the caller as a master panel.
	c.Request.Header.Del(wirecodec.MasterPushHeader)
	c.Request.Header.Del(wirecodec.MasterGuidHeader)

	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxRestrictedBodyBytes))
	if err != nil {
		denyAdminRequest(c, http.StatusRequestEntityTooLarge, err)
		return
	}
	c.Request.Body = io.NopCloser(bytes.NewReader(body))
	if err := rule.check(&adminRequest{c: c, user: user, body: body}); err != nil {
		denyAdminRequest(c, http.StatusForbidden, err)
		return
	}
	c.Next()
}
