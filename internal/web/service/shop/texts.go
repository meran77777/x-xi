package shop

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
)

// texts are {Persian, English}. Customers read the bot's language, not the panel's.
//
//nolint:staticcheck // Persian spelling needs the zero-width non-joiner
var texts = map[string][2]string{
	"menu":            {"یک گزینه را انتخاب کنید.", "Choose an option."},
	"buy":             {"🛒 خرید سرویس", "🛒 Buy a service"},
	"services":        {"📦 سرویس‌های من", "📦 My services"},
	"wallet":          {"👛 کیف پول", "👛 Wallet"},
	"test":            {"🎁 اکانت تست", "🎁 Free test"},
	"invite":          {"👥 دعوت دوستان", "👥 Invite friends"},
	"help":            {"📚 راهنما", "📚 Help"},
	"support":         {"☎️ پشتیبانی", "☎️ Support"},
	"manage":          {"⚙️ مدیریت", "⚙️ Manage"},
	"back":            {"↩️ منوی اصلی", "↩️ Main menu"},
	"cancel":          {"✖️ انصراف", "✖️ Cancel"},
	"choosePlan":      {"یک پلن انتخاب کنید:", "Choose a plan:"},
	"noPlans":         {"اکنون پلنی برای فروش وجود ندارد.", "There is no plan on sale now."},
	"noServices":      {"شما هنوز سرویسی ندارید.", "You have no service yet."},
	"chooseService":   {"یک سرویس را انتخاب کنید:", "Choose a service:"},
	"invoiceBuy":      {"🧾 <b>خرید سرویس</b>", "🧾 <b>New service</b>"},
	"invoiceRenew":    {"🧾 <b>تمدید سرویس</b> <code>%s</code>", "🧾 <b>Renewal of</b> <code>%s</code>"},
	"plan":            {"پلن: %s", "Plan: %s"},
	"traffic":         {"حجم: %s", "Traffic: %s"},
	"duration":        {"مدت: %s", "Duration: %s"},
	"price":           {"قیمت: <b>%s</b>", "Price: <b>%s</b>"},
	"discounted":      {"قیمت با کد %s: <b>%s</b>", "Price with code %s: <b>%s</b>"},
	"balance":         {"موجودی کیف پول: <b>%s</b>", "Wallet balance: <b>%s</b>"},
	"unlimited":       {"نامحدود", "Unlimited"},
	"days":            {"%d روز", "%d days"},
	"hours":           {"%d ساعت", "%d hours"},
	"toman":           {"%s تومان", "%s toman"},
	"payWallet":       {"👛 پرداخت از کیف پول", "👛 Pay from the wallet"},
	"payCard":         {"💳 کارت‌به‌کارت: %s", "💳 Card transfer: %s"},
	"payZarinpal":     {"🌐 درگاه آنلاین: %s", "🌐 Online gateway: %s"},
	"payCrypto":       {"🪙 ارز دیجیتال: %s", "🪙 Crypto: %s"},
	"noMethods":       {"روش پرداختی فعال نیست. به پشتیبانی پیام دهید.", "No payment method is active. Contact support."},
	"discount":        {"🏷 کد تخفیف", "🏷 Discount code"},
	"askDiscount":     {"کد تخفیف را بفرستید.", "Send the discount code."},
	"badDiscount":     {"این کد معتبر نیست.", "This code is not valid."},
	"cardInfo":        {"مبلغ <b>%s</b> را به این کارت واریز کنید:\n\n<code>%s</code>\n%s\n\nسپس عکس رسید را همین‌جا بفرستید.", "Transfer <b>%s</b> to this card:\n\n<code>%s</code>\n%s\n\nThen send a photo of the receipt here."},
	"receiptTaken":    {"✅ رسید شما دریافت شد. بعد از بررسی به شما خبر می‌دهیم.", "✅ Your receipt was received. We will tell you when it is checked."},
	"noReceiptWanted": {"اکنون پرداختی منتظر رسید نیست.", "No payment is waiting for a receipt."},
	"gatewayInfo":     {"مبلغ <b>%s</b> را با دکمهٔ زیر پرداخت کنید. نتیجه خودکار بررسی می‌شود.", "Pay <b>%s</b> with the button below. The result is checked automatically."},
	"openGateway":     {"🌐 رفتن به درگاه", "🌐 Open the gateway"},
	"cryptoInfo":      {"دقیقاً این مقدار را بفرستید:\n<code>%s</code>\n\nبه این آدرس:\n<code>%s</code>\n\nنتیجه خودکار بررسی می‌شود.", "Send exactly this amount:\n<code>%s</code>\n\nTo this address:\n<code>%s</code>\n\nThe result is checked automatically."},
	"checkPayment":    {"🔄 بررسی پرداخت", "🔄 Check the payment"},
	"stillWaiting":    {"پرداخت هنوز تأیید نشده است.", "The payment is not confirmed yet."},
	"gatewayFailed":   {"این روش اکنون در دسترس نیست. روش دیگری انتخاب کنید.", "This method is not available now. Choose another one."},
	"paid":            {"✅ مبلغ <b>%s</b> به کیف پول شما اضافه شد.", "✅ <b>%s</b> was added to your wallet."},
	"rejected":        {"❌ رسید <b>%s</b> تأیید نشد. به پشتیبانی پیام دهید.", "❌ The receipt for <b>%s</b> was not accepted. Contact support."},
	"paymentClosed":   {"❌ پرداخت <b>%s</b> انجام نشد.", "❌ The payment of <b>%s</b> was not completed."},
	"adjusted":        {"موجودی کیف پول شما <b>%s</b> تغییر کرد.", "Your wallet changed by <b>%s</b>."},
	"orderClosed":     {"این سفارش دیگر باز نیست.", "This order is no longer open."},
	"walletShort":     {"موجودی کیف پول کافی نیست.", "The wallet does not have enough money."},
	"delivered":       {"✅ سرویس شما آماده است.", "✅ Your service is ready."},
	"renewed":         {"✅ سرویس <code>%s</code> تمدید شد.", "✅ The service <code>%s</code> was renewed."},
	"deliveryFailed":  {"❌ سفارش انجام نشد. مبلغ به کیف پول شما برگشت. به پشتیبانی پیام دهید.", "❌ The order failed. The money is back in your wallet. Contact support."},
	"testUsed":        {"شما قبلاً اکانت تست گرفته‌اید.", "You already used your free test."},
	"testFailed":      {"ساخت اکانت تست انجام نشد. بعداً دوباره امتحان کنید.", "The test account could not be created. Try again later."},
	"serviceName":     {"📦 <b>%s</b>", "📦 <b>%s</b>"},
	"statusOn":        {"وضعیت: فعال 🟢", "Status: active 🟢"},
	"statusOff":       {"وضعیت: غیرفعال 🔴", "Status: inactive 🔴"},
	"used":            {"مصرف: %s از %s", "Used: %s of %s"},
	"expires":         {"انقضا: %s", "Expires: %s"},
	"renew":           {"🔁 تمدید", "🔁 Renew"},
	"links":           {"🔗 لینک و QR", "🔗 Link and QR"},
	"subLink":         {"🔗 لینک اشتراک:\n<code>%s</code>", "🔗 Subscription link:\n<code>%s</code>"},
	"noLinks":         {"لینکی برای این سرویس وجود ندارد. به پشتیبانی پیام دهید.", "This service has no link. Contact support."},
	"topUp":           {"➕ افزایش موجودی", "➕ Top up"},
	"askTopUp":        {"مبلغ را به تومان بفرستید. مثال: 100000", "Send the amount in toman. Example: 100000"},
	"badAmount":       {"مبلغ باید عددی از ۱٬۰۰۰ تا ۱۰۰٬۰۰۰٬۰۰۰ باشد.", "The amount must be a number from 1,000 to 100,000,000."},
	"chooseMethod":    {"افزایش موجودی: <b>%s</b>\nروش پرداخت را انتخاب کنید:", "Top up: <b>%s</b>\nChoose how to pay:"},
	"inviteInfo":      {"با هر خرید دوستتان، <b>%d٪</b> مبلغ به کیف پول شما اضافه می‌شود.\n\nلینک دعوت شما:\n%s\n\nدعوت‌شده‌ها: %d\nپاداش شما: %s", "You receive <b>%d%%</b> of each purchase your friends make.\n\nYour invite link:\n%s\n\nInvited: %d\nYour rewards: %s"},
	"rewarded":        {"🎉 <b>%s</b> پاداش دعوت گرفتید.", "🎉 You received an invite reward of <b>%s</b>."},
	"noHelp":          {"راهنمایی ثبت نشده است.", "There is no help text."},
	"noSupport":       {"راه ارتباطی ثبت نشده است.", "There is no support contact."},
	"mustJoin":        {"برای ادامه، اول در کانال ما عضو شوید.", "Join our channel first to continue."},
	"join":            {"📢 عضویت در کانال", "📢 Join the channel"},
	"joined":          {"✅ عضو شدم", "✅ I joined"},
	"somethingWrong":  {"مشکلی پیش آمد. دوباره امتحان کنید.", "Something went wrong. Try again."},

	"opReceipt":   {"🧾 رسید جدید\nمشتری: %s\nشناسه: <code>%d</code>\nمبلغ: <b>%s</b>\nبابت: %s", "🧾 New receipt\nCustomer: %s\nId: <code>%d</code>\nAmount: <b>%s</b>\nFor: %s"},
	"opDuplicate": {"⚠️ این عکس قبلاً هم فرستاده شده است.", "⚠️ This photo was sent before."},
	"opTopUp":     {"افزایش موجودی", "wallet top-up"},
	"opOrder":     {"سفارش %d — %s", "order %d — %s"},
	"opApprove":   {"✅ تأیید", "✅ Approve"},
	"opReject":    {"❌ رد", "❌ Reject"},
	"opApproved":  {"✅ تأیید شد: %s", "✅ Approved by %s"},
	"opRejected":  {"❌ رد شد: %s", "❌ Rejected by %s"},
	"opDecided":   {"این پرداخت قبلاً بررسی شده است.", "This payment was already decided."},
	"opSale":      {"💰 فروش جدید\nمشتری: %s\nپلن: %s\nمبلغ: <b>%s</b>\nسرویس: <code>%s</code>", "💰 New sale\nCustomer: %s\nPlan: %s\nAmount: <b>%s</b>\nService: <code>%s</code>"},
	"opFailed":    {"⚠️ تحویل سفارش %d انجام نشد. مبلغ به کیف پول مشتری برگشت.\nمشتری: %s\nعلت: %s", "⚠️ Order %d was not delivered. The money is back in the customer's wallet.\nCustomer: %s\nReason: %s"},
	"opPartial":   {"⚠️ سفارش %d روی همهٔ اینباندها ساخته نشد: %s", "⚠️ Order %d was not created on every inbound: %s"},
	"opReport":    {"📊 <b>گزارش</b>\nفروش امروز: %s\nفروش ۳۰ روز: %s\nکل فروش: %s\nسفارش‌ها: %d\nمشتریان: %d\nموجودی کیف پول‌ها: %s\nرسید منتظر بررسی: %d", "📊 <b>Report</b>\nSales today: %s\nSales in 30 days: %s\nAll sales: %s\nOrders: %d\nCustomers: %d\nMoney in wallets: %s\nReceipts to check: %d"},
	"opPending":   {"🧾 رسیدهای منتظر", "🧾 Waiting receipts"},
	"opNone":      {"رسیدی منتظر بررسی نیست.", "No receipt is waiting."},
	"opBroadcast": {"📣 پیام همگانی", "📣 Broadcast"},
	"opAskText":   {"متن پیام همگانی را بفرستید.", "Send the text of the broadcast."},
	"opStarted":   {"ارسال شروع شد. در پایان نتیجه را می‌فرستیم.", "Sending has started. You will get the result at the end."},
	"opBusy":      {"یک پیام همگانی در حال ارسال است.", "A broadcast is already running."},
	"opSent":      {"📣 پیام همگانی تمام شد. موفق: %d، ناموفق: %d", "📣 The broadcast is finished. Sent: %d, failed: %d"},
}

