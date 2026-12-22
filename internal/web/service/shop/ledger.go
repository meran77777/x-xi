package shop

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/random"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const orderLifetime = 24 * time.Hour

var (
	errWalletShort   = errors.New("the wallet does not have enough money")
	errOrderClosed   = errors.New("this order is no longer open")
	errPaymentClosed = errors.New("this payment was already decided")
	errTestUsed      = errors.New("the test account was already used")
	errDiscount      = errors.New("this discount code is not valid")
)

func nowMs() int64 { return time.Now().UnixMilli() }

// moveWallet is the only place that changes a balance, and never takes it below zero.
func moveWallet(tx *gorm.DB, entry model.ShopWalletEntry) error {
	if entry.Amount == 0 {
		return nil
	}
	moved := tx.Model(&model.ShopCustomer{}).
		Where("id = ? AND bot_id = ? AND balance + ? >= 0", entry.CustomerId, entry.BotId, entry.Amount).
		UpdateColumn("balance", gorm.Expr("balance + ?", entry.Amount))
	if moved.Error != nil {
		return moved.Error
	}
	if moved.RowsAffected == 0 {
		return errWalletShort
	}
	if err := tx.Model(&model.ShopCustomer{}).Where("id = ?", entry.CustomerId).Pluck("balance", &entry.Balance).Error; err != nil {
		return err
	}
	entry.At = nowMs()
	return tx.Create(&entry).Error
}

// customerFor finds or adds the customer; only a new one takes the referrer.
func customerFor(botID int, chatID int64, username, name string, referrerID int) (*model.ShopCustomer, error) {
	db := database.GetDB()
	customer := &model.ShopCustomer{}
	find := func() error {
		return db.Where("bot_id = ? AND chat_id = ?", botID, chatID).Limit(1).Find(customer).Error
	}
	if err := find(); err != nil {
		return nil, err
	}
	if customer.Id != 0 {
		if customer.Username != username || customer.Name != name {
			customer.Username, customer.Name = username, name
			return customer, db.Model(customer).Select("username", "name").Updates(customer).Error
		}
		return customer, nil
	}
	if referrerID != 0 {
		var known int64
		if err := db.Model(&model.ShopCustomer{}).Where("id = ? AND bot_id = ?", referrerID, botID).Count(&known).Error; err != nil {
			return nil, err
		}
		if known == 0 {
			referrerID = 0
		}
	}
	created := model.ShopCustomer{BotId: botID, ChatId: chatID, Username: username, Name: name, ReferrerId: referrerID}
	if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&created).Error; err != nil {
		return nil, err
	}
	return customer, find()
}

func clientName(bot *model.ShopBot) string {
	prefix := bot.ClientPrefix
	if prefix == "" {
		prefix = "shop"
	}
	return fmt.Sprintf("%s-%d-%s", prefix, bot.Id, random.NumLower(8))
}

// placeOrder records the plan's current price and limits and drops the customer's other
// unpaid orders. renewClientID is 0 for a new service.
func placeOrder(bot *model.ShopBot, customer *model.ShopCustomer, planID, renewClientID int) (*model.ShopOrder, error) {
	db := database.GetDB()
	plan := &model.ShopPlan{}
	if err := db.Where("id = ? AND bot_id = ? AND enabled = ?", planID, bot.Id, true).Limit(1).Find(plan).Error; err != nil {
		return nil, err
	}
	if plan.Id == 0 {
		return nil, errors.New("this plan is not on sale")
	}
	if plan.BillingPlanId != 0 {
		base, err := (&service.BillingService{}).PlanOnSale(plan.BillingPlanId)
		if err != nil {
			return nil, err
		}
		plan.Days, plan.TotalGB = base.Days, base.TotalGB
	}
	// Refused before the customer pays, not after.
	if _, err := sellableInbounds(db, bot); err != nil {
		return nil, err
	}
	order := &model.ShopOrder{
		BotId: bot.Id, CustomerId: customer.Id, Kind: model.ShopOrderBuy, Status: model.ShopOrderOpen, Plan: plan.Name,
		Bytes: plan.TotalGB * bytesPerGB, Duration: int64(plan.Days) * msPerDay, BillingPlanId: plan.BillingPlanId,
		ListPrice: plan.Price, Price: plan.Price, Email: clientName(bot),
	}
	if renewClientID != 0 {
		client, err := customerService(bot, customer.Id, renewClientID)
		if err != nil {
			return nil, err
		}
		order.Kind, order.ClientId, order.Email = model.ShopOrderRenew, client.Id, client.Email
	}
	if err := closeOrders(db.Where("customer_id = ?", customer.Id)); err != nil {
		return nil, err
	}
	return order, db.Create(order).Error
}

