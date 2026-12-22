package model

const (
	ShopOrderBuy   = "buy"
	ShopOrderRenew = "renew"
	ShopOrderTest  = "test"

	ShopOrderOpen       = "open"
	ShopOrderDelivering = "delivering"
	ShopOrderDone       = "done"
	ShopOrderFailed     = "failed"
	ShopOrderCanceled   = "canceled"
	// ShopOrderUnclear is a renewal the panel died in the middle of: only a person can tell.
	ShopOrderUnclear = "unclear"

	ShopPayCard     = "card"
	ShopPayZarinpal = "zarinpal"
	ShopPayCrypto   = "crypto"

	ShopPaymentPending  = "pending"
	ShopPaymentReview   = "review"
	ShopPaymentPaid     = "paid"
	ShopPaymentRejected = "rejected"
	ShopPaymentExpired  = "expired"

	ShopWalletTopUp      = "topup"
	ShopWalletPurchase   = "purchase"
	ShopWalletRefund     = "refund"
	ShopWalletReferral   = "referral"
	ShopWalletAdjustment = "adjustment"
)

// ShopBot is one Telegram shop with its own customers, plans and money. Its clients
// belong to OwnerId, a restricted admin, or to the main admin when that is 0.
type ShopBot struct {
	Id            int    `json:"id" gorm:"primaryKey;autoIncrement" example:"1"`
	OwnerId       int    `json:"ownerId" gorm:"index;column:owner_id" example:"2"`
	Name          string `json:"name" gorm:"not null" example:"My shop"`
	Token         string `json:"token" gorm:"uniqueIndex" example:"•••wXyZ"`
	Enabled       bool   `json:"enabled" example:"true"`
	Language      string `json:"language" gorm:"size:8" example:"fa"` // fa | en
	OperatorChats string `json:"operatorChats" example:"123456789"`   // comma-separated Telegram ids
	InboundIds    []int  `json:"inboundIds" gorm:"serializer:json;type:text;column:inbound_ids" example:"[1,3]"`
	ClientPrefix  string `json:"clientPrefix" gorm:"size:32" example:"shop"`
	LimitIp       int    `json:"limitIp" gorm:"column:limit_ip" example:"2"`

	Welcome string `json:"welcome" gorm:"type:text" example:"Welcome!"`
	Help    string `json:"help" gorm:"type:text" example:"Install the app and import the link."`
	Support string `json:"support" example:"@my_support"`
	Channel string `json:"channel" example:"@my_channel"` // buyers must be members; empty is off

	CardNumber       string `json:"cardNumber" example:"6037000000000000"`
	CardHolder       string `json:"cardHolder" example:"A. Example"`
	ZarinpalKey      string `json:"zarinpalKey" example:""`
	ZarinpalCallback string `json:"zarinpalCallback" example:"https://shop.example.com/thanks"`
	NowpaymentsKey   string `json:"nowpaymentsKey" example:""`
	CryptoCurrency   string `json:"cryptoCurrency" gorm:"size:32" example:"usdttrc20"`
	UsdRate          int64  `json:"usdRate" gorm:"column:usd_rate" example:"100000"` // toman per dollar

	TestMB          int64 `json:"testMB" gorm:"column:test_mb" example:"200"`
	TestHours       int   `json:"testHours" gorm:"column:test_hours" example:"24"`
	ReferralPercent int   `json:"referralPercent" gorm:"column:referral_percent" example:"10"`
	CreatedAt       int64 `json:"createdAt" gorm:"autoCreateTime:milli" example:"1735689600000"`
}

// ShopPlan is what a bot sells; zero GB or days is unlimited. BillingPlanId resells a plan
// of the main admin, whose limits then replace these.
type ShopPlan struct {
	Id            int    `json:"id" gorm:"primaryKey;autoIncrement" example:"1"`
	BotId         int    `json:"botId" gorm:"index;column:bot_id" example:"1"`
	Name          string `json:"name" gorm:"not null" example:"30 days, 50 GB"`
	Days          int    `json:"days" example:"30"`
	TotalGB       int64  `json:"totalGB" gorm:"column:total_gb" example:"50"`
	Price         int64  `json:"price" example:"190000"`
	Enabled       bool   `json:"enabled" example:"true"`
	Sort          int    `json:"sort" example:"0"`
	BillingPlanId int    `json:"billingPlanId" gorm:"column:billing_plan_id" example:"0"`
}

type ShopDiscount struct {
	Id        int    `json:"id" gorm:"primaryKey;autoIncrement" example:"1"`
	BotId     int    `json:"botId" gorm:"uniqueIndex:idx_shop_discount_code;column:bot_id" example:"1"`
	Code      string `json:"code" gorm:"size:64;uniqueIndex:idx_shop_discount_code" example:"NOWRUZ"`
	Percent   int    `json:"percent" example:"20"`
	MaxUses   int    `json:"maxUses" gorm:"column:max_uses" example:"100"` // 0 is no limit
	Used      int    `json:"used" example:"12"`
	ExpiresAt int64  `json:"expiresAt" gorm:"column:expires_at" example:"0"` // 0 is never
	Enabled   bool   `json:"enabled" example:"true"`
}

