package service

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const (
	auditRetention     = 365 * 24 * time.Hour
	auditPruneEvery    = 500
	auditMaxChanges    = 100
	auditMaxValueBytes = 300
	auditMaxBodyBytes  = 4 << 10
	auditMaxClients    = 50
	auditMask          = "•••"
)

type AuditLogService struct{}

type AuditChange struct {
	Path string `json:"path" example:"client#12.totalGB"`
	Old  string `json:"old" example:"10737418240"`
	New  string `json:"new" example:"21474836480"`
}

// AuditLogView is a log row with its change list decoded.
type AuditLogView struct {
	Id       int64         `json:"id" example:"42"`
	At       int64         `json:"at" example:"1735689600000"`
	UserId   int           `json:"userId" example:"2"`
	Username string        `json:"username" example:"reseller1"`
	Via      string        `json:"via" example:"panel"`
	Token    string        `json:"token" example:""`
	Ip       string        `json:"ip" example:"203.0.113.7"`
	Action   string        `json:"action" example:"POST /clients/update/:email"`
	Target   string        `json:"target" example:"alice@example.com"`
	Success  bool          `json:"success" example:"true"`
	Message  string        `json:"message" example:""`
	Changes  []AuditChange `json:"changes"`
	Request  string        `json:"request" example:"{}"`
}

type AuditLogPage struct {
	Items    []AuditLogView `json:"items"`
	Total    int64          `json:"total" example:"1"`
	Page     int            `json:"page" example:"1"`
	PageSize int            `json:"pageSize" example:"25"`
}

type AuditLogParams struct {
	Page     int    `form:"page"`
	PageSize int    `form:"pageSize"`
	UserId   int    `form:"userId"`
	Search   string `form:"search"`
	Failed   bool   `form:"failed"`
}

func (s *AuditLogService) Record(row *model.AuditLog) error {
	row.At = time.Now().UnixMilli()
	db := database.GetDB()
	if err := db.Create(row).Error; err != nil {
		return err
	}
	if row.Id%auditPruneEvery != 0 {
		return nil
	}
	return db.Where("at < ?", time.Now().Add(-auditRetention).UnixMilli()).Delete(&model.AuditLog{}).Error
}

func (s *AuditLogService) List(params AuditLogParams) (*AuditLogPage, error) {
	page, size := max(params.Page, 1), params.PageSize
	if size <= 0 {
		size = clientPageDefaultSize
	}
	size = min(size, clientPageMaxSize)
	tx := database.GetDB().Model(&model.AuditLog{})
	if params.UserId != 0 {
		tx = tx.Where("user_id = ?", params.UserId)
	}
	if params.Failed {
		tx = tx.Where("success = ?", false)
	}
	if needle := strings.TrimSpace(params.Search); needle != "" {
		parts, args := clientTextSearch(caseVariants(needle), []string{"username", "token", "ip", "action", "target"})
		tx = tx.Where("("+strings.Join(parts, " OR ")+")", args...)
	}
	out := &AuditLogPage{Items: []AuditLogView{}, Page: page, PageSize: size}
	if err := tx.Session(&gorm.Session{}).Count(&out.Total).Error; err != nil {
		return nil, err
	}
	var rows []model.AuditLog
	if err := tx.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		view := AuditLogView{
			Id: r.Id, At: r.At, UserId: r.UserId, Username: r.Username, Via: r.Via, Token: r.Token, Ip: r.Ip,
			Action: r.Action, Target: r.Target, Success: r.Success, Message: r.Message, Changes: []AuditChange{}, Request: r.Request,
		}
		if r.Changes != "" {
			if err := json.Unmarshal([]byte(r.Changes), &view.Changes); err != nil {
				return nil, err
			}
		}
		out.Items = append(out.Items, view)
	}
	return out, nil
}

// AuditScope names the stored objects one request can change.
type AuditScope struct {
	Emails    []string
	InboundID int
	NodeID    int
	AdminID   int
	// BillingUserID is the admin whose account changes.
	BillingUserID int
	PlanID        int
	ShopBotID     int
	// ShopItem is the bot's object the route changes: "plans", "discounts", "customers", "orders" or "payments".
	ShopItem   string
	ShopItemID int
	HostGroup  string
	Settings   bool
	Xray       bool

	clientIDs []int
}