func text(language, key string, args ...any) string {
	pair := texts[key]
	format := pair[0]
	if language == "en" {
		format = pair[1]
	}
	if len(args) == 0 {
		return strings.ReplaceAll(format, "%%", "%")
	}
	return fmt.Sprintf(format, args...)
}

func groupDigits(n int64) string {
	digits, sign := strconv.FormatInt(n, 10), ""
	if n < 0 {
		digits, sign = digits[1:], "-"
	}
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return sign + digits
}

func money(language string, amount int64) string { return text(language, "toman", groupDigits(amount)) }

func trafficText(language string, bytes int64) string {
	if bytes == 0 {
		return text(language, "unlimited")
	}
	return common.FormatTraffic(bytes)
}

func durationText(language string, duration int64) string {
	switch {
	case duration == 0:
		return text(language, "unlimited")
	case duration%msPerDay == 0:
		return text(language, "days", duration/msPerDay)
	default:
		return text(language, "hours", duration/msPerHour)
	}
}

func expiryText(language string, expiry int64) string {
	switch {
	case expiry == 0:
		return text(language, "unlimited")
	case expiry < 0:
		return durationText(language, -expiry)
	default:
		return time.UnixMilli(expiry).Format("2006-01-02 15:04")
	}
}

func orderText(language string, order *model.ShopOrder) string {
	if order.Plan == "" {
		return text(language, "test")
	}
	return order.Plan
}

// parseAmount accepts Persian and Arabic digits and separators, as phones type them.
func parseAmount(raw string) (int64, bool) {
	var digits strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r >= '۰' && r <= '۹':
			digits.WriteRune('0' + r - '۰')
		case r >= '٠' && r <= '٩':
			digits.WriteRune('0' + r - '٠')
		case r == ',' || r == '٬' || r == '،' || r == ' ':
		default:
			return 0, false
		}
	}
	amount, err := strconv.ParseInt(digits.String(), 10, 64)
	return amount, err == nil && amount >= 1000 && amount <= 100_000_000
}
