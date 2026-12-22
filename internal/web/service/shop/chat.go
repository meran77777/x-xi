package shop

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// visit is one message or button press of a customer.
type visit struct {
	*runner
	bot       *model.ShopBot
	customer  *model.ShopCustomer
	messageID int  // the bot's own message under the button; 0 for a typed message
	editable  bool // that message is text, not a picture
	args      []string
}

func (r *runner) handle(update telego.Update) {
	switch {
	case update.CallbackQuery != nil:
		r.handleButton(update.CallbackQuery)
	case update.Message != nil && update.Message.From != nil && update.Message.Chat.Type == telego.ChatTypePrivate:
		r.handleMessage(update.Message)
	}
}

func (r *runner) isOperator(ids ...int64) bool {
	chats, _ := parseChats(r.config().OperatorChats)
	return slices.ContainsFunc(ids, func(id int64) bool { return slices.Contains(chats, id) })
}

func (r *runner) visitOf(from *telego.User, referrer int) (*visit, bool) {
	bot := r.config()
	name := strings.TrimSpace(from.FirstName + " " + from.LastName)
	customer, err := customerFor(bot.Id, from.ID, from.Username, name, referrer)
	if err != nil {
		r.report("load a customer", err)
		return nil, false
	}
	return &visit{runner: r, bot: bot, customer: customer}, !customer.Blocked
}

func (r *runner) ask(chatID int64, q question) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if q.kind == "" {
		delete(r.asked, chatID)
		return
	}
	r.asked[chatID] = q
}

func (r *runner) handleMessage(message *telego.Message) {
	referrer := 0
	command, payload, _ := strings.Cut(message.Text, " ")
	if command == "/start" {
		referrer, _ = strconv.Atoi(strings.TrimPrefix(payload, "ref"))
	}
	v, ok := r.visitOf(message.From, referrer)
	if !ok {
		return
	}
	r.mu.Lock()
	asked := r.asked[v.customer.ChatId]
	r.mu.Unlock()
	fileID, uniqueID := receiptFile(message)
	switch {
	case fileID != "":
		v.takeReceipt(fileID, uniqueID)
	case command == "/start" || strings.HasPrefix(message.Text, "/") || message.Text == "" || asked.kind == "":
		r.ask(v.customer.ChatId, question{})
		v.menu()
	default:
		v.answer(asked, message.Text)
	}
}

func receiptFile(message *telego.Message) (id, unique string) {
	if n := len(message.Photo); n > 0 {
		return message.Photo[n-1].FileID, message.Photo[n-1].FileUniqueID
	}
	if message.Document != nil && strings.HasPrefix(message.Document.MimeType, "image/") {
		return message.Document.FileID, message.Document.FileUniqueID
	}
	return "", ""
}

func (r *runner) handleButton(query *telego.CallbackQuery) {
	tg := r.telegram()
	notice := ""
	defer func() {
		answer := tu.CallbackQuery(query.ID)
		if notice != "" {
			answer = answer.WithText(notice)
		}
		r.report("answer a button", tg.AnswerCallbackQuery(r.ctx, answer))
	}()
	args := strings.Split(query.Data, ":")
	if args[0] == "op" {
		chat := int64(0)
		if query.Message != nil {
			chat = query.Message.GetChat().ID
		}
		if r.isOperator(query.From.ID, chat) {
			notice = r.handleOperator(query, args[1:])
		}
		return
	}
	v, ok := r.visitOf(&query.From, 0)
	if !ok {
		return
	}
	if message, isMessage := query.Message.(*telego.Message); isMessage && message.Chat.ID == v.customer.ChatId {
		v.messageID, v.editable = message.MessageID, message.Text != ""
	}
	v.args = args[1:]
	r.ask(v.customer.ChatId, question{})
	if handler, known := buttons[args[0]]; known {
		handler(v)
	}
}