// closeOrders cancels the open orders of the scope that no payment is waiting for.
func closeOrders(scope *gorm.DB) error {
	var orders []model.ShopOrder
	err := scope.Where("status = ? AND id NOT IN (SELECT order_id FROM shop_payments WHERE status IN ?)", model.ShopOrderOpen,
		[]string{model.ShopPaymentPending, model.ShopPaymentReview}).Find(&orders).Error
	if err != nil {
		return err
	}
	for _, order := range orders {
		if err := cancelOrder(order.BotId, order.CustomerId, order.Id); err != nil && !errors.Is(err, errOrderClosed) {
			return err
		}
	}
	return nil
}

func cancelOrder(botID, customerID int, id int64) error {
	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		order, err := advanceOrder(tx, id, model.ShopOrderCanceled, model.ShopOrderOpen)
		if err != nil {
			return err
		}
		if order.BotId != botID || order.CustomerId != customerID {
			return errOrderClosed
		}
		return releaseHolds(tx, order)
	})
}

// advanceOrder moves an order on only if it still has the expected status, so of two
// concurrent decisions exactly one wins.
func advanceOrder(tx *gorm.DB, id int64, to string, from ...string) (*model.ShopOrder, error) {
	moved := tx.Model(&model.ShopOrder{}).Where("id = ? AND status IN ?", id, from).Update("status", to)
	if moved.Error != nil {
		return nil, moved.Error
	}
	if moved.RowsAffected == 0 {
		return nil, errOrderClosed
	}
	order := &model.ShopOrder{}
	return order, tx.Where("id = ?", id).Take(order).Error
}

// releaseHolds gives back the discount use and the test account of an order that delivered nothing.
func releaseHolds(tx *gorm.DB, order *model.ShopOrder) error {
	if order.Kind == model.ShopOrderTest {
		return tx.Model(&model.ShopCustomer{}).Where("id = ?", order.CustomerId).UpdateColumn("test_at", 0).Error
	}
	if order.DiscountId == 0 {
		return nil
	}
	return tx.Model(&model.ShopDiscount{}).Where("id = ? AND used > 0", order.DiscountId).UpdateColumn("used", gorm.Expr("used - 1")).Error
}

