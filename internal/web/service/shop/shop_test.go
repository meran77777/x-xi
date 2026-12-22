package shop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mymmrac/telego"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/dbtest"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const (
	aliceChat    = int64(1001)
	bobChat      = int64(1002)
	operatorChat = int64(9000)
	gb           = int64(1) << 30
)

func token(n int) string { return fmt.Sprintf("%d:%035d", 100+n, n) }

// call is one request the bots sent to Telegram.
type call struct {
	token, method, body string
	chat                int64
}

// telegram is a stand-in Bot API server: tests queue updates on it and read what the bots did.
type telegram struct {
	t       *testing.T
	url     string
	mu      sync.Mutex
	updates map[string][]map[string]any
	calls   []call
	seen    int
	nextID  int
	members map[int64]string
}

func newTelegram(t *testing.T) *telegram {
	t.Helper()
	f := &telegram{t: t, updates: map[string][]map[string]any{}, members: map[int64]string{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	f.url = srv.URL
	previous := connect
	connect = func(token string, _ <-chan struct{}) (*telego.Bot, error) {
		return telego.NewBot(token, telego.WithAPIServer(srv.URL), telego.WithDiscardLogger())
	}
	t.Cleanup(func() {
		Stop()
		connect = previous
		srv.Close()
	})
	return f
}

func (f *telegram) serve(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/bot"), "/")
	botToken, method := parts[0], parts[1]
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		ChatID any   `json:"chat_id"`
		UserID int64 `json:"user_id"`
		Offset int   `json:"offset"`
	}
	_ = json.Unmarshal(raw, &body)
	reply := func(result any) { _ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result}) }
	message := map[string]any{"message_id": 1, "date": 1, "chat": map[string]any{"id": 1, "type": "private"}}
	switch method {
	case "getMe":
		reply(map[string]any{"id": 1, "is_bot": true, "first_name": "shop", "username": "shop_bot"})
	case "getUpdates":
		for range 20 {
			f.mu.Lock()
			pending := f.updates[botToken]
			for len(pending) > 0 && pending[0]["update_id"].(int) < body.Offset {
				pending = pending[1:]
			}
			f.updates[botToken] = pending
			f.mu.Unlock()
			if len(pending) > 0 {
				reply(pending)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		reply([]any{})
	case "getChatMember":
		f.mu.Lock()
		status := f.members[body.UserID]
		f.mu.Unlock()
		if status == "" {
			status = "left"
		}
		reply(map[string]any{"status": status, "user": map[string]any{"id": body.UserID, "is_bot": false, "first_name": "x"}})
	default:
		chat, _ := body.ChatID.(float64)
		text := string(raw)
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/") {
			if m := regexp.MustCompile(`name="chat_id"\r\n\r\n(\d+)`).FindStringSubmatch(text); m != nil {
				_, _ = fmt.Sscan(m[1], &chat)
			}
		} else {
			var decoded any
			_ = json.Unmarshal(raw, &decoded)
			var plain strings.Builder
			enc := json.NewEncoder(&plain)
			enc.SetEscapeHTML(false)
			_ = enc.Encode(decoded)
			text = plain.String()
		}
		f.mu.Lock()
		f.calls = append(f.calls, call{botToken, method, text, int64(chat)})
		f.mu.Unlock()
		if method == "answerCallbackQuery" {
			reply(true)
			return
		}
		reply(message)
	}
}

func (f *telegram) push(botToken string, update map[string]any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	update["update_id"] = f.nextID
	f.updates[botToken] = append(f.updates[botToken], update)
	f.seen = len(f.calls)
}

func person(id int64) map[string]any {
	return map[string]any{"id": id, "is_bot": false, "first_name": fmt.Sprintf("user%d", id)}
}

func (f *telegram) message(botToken string, from int64, fields map[string]any) {
	message := map[string]any{"message_id": 5, "date": 1, "from": person(from), "chat": map[string]any{"id": from, "type": "private"}}
	for key, value := range fields {
		message[key] = value
	}
	f.push(botToken, map[string]any{"message": message})
}

func (f *telegram) say(botToken string, from int64, text string) {
	f.message(botToken, from, map[string]any{"text": text})
}

func (f *telegram) photo(botToken string, from int64, unique string) {
	f.message(botToken, from, map[string]any{"photo": []any{map[string]any{"file_id": "file-" + unique, "file_unique_id": unique, "width": 1, "height": 1}}})
}

func (f *telegram) press(botToken string, from int64, data string) {
	f.push(botToken, map[string]any{"callback_query": map[string]any{
		"id": "q", "from": person(from), "chat_instance": "c", "data": data,
		"message": map[string]any{"message_id": 6, "date": 1, "text": "old", "chat": map[string]any{"id": from, "type": "private"}},
	}})
}

