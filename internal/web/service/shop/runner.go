package shop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mymmrac/telego"
	ta "github.com/mymmrac/telego/telegoapi"
	tu "github.com/mymmrac/telego/telegoutil"
	"github.com/skip2/go-qrcode"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const maxReceiptBytes = 10 << 20

type row = []telego.InlineKeyboardButton

func escape(s string) string { return html.EscapeString(s) }

func button(label, data string) telego.InlineKeyboardButton {
	return tu.InlineKeyboardButton(label).WithCallbackData(data)
}

// runner is one connected bot. The configuration is swapped in place, so a price or text
// change does not drop the connection.
type runner struct {
	bot     atomic.Pointer[model.ShopBot]
	ctx     context.Context
	cancel  context.CancelFunc
	stopped chan struct{}
	wg      sync.WaitGroup
	outbox  chan func()

	mu     sync.Mutex
	tg     *telego.Bot
	status BotStatus
	asked  map[int64]question
}

// question is what the bot asked a chat to type.
type question struct {
	kind    string
	orderID int64
}

const (
	askTopUp     = "topup"
	askDiscount  = "discount"
	askBroadcast = "broadcast"
)

func (r *runner) config() *model.ShopBot { return r.bot.Load() }

func startRunner(bot *model.ShopBot) *runner {
	r := &runner{stopped: make(chan struct{}), outbox: make(chan func(), 1000), asked: map[int64]question{}}
	r.bot.Store(bot)
	r.ctx, r.cancel = context.WithCancel(context.Background())
	r.wg.Go(r.run)
	r.wg.Go(func() {
		for {
			select {
			case <-r.ctx.Done():
				return
			case job := <-r.outbox:
				job()
			}
		}
	})
	return r
}

func (r *runner) stop() {
	r.cancel()
	done := make(chan struct{})
	go func() {
		r.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		close(r.stopped)
		return
	case <-time.After(stopWait):
	}
	// Ends the calls to a Telegram that does not answer; a delivery still gets to finish.
	close(r.stopped)
	select {
	case <-done:
	case <-time.After(stopWait):
		logger.Warningf("shop bot %q did not stop in time", r.config().Name)
	}
}

func (r *runner) currentStatus() BotStatus {
	r.mu.Lock()
	defer r.mu.Unlock()
	status := r.status
	if status.Broadcast != nil {
		copied := *status.Broadcast
		status.Broadcast = &copied
	}
	return status
}

func (r *runner) telegram() *telego.Bot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tg
}

func (r *runner) run() {
	for r.ctx.Err() == nil {
		tg, err := connect(r.config().Token, r.stopped)
		var me *telego.BotFullInfo
		if err == nil {
			me, err = tg.GetMe(r.ctx)
		}
		if err == nil {
			r.mu.Lock()
			r.tg, r.status.Running, r.status.Username, r.status.Problem = tg, true, me.Username, ""
			r.mu.Unlock()
			r.serve(tg)
			r.mu.Lock()
			r.status.Running = false
			r.mu.Unlock()
			continue
		}
		if r.ctx.Err() != nil {
			return
		}
		r.mu.Lock()
		r.status.Problem = strings.ReplaceAll(err.Error(), r.config().Token, secretMask)
		r.mu.Unlock()
		select {
		case <-r.ctx.Done():
		case <-time.After(retryInterval):
		}
	}
}

// serve handles updates until the runner stops. One chat always lands on the same worker,
// so its messages keep their order.
func (r *runner) serve(tg *telego.Bot) {
	updates, err := tg.UpdatesViaLongPolling(r.ctx, &telego.GetUpdatesParams{Timeout: 20, AllowedUpdates: []string{"message", "callback_query"}})
	if err != nil {
		logger.Warningf("shop bot %q: %v", r.config().Name, err)
		return
	}
	var workers sync.WaitGroup
	queues := make([]chan telego.Update, chatWorkers)
	for i := range queues {
		queues[i] = make(chan telego.Update, 20)
		workers.Go(func() {
			for update := range queues[i] {
				if !withDatabase(func() { r.handle(update) }) {
					logger.Warningf("shop bot %q skipped a message during a database restore", r.config().Name)
				}
			}
		})
	}
	for update := range updates {
		chat := int64(0)
		switch {
		case update.Message != nil:
			chat = update.Message.Chat.ID
		case update.CallbackQuery != nil:
			chat = update.CallbackQuery.From.ID
		}
		queues[uint64(chat)%chatWorkers] <- update //nolint:gosec // only spreads the chats
	}
	for _, queue := range queues {
		close(queue)
	}
	workers.Wait()
}