// applyDiscount reserves one use of the code for the order; a customer can use a code once.
func applyDiscount(botID, customerID int, orderID int64, code string) (*model.ShopOrder, error) {
	order := &model.ShopOrder{}
	err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		discount := &model.ShopDiscount{}
		if err := tx.Where("bot_id = ? AND code = ?", botID, normalizeCode(code)).Limit(1).Find(discount).Error; err != nil {
			return err
		}
		if discount.Id == 0 {
			return errDiscount
		}
		// The write comes first: it serializes two uses of the last one.
		reserved := tx.Model(&model.ShopDiscount{}).
			Where("id = ? AND enabled = ? AND (max_uses = 0 OR used < max_uses) AND (expires_at = 0 OR expires_at > ?)", discount.Id, true, nowMs()).
			UpdateColumn("used", gorm.Expr("used + 1"))
		if reserved.Error != nil {
			return reserved.Error
		}
		if reserved.RowsAffected == 0 {
			return errDiscount
		}
		var before int64
		if err := tx.Model(&model.ShopOrder{}).Where("customer_id = ? AND discount_id = ? AND status NOT IN ?", customerID, discount.Id,
			[]string{model.ShopOrderCanceled, model.ShopOrderFailed}).Count(&before).Error; err != nil {
			return err
		}
		if before > 0 {
			return errDiscount
		}
		// A payment for the full price may already be on its way.
		var paying int64
		if err := tx.Model(&model.ShopPayment{}).Where("order_id = ? AND status IN ?", orderID,
			[]string{model.ShopPaymentPending, model.ShopPaymentReview}).Count(&paying).Error; err != nil {
			return err
		}
		if paying > 0 {
			return errOrderClosed
		}
		saved := tx.Model(&model.ShopOrder{}).
			Where("id = ? AND bot_id = ? AND customer_id = ? AND status = ? AND discount_id = 0", orderID, botID, customerID, model.ShopOrderOpen).
			Updates(map[string]any{"discount_id": discount.Id, "discount_code": discount.Code, "price": gorm.Expr("list_price - list_price * ? / 100", discount.Percent)})
		if saved.Error != nil {
			return saved.Error
		}
		if saved.RowsAffected == 0 {
			return errOrderClosed
		}
		return tx.Where("id = ?", orderID).Take(order).Error
	})
	return order, err
}

func customerOrder(botID, customerID int, id int64) (*model.ShopOrder, error) {
	order := &model.ShopOrder{}
	err := database.GetDB().Where("id = ? AND bot_id = ? AND customer_id = ?", id, botID, customerID).Take(order).Error
	if database.IsNotFound(err) {
		return nil, errOrderClosed
	}
	return order, err
}

// soldClients is what the customer bought and the bot's owner still holds: a client moved
// to another admin must not be read or renewed at that admin's expense.
func soldClients(bot *model.ShopBot, customerID int) *gorm.DB {
	return database.GetDB().
		Joins("JOIN shop_services ss ON ss.client_id = clients.id AND ss.bot_id = ? AND ss.customer_id = ?", bot.Id, customerID).
		Joins("LEFT JOIN client_owners co ON co.client_id = clients.id").
		Where("COALESCE(co.user_id, 0) = ?", bot.OwnerId)
}

func customerServices(bot *model.ShopBot, customerID int) ([]model.ClientRecord, error) {
	var clients []model.ClientRecord
	err := soldClients(bot, customerID).Order("clients.id DESC").Find(&clients).Error
	return clients, err
}

func customerService(bot *model.ShopBot, customerID, clientID int) (*model.ClientRecord, error) {
	client := &model.ClientRecord{}
	err := soldClients(bot, customerID).Where("clients.id = ?", clientID).Limit(1).Find(client).Error
	if err == nil && client.Id == 0 {
		err = errors.New("this service no longer exists")
	}
	return client, err
}

// zarinpalReuse is how long a payment page is offered again; the gateway closes it soon after.
const zarinpalReuse = 10 * time.Minute

// startPayment opens a payment for what the wallet lacks, or returns the one already open.
func startPayment(customer *model.ShopCustomer, order *model.ShopOrder, method string, amount int64) (*model.ShopPayment, error) {
	payment := &model.ShopPayment{BotId: customer.BotId, CustomerId: customer.Id, Method: method, Amount: amount, Status: model.ShopPaymentPending}
	if order != nil {
		if order.Status != model.ShopOrderOpen {
			return nil, errOrderClosed
		}
		payment.OrderId = order.Id
	}
	open := &model.ShopPayment{}
	db := database.GetDB()
	oldest := int64(0)
	if method == model.ShopPayZarinpal {
		oldest = time.Now().Add(-zarinpalReuse).UnixMilli()
	}
	if err := db.Where("customer_id = ? AND order_id = ? AND method = ? AND amount = ? AND status = ? AND created_at >= ?", customer.Id, payment.OrderId, method, amount, model.ShopPaymentPending, oldest).
		Order("id DESC").Limit(1).Find(open).Error; err != nil {
		return nil, err
	}
	if open.Id != 0 {
		return open, nil
	}
	return payment, db.Create(payment).Error
}