// waitCall returns the first call after the last pushed update that has the method, the chat and every fragment.
func (f *telegram) waitCall(methods string, chat int64, fragments ...string) call {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		f.mu.Lock()
		recent := slices.Clone(f.calls[f.seen:])
		f.mu.Unlock()
		for _, c := range recent {
			if (chat == 0 || c.chat == chat) && strings.Contains(methods, c.method) &&
				!slices.ContainsFunc(fragments, func(fragment string) bool { return !strings.Contains(c.body, fragment) }) {
				return c
			}
		}
		if time.Now().After(deadline) {
			f.t.Fatalf("no %s to %d with %q; got %+v", methods, chat, fragments, recent)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (f *telegram) waitText(chat int64, fragments ...string) call {
	f.t.Helper()
	return f.waitCall("sendMessage editMessageText", chat, fragments...)
}

func buttonData(t *testing.T, c call, pattern string) string {
	t.Helper()
	found := regexp.MustCompile(`"callback_data":"(` + pattern + `)"`).FindStringSubmatch(strings.ReplaceAll(c.body, `\"`, `"`))
	if found == nil {
		t.Fatalf("no button %s in %s", pattern, c.body)
	}
	return found[1]
}

type fixture struct {
	t       *testing.T
	inbound int
	svc     Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dbtest.InitDB(t, filepath.Join(t.TempDir(), "x-xi.db"))
	in := &model.Inbound{UserId: 1, Enable: true, Port: 21001, Tag: "in-1", Remark: "in-1", Protocol: model.VLESS, Settings: `{"clients":[],"decryption":"none"}`, StreamSettings: `{"network":"tcp","security":"none"}`}
	if err := database.GetDB().Create(in).Error; err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, inbound: in.Id}
}

func (f *fixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) bot(n, ownerID int, change func(*model.ShopBot)) *model.ShopBot {
	f.t.Helper()
	bot := model.ShopBot{Name: fmt.Sprintf("shop %d", n), Token: token(n), Enabled: true, Language: "en", OperatorChats: fmt.Sprint(operatorChat), InboundIds: []int{f.inbound}, CardNumber: "6037000000000000", CardHolder: "A. Example"}
	if change != nil {
		change(&bot)
	}
	id, err := f.svc.SaveBot(bot, ownerID)
	f.must(err)
	stored, err := loadBot(id)
	f.must(err)
	return stored
}

func (f *fixture) plan(bot *model.ShopBot, price int64) int {
	f.t.Helper()
	id, err := f.svc.SavePlan(bot.Id, model.ShopPlan{Name: "30 days", Days: 30, TotalGB: 50, Price: price, Enabled: true})
	f.must(err)
	return id
}

func (f *fixture) customer(bot *model.ShopBot, chat int64, balance int64) *model.ShopCustomer {
	f.t.Helper()
	customer, err := customerFor(bot.Id, chat, "", fmt.Sprint("user", chat), 0)
	f.must(err)
	if balance > 0 {
		f.must(f.svc.AdjustWallet(bot.Id, customer.Id, AdjustRequest{Amount: balance}, "owner"))
	}
	return f.reload(customer)
}

func (f *fixture) reload(customer *model.ShopCustomer) *model.ShopCustomer {
	f.t.Helper()
	out := &model.ShopCustomer{}
	f.must(database.GetDB().Where("id = ?", customer.Id).Take(out).Error)
	return out
}

func (f *fixture) order(bot *model.ShopBot, customer *model.ShopCustomer, plan int) *model.ShopOrder {
	f.t.Helper()
	order, err := placeOrder(bot, customer, plan, 0)
	f.must(err)
	return order
}

func (f *fixture) status(id int64) string {
	f.t.Helper()
	var status string
	f.must(database.GetDB().Model(&model.ShopOrder{}).Where("id = ?", id).Pluck("status", &status).Error)
	return status
}

func (f *fixture) clients() []model.ClientRecord {
	f.t.Helper()
	var rows []model.ClientRecord
	f.must(database.GetDB().Order("id").Find(&rows).Error)
	return rows
}

// wallet returns "kind amount balance", oldest first.
func (f *fixture) wallet(customer *model.ShopCustomer) []string {
	f.t.Helper()
	var rows []model.ShopWalletEntry
	f.must(database.GetDB().Where("customer_id = ?", customer.Id).Order("id").Find(&rows).Error)
	out := []string{}
	for _, row := range rows {
		out = append(out, fmt.Sprintf("%s %d %d", row.Kind, row.Amount, row.Balance))
	}
	return out
}

func assertLines(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func assertError(t *testing.T, what string, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("%s: %v, want %v", what, got, want)
	}
}

// A customer buys with a card receipt, the operator approves it, and the client is there once.
func TestCardPurchaseFromChatToClient(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, func(b *model.ShopBot) { b.LimitIp = 2 })
	f.plan(bot, 190000)
	tg := newTelegram(t)
	Start()

	tg.say(bot.Token, aliceChat, "/start")
	tg.waitText(aliceChat, `"callback_data":"buy"`)
	tg.press(bot.Token, aliceChat, "buy")
	pick := buttonData(t, tg.waitText(aliceChat, "190,000 toman"), `plan:\d+:0`)
	tg.press(bot.Token, aliceChat, pick)
	pay := buttonData(t, tg.waitText(aliceChat, "50.00GB", "30 days"), `pay:\d+:card`)
	tg.press(bot.Token, aliceChat, pay)
	tg.waitText(aliceChat, "6037000000000000", "190,000")
	tg.photo(bot.Token, aliceChat, "receipt-1")
	receipt := tg.waitCall("sendPhoto", operatorChat, "file-receipt-1", "190,000")
	approve := buttonData(t, receipt, `op:ok:\d+`)

	tg.press(bot.Token, aliceChat, approve)
	tg.waitCall("answerCallbackQuery", 0)
	if got := f.clients(); len(got) != 0 {
		t.Fatalf("a customer approved their own receipt: %+v", got)
	}

	tg.press(bot.Token, operatorChat, approve)
	tg.waitText(aliceChat, "Your service is ready")
	tg.waitCall("sendPhoto", aliceChat, "qr.png")
	tg.waitText(operatorChat, "New sale", "190,000")
	tg.press(bot.Token, operatorChat, approve)
	tg.waitCall("answerCallbackQuery", 0, "already decided")

	clients := f.clients()
	if len(clients) != 1 {
		t.Fatalf("%d clients, want 1", len(clients))
	}
	left := time.Until(time.UnixMilli(clients[0].ExpiryTime))
	if clients[0].TotalGB != 50*gb || clients[0].LimitIP != 2 || left < 30*24*time.Hour-time.Minute || left > 30*24*time.Hour {
		t.Errorf("client %+v, want 50 GB, 2 IPs and 30 days", clients[0])
	}
	assertLines(t, "wallet", f.wallet(f.customer(bot, aliceChat, 0)), "topup 190000 190000", "purchase -190000 0")
	report, err := f.svc.Report(bot.Id)
	f.must(err)
	if report.Sales != 190000 || report.SalesToday != 190000 || report.Services != 1 || report.Orders != 1 || report.Received["card"] != 190000 || report.WalletTotal != 0 {
		t.Errorf("report %+v", report)
	}
	var log []model.AuditLog
	f.must(database.GetDB().Order("action").Find(&log).Error)
	lines := []string{}
	for _, row := range log {
		lines = append(lines, fmt.Sprint(row.Via, " ", row.Token, " ", row.Action, " ", row.Username, " ", row.UserId, " ", row.Success))
	}
	assertLines(t, "activity log", lines, "bot shop 1 BOT /order/buy user1001 1 true", "bot shop 1 BOT /payment/approve Telegram 9000 1 true")

	// The renewal is paid from the wallet and extends the same client.
	f.customer(bot, aliceChat, 200000)
	tg.press(bot.Token, aliceChat, fmt.Sprintf("renew:%d", clients[0].Id))
	pick = buttonData(t, tg.waitText(aliceChat, "190,000 toman"), `plan:\d+:\d+`)
	tg.press(bot.Token, aliceChat, pick)
	tg.press(bot.Token, aliceChat, buttonData(t, tg.waitText(aliceChat, "Renewal of"), `pay:\d+:wallet`))
	tg.waitText(aliceChat, "was renewed")
	renewed := f.clients()
	if len(renewed) != 1 || renewed[0].TotalGB != 100*gb || renewed[0].ExpiryTime != clients[0].ExpiryTime+30*msPerDay {
		t.Errorf("after the renewal %+v", renewed)
	}
	if got := f.customer(bot, aliceChat, 0).Balance; got != 10000 {
		t.Errorf("balance %d, want 10000", got)
	}
}