var buttons = map[string]func(*visit){
	"menu": (*visit).menu, "buy": (*visit).choosePlan, "plan": (*visit).order, "test": (*visit).test,
	"svcs": (*visit).services, "svc": (*visit).service, "link": (*visit).link, "renew": (*visit).choosePlan,
	"order": (*visit).showOrder, "code": (*visit).askCode, "pay": (*visit).pay, "cancel": (*visit).cancelOrder,
	"wallet": (*visit).wallet, "topup": (*visit).askAmount, "add": (*visit).addMoney, "check": (*visit).check,
	"invite": (*visit).invite, "help": (*visit).help, "support": (*visit).support,
}

func (v *visit) int(i int) int { return int(v.int64(i)) }

func (v *visit) int64(i int) int64 {
	if i >= len(v.args) {
		return 0
	}
	n, _ := strconv.ParseInt(v.args[i], 10, 64)
	return n
}

// show redraws the message under the pressed button, or sends a new one.
func (v *visit) show(body string, rows ...row) {
	if v.editable {
		edit := &telego.EditMessageTextParams{
			ChatID: tu.ID(v.customer.ChatId), MessageID: v.messageID, Text: body, ParseMode: telego.ModeHTML,
			ReplyMarkup: tu.InlineKeyboard(withoutEmpty(rows)...),
		}
		_, err := v.telegram().EditMessageText(v.ctx, edit)
		if err == nil || strings.Contains(err.Error(), "message is not modified") {
			return
		}
	}
	v.report("send a message", v.message(v.customer.ChatId, body, rows...))
}

func (v *visit) fail(action string, err error) {
	key := "somethingWrong"
	switch {
	case errors.Is(err, errOrderClosed), errors.Is(err, errPaymentClosed):
		key = "orderClosed"
	case errors.Is(err, errWalletShort):
		key = "walletShort"
	case errors.Is(err, errTestUsed):
		key = "testUsed"
	default:
		v.report(action, err)
	}
	v.show(v.text(key), v.menuRow())
}

func (v *visit) menu() {
	welcome := escape(v.bot.Welcome)
	if welcome == "" {
		welcome = "<b>" + escape(v.bot.Name) + "</b>"
	}
	rows := []row{{button(v.text("buy"), "buy")}, {button(v.text("services"), "svcs"), button(v.text("wallet"), "wallet")}}
	if v.bot.TestMB > 0 && v.bot.TestHours > 0 && v.customer.TestAt == 0 {
		rows = append(rows, row{button(v.text("test"), "test")})
	}
	if v.bot.ReferralPercent > 0 {
		rows = append(rows, row{button(v.text("invite"), "invite")})
	}
	rows = append(rows, row{button(v.text("help"), "help"), button(v.text("support"), "support")})
	if v.isOperator(v.customer.ChatId) {
		rows = append(rows, row{button(v.text("manage"), "op:menu")})
	}
	v.show(welcome+"\n\n"+v.text("menu"), rows...)
}

func (v *visit) help() {
	body := escape(v.bot.Help)
	if body == "" {
		body = v.text("noHelp")
	}
	v.show(body, v.menuRow())
}

func (v *visit) support() {
	body := escape(v.bot.Support)
	if body == "" {
		body = v.text("noSupport")
	}
	v.show(body, v.menuRow())
}

// joined reports whether the customer may buy. If Telegram cannot say, because the bot is
// not an admin of the channel, the shop stays open and the panel shows the problem.
func (v *visit) joined() bool {
	if v.bot.Channel == "" {
		return true
	}
	member, err := v.telegram().GetChatMember(v.ctx, &telego.GetChatMemberParams{ChatID: tu.Username(v.bot.Channel), UserID: v.customer.ChatId})
	v.mu.Lock()
	v.status.Problem = ""
	if err != nil {
		v.status.Problem = fmt.Sprintf("cannot check the members of %s; make the bot an admin of the channel: %v", v.bot.Channel, err)
	}
	v.mu.Unlock()
	if err != nil || member.MemberIsMember() {
		return true
	}
	v.show(v.text("mustJoin"),
		row{tu.InlineKeyboardButton(v.text("join")).WithURL("https://t.me/" + strings.TrimPrefix(v.bot.Channel, "@"))},
		row{button(v.text("joined"), "buy")}, v.menuRow())
	return false
}