// attachReceipt sends the customer's newest unpaid card payment to review.
func attachReceipt(customer *model.ShopCustomer, fileID, uniqueID string) (payment *model.ShopPayment, seenBefore bool, err error) {
	db := database.GetDB()
	payment = &model.ShopPayment{}
	if err := db.Where("customer_id = ? AND method = ? AND status = ?", customer.Id, model.ShopPayCard, model.ShopPaymentPending).
		Order("id DESC").Limit(1).Find(payment).Error; err != nil || payment.Id == 0 {
		return nil, false, err
	}
	var before int64
	if err := db.Model(&model.ShopPayment{}).Where("bot_id = ? AND file_unique_id = ?", customer.BotId, uniqueID).Count(&before).Error; err != nil {
		return nil, false, err
	}
	sent := db.Model(&model.ShopPayment{}).Where("id = ? AND status = ?", payment.Id, model.ShopPaymentPending).
		Updates(map[string]any{"status": model.ShopPaymentReview, "file_id": fileID, "file_unique_id": uniqueID})
	if sent.Error != nil {
		return nil, false, sent.Error
	}
	if sent.RowsAffected == 0 {
		return nil, false, errPaymentClosed
	}
	payment.Status, payment.FileId, payment.FileUniqueId = model.ShopPaymentReview, fileID, uniqueID
	return payment, before > 0, nil
}

// confirmPayment credits the wallet once, however many times and from wherever it is called.
func confirmPayment(botID int, id int64, actor string, from ...string) (*model.ShopPayment, error) {
	payment := &model.ShopPayment{}
	err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		paid := tx.Model(&model.ShopPayment{}).Where("id = ? AND bot_id = ? AND status IN ?", id, botID, from).
			Updates(map[string]any{"status": model.ShopPaymentPaid, "paid_at": nowMs(), "actor": actor})
		if paid.Error != nil {
			return paid.Error
		}
		if paid.RowsAffected == 0 {
			return errPaymentClosed
		}
		if err := tx.Where("id = ?", id).Take(payment).Error; err != nil {
			return err
		}
		return moveWallet(tx, model.ShopWalletEntry{
			BotId: botID, CustomerId: payment.CustomerId, Kind: model.ShopWalletTopUp, Amount: payment.Amount,
			OrderId: payment.OrderId, PaymentId: payment.Id, Actor: actor,
		})
	})
	return payment, err
}

func rejectPayment(botID int, id int64, actor string) (*model.ShopPayment, error) {
	db := database.GetDB()
	rejected := db.Model(&model.ShopPayment{}).Where("id = ? AND bot_id = ? AND status = ?", id, botID, model.ShopPaymentReview).
		Updates(map[string]any{"status": model.ShopPaymentRejected, "actor": actor})
	if rejected.Error != nil {
		return nil, rejected.Error
	}
	if rejected.RowsAffected == 0 {
		return nil, errPaymentClosed
	}
	payment := &model.ShopPayment{}
	return payment, db.Where("id = ?", id).Take(payment).Error
}

// placeTest spends the customer's one test account on a free order.
func placeTest(bot *model.ShopBot, customer *model.ShopCustomer) (*model.ShopOrder, error) {
	if bot.TestMB == 0 || bot.TestHours == 0 {
		return nil, errTestUsed
	}
	if _, err := sellableInbounds(database.GetDB(), bot); err != nil {
		return nil, err
	}
	order := &model.ShopOrder{
		BotId: bot.Id, CustomerId: customer.Id, Kind: model.ShopOrderTest, Status: model.ShopOrderOpen,
		Bytes: bot.TestMB * bytesPerMB, Duration: int64(bot.TestHours) * msPerHour, Email: clientName(bot),
	}
	err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		used := tx.Model(&model.ShopCustomer{}).Where("id = ? AND test_at = 0", customer.Id).UpdateColumn("test_at", nowMs())
		if used.Error != nil {
			return used.Error
		}
		if used.RowsAffected == 0 {
			return errTestUsed
		}
		return tx.Create(order).Error
	})
	return order, err
}