// One Telegram user in two shops has two wallets, and no button reaches into the other's services.
func TestShopsAndCustomersAreSeparate(t *testing.T) {
	f := newFixture(t)
	first, second := f.bot(1, 0, nil), f.bot(2, 0, nil)
	plan := f.plan(first, 1000)
	alice := f.customer(first, aliceChat, 5000)
	order := f.order(first, alice, plan)
	done, err := fulfil(order.Id)
	f.must(err)
	open := f.order(first, alice, plan)
	tg := newTelegram(t)
	Start()

	for _, visitor := range []struct {
		token string
		chat  int64
	}{{first.Token, bobChat}, {second.Token, aliceChat}} {
		for _, data := range []string{
			fmt.Sprintf("svc:%d", done.order.ClientId), fmt.Sprintf("link:%d", done.order.ClientId),
			fmt.Sprintf("plan:%d:%d", plan, done.order.ClientId), fmt.Sprintf("order:%d", open.Id), fmt.Sprintf("pay:%d:wallet", open.Id), fmt.Sprintf("cancel:%d", open.Id),
		} {
			tg.press(visitor.token, visitor.chat, data)
			tg.waitCall("answerCallbackQuery", 0)
			tg.mu.Lock()
			for _, c := range tg.calls[tg.seen:] {
				if strings.Contains(c.body, order.Email) {
					t.Errorf("%s showed another customer's service: %s", data, c.body)
				}
			}
			tg.mu.Unlock()
		}
	}
	if got := f.status(open.Id); got != model.ShopOrderOpen {
		t.Errorf("a stranger changed the order to %s", got)
	}
	if got := f.reload(alice).Balance; got != 4000 {
		t.Errorf("balance %d, want 4000", got)
	}
	if got := f.customer(second, aliceChat, 0).Balance; got != 0 {
		t.Errorf("the second shop shows the first one's money: %d", got)
	}
	assertError(t, "approve through another bot", f.svc.AdjustWallet(second.Id, alice.Id, AdjustRequest{Amount: 1}, "x"), errWalletShort)
}