// choosePlan lists the plans, for a new service or for the client named in the button.
func (v *visit) choosePlan() {
	if !v.joined() {
		return
	}
	var plans []model.ShopPlan
	if err := database.GetDB().Where("bot_id = ? AND enabled = ?", v.bot.Id, true).Order("sort, id").Find(&plans).Error; err != nil {
		v.fail("list the plans", err)
		return
	}
	if len(plans) == 0 {
		v.show(v.text("noPlans"), v.menuRow())
		return
	}
	rows := make([]row, 0, len(plans)+1)
	for _, plan := range plans {
		rows = append(rows, row{button(plan.Name+" — "+v.money(plan.Price), fmt.Sprintf("plan:%d:%d", plan.Id, v.int(0)))})
	}
	v.show(v.text("choosePlan"), append(rows, v.menuRow())...)
}

func (v *visit) order() {
	if !v.joined() {
		return
	}
	order, err := placeOrder(v.bot, v.customer, v.int(0), v.int(1))
	if err != nil {
		v.fail("place an order", err)
		return
	}
	v.invoice(order)
}

func (v *visit) showOrder() {
	order, err := customerOrder(v.bot.Id, v.customer.Id, v.int64(0))
	if err == nil && order.Status != model.ShopOrderOpen {
		err = errOrderClosed
	}
	if err != nil {
		v.fail("load an order", err)
		return
	}
	v.invoice(order)
}

// methodRows offers the ways to pay amount; prefix is the button data before the method.
func (v *visit) methodRows(amount int64, prefix string) []row {
	var rows []row
	if v.bot.CardNumber != "" {
		rows = append(rows, row{button(v.text("payCard", v.money(amount)), prefix+model.ShopPayCard)})
	}
	if v.bot.ZarinpalKey != "" {
		rows = append(rows, row{button(v.text("payZarinpal", v.money(amount)), prefix+model.ShopPayZarinpal)})
	}
	if v.bot.NowpaymentsKey != "" {
		rows = append(rows, row{button(v.text("payCrypto", v.money(amount)), prefix+model.ShopPayCrypto)})
	}
	return rows
}

func (v *visit) invoice(order *model.ShopOrder) {
	language := v.bot.Language
	title := v.text("invoiceBuy")
	if order.Kind == model.ShopOrderRenew {
		title = v.text("invoiceRenew", escape(order.Email))
	}
	lines := []string{
		title, "", v.text("plan", escape(order.Plan)), v.text("traffic", trafficText(language, order.Bytes)),
		v.text("duration", durationText(language, order.Duration)), v.text("price", v.money(order.ListPrice)),
	}
	if order.DiscountId != 0 {
		lines = append(lines, v.text("discounted", escape(order.DiscountCode), v.money(order.Price)))
	}
	lines = append(lines, v.text("balance", v.money(v.customer.Balance)))
	var rows []row
	if missing := order.Price - v.customer.Balance; missing <= 0 {
		rows = append(rows, row{button(v.text("payWallet"), fmt.Sprintf("pay:%d:wallet", order.Id))})
	} else if rows = v.methodRows(missing, fmt.Sprintf("pay:%d:", order.Id)); len(rows) == 0 {
		lines = append(lines, "", v.text("noMethods"))
	}
	if order.DiscountId == 0 && order.Price > 0 {
		rows = append(rows, row{button(v.text("discount"), fmt.Sprintf("code:%d", order.Id))})
	}
	rows = append(rows, row{button(v.text("cancel"), fmt.Sprintf("cancel:%d", order.Id))})
	v.show(strings.Join(lines, "\n"), rows...)
}