// delivering holds the orders this process is working on, which recovery must not touch.
var delivering sync.Map

type delivery struct {
	order       *model.ShopOrder
	referrer    *model.ShopCustomer
	reward      int64
	warning     error // delivered, but not on every inbound
	needRestart bool
}

// fulfil pays an open order from the wallet and delivers it. When delivery fails the money
// goes back to the wallet and the returned error says why.
func fulfil(orderID int64) (*delivery, error) {
	delivering.Store(orderID, struct{}{})
	defer delivering.Delete(orderID)
	var order *model.ShopOrder
	err := database.GetDB().Transaction(func(tx *gorm.DB) (err error) {
		if order, err = advanceOrder(tx, orderID, model.ShopOrderDelivering, model.ShopOrderOpen); err != nil {
			return err
		}
		return moveWallet(tx, model.ShopWalletEntry{BotId: order.BotId, CustomerId: order.CustomerId, Kind: model.ShopWalletPurchase, Amount: -order.Price, OrderId: order.Id})
	})
	if err != nil {
		return nil, err
	}
	needRestart, applied, deliverErr := deliver(order)
	if !applied {
		if err := failOrder(order.Id, deliverErr.Error(), "", model.ShopOrderDelivering); err != nil {
			return nil, errors.Join(deliverErr, err)
		}
		return nil, deliverErr
	}
	done, err := finishOrder(order.Id, model.ShopOrderDelivering)
	if err != nil {
		return nil, err
	}
	done.needRestart, done.warning = needRestart, deliverErr
	return done, nil
}

func clientExists(email string) bool {
	exists, err := (&service.ClientService{}).EmailExists(email)
	if err != nil {
		logger.Warningf("shop: look up client %s: %v", email, err)
	}
	return exists
}

// deliver reports applied when the customer has what they paid for, even if a node or a
// second inbound failed: refunding that would give the service away.
func deliver(order *model.ShopOrder) (needRestart, applied bool, err error) {
	bot, err := loadBot(order.BotId)
	if err != nil {
		return false, false, err
	}
	inbounds, err := sellableInbounds(database.GetDB(), bot)
	if err != nil {
		return false, false, err
	}
	clients := &service.ClientService{OwnerUserID: bot.OwnerId}
	if order.Kind == model.ShopOrderRenew {
		before, err := customerService(bot, order.CustomerId, order.ClientId)
		if err != nil {
			return false, false, err
		}
		needRestart, err := clients.RenewLimits(&service.InboundService{}, before.Email, order.Bytes, order.Duration, order.BillingPlanId)
		if err == nil {
			return needRestart, true, nil
		}
		after, loadErr := customerService(bot, order.CustomerId, order.ClientId)
		applied := loadErr == nil && (after.TotalGB != before.TotalGB || after.ExpiryTime != before.ExpiryTime)
		return needRestart, applied, err
	}
	client := model.Client{Email: order.Email, Enable: true, TotalGB: order.Bytes, LimitIP: bot.LimitIp, Comment: fmt.Sprintf("%s #%d", bot.Name, order.Id)}
	if order.Duration > 0 {
		client.ExpiryTime = nowMs() + order.Duration
	}
	needRestart, err = clients.Create(&service.InboundService{}, &service.ClientCreatePayload{Client: client, InboundIds: inbounds, PlanId: order.BillingPlanId})
	return needRestart, err == nil || clientExists(order.Email), err
}

// finishOrder books a delivered order and pays the referrer.
func finishOrder(id int64, from ...string) (*delivery, error) {
	out := &delivery{}
	err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		order, err := advanceOrder(tx, id, model.ShopOrderDone, from...)
		if err != nil {
			return err
		}
		order.DoneAt = nowMs()
		if order.Kind != model.ShopOrderRenew {
			if err := tx.Model(&model.ClientRecord{}).Where("LOWER(email) = LOWER(?)", order.Email).Limit(1).Pluck("id", &order.ClientId).Error; err != nil {
				return err
			}
			if err := tx.Create(&model.ShopService{ClientId: order.ClientId, BotId: order.BotId, CustomerId: order.CustomerId}).Error; err != nil {
				return err
			}
		}
		out.order = order
		if err := tx.Model(order).Select("done_at", "client_id").Updates(order).Error; err != nil {
			return err
		}
		return rewardReferrer(tx, out)
	})
	return out, err
}

