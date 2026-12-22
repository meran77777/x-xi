package shop

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/mymmrac/telego"
	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/tgbot"
)

const (
	tickInterval  = 20 * time.Second
	retryInterval = 30 * time.Second
	stopWait      = 10 * time.Second
	chatWorkers   = 8
)

// BotStatus is the live state of one bot.
type BotStatus struct {
	Running   bool             `json:"running" example:"true"`
	Username  string           `json:"username" example:"my_shop_bot"`
	Problem   string           `json:"problem" example:""`
	Broadcast *BroadcastStatus `json:"broadcast,omitempty"`
}

type BroadcastStatus struct {
	Total  int `json:"total" example:"120"`
	Sent   int `json:"sent" example:"80"`
	Failed int `json:"failed" example:"2"`
}

// connect opens a bot connection with the panel's Telegram proxy settings; tests replace it.
var connect = func(token string, stopped <-chan struct{}) (*telego.Bot, error) {
	settings := service.SettingService{}
	proxy, err := settings.GetTgBotProxy()
	if err != nil {
		return nil, err
	}
	server, err := settings.GetTgBotAPIServer()
	if err != nil {
		return nil, err
	}
	return (&tgbot.Tgbot{}).NewBot(token, proxy, server, stopped)
}

// botManager keeps one runner per enabled bot and matches them to the database, so a
// restored backup or a disabled owner takes effect without anyone telling it.
type botManager struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	done    chan struct{}
	runners map[int]*runner
}

var manager = &botManager{}

// Start runs the shop bots until Stop.
func Start() {
	Stop()
	manager.mu.Lock()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	manager.cancel, manager.done, manager.runners = cancel, done, map[int]*runner{}
	manager.mu.Unlock()
	go func() {
		defer close(done)
		withDatabase(recoverOrders)
		manager.sync()
		ticker := time.NewTicker(tickInterval)
		defer ticker.Stop()
		for tick := 1; ; tick++ {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				manager.sync()
				withDatabase(func() { settlePayments(ctx, tick%15 == 0) })
			}
		}
	}()
}

// Stop ends every bot and waits for the deliveries in progress.
func Stop() {
	manager.mu.Lock()
	cancel, done, runners := manager.cancel, manager.done, manager.runners
	manager.cancel, manager.done, manager.runners = nil, nil, nil
	manager.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	var wg sync.WaitGroup
	for _, r := range runners {
		wg.Go(r.stop)
	}
	wg.Wait()
	select {
	case <-done:
	case <-time.After(stopWait):
		logger.Warning("shop: a payment check did not stop in time")
	}
}

func withDatabase(work func()) bool {
	end, ok := service.BeginDatabaseWork()
	if !ok {
		return false
	}
	defer end()
	defer func() {
		if r := recover(); r != nil {
			logger.Error("shop: panic:", r)
		}
	}()
	work()
	return true
}

func (m *botManager) sync() {
	var bots []model.ShopBot
	if !withDatabase(func() {
		if err := database.GetDB().Where("enabled = ?", true).Find(&bots).Error; err != nil {
			logger.Warning("shop: load bots:", err)
			bots = nil
			return
		}
		m.apply(bots)
	}) {
		return
	}
}

func (m *botManager) apply(bots []model.ShopBot) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.runners == nil {
		return
	}
	wanted := make(map[int]*model.ShopBot, len(bots))
	for i := range bots {
		wanted[bots[i].Id] = &bots[i]
	}
	for id, r := range m.runners {
		bot := wanted[id]
		if bot != nil && bot.Token == r.config().Token {
			if !reflect.DeepEqual(bot, r.config()) {
				r.bot.Store(bot)
			}
			delete(wanted, id)
			continue
		}
		delete(m.runners, id)
		go r.stop()
	}
	for id, bot := range wanted {
		m.runners[id] = startRunner(bot)
	}
}

func (m *botManager) runner(id int) *runner {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.runners[id]
}

func (m *botManager) stopBot(id int) {
	m.mu.Lock()
	r := m.runners[id]
	delete(m.runners, id)
	m.mu.Unlock()
	if r != nil {
		r.stop()
	}
}

func (m *botManager) status(id int) BotStatus {
	if r := m.runner(id); r != nil {
		return r.currentStatus()
	}
	return BotStatus{}
}