// However many checks confirm a gateway payment at once, the wallet gets it once.
func TestGatewayPaymentIsCreditedOnce(t *testing.T) {
	f := newFixture(t)
	paid := false
	var mu sync.Mutex
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/request.json"):
			if body["currency"] != "IRT" || body["amount"] != float64(190000) || body["merchant_id"] != "merchant" {
				t.Errorf("payment request %v", body)
			}
			_, _ = io.WriteString(w, `{"data":{"code":100,"authority":"A1"},"errors":[]}`)
		case paid:
			_, _ = io.WriteString(w, `{"data":{"code":101},"errors":[]}`)
		default:
			_, _ = io.WriteString(w, `{"data":[],"errors":{"code":-51,"message":"not paid"}}`)
		}
	}))
	defer gateway.Close()
	previous := zarinpalAPI
	zarinpalAPI = gateway.URL
	defer func() { zarinpalAPI = previous }()

	bot := f.bot(1, 0, func(b *model.ShopBot) {
		b.ZarinpalKey, b.ZarinpalCallback = "merchant", "https://shop.example.com/thanks"
	})
	alice := f.customer(bot, aliceChat, 0)
	order := f.order(bot, alice, f.plan(bot, 190000))
	payment, err := startPayment(alice, order, model.ShopPayZarinpal, order.Price)
	f.must(err)
	f.must(openGateway(t.Context(), bot, payment))
	if payment.Url != gateway.URL+"/StartPay/A1" {
		t.Errorf("payment page %q", payment.Url)
	}
	if done, err := checkPayment(t.Context(), payment); done || err != nil {
		t.Fatalf("an unpaid payment was settled: %v %v", done, err)
	}
	mu.Lock()
	paid = true
	mu.Unlock()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := checkPayment(t.Context(), payment); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	assertLines(t, "wallet", f.wallet(alice), "topup 190000 190000", "purchase -190000 0")
	if got := len(f.clients()); got != 1 || f.status(order.Id) != model.ShopOrderDone {
		t.Errorf("%d clients, order %s", got, f.status(order.Id))
	}
}