func rewardReferrer(tx *gorm.DB, out *delivery) error {
	var bot model.ShopBot
	if err := tx.Select("referral_percent").Where("id = ?", out.order.BotId).Limit(1).Find(&bot).Error; err != nil {
		return err
	}
	var customer model.ShopCustomer
	if err := tx.Where("id = ?", out.order.CustomerId).Limit(1).Find(&customer).Error; err != nil {
		return err
	}
	reward := out.order.Price * int64(bot.ReferralPercent) / 100
	if reward == 0 || customer.ReferrerId == 0 {
		return nil
	}
	referrer := &model.ShopCustomer{}
	if err := tx.Where("id = ? AND bot_id = ?", customer.ReferrerId, out.order.BotId).Limit(1).Find(referrer).Error; err != nil || referrer.Id == 0 {
		return err
	}
	out.referrer, out.reward = referrer, reward
	return moveWallet(tx, model.ShopWalletEntry{BotId: out.order.BotId, CustomerId: referrer.Id, Kind: model.ShopWalletReferral, Amount: reward, OrderId: out.order.Id})
}

// failOrder returns the money and everything the order held.
func failOrder(id int64, reason, actor string, from ...string) error {
	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		order, err := advanceOrder(tx, id, model.ShopOrderFailed, from...)
		if err != nil {
			return err
		}
		if err := tx.Model(order).Update("message", reason).Error; err != nil {
			return err
		}
		if err := releaseHolds(tx, order); err != nil {
			return err
		}
		return moveWallet(tx, model.ShopWalletEntry{BotId: order.BotId, CustomerId: order.CustomerId, Kind: model.ShopWalletRefund, Amount: order.Price, OrderId: order.Id, Actor: actor})
	})
}

// recoverOrders settles the orders a stopped panel left behind. A sale is known by its
// client; whether a renewal was written cannot be told, so its operator decides.
func recoverOrders() {
	var orders []model.ShopOrder
	if err := database.GetDB().Where("status = ?", model.ShopOrderDelivering).Find(&orders).Error; err != nil {
		logger.Warning("shop: look for interrupted orders:", err)
		return
	}
	for _, order := range orders {
		if _, busy := delivering.Load(order.Id); busy {
			continue
		}
		var err error
		switch {
		case order.Kind == model.ShopOrderRenew:
			_, err = advanceOrder(database.GetDB(), order.Id, model.ShopOrderUnclear, model.ShopOrderDelivering)
		case clientExists(order.Email):
			_, err = finishOrder(order.Id, model.ShopOrderDelivering)
		default:
			err = failOrder(order.Id, "the panel stopped during delivery", "", model.ShopOrderDelivering)
		}
		if err != nil {
			logger.Warningf("shop: settle interrupted order %d: %v", order.Id, err)
		}
	}
}

// expireStale closes the payments nobody completed, and then the orders nobody pays for.
func expireStale() error {
	db := database.GetDB()
	limit := time.Now().Add(-orderLifetime).UnixMilli()
	// Coins can take long to confirm, so an open crypto payment waits for its gateway.
	if err := db.Model(&model.ShopPayment{}).Where("status = ? AND ((created_at < ? AND (method <> ? OR reference = '')) OR created_at < ?)",
		model.ShopPaymentPending, limit, model.ShopPayCrypto, time.Now().Add(-7*24*time.Hour).UnixMilli()).
		Update("status", model.ShopPaymentExpired).Error; err != nil {
		return err
	}
	return closeOrders(db.Where("created_at < ?", limit))
}