func (v *visit) cancelOrder() {
	if err := cancelOrder(v.bot.Id, v.customer.Id, v.int64(0)); err != nil && !errors.Is(err, errOrderClosed) {
		v.fail("cancel an order", err)
		return
	}
	v.menu()
}

func (v *visit) askCode() {
	v.ask(v.customer.ChatId, question{kind: askDiscount, orderID: v.int64(0)})
	v.show(v.text("askDiscount"), row{button(v.text("cancel"), fmt.Sprintf("order:%d", v.int64(0)))})
}

func (v *visit) askAmount() {
	v.ask(v.customer.ChatId, question{kind: askTopUp})
	v.show(v.text("askTopUp"), v.menuRow())
}

// answer takes the text the bot asked for.
func (v *visit) answer(asked question, reply string) {
	switch asked.kind {
	case askDiscount:
		order, err := applyDiscount(v.bot.Id, v.customer.Id, asked.orderID, reply)
		if errors.Is(err, errDiscount) {
			v.show(v.text("badDiscount"), row{button(v.text("cancel"), fmt.Sprintf("order:%d", asked.orderID))})
			return
		}
		v.ask(v.customer.ChatId, question{})
		if err != nil {
			v.fail("apply a discount", err)
			return
		}
		v.invoice(order)
	case askTopUp:
		amount, ok := parseAmount(reply)
		if !ok {
			v.show(v.text("badAmount"), v.menuRow())
			return
		}
		v.ask(v.customer.ChatId, question{})
		rows := v.methodRows(amount, fmt.Sprintf("add:%d:", amount))
		if len(rows) == 0 {
			v.show(v.text("noMethods"), v.menuRow())
			return
		}
		v.show(v.text("chooseMethod", v.money(amount)), append(rows, v.menuRow())...)
	case askBroadcast:
		v.ask(v.customer.ChatId, question{})
		if v.isOperator(v.customer.ChatId) {
			v.sendBroadcast(reply)
		}
	}
}

func (v *visit) pay() {
	order, err := customerOrder(v.bot.Id, v.customer.Id, v.int64(0))
	if err != nil {
		v.fail("load an order", err)
		return
	}
	missing := order.Price - v.customer.Balance
	if len(v.args) > 1 && v.args[1] == "wallet" {
		if missing > 0 {
			v.fail("", errWalletShort)
			return
		}
		completeOrder(v.bot, order)
		return
	}
	// The wallet may have been filled since the invoice was drawn.
	if missing <= 0 {
		v.invoice(order)
		return
	}
	v.requestPayment(order, missing)
}

func (v *visit) addMoney() {
	amount := v.int64(0)
	if _, ok := parseAmount(strconv.FormatInt(amount, 10)); !ok {
		v.show(v.text("badAmount"), v.menuRow())
		return
	}
	v.requestPayment(nil, amount)
}

func (v *visit) requestPayment(order *model.ShopOrder, amount int64) {
	method := ""
	if len(v.args) > 1 {
		method = v.args[1]
	}
	offered := slices.ContainsFunc(v.methodRows(amount, ""), func(r row) bool { return r[0].CallbackData == method })
	if !offered {
		v.show(v.text("noMethods"), v.menuRow())
		return
	}
	payment, err := startPayment(v.customer, order, method, amount)
	if err != nil {
		v.fail("start a payment", err)
		return
	}
	if err := openGateway(v.ctx, v.bot, payment); err != nil {
		v.report("open the "+method+" gateway", err)
		// Without a reference nothing can arrive for it, and it would keep its order open.
		v.report("close a payment", database.GetDB().Model(payment).Update("status", model.ShopPaymentExpired).Error)
		v.show(v.text("gatewayFailed"), v.menuRow())
		return
	}
	check := row{button(v.text("checkPayment"), fmt.Sprintf("check:%d", payment.Id))}
	switch method {
	case model.ShopPayCard:
		v.show(v.text("cardInfo", v.money(amount), escape(v.bot.CardNumber), escape(v.bot.CardHolder)), v.menuRow())
	case model.ShopPayZarinpal:
		v.show(v.text("gatewayInfo", v.money(amount)), row{tu.InlineKeyboardButton(v.text("openGateway")).WithURL(payment.Url)}, check, v.menuRow())
	case model.ShopPayCrypto:
		v.show(v.text("cryptoInfo", escape(payment.Details), escape(payment.Url)), check, v.menuRow())
	}
}