func TestCryptoPaymentIsConfirmedOnlyWhenFinished(t *testing.T) {
	f := newFixture(t)
	status, orderID := "waiting", ""
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "np-key" {
			t.Errorf("api key %q", r.Header.Get("x-api-key"))
		}
		if r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			// 190000 at 90000 per dollar is 2.111…: rounded up.
			if body["price_amount"] != 2.12 || body["price_currency"] != "usd" || body["pay_currency"] != "usdttrc20" {
				t.Errorf("payment request %v", body)
			}
			orderID = body["order_id"].(string)
			_, _ = io.WriteString(w, `{"payment_id":"777","pay_address":"TAddr","pay_amount":2.13,"pay_currency":"usdttrc20"}`)
			return
		}
		_, _ = fmt.Fprintf(w, `{"payment_id":777,"payment_status":%q,"order_id":%q}`, status, orderID)
	}))
	defer gateway.Close()
	previous := cryptoAPI
	cryptoAPI = gateway.URL
	defer func() { cryptoAPI = previous }()

	bot := f.bot(1, 0, func(b *model.ShopBot) { b.NowpaymentsKey, b.UsdRate = "np-key", 90000 })
	alice := f.customer(bot, aliceChat, 0)
	payment, err := startPayment(alice, nil, model.ShopPayCrypto, 190000)
	f.must(err)
	f.must(openGateway(t.Context(), bot, payment))
	if payment.Url != "TAddr" || payment.Details != "2.13 usdttrc20" || payment.Reference != "777" {
		t.Errorf("payment %+v", payment)
	}
	for _, status = range []string{"waiting", "confirming", "partially_paid"} {
		if done, err := checkPayment(t.Context(), payment); done || err != nil {
			t.Errorf("%s: settled=%v err=%v", status, done, err)
		}
	}
	own := orderID
	status, orderID = "finished", "999"
	if _, err := checkPayment(t.Context(), payment); !errors.Is(err, errGatewayRefused) {
		t.Errorf("a payment of another order was accepted: %v", err)
	}
	orderID = own
	if done, err := checkPayment(t.Context(), payment); !done || err != nil {
		t.Errorf("finished: settled=%v err=%v", done, err)
	}
	assertLines(t, "wallet", f.wallet(alice), "topup 190000 190000")
}

// A sale that cannot be delivered gives back the money, the discount and the test account.
func TestFailedDeliveryReturnsEverything(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, func(b *model.ShopBot) { b.TestMB, b.TestHours = 200, 24 })
	alice := f.customer(bot, aliceChat, 1000)
	order := f.order(bot, alice, f.plan(bot, 1000))
	discount, err := f.svc.SaveDiscount(bot.Id, model.ShopDiscount{Code: "half", Percent: 50, MaxUses: 1, Enabled: true})
	f.must(err)
	_, err = applyDiscount(bot.Id, alice.Id, order.Id, " Half ")
	f.must(err)
	test, err := placeTest(bot, alice)
	f.must(err)
	_, err = placeTest(bot, alice)
	assertError(t, "a second test", err, errTestUsed)

	f.must(database.GetDB().Delete(&model.Inbound{}, f.inbound).Error)
	for _, id := range []int64{order.Id, test.Id} {
		if _, err := fulfil(id); err == nil || f.status(id) != model.ShopOrderFailed {
			t.Errorf("order %d: %v, status %s", id, err, f.status(id))
		}
		_, err := fulfil(id)
		assertError(t, "deliver a failed order again", err, errOrderClosed)
	}
	assertLines(t, "wallet", f.wallet(alice), "adjustment 1000 1000", "purchase -500 500", "refund 500 1000")
	var stored model.ShopDiscount
	f.must(database.GetDB().Where("id = ?", discount).Take(&stored).Error)
	if stored.Used != 0 || f.reload(alice).TestAt != 0 {
		t.Errorf("used %d, test at %d; want both free again", stored.Used, f.reload(alice).TestAt)
	}
}

func TestDiscountLimits(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, nil)
	plan := f.plan(bot, 1000)
	for _, code := range []model.ShopDiscount{
		{Code: "ONE", Percent: 25, MaxUses: 1, Enabled: true},
		{Code: "MANY", Percent: 10, Enabled: true},
		{Code: "OFF", Percent: 10},
		{Code: "OLD", Percent: 10, ExpiresAt: 1, Enabled: true},
	} {
		_, err := f.svc.SaveDiscount(bot.Id, code)
		f.must(err)
	}
	alice, bob := f.customer(bot, aliceChat, 5000), f.customer(bot, bobChat, 5000)
	apply := func(customer *model.ShopCustomer, code string) (*model.ShopOrder, error) {
		return applyDiscount(bot.Id, customer.Id, f.order(bot, customer, plan).Id, code)
	}
	for _, code := range []string{"OFF", "OLD", "NONE"} {
		_, err := apply(alice, code)
		assertError(t, code, err, errDiscount)
	}
	order, err := apply(alice, "ONE")
	f.must(err)
	if order.Price != 750 {
		t.Errorf("price %d, want 750", order.Price)
	}
	_, err = apply(bob, "ONE")
	assertError(t, "the last use is reserved", err, errDiscount)
	f.must(cancelOrder(bot.Id, alice.Id, order.Id))
	order, err = apply(bob, "ONE")
	f.must(err)
	_, err = fulfil(order.Id)
	f.must(err)
	_, err = apply(alice, "ONE")
	assertError(t, "the last use is spent", err, errDiscount)

	order, err = apply(alice, "MANY")
	f.must(err)
	_, err = fulfil(order.Id)
	f.must(err)
	_, err = apply(alice, "MANY")
	assertError(t, "a second use by one customer", err, errDiscount)
	assertLines(t, "wallet", f.wallet(alice), "adjustment 5000 5000", "purchase -900 4100")
}