// ReportView is a bot's books. Sales count delivered orders; received counts money that came in.
type ReportView struct {
	Customers      int64            `json:"customers" example:"120"`
	Services       int64            `json:"services" example:"95"`
	Orders         int64            `json:"orders" example:"140"`
	SalesToday     int64            `json:"salesToday" example:"450000"`
	SalesMonth     int64            `json:"salesMonth" example:"9500000"`
	Sales          int64            `json:"sales" example:"42000000"`
	Received       map[string]int64 `json:"received"`
	WalletTotal    int64            `json:"walletTotal" example:"350000"`
	Referrals      int64            `json:"referrals" example:"120000"`
	PendingReviews int64            `json:"pendingReviews" example:"2"`
}

func (s *Service) Report(botID int) (*ReportView, error) {
	db := database.GetDB()
	out := &ReportView{Received: map[string]int64{}}
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	paidOrders := func() *gorm.DB {
		return db.Model(&model.ShopOrder{}).Where("bot_id = ? AND status = ?", botID, model.ShopOrderDone)
	}
	sum := func(tx *gorm.DB, column string, into *int64) error {
		return tx.Select("COALESCE(SUM(" + column + "), 0)").Scan(into).Error
	}
	var received []struct {
		Method string
		Amount int64
	}
	err := errors.Join(
		db.Model(&model.ShopCustomer{}).Where("bot_id = ?", botID).Count(&out.Customers).Error,
		db.Model(&model.ShopService{}).Joins("JOIN clients ON clients.id = shop_services.client_id").Where("bot_id = ?", botID).Count(&out.Services).Error,
		paidOrders().Where("kind <> ?", model.ShopOrderTest).Count(&out.Orders).Error,
		sum(paidOrders(), "price", &out.Sales),
		sum(paidOrders().Where("done_at >= ?", today), "price", &out.SalesToday),
		sum(paidOrders().Where("done_at >= ?", now.AddDate(0, 0, -30).UnixMilli()), "price", &out.SalesMonth),
		sum(db.Model(&model.ShopCustomer{}).Where("bot_id = ?", botID), "balance", &out.WalletTotal),
		sum(db.Model(&model.ShopWalletEntry{}).Where("bot_id = ? AND kind = ?", botID, model.ShopWalletReferral), "amount", &out.Referrals),
		db.Model(&model.ShopPayment{}).Where("bot_id = ? AND status = ?", botID, model.ShopPaymentReview).Count(&out.PendingReviews).Error,
		db.Model(&model.ShopPayment{}).Where("bot_id = ? AND status = ?", botID, model.ShopPaymentPaid).
			Select("method, SUM(amount) AS amount").Group("method").Scan(&received).Error,
	)
	for _, row := range received {
		out.Received[row.Method] = row.Amount
	}
	return out, err
}

type ListParams struct {
	Page       int    `form:"page"`
	PageSize   int    `form:"pageSize"`
	Status     string `form:"status"`
	CustomerId int    `form:"customerId"`
	Search     string `form:"search"`
}

// OrderView and PaymentView add who the customer is.
type OrderView struct {
	model.ShopOrder
	Customer string `json:"customer" example:"Alice @alice"`
}

type PaymentView struct {
	model.ShopPayment
	Customer   string `json:"customer" example:"Alice @alice"`
	HasReceipt bool   `json:"hasReceipt" example:"true"`
}

type OrderPage struct {
	Items []OrderView `json:"items"`
	Total int64       `json:"total" example:"1"`
}

type PaymentPage struct {
	Items []PaymentView `json:"items"`
	Total int64         `json:"total" example:"1"`
}

type CustomerPage struct {
	Items []model.ShopCustomer `json:"items"`
	Total int64                `json:"total" example:"1"`
}

type WalletPage struct {
	Items []model.ShopWalletEntry `json:"items"`
	Total int64                   `json:"total" example:"1"`
}

func displayName(customer *model.ShopCustomer) string {
	name := customer.Name
	if customer.Username != "" {
		name = strings.TrimSpace(name + " @" + customer.Username)
	}
	if name == "" {
		name = fmt.Sprint(customer.ChatId)
	}
	return name
}