// settlePayments asks the gateways about open payments; those older than an hour only when all is set.
func settlePayments(ctx context.Context, all bool) {
	if all {
		if err := expireStale(); err != nil {
			logger.Warning("shop: close stale orders:", err)
		}
	}
	tx := database.GetDB().Where("status = ? AND method <> ? AND reference <> ''", model.ShopPaymentPending, model.ShopPayCard)
	if !all {
		tx = tx.Where("created_at > ?", time.Now().Add(-time.Hour).UnixMilli())
	}
	var payments []model.ShopPayment
	if err := tx.Order("id").Find(&payments).Error; err != nil {
		logger.Warning("shop: load open payments:", err)
		return
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, 5)
	for i := range payments {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if _, err := checkPayment(ctx, &payments[i]); err != nil && ctx.Err() == nil {
				logger.Warningf("shop: check payment %d: %v", payments[i].Id, err)
			}
		})
	}
	wg.Wait()
}

// checkPayment settles one gateway payment and tells the customer; false means it still waits.
func checkPayment(ctx context.Context, payment *model.ShopPayment) (bool, error) {
	bot, err := loadBot(payment.BotId)
	if err != nil {
		return false, err
	}
	state, err := askGateway(ctx, bot, payment)
	if err != nil {
		return false, err
	}
	switch state {
	case gatewayPaid:
		paid, err := confirmPayment(bot.Id, payment.Id, payment.Method, model.ShopPaymentPending, model.ShopPaymentExpired)
		if errors.Is(err, errPaymentClosed) {
			return true, nil
		}
		if err != nil {
			return false, err
		}
		settled(bot, paid)
		return true, nil
	case gatewayClosed:
		closed := database.GetDB().Model(&model.ShopPayment{}).Where("id = ? AND status = ?", payment.Id, model.ShopPaymentPending).Update("status", model.ShopPaymentExpired)
		if closed.Error != nil {
			return false, closed.Error
		}
		if closed.RowsAffected == 1 {
			tell(bot, payment.CustomerId, "paymentClosed", money(bot.Language, payment.Amount))
		}
		return true, nil
	}
	return false, nil
}

// settled continues after money reached the wallet: it tells the customer and delivers the order.
func settled(bot *model.ShopBot, payment *model.ShopPayment) {
	tell(bot, payment.CustomerId, "paid", money(bot.Language, payment.Amount))
	if payment.OrderId == 0 {
		return
	}
	order, err := customerOrder(bot.Id, payment.CustomerId, payment.OrderId)
	if err != nil || order.Status != model.ShopOrderOpen {
		return
	}
	completeOrder(bot, order)
}

// completeOrder delivers a paid order and reports it to the customer, the operator and the activity log.
func completeOrder(bot *model.ShopBot, order *model.ShopOrder) {
	customer := &model.ShopCustomer{}
	if err := database.GetDB().Where("id = ?", order.CustomerId).Limit(1).Find(customer).Error; err != nil {
		logger.Warningf("shop: load customer of order %d: %v", order.Id, err)
		return
	}
	done, err := fulfil(order.Id)
	action := "BOT /order/" + order.Kind
	switch {
	case errors.Is(err, errOrderClosed):
		return
	case errors.Is(err, errWalletShort):
		tell(bot, customer.Id, "walletShort")
		return
	case err != nil:
		logActivity(bot, displayName(customer), action, order.Email, err)
		key := "deliveryFailed"
		if order.Kind == model.ShopOrderTest {
			key = "testFailed"
		}
		tell(bot, customer.Id, key)
		tellOperators(bot, "opFailed", order.Id, escape(displayName(customer)), escape(err.Error()))
		return
	}
	logActivity(bot, displayName(customer), action, done.order.Email, nil)
	if done.needRestart {
		(&service.XrayService{}).SetToNeedRestart()
	}
	if r := manager.runner(bot.Id); r != nil {
		r.sendDelivery(customer, done.order)
	}
	if done.order.Kind != model.ShopOrderTest {
		tellOperators(bot, "opSale", escape(displayName(customer)), escape(orderText(bot.Language, done.order)), money(bot.Language, done.order.Price), escape(done.order.Email))
	}
	if done.warning != nil {
		tellOperators(bot, "opPartial", done.order.Id, escape(done.warning.Error()))
	}
	if done.referrer != nil {
		tell(bot, done.referrer.Id, "rewarded", money(bot.Language, done.reward))
	}
}

func tell(bot *model.ShopBot, customerID int, key string, args ...any) {
	r := manager.runner(bot.Id)
	if r == nil {
		return
	}
	customer := &model.ShopCustomer{}
	if err := database.GetDB().Where("id = ?", customerID).Limit(1).Find(customer).Error; err != nil || customer.Id == 0 {
		return
	}
	r.send(customer.ChatId, text(bot.Language, key, args...), r.menuRow())
}