func TestReferralRewardIsPaidOncePerPurchase(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, func(b *model.ShopBot) { b.ReferralPercent = 10 })
	other := f.customer(f.bot(2, 0, nil), 1, 0)
	alice := f.customer(bot, aliceChat, 0)
	stranger, err := customerFor(bot.Id, 77, "", "x", other.Id)
	f.must(err)
	if stranger.ReferrerId != 0 {
		t.Errorf("a customer of another bot became the referrer")
	}
	bob, err := customerFor(bot.Id, bobChat, "", "bob", alice.Id)
	f.must(err)
	if again, _ := customerFor(bot.Id, bobChat, "", "bob", stranger.Id); again.ReferrerId != alice.Id {
		t.Errorf("a second invite link replaced the referrer")
	}
	f.must(f.svc.AdjustWallet(bot.Id, bob.Id, AdjustRequest{Amount: 1500}, "owner"))
	order := f.order(bot, bob, f.plan(bot, 1500))
	done, err := fulfil(order.Id)
	f.must(err)
	if done.reward != 150 || done.referrer.Id != alice.Id {
		t.Errorf("reward %d to %+v", done.reward, done.referrer)
	}
	assertLines(t, "wallet", f.wallet(alice), "referral 150 150")
}

// Orders cut off by a stopped panel are settled from what is really there.
func TestInterruptedOrdersAreSettled(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, nil)
	plan := f.plan(bot, 1000)
	alice := f.customer(bot, aliceChat, 10000)
	interrupt := func(order *model.ShopOrder) {
		_, err := advanceOrder(database.GetDB(), order.Id, model.ShopOrderDelivering, model.ShopOrderOpen)
		f.must(err)
		f.must(moveWallet(database.GetDB(), model.ShopWalletEntry{BotId: bot.Id, CustomerId: alice.Id, Kind: model.ShopWalletPurchase, Amount: -order.Price, OrderId: order.Id}))
	}
	lost := f.order(bot, alice, plan)
	interrupt(lost)
	made := f.order(bot, alice, plan)
	interrupt(made)
	if _, applied, err := deliver(made); !applied || err != nil {
		t.Fatal(applied, err)
	}
	sold, err := fulfil(f.order(bot, alice, plan).Id)
	f.must(err)
	renewal, err := placeOrder(bot, alice, plan, sold.order.ClientId)
	f.must(err)
	interrupt(renewal)

	recoverOrders()
	assertLines(t, "statuses", []string{f.status(lost.Id), f.status(made.Id), f.status(renewal.Id)}, "failed", "done", "unclear")
	if got := f.reload(alice).Balance; got != 7000 {
		t.Errorf("balance %d, want 7000", got)
	}
	if services, _ := customerServices(bot, alice.Id); len(services) != 2 {
		t.Errorf("%d services, want 2", len(services))
	}
	f.must(f.svc.ResolveOrder(bot.Id, renewal.Id, false, "owner"))
	assertError(t, "resolve twice", f.svc.ResolveOrder(bot.Id, renewal.Id, false, "owner"), errOrderClosed)
	if got := f.reload(alice).Balance; got != 8000 {
		t.Errorf("balance %d after the refund, want 8000", got)
	}
}

func (f *fixture) admin(name string, permissions ...string) *model.User {
	f.t.Helper()
	user := &model.User{Username: name, Password: "x", Role: "admin", Permissions: permissions, InboundIds: []int{f.inbound}}
	f.must(database.GetDB().Create(user).Error)
	return user
}