func (r *runner) report(action string, err error) {
	if err != nil && r.ctx.Err() == nil {
		logger.Warningf("shop bot %q: %s: %v", r.config().Name, action, err)
	}
}

func (r *runner) message(chatID int64, body string, rows ...row) error {
	tg := r.telegram()
	if tg == nil {
		return errors.New("not connected")
	}
	params := tu.Message(tu.ID(chatID), body).WithParseMode(telego.ModeHTML)
	if rows = withoutEmpty(rows); len(rows) > 0 {
		params.WithReplyMarkup(tu.InlineKeyboard(rows...))
	}
	_, err := tg.SendMessage(r.ctx, params)
	return err
}

func withoutEmpty(rows []row) []row {
	return slices.DeleteFunc(slices.Clone(rows), func(buttons row) bool { return len(buttons) == 0 })
}

// send queues a message, so nobody who pays or approves waits for Telegram.
func (r *runner) send(chatID int64, body string, rows ...row) {
	r.queue(func() { r.report("send a message", r.message(chatID, body, rows...)) })
}

func (r *runner) queue(job func()) {
	select {
	case r.outbox <- job:
	default:
		logger.Warningf("shop bot %q: too many waiting messages, one was dropped", r.config().Name)
	}
}

func (r *runner) menuRow() row { return row{button(r.text("back"), "menu")} }

func (r *runner) text(key string, args ...any) string { return text(r.config().Language, key, args...) }

func (r *runner) money(amount int64) string { return money(r.config().Language, amount) }

func subscriptionHost() string {
	settings := service.SettingService{}
	if domain, err := settings.GetWebDomain(); err == nil && domain != "" {
		return domain
	}
	host, _ := os.Hostname()
	return host
}

// serviceLinks returns the subscription address, and the configs themselves when the
// panel serves no subscription. A device-limited client gets only what its sub page shows.
func serviceLinks(client *model.ClientRecord) (subscription string, configs []string, err error) {
	settings := service.SettingService{}
	host := subscriptionHost()
	links, err := settings.GetPanelSubscriptionLinks(host)
	if err != nil {
		return "", nil, err
	}
	if links.Enable && client.SubID != "" {
		return strings.TrimSuffix(links.URI, "/") + "/" + client.SubID, nil, nil
	}
	access, err := (&service.ClientService{}).ConfigAccessWithoutDevice(client.SubID)
	if err != nil || access == service.SubConfigsNone {
		return "", nil, err
	}
	inbounds := service.InboundService{}
	if access == service.SubConfigsHandImport {
		configs, err = inbounds.GetHandImportSubLinks(host, client.SubID)
	} else {
		configs, err = inbounds.GetAllClientLinks(host, client.Email)
	}
	return "", configs, err
}

func (r *runner) sendDelivery(customer *model.ShopCustomer, order *model.ShopOrder) {
	r.queue(func() {
		withDatabase(func() {
			client, err := customerService(r.config(), order.CustomerId, order.ClientId)
			if err != nil {
				r.report("load a delivered service", err)
				return
			}
			title := r.text("delivered")
			if order.Kind == model.ShopOrderRenew {
				title = r.text("renewed", escape(client.Email))
			}
			body, err := r.serviceText(client)
			r.report("read a service", err)
			r.report("send a delivery", r.message(customer.ChatId, title+"\n\n"+body))
			if order.Kind != model.ShopOrderRenew {
				r.sendLinks(customer.ChatId, client)
			}
		})
	})
}

func (r *runner) sendLinks(chatID int64, client *model.ClientRecord) {
	subscription, configs, err := serviceLinks(client)
	if err != nil {
		r.report("build the links of "+client.Email, err)
	}
	if subscription == "" && len(configs) == 0 {
		r.report("send links", r.message(chatID, r.text("noLinks"), r.menuRow()))
		return
	}
	if subscription != "" {
		r.sendQR(chatID, subscription, r.text("subLink", escape(subscription)))
		return
	}
	for _, config := range configs {
		r.sendQR(chatID, config, "<code>"+escape(config)+"</code>")
	}
}