// Snapshot reads the current state of the scope, keyed by object.
func (s *AuditLogService) Snapshot(scope *AuditScope) map[string]any {
	out := map[string]any{}
	db := database.GetDB()
	put := func(key string, value any, drop ...string) {
		if doc, ok := auditDocument(value); ok {
			for _, field := range drop {
				delete(doc, field)
			}
			out[key] = doc
		}
	}
	if len(scope.Emails) > 0 || len(scope.clientIDs) > 0 {
		s.snapshotClients(db, scope, out)
	}
	if scope.InboundID > 0 {
		var row model.Inbound
		if db.Where("id = ?", scope.InboundID).Limit(1).Find(&row).RowsAffected == 1 {
			put("inbound", row, "clientStats", "up", "down", "lastTrafficResetTime")
			if doc, ok := out["inbound"].(map[string]any); ok {
				if settings, ok := doc["settings"].(map[string]any); ok {
					delete(settings, "clients")
				}
			}
		}
	}
	if scope.NodeID > 0 {
		var row struct {
			Id      int    `json:"id"`
			Name    string `json:"name"`
			Remark  string `json:"remark"`
			Address string `json:"address"`
			Port    int    `json:"port"`
			Enable  bool   `json:"enable"`
		}
		if db.Model(&model.Node{}).Where("id = ?", scope.NodeID).Limit(1).Find(&row).RowsAffected == 1 {
			put("node", row)
		}
	}
	if scope.AdminID > 0 {
		var row model.User
		if db.Where("id = ?", scope.AdminID).Limit(1).Find(&row).RowsAffected == 1 {
			put("admin", row)
		}
	}
	if scope.BillingUserID > 0 {
		if account, err := billingAccount(db, scope.BillingUserID); err == nil {
			put("account", account)
		}
	}
	if scope.PlanID > 0 {
		var row model.BillingPlan
		if db.Where("id = ?", scope.PlanID).Limit(1).Find(&row).RowsAffected == 1 {
			put("plan", row)
		}
	}
	if scope.ShopBotID > 0 {
		snapshotShop(db, scope, put)
	}
	if scope.HostGroup != "" {
		var rows []model.Host
		if db.Where("group_id = ?", scope.HostGroup).Order("id").Find(&rows).Error == nil {
			for _, row := range rows {
				put(fmt.Sprintf("host#%d", row.Id), row, "updatedAt")
			}
		}
	}
	if scope.Settings || scope.Xray {
		snapshotSettings(db, scope, out)
	}
	return out
}

func snapshotShop(db *gorm.DB, scope *AuditScope, put func(string, any, ...string)) {
	if scope.ShopItem == "" {
		var row model.ShopBot
		if db.Where("id = ?", scope.ShopBotID).Limit(1).Find(&row).RowsAffected == 1 {
			put("bot", row)
		}
		return
	}
	row, ok := map[string]any{
		"plans": &model.ShopPlan{}, "discounts": &model.ShopDiscount{}, "customers": &model.ShopCustomer{},
		"orders": &model.ShopOrder{}, "payments": &model.ShopPayment{},
	}[scope.ShopItem]
	if ok && db.Where("id = ? AND bot_id = ?", scope.ShopItemID, scope.ShopBotID).Limit(1).Find(row).RowsAffected == 1 {
		put(strings.TrimSuffix(scope.ShopItem, "s"), row)
	}
}

func (s *AuditLogService) snapshotClients(db *gorm.DB, scope *AuditScope, out map[string]any) {
	emails := scope.Emails[:min(len(scope.Emails), auditMaxClients)]
	var rows []model.ClientRecord
	// The ids from the first read keep a renamed client in the second one.
	if db.Where("email IN ? OR id IN ?", emails, scope.clientIDs).Find(&rows).Error != nil {
		return
	}
	for _, row := range rows {
		if !slices.Contains(scope.clientIDs, row.Id) {
			scope.clientIDs = append(scope.clientIDs, row.Id)
		}
		doc, ok := auditDocument(row)
		if !ok {
			continue
		}
		delete(doc, "updatedAt")
		var inboundIDs []int
		if db.Model(&model.ClientInbound{}).Where("client_id = ?", row.Id).Order("inbound_id").Pluck("inbound_id", &inboundIDs).Error == nil {
			doc["inboundIds"] = fmt.Sprint(inboundIDs)
		}
		out[fmt.Sprintf("client#%d", row.Id)] = doc
	}
}

