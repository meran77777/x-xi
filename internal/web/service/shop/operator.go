package shop

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/mymmrac/telego"
	tu "github.com/mymmrac/telego/telegoutil"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

// offerReceipt shows a receipt to every operator with its two decisions.
func (r *runner) offerReceipt(payment *model.ShopPayment, customer *model.ShopCustomer, seenBefore bool) {
	bot := r.config()
	purpose := r.text("opTopUp")
	if payment.OrderId != 0 {
		if order, err := customerOrder(bot.Id, payment.CustomerId, payment.OrderId); err == nil {
			purpose = r.text("opOrder", order.Id, escape(orderText(bot.Language, order)))
		}
	}
	caption := r.text("opReceipt", escape(displayName(customer)), customer.ChatId, r.money(payment.Amount), purpose)
	if seenBefore {
		caption += "\n\n" + r.text("opDuplicate")
	}
	decisions := row{button(r.text("opApprove"), fmt.Sprintf("op:ok:%d", payment.Id)), button(r.text("opReject"), fmt.Sprintf("op:no:%d", payment.Id))}
	chats, _ := parseChats(bot.OperatorChats)
	for _, chat := range chats {
		r.queue(func() {
			photo := tu.Photo(tu.ID(chat), tu.FileFromID(payment.FileId)).WithCaption(caption).WithParseMode(telego.ModeHTML).WithReplyMarkup(tu.InlineKeyboard(decisions))
			if _, err := r.telegram().SendPhoto(r.ctx, photo); err != nil {
				// A receipt sent as a file cannot be sent on as a photo.
				document := tu.Document(tu.ID(chat), tu.FileFromID(payment.FileId)).WithCaption(caption).WithParseMode(telego.ModeHTML).WithReplyMarkup(tu.InlineKeyboard(decisions))
				_, err = r.telegram().SendDocument(r.ctx, document)
				r.report("send a receipt to an operator", err)
			}
		})
	}
}

func operatorName(user *telego.User) string {
	if user.Username != "" {
		return "@" + user.Username
	}
	return "Telegram " + strconv.FormatInt(user.ID, 10)
}

// handleOperator runs one operator button and returns the notice to show on it.
func (r *runner) handleOperator(query *telego.CallbackQuery, args []string) string {
	bot := r.config()
	actor := operatorName(&query.From)
	var id int64
	if len(args) > 1 {
		id, _ = strconv.ParseInt(args[1], 10, 64)
	}
	chat := query.From.ID
	if query.Message != nil {
		chat = query.Message.GetChat().ID
	}
	action := ""
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "ok", "no":
		approve := action == "ok"
		err := decide(bot, id, approve, actor)
		if errors.Is(err, errPaymentClosed) {
			return r.text("opDecided")
		}
		logActivity(bot, actor, map[bool]string{true: "BOT /payment/approve", false: "BOT /payment/reject"}[approve], fmt.Sprint(id), err)
		if err != nil {
			r.report("decide a payment", err)
			return r.text("somethingWrong")
		}
		result := r.text(map[bool]string{true: "opApproved", false: "opRejected"}[approve], actor)
		r.markDecided(query, result)
		return result
	case "menu":
		r.report("send the operator menu", r.message(chat, r.operatorReport(),
			row{button(r.text("opPending"), "op:pending")}, row{button(r.text("opBroadcast"), "op:cast")}, r.menuRow()))
	case "pending":
		var payments []model.ShopPayment
		if err := database.GetDB().Where("bot_id = ? AND status = ?", bot.Id, model.ShopPaymentReview).Order("id").Limit(10).Find(&payments).Error; err != nil {
			r.report("list receipts", err)
			return r.text("somethingWrong")
		}
		if len(payments) == 0 {
			return r.text("opNone")
		}
		for i := range payments {
			customer := &model.ShopCustomer{}
			if err := database.GetDB().Where("id = ?", payments[i].CustomerId).Limit(1).Find(customer).Error; err != nil {
				r.report("load a customer", err)
				continue
			}
			r.offerReceipt(&payments[i], customer, false)
		}
	case "cast":
		// The text is typed in the operator's own chat with the bot, never in a group.
		r.ask(query.From.ID, question{kind: askBroadcast})
		r.report("ask for a broadcast", r.message(query.From.ID, r.text("opAskText"), r.menuRow()))
	}
	return ""
}

func (r *runner) markDecided(query *telego.CallbackQuery, result string) {
	message, ok := query.Message.(*telego.Message)
	if !ok {
		return
	}
	_, err := r.telegram().EditMessageCaption(r.ctx, &telego.EditMessageCaptionParams{
		ChatID: tu.ID(message.Chat.ID), MessageID: message.MessageID, Caption: message.Caption + "\n\n" + result,
	})
	r.report("mark a receipt", err)
}

func (r *runner) operatorReport() string {
	report, err := (&Service{}).Report(r.config().Id)
	if err != nil {
		r.report("build a report", err)
		return r.text("somethingWrong")
	}
	return r.text("opReport", r.money(report.SalesToday), r.money(report.SalesMonth), r.money(report.Sales), report.Orders, report.Customers, r.money(report.WalletTotal), report.PendingReviews)
}

func (v *visit) sendBroadcast(message string) {
	err := v.startBroadcast(message)
	logActivity(v.bot, displayName(v.customer), "BOT /broadcast", "", err)
	switch {
	case errors.Is(err, errBroadcastBusy):
		v.show(v.text("opBusy"), v.menuRow())
	case err != nil:
		v.fail("start a broadcast", err)
	default:
		v.show(v.text("opStarted"), v.menuRow())
	}
}