// sendQR falls back to plain text when the link is too long for a picture or its caption.
func (r *runner) sendQR(chatID int64, link, caption string) {
	png, err := qrcode.Encode(link, qrcode.Medium, 512)
	tg := r.telegram()
	if err != nil || tg == nil || len(caption) > 1000 {
		r.report("send a link", r.message(chatID, caption, r.menuRow()))
		return
	}
	photo := tu.Photo(tu.ID(chatID), tu.File(tu.NameReader(bytes.NewReader(png), "qr.png"))).
		WithCaption(caption).WithParseMode(telego.ModeHTML).WithReplyMarkup(tu.InlineKeyboard(r.menuRow()))
	if _, err := tg.SendPhoto(r.ctx, photo); err != nil {
		r.report("send a QR code", err)
		r.report("send a link", r.message(chatID, caption, r.menuRow()))
	}
}

func (r *runner) serviceText(client *model.ClientRecord) (string, error) {
	traffic, err := (&service.InboundService{}).GetClientTrafficByEmail(client.Email)
	used, active := int64(0), client.Enable
	if traffic != nil {
		used, active = traffic.Up+traffic.Down, active && traffic.Enable
	}
	if (client.TotalGB > 0 && used >= client.TotalGB) || (client.ExpiryTime > 0 && client.ExpiryTime < nowMs()) {
		active = false
	}
	status := "statusOff"
	if active {
		status = "statusOn"
	}
	language := r.config().Language
	usedText := "0 B"
	if used > 0 {
		usedText = trafficText(language, used)
	}
	return strings.Join([]string{
		r.text("serviceName", escape(client.Email)), r.text(status),
		r.text("used", usedText, trafficText(language, client.TotalGB)), r.text("expires", expiryText(language, client.ExpiryTime)),
	}, "\n"), err
}

func (r *runner) download(ctx context.Context, fileID string) ([]byte, error) {
	tg := r.telegram()
	if tg == nil {
		return nil, errors.New("not connected")
	}
	file, err := tg.GetFile(ctx, &telego.GetFileParams{FileID: fileID})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tg.FileDownloadURL(file.FilePath), nil)
	if err != nil {
		return nil, err
	}
	resp, err := (&service.SettingService{}).NewProxiedHTTPClient(20 * time.Second).Do(req)
	if err != nil {
		// The address in the error holds the bot token.
		return nil, errors.New(strings.ReplaceAll(err.Error(), tg.Token(), secretMask))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(io.LimitReader(resp.Body, maxReceiptBytes))
}

func (r *runner) startBroadcast(message string) error {
	message = strings.TrimSpace(message)
	if message == "" || len([]rune(message)) > 4000 {
		return errors.New("the text must have 1 to 4000 characters")
	}
	var chats []int64
	if err := database.GetDB().Model(&model.ShopCustomer{}).Where("bot_id = ? AND blocked = ?", r.config().Id, false).Order("id").Pluck("chat_id", &chats).Error; err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tg == nil || r.ctx.Err() != nil {
		return errors.New("the bot is not connected")
	}
	if b := r.status.Broadcast; b != nil && b.Sent+b.Failed < b.Total {
		return errBroadcastBusy
	}
	progress := &BroadcastStatus{Total: len(chats)}
	r.status.Broadcast = progress
	r.wg.Go(func() { r.broadcast(chats, escape(message), progress) })
	return nil
}

var errBroadcastBusy = errors.New("a broadcast is already running")

// broadcastGap stays under Telegram's 30 messages per second for all chats together.
const broadcastGap = 50 * time.Millisecond

func (r *runner) broadcast(chats []int64, body string, progress *BroadcastStatus) {
	for _, chat := range chats {
		err := r.message(chat, body)
		var limited *ta.Error
		if errors.As(err, &limited) && limited.Parameters != nil && limited.Parameters.RetryAfter > 0 {
			select {
			case <-r.ctx.Done():
			case <-time.After(time.Duration(limited.Parameters.RetryAfter) * time.Second):
			}
			err = r.message(chat, body)
		}
		if r.ctx.Err() != nil {
			return
		}
		r.mu.Lock()
		if err == nil {
			progress.Sent++
		} else {
			progress.Failed++
		}
		r.mu.Unlock()
		select {
		case <-r.ctx.Done():
			return
		case <-time.After(broadcastGap):
		}
	}
	tellOperators(r.config(), "opSent", progress.Sent, progress.Failed)
}