func listPage[T any](tx *gorm.DB, params ListParams, columns ...string) (rows []T, total int64, err error) {
	if params.Status != "" {
		tx = tx.Where("status = ?", params.Status)
	}
	if params.CustomerId != 0 {
		tx = tx.Where("customer_id = ?", params.CustomerId)
	}
	if needle := strings.ToLower(strings.TrimSpace(params.Search)); needle != "" {
		pattern := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(needle) + "%"
		parts, args := []string{}, []any{}
		for _, column := range columns {
			parts, args = append(parts, "LOWER(CAST("+column+` AS TEXT)) LIKE ? ESCAPE '\'`), append(args, pattern)
		}
		tx = tx.Where("("+strings.Join(parts, " OR ")+")", args...)
	}
	if err := tx.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	size := params.PageSize
	if size <= 0 {
		size = 25
	}
	size = min(size, 200)
	rows = []T{}
	return rows, total, tx.Order("id DESC").Offset((max(params.Page, 1) - 1) * size).Limit(size).Find(&rows).Error
}

func customerNames(ids []int) (map[int]string, error) {
	slices.Sort(ids)
	var customers []model.ShopCustomer
	err := database.GetDB().Where("id IN ?", slices.Compact(ids)).Find(&customers).Error
	names := make(map[int]string, len(customers))
	for i := range customers {
		names[customers[i].Id] = displayName(&customers[i])
	}
	return names, err
}

func (s *Service) Orders(botID int, params ListParams) (*OrderPage, error) {
	rows, total, err := listPage[model.ShopOrder](database.GetDB().Model(&model.ShopOrder{}).Where("bot_id = ?", botID), params, "id", "email", "plan", "discount_code")
	if err != nil {
		return nil, err
	}
	ids := []int{}
	for _, row := range rows {
		ids = append(ids, row.CustomerId)
	}
	names, err := customerNames(ids)
	out := &OrderPage{Items: []OrderView{}, Total: total}
	for _, row := range rows {
		out.Items = append(out.Items, OrderView{ShopOrder: row, Customer: names[row.CustomerId]})
	}
	return out, err
}

func (s *Service) Payments(botID int, params ListParams) (*PaymentPage, error) {
	rows, total, err := listPage[model.ShopPayment](database.GetDB().Model(&model.ShopPayment{}).Where("bot_id = ?", botID), params, "id", "order_id", "reference")
	if err != nil {
		return nil, err
	}
	ids := []int{}
	for _, row := range rows {
		ids = append(ids, row.CustomerId)
	}
	names, err := customerNames(ids)
	out := &PaymentPage{Items: []PaymentView{}, Total: total}
	for _, row := range rows {
		out.Items = append(out.Items, PaymentView{ShopPayment: row, Customer: names[row.CustomerId], HasReceipt: row.FileId != ""})
	}
	return out, err
}

func (s *Service) Customers(botID int, params ListParams) (*CustomerPage, error) {
	rows, total, err := listPage[model.ShopCustomer](database.GetDB().Model(&model.ShopCustomer{}).Where("bot_id = ?", botID), params, "username", "name", "chat_id")
	return &CustomerPage{Items: rows, Total: total}, err
}

func (s *Service) Wallet(botID int, params ListParams) (*WalletPage, error) {
	rows, total, err := listPage[model.ShopWalletEntry](database.GetDB().Model(&model.ShopWalletEntry{}).Where("bot_id = ?", botID), params, "note", "order_id")
	return &WalletPage{Items: rows, Total: total}, err
}

type AdjustRequest struct {
	Amount int64  `json:"amount" example:"50000"`
	Note   string `json:"note" example:"card payment without a receipt"`
}

type BlockRequest struct {
	Blocked bool `json:"blocked" example:"true"`
}

func (s *Service) BlockCustomer(botID, customerID int, blocked bool) error {
	return database.GetDB().Model(&model.ShopCustomer{}).Where("id = ? AND bot_id = ?", customerID, botID).UpdateColumn("blocked", blocked).Error
}