func (v *visit) check() {
	payment := &model.ShopPayment{}
	if err := database.GetDB().Where("id = ? AND customer_id = ?", v.int64(0), v.customer.Id).Limit(1).Find(payment).Error; err != nil {
		v.fail("load a payment", err)
		return
	}
	if payment.Status != model.ShopPaymentPending {
		v.menu()
		return
	}
	settled, err := checkPayment(v.ctx, payment)
	v.report("check a payment", err)
	if !settled {
		v.report("send a message", v.message(v.customer.ChatId, v.text("stillWaiting")))
	}
}

func (v *visit) takeReceipt(fileID, uniqueID string) {
	payment, seenBefore, err := attachReceipt(v.customer, fileID, uniqueID)
	if err != nil {
		v.fail("save a receipt", err)
		return
	}
	if payment == nil {
		v.show(v.text("noReceiptWanted"), v.menuRow())
		return
	}
	v.show(v.text("receiptTaken"), v.menuRow())
	v.offerReceipt(payment, v.customer, seenBefore)
}

func (v *visit) test() {
	if !v.joined() {
		return
	}
	order, err := placeTest(v.bot, v.customer)
	if err != nil {
		v.fail("place a test order", err)
		return
	}
	completeOrder(v.bot, order)
}

func (v *visit) services() {
	clients, err := customerServices(v.bot, v.customer.Id)
	if err != nil {
		v.fail("list services", err)
		return
	}
	if len(clients) == 0 {
		v.show(v.text("noServices"), row{button(v.text("buy"), "buy")}, v.menuRow())
		return
	}
	// Telegram takes at most 100 buttons.
	rows := make([]row, 0, len(clients)+1)
	for _, client := range clients[:min(len(clients), 90)] {
		rows = append(rows, row{button(client.Email, fmt.Sprintf("svc:%d", client.Id))})
	}
	v.show(v.text("chooseService"), append(rows, v.menuRow())...)
}

func (v *visit) service() {
	client, err := customerService(v.bot, v.customer.Id, v.int(0))
	if err != nil {
		v.fail("load a service", err)
		return
	}
	body, err := v.serviceText(client)
	v.report("read a service", err)
	v.show(body, row{button(v.text("renew"), fmt.Sprintf("renew:%d", client.Id)), button(v.text("links"), fmt.Sprintf("link:%d", client.Id))}, v.menuRow())
}

func (v *visit) link() {
	client, err := customerService(v.bot, v.customer.Id, v.int(0))
	if err != nil {
		v.fail("load a service", err)
		return
	}
	v.sendLinks(v.customer.ChatId, client)
}

func (v *visit) wallet() {
	v.show(v.text("balance", v.money(v.customer.Balance)), row{button(v.text("topUp"), "topup")}, v.menuRow())
}

func (v *visit) invite() {
	var invited, rewards int64
	db := database.GetDB()
	err := errors.Join(
		db.Model(&model.ShopCustomer{}).Where("bot_id = ? AND referrer_id = ?", v.bot.Id, v.customer.Id).Count(&invited).Error,
		db.Model(&model.ShopWalletEntry{}).Where("customer_id = ? AND kind = ?", v.customer.Id, model.ShopWalletReferral).
			Select("COALESCE(SUM(amount), 0)").Scan(&rewards).Error,
	)
	if err != nil {
		v.fail("count invites", err)
		return
	}
	link := fmt.Sprintf("https://t.me/%s?start=ref%d", v.currentStatus().Username, v.customer.Id)
	v.show(v.text("inviteInfo", v.bot.ReferralPercent, link, invited, v.money(rewards)), v.menuRow())
}