// A bot sells on its admin's account, and stops when the main admin takes the right away.
func TestBotSellsForItsAdmin(t *testing.T) {
	f := newFixture(t)
	reseller, other := f.admin("reseller", model.AdminPermShopBots), f.admin("other", model.AdminPermShopBots)
	f.must(database.GetDB().Create(&model.BillingAccount{UserId: reseller.Id, Billed: true, CustomSales: true, PricePerGB: 10, DebtLimit: 500}).Error)
	bot := f.bot(1, reseller.Id, nil)
	plan := f.plan(bot, 90000)
	alice := f.customer(bot, aliceChat, 500000)
	sold, err := fulfil(f.order(bot, alice, plan).Id)
	f.must(err)
	var owner model.ClientOwner
	f.must(database.GetDB().Where("client_id = ?", sold.order.ClientId).Take(&owner).Error)
	var charge model.BillingTransaction
	f.must(database.GetDB().Take(&charge).Error)
	if owner.UserId != reseller.Id || charge.Amount != -500 || charge.UserId != reseller.Id {
		t.Errorf("owner %+v, charge %+v; want the reseller and -500", owner, charge)
	}

	if _, err := fulfil(f.order(bot, alice, plan).Id); err == nil || f.reload(alice).Balance != 410000 {
		t.Errorf("a sale past the admin's debt limit: %v, balance %d", err, f.reload(alice).Balance)
	}

	f.must(database.GetDB().Model(&owner).Update("user_id", other.Id).Error)
	if _, err := placeOrder(bot, alice, plan, sold.order.ClientId); err == nil {
		t.Error("the bot renews a client that belongs to another admin now")
	}

	f.must(database.GetDB().Model(reseller).Update("disabled", true).Error)
	if _, err := placeOrder(bot, alice, plan, 0); err == nil {
		t.Error("the bot of a disabled admin still sells")
	}
}

func TestBotSettingsAreChecked(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, func(b *model.ShopBot) { b.NowpaymentsKey, b.UsdRate = "secret-key-1234", 90000 })
	views, err := f.svc.Bots(0)
	f.must(err)
	view := views[0].ShopBot
	if view.Token != "•••0001" || view.NowpaymentsKey != "•••1234" {
		t.Errorf("secrets leave the panel: %q %q", view.Token, view.NowpaymentsKey)
	}
	view.Name = "renamed"
	_, err = f.svc.SaveBot(view, 0)
	f.must(err)
	stored, err := loadBot(bot.Id)
	f.must(err)
	if stored.Token != bot.Token || stored.NowpaymentsKey != "secret-key-1234" || stored.Name != "renamed" {
		t.Errorf("saving the masked form changed the secrets: %+v", stored)
	}
	for name, test := range map[string]struct {
		change func(*model.ShopBot)
		want   string
	}{
		"used token":       {func(b *model.ShopBot) { b.Token = bot.Token }, "already uses this token"},
		"bad token":        {func(b *model.ShopBot) { b.Token = "123:abc" }, "token is not valid"},
		"no operator":      {func(b *model.ShopBot) { b.OperatorChats = " " }, "Telegram id of the operator"},
		"no inbound":       {func(b *model.ShopBot) { b.InboundIds = nil }, "no inbound to sell"},
		"unknown inbound":  {func(b *model.ShopBot) { b.InboundIds = []int{f.inbound, 99} }, "no longer exists"},
		"crypto, no rate":  {func(b *model.ShopBot) { b.NowpaymentsKey = "k" }, "need a dollar rate"},
		"gateway, no site": {func(b *model.ShopBot) { b.ZarinpalKey = "k" }, "return address"},
	} {
		candidate := model.ShopBot{Name: "x", Token: token(5), Enabled: true, Language: "en", OperatorChats: "1", InboundIds: []int{f.inbound}}
		test.change(&candidate)
		if _, err := f.svc.SaveBot(candidate, 0); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: %v, want %q", name, err, test.want)
		}
	}
}

func TestChannelMembersOnlyAndBroadcast(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, func(b *model.ShopBot) { b.Channel = "@my_channel" })
	f.plan(bot, 1000)
	blocked := f.customer(bot, 55, 0)
	f.must(f.svc.BlockCustomer(bot.Id, blocked.Id, true))
	tg := newTelegram(t)
	Start()

	tg.press(bot.Token, aliceChat, "buy")
	tg.waitText(aliceChat, "https://t.me/my_channel")
	tg.mu.Lock()
	tg.members[aliceChat] = "member"
	tg.mu.Unlock()
	tg.press(bot.Token, aliceChat, "buy")
	tg.waitText(aliceChat, "1,000 toman")

	tg.say(bot.Token, 55, "/start")
	tg.press(bot.Token, operatorChat, "op:cast")
	tg.waitText(operatorChat, "Send the text")
	tg.say(bot.Token, operatorChat, "sale <today>")
	tg.waitText(aliceChat, "sale &lt;today&gt;")
	tg.waitText(operatorChat, "Sent: 2, failed: 0")
	tg.mu.Lock()
	defer tg.mu.Unlock()
	for _, c := range tg.calls {
		if c.chat == 55 {
			t.Errorf("a blocked customer got %s", c.body)
		}
	}
}