func snapshotSettings(db *gorm.DB, scope *AuditScope, out map[string]any) {
	var rows []model.Setting
	if db.Find(&rows).Error != nil {
		return
	}
	settings := map[string]any{}
	for _, row := range rows {
		if row.Key != "xrayTemplateConfig" {
			settings[row.Key] = row.Value
			continue
		}
		var template any
		if scope.Xray && json.Unmarshal([]byte(row.Value), &template) == nil {
			out["xray"] = template
		}
	}
	if scope.Settings {
		out["settings"] = settings
	}
}

func auditDocument(value any) (map[string]any, bool) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, false
	}
	var doc map[string]any
	return doc, json.Unmarshal(raw, &doc) == nil
}

// AuditDiff lists the leaves that differ, with secrets masked.
func AuditDiff(before, after map[string]any) []AuditChange {
	changes := []AuditChange{}
	diffAuditValue("", "", before, after, &changes)
	return changes
}

func diffAuditValue(path, key string, before, after any, changes *[]AuditChange) {
	if len(*changes) >= auditMaxChanges || reflect.DeepEqual(before, after) {
		return
	}
	join := func(child string) string {
		if path == "" {
			return child
		}
		return path + "." + child
	}
	oldMap, oldIsMap := before.(map[string]any)
	newMap, newIsMap := after.(map[string]any)
	if (oldIsMap || before == nil) && (newIsMap || after == nil) {
		names := make([]string, 0, len(oldMap)+len(newMap))
		for name := range oldMap {
			names = append(names, name)
		}
		for name := range newMap {
			if _, ok := oldMap[name]; !ok {
				names = append(names, name)
			}
		}
		slices.Sort(names)
		for _, name := range names {
			diffAuditValue(join(name), name, oldMap[name], newMap[name], changes)
		}
		return
	}
	oldList, oldIsList := before.([]any)
	newList, newIsList := after.([]any)
	if oldIsList && newIsList {
		for i := range max(len(oldList), len(newList)) {
			var a, b any
			if i < len(oldList) {
				a = oldList[i]
			}
			if i < len(newList) {
				b = newList[i]
			}
			diffAuditValue(join(fmt.Sprint(i)), key, a, b, changes)
		}
		return
	}
	*changes = append(*changes, AuditChange{Path: path, Old: auditValue(key, before), New: auditValue(key, after)})
}

func auditValue(key string, value any) string {
	if value == nil || value == "" {
		return ""
	}
	if _, isFlag := value.(bool); !isFlag && isAuditSecret(key, value) {
		return auditMask
	}
	text, ok := value.(string)
	if !ok {
		raw, _ := json.Marshal(maskAuditSecrets(value))
		text = string(raw)
	}
	return truncateAudit(text, auditMaxValueBytes)
}

func truncateAudit(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}

var auditSecretNames = []string{"uuid", "auth", "subid", "pass", "psk", "seed", "license"}

func isAuditSecret(key string, value any) bool {
	key = strings.ToLower(key)
	text, isText := value.(string)
	// A client's credential travels as "id"; row ids are numbers.
	if (key == "id" && isText) || slices.Contains(auditSecretNames, key) {
		return true
	}
	if isText && strings.Contains(text, "://") && strings.Contains(text, "@") {
		return true
	}
	if strings.HasSuffix(key, "key") && !strings.HasSuffix(key, "publickey") {
		return true
	}
	for _, part := range []string{"password", "token", "secret", "webhookurl", "twofactorcode"} {
		if strings.Contains(key, part) {
			return true
		}
	}
	return false
}

func maskAuditSecrets(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if _, isFlag := item.(bool); !isFlag && item != nil && item != "" && isAuditSecret(key, item) {
				out[key] = auditMask
			} else {
				out[key] = maskAuditSecrets(item)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = maskAuditSecrets(item)
		}
		return out
	case string:
		// Inbound settings and imports travel as JSON text inside the body.
		var nested any
		if strings.HasPrefix(v, "{") || strings.HasPrefix(v, "[") {
			if json.Unmarshal([]byte(v), &nested) == nil {
				return maskAuditSecrets(nested)
			}
		}
	}
	return value
}

// AuditRequest renders a decoded request body for the log.
func AuditRequest(body any) string {
	if body == nil {
		return ""
	}
	raw, err := json.Marshal(maskAuditSecrets(body))
	if err != nil {
		return ""
	}
	return truncateAudit(string(raw), auditMaxBodyBytes)
}