type ShopCustomer struct {
	Id         int    `json:"id" gorm:"primaryKey;autoIncrement" example:"7"`
	BotId      int    `json:"botId" gorm:"uniqueIndex:idx_shop_customer_chat;column:bot_id" example:"1"`
	ChatId     int64  `json:"chatId" gorm:"uniqueIndex:idx_shop_customer_chat;column:chat_id" example:"123456789"`
	Username   string `json:"username" example:"alice"`
	Name       string `json:"name" example:"Alice"`
	Balance    int64  `json:"balance" example:"50000"`
	ReferrerId int    `json:"referrerId" gorm:"index;column:referrer_id" example:"0"`
	TestAt     int64  `json:"testAt" gorm:"column:test_at" example:"0"` // 0 is still available
	Blocked    bool   `json:"blocked" example:"false"`
	CreatedAt  int64  `json:"createdAt" gorm:"autoCreateTime:milli" example:"1735689600000"`
}

// ShopService ties a client to the customer that bought it. Client ids are never reused.
type ShopService struct {
	ClientId   int `json:"clientId" gorm:"primaryKey;autoIncrement:false;column:client_id"`
	BotId      int `json:"botId" gorm:"index;column:bot_id"`
	CustomerId int `json:"customerId" gorm:"index;column:customer_id"`
}

// ShopOrder keeps the price and limits it was placed with, whatever happens to the plan.
type ShopOrder struct {
	Id            int64  `json:"id" gorm:"primaryKey;autoIncrement" example:"120"`
	BotId         int    `json:"botId" gorm:"index;column:bot_id" example:"1"`
	CustomerId    int    `json:"customerId" gorm:"index;column:customer_id" example:"7"`
	Kind          string `json:"kind" gorm:"size:16" example:"buy"`          // buy | renew | test
	Status        string `json:"status" gorm:"size:16;index" example:"done"` // open | delivering | done | failed | canceled | unclear
	Plan          string `json:"plan" example:"30 days, 50 GB"`
	Bytes         int64  `json:"bytes" example:"53687091200"`   // 0 is unlimited
	Duration      int64  `json:"duration" example:"2592000000"` // ms; 0 is unlimited
	BillingPlanId int    `json:"billingPlanId" gorm:"column:billing_plan_id" example:"0"`
	ListPrice     int64  `json:"listPrice" gorm:"column:list_price" example:"190000"`
	Price         int64  `json:"price" example:"152000"`
	DiscountId    int    `json:"discountId" gorm:"index;column:discount_id" example:"0"`
	DiscountCode  string `json:"discountCode" example:"NOWRUZ"`
	ClientId      int    `json:"clientId" gorm:"column:client_id" example:"14"`
	Email         string `json:"email" gorm:"index" example:"shop-120-x7k2"`
	Message       string `json:"message" gorm:"type:text" example:""`
	CreatedAt     int64  `json:"createdAt" gorm:"index;autoCreateTime:milli" example:"1735689600000"`
	DoneAt        int64  `json:"doneAt" gorm:"index;column:done_at" example:"1735689700000"`
}

// ShopPayment brings money into a customer's wallet; one with an OrderId then pays that order.
type ShopPayment struct {
	Id           int64  `json:"id" gorm:"primaryKey;autoIncrement" example:"55"`
	BotId        int    `json:"botId" gorm:"index;column:bot_id" example:"1"`
	CustomerId   int    `json:"customerId" gorm:"index;column:customer_id" example:"7"`
	OrderId      int64  `json:"orderId" gorm:"index;column:order_id" example:"120"` // 0 is a wallet top-up
	Method       string `json:"method" gorm:"size:16" example:"card"`               // card | zarinpal | crypto
	Amount       int64  `json:"amount" example:"152000"`
	Status       string `json:"status" gorm:"size:16;index" example:"review"` // pending | review | paid | rejected | expired
	Reference    string `json:"reference" gorm:"index" example:""`            // the gateway's own id
	Url          string `json:"-"`
	Details      string `json:"details" gorm:"type:text" example:""`
	FileId       string `json:"-" gorm:"column:file_id"`
	FileUniqueId string `json:"-" gorm:"index;column:file_unique_id"`
	Actor        string `json:"actor" example:"reseller1"`
	CreatedAt    int64  `json:"createdAt" gorm:"index;autoCreateTime:milli" example:"1735689600000"`
	PaidAt       int64  `json:"paidAt" gorm:"index;column:paid_at" example:"1735689700000"`
}

// ShopWalletEntry is one line of a customer's wallet. Lines are only ever added.
type ShopWalletEntry struct {
	Id         int64  `json:"id" gorm:"primaryKey;autoIncrement" example:"300"`
	BotId      int    `json:"botId" gorm:"index;column:bot_id" example:"1"`
	CustomerId int    `json:"customerId" gorm:"index;column:customer_id" example:"7"`
	At         int64  `json:"at" gorm:"index" example:"1735689600000"`
	Kind       string `json:"kind" gorm:"size:16" example:"purchase"` // topup | purchase | refund | referral | adjustment
	Amount     int64  `json:"amount" example:"-152000"`
	Balance    int64  `json:"balance" example:"48000"`
	OrderId    int64  `json:"orderId" gorm:"index;column:order_id" example:"120"`
	PaymentId  int64  `json:"paymentId" gorm:"column:payment_id" example:"0"`
	Note       string `json:"note" gorm:"type:text" example:""`
	Actor      string `json:"actor" example:""`
}
