package model

const (
	BillingKindCreate     = "create"
	BillingKindRenew      = "renew"
	BillingKindPayment    = "payment"
	BillingKindAdjustment = "adjustment"
)

// BillingAccount holds the prices and the balance of one restricted admin, in toman.
// An admin without a row, or with Billed off, sells for free but is still recorded.
type BillingAccount struct {
	UserId int  `json:"userId" gorm:"primaryKey;autoIncrement:false;column:user_id" example:"2"`
	Billed bool `json:"billed" example:"true"`
	// CustomSales allows any quota and duration at the two rates; off means plans only.
	CustomSales bool  `json:"customSales" example:"true"`
	PricePerGB  int64 `json:"pricePerGB" gorm:"column:price_per_gb" example:"2000"`
	PricePerDay int64 `json:"pricePerDay" gorm:"column:price_per_day" example:"500"`
	DebtLimit   int64 `json:"debtLimit" gorm:"column:debt_limit" example:"100000"`
	Balance     int64 `json:"balance" example:"250000"`
}

// BillingPlan is a fixed quota and duration for a fixed price; zero GB or days is unlimited.
type BillingPlan struct {
	Id      int    `json:"id" gorm:"primaryKey;autoIncrement" example:"1"`
	Name    string `json:"name" gorm:"not null" example:"30 days, 50 GB"`
	Days    int    `json:"days" example:"30"`
	TotalGB int64  `json:"totalGB" gorm:"column:total_gb" example:"50"`
	Price   int64  `json:"price" example:"150000"`
	Enabled bool   `json:"enabled" example:"true"`
}

// BillingTransaction is one line of an admin's account. Lines are only ever added: a
// mistake is corrected with an adjustment. The names outlive the admin and the client.
type BillingTransaction struct {
	Id       int64  `json:"id" gorm:"primaryKey;autoIncrement" example:"42"`
	At       int64  `json:"at" gorm:"index" example:"1735689600000"`
	UserId   int    `json:"userId" gorm:"index;column:user_id" example:"2"`
	Username string `json:"username" example:"reseller1"`
	Kind     string `json:"kind" gorm:"size:16" example:"create"` // create | renew | payment | adjustment
	Amount   int64  `json:"amount" example:"-150000"`             // negative for a sale
	Balance  int64  `json:"balance" example:"100000"`             // after this line
	ClientId int    `json:"clientId" gorm:"column:client_id" example:"14"`
	Email    string `json:"email" gorm:"index" example:"alice@example.com"`
	Plan     string `json:"plan" example:"30 days, 50 GB"`
	Bytes    int64  `json:"bytes" example:"53687091200"`   // quota sold; -1 is unlimited
	Duration int64  `json:"duration" example:"2592000000"` // time sold in ms; -1 is unlimited
	Note     string `json:"note" gorm:"type:text" example:""`
	Actor    string `json:"actor" example:"reseller1"`
}
