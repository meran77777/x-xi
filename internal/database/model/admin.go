package model

import "slices"

// UserRoleOwner marks the main admin. Every other value is restricted, so a row that
// was never classified gets the least access.
const UserRoleOwner = "owner"

const (
	AdminPermClientCreate = "client.create"
	AdminPermClientEdit   = "client.edit"
	AdminPermClientReset  = "client.reset"
	AdminPermClientDelete = "client.delete"
	// AdminPermShopBots lets an admin run its own shop bots, which sell on its account.
	AdminPermShopBots = "shop.bots"
)

func AdminPermissions() []string {
	return []string{AdminPermClientCreate, AdminPermClientEdit, AdminPermClientReset, AdminPermClientDelete, AdminPermShopBots}
}

func (u *User) IsOwner() bool { return u != nil && u.Role == UserRoleOwner }

func (u *User) Can(permission string) bool {
	return u.IsOwner() || (u != nil && !u.Disabled && slices.Contains(u.Permissions, permission))
}

// ClientOwner names the restricted admin a client belongs to; a client without a row
// belongs to the main admin. Client ids are never reused, so a stale row matches nothing.
type ClientOwner struct {
	ClientId int `json:"clientId" gorm:"primaryKey;autoIncrement:false;column:client_id"`
	UserId   int `json:"userId" gorm:"not null;index;column:user_id"`
}

func (ClientOwner) TableName() string { return "client_owners" }

// AuditLog is one state-changing panel request.
type AuditLog struct {
	Id       int64  `json:"id" gorm:"primaryKey;autoIncrement"`
	At       int64  `json:"at" gorm:"index"`
	UserId   int    `json:"userId" gorm:"index"`
	Username string `json:"username"`
	Via      string `json:"via" gorm:"size:16"` // panel | token | bot
	Token    string `json:"token"`              // API token name when via is "token", or the shop bot's name
	Ip       string `json:"ip"`
	Action   string `json:"action" gorm:"index"`
	Target   string `json:"target" gorm:"type:text"`
	Success  bool   `json:"success"`
	Message  string `json:"message" gorm:"type:text"`
	Changes  string `json:"changes" gorm:"type:text"` // JSON array of {path, old, new}, secrets masked
	Request  string `json:"request" gorm:"type:text"` // JSON request body, secrets masked
}