func TestStaleOrdersCloseButPaidOnesWait(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, nil)
	plan := f.plan(bot, 1000)
	alice, bob := f.customer(bot, aliceChat, 0), f.customer(bot, bobChat, 0)
	abandoned, reviewed := f.order(bot, alice, plan), f.order(bot, bob, plan)
	for customer, order := range map[*model.ShopCustomer]*model.ShopOrder{alice: abandoned, bob: reviewed} {
		_, err := startPayment(customer, order, model.ShopPayCard, 1000)
		f.must(err)
	}
	payment, _, err := attachReceipt(bob, "f", "u")
	f.must(err)
	old := time.Now().Add(-48 * time.Hour).UnixMilli()
	f.must(database.GetDB().Model(&model.ShopOrder{}).Where("1 = 1").Update("created_at", old).Error)
	f.must(database.GetDB().Model(&model.ShopPayment{}).Where("1 = 1").Update("created_at", old).Error)
	f.must(expireStale())
	assertLines(t, "statuses", []string{f.status(abandoned.Id), f.status(reviewed.Id)}, "canceled", "open")

	// The operator is late, but the customer's money still buys the service.
	f.must(f.svc.Decide(bot.Id, payment.Id, true, "owner"))
	assertError(t, "reject after approve", f.svc.Decide(bot.Id, payment.Id, false, "owner"), errPaymentClosed)
	if f.status(reviewed.Id) != model.ShopOrderDone {
		t.Errorf("order is %s", f.status(reviewed.Id))
	}
}

func TestParseAmount(t *testing.T) {
	for raw, want := range map[string]int64{"100000": 100000, "۱۰۰٬۰۰۰": 100000, "٢٥,٠٠٠": 25000, "999": 0, "-5000": 0, "5000.5": 0, "99999999999999999999": 0} {
		got, ok := parseAmount(raw)
		if ok != (want != 0) || (ok && got != want) {
			t.Errorf("%q = %d %v, want %d", raw, got, ok, want)
		}
	}
}

func TestWalletIsNotSpentTwice(t *testing.T) {
	f := newFixture(t)
	bot := f.bot(1, 0, nil)
	plan := f.plan(bot, 1000)
	alice := f.customer(bot, aliceChat, 1000)
	first := f.order(bot, alice, plan)
	// A waiting payment keeps the first order open next to the second.
	_, err := startPayment(alice, first, model.ShopPayCard, 1000)
	f.must(err)
	second := f.order(bot, alice, plan)
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i, order := range []*model.ShopOrder{first, second} {
		wg.Go(func() { _, results[i] = fulfil(order.Id) })
	}
	wg.Wait()
	if (results[0] == nil) == (results[1] == nil) || !errors.Is(errors.Join(results...), errWalletShort) {
		t.Errorf("results %v, want one sale and one %v", results, errWalletShort)
	}
	statuses := []string{f.status(first.Id), f.status(second.Id)}
	slices.Sort(statuses)
	assertLines(t, "statuses", statuses, "done", "open")
	if got := len(f.clients()); got != 1 || f.reload(alice).Balance != 0 {
		t.Errorf("%d clients, balance %d", got, f.reload(alice).Balance)
	}
}

// A renewal that reached one inbound but not the other was still received: no refund.
func TestPartialRenewalIsNotRefunded(t *testing.T) {
	f := newFixture(t)
	second := &model.Inbound{UserId: 1, Enable: true, Port: 21002, Tag: "in-2", Protocol: model.VLESS, Settings: `{"clients":[],"decryption":"none"}`, StreamSettings: `{"network":"tcp","security":"none"}`}
	f.must(database.GetDB().Create(second).Error)
	bot := f.bot(1, 0, func(b *model.ShopBot) { b.InboundIds = []int{f.inbound, second.Id} })
	plan := f.plan(bot, 1000)
	alice := f.customer(bot, aliceChat, 2000)
	sold, err := fulfil(f.order(bot, alice, plan).Id)
	f.must(err)
	f.must(database.GetDB().Model(second).Update("settings", "{broken").Error)
	renewal, err := placeOrder(bot, alice, plan, sold.order.ClientId)
	f.must(err)
	done, err := fulfil(renewal.Id)
	f.must(err)
	if done.warning == nil {
		t.Error("the operator is not told about the inbound that failed")
	}
	if got := f.clients()[0].TotalGB; got != 100*gb || f.reload(alice).Balance != 0 {
		t.Errorf("quota %d, balance %d; want 100 GB and no refund", got, f.reload(alice).Balance)
	}
}