func tellOperators(bot *model.ShopBot, key string, args ...any) {
	r := manager.runner(bot.Id)
	if r == nil {
		return
	}
	chats, _ := parseChats(bot.OperatorChats)
	for _, chat := range chats {
		r.send(chat, text(bot.Language, key, args...))
	}
}

// logActivity files what happened in a bot under the bot's owner, next to the panel's own changes.
func logActivity(bot *model.ShopBot, actor, action, target string, failure error) {
	row := &model.AuditLog{UserId: bot.OwnerId, Username: actor, Via: "bot", Token: bot.Name, Action: action, Target: target, Success: failure == nil}
	if failure != nil {
		row.Message = failure.Error()
	}
	if row.UserId == 0 {
		if err := database.GetDB().Model(&model.User{}).Where("role = ?", model.UserRoleOwner).Limit(1).Pluck("id", &row.UserId).Error; err != nil {
			logger.Warning("shop: find the main admin:", err)
		}
	}
	if err := (&service.AuditLogService{}).Record(row); err != nil {
		logger.Errorf("audit log: %s in bot %q was not recorded: %v", action, bot.Name, err)
	}
}

// AdjustWallet changes a balance by hand and tells the customer.
func (s *Service) AdjustWallet(botID, customerID int, req AdjustRequest, actor string) error {
	bot, err := loadBot(botID)
	if err != nil {
		return err
	}
	if req.Amount == 0 || max(req.Amount, -req.Amount) > maxAmount {
		return errors.New("the amount is out of range")
	}
	err = database.GetDB().Transaction(func(tx *gorm.DB) error {
		return moveWallet(tx, model.ShopWalletEntry{BotId: botID, CustomerId: customerID, Kind: model.ShopWalletAdjustment, Amount: req.Amount, Note: strings.TrimSpace(req.Note), Actor: actor})
	})
	if err == nil {
		tell(bot, customerID, "adjusted", money(bot.Language, req.Amount))
	}
	return err
}

// Decide approves or rejects a receipt from the panel.
func (s *Service) Decide(botID int, id int64, approve bool, actor string) error {
	bot, err := loadBot(botID)
	if err != nil {
		return err
	}
	return decide(bot, id, approve, actor)
}

func decide(bot *model.ShopBot, id int64, approve bool, actor string) error {
	if approve {
		payment, err := confirmPayment(bot.Id, id, actor, model.ShopPaymentReview)
		if err != nil {
			return err
		}
		settled(bot, payment)
		return nil
	}
	payment, err := rejectPayment(bot.Id, id, actor)
	if err != nil {
		return err
	}
	tell(bot, payment.CustomerId, "rejected", money(bot.Language, payment.Amount))
	return nil
}

// ResolveRequest settles an order whose delivery was interrupted.
type ResolveRequest struct {
	Delivered bool `json:"delivered" example:"true"`
}

func (s *Service) ResolveOrder(botID int, id int64, delivered bool, actor string) error {
	order := &model.ShopOrder{}
	if err := database.GetDB().Where("id = ? AND bot_id = ? AND status = ?", id, botID, model.ShopOrderUnclear).Limit(1).Find(order).Error; err != nil {
		return err
	}
	if order.Id == 0 {
		return errOrderClosed
	}
	if !delivered {
		return failOrder(id, "", actor, model.ShopOrderUnclear)
	}
	_, err := finishOrder(id, model.ShopOrderUnclear)
	return err
}

type BroadcastRequest struct {
	Text string `json:"text" example:"New plans are available."`
}

// Broadcast starts sending a text to every customer of the bot.
func (s *Service) Broadcast(botID int, message string) error {
	r := manager.runner(botID)
	if r == nil {
		return errors.New("the bot is not running")
	}
	return r.startBroadcast(message)
}

// Receipt downloads a payment's photo through the bot, so its token never reaches the browser.
func (s *Service) Receipt(ctx context.Context, botID int, id int64) ([]byte, error) {
	payment := &model.ShopPayment{}
	if err := database.GetDB().Where("id = ? AND bot_id = ?", id, botID).Limit(1).Find(payment).Error; err != nil {
		return nil, err
	}
	if payment.FileId == "" {
		return nil, errors.New("this payment has no receipt")
	}
	r := manager.runner(botID)
	if r == nil {
		return nil, errors.New("the bot is not running")
	}
	data, err := r.download(ctx, payment.FileId)
	if err != nil {
		return nil, fmt.Errorf("download the receipt: %w", err)
	}
	return data, nil
}
