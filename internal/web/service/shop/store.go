// Package shop runs the Telegram shop bots: several bots per panel, each with its own
// customers, plans, wallets and books.
package shop

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
)

const (
	bytesPerGB = int64(1) << 30
	bytesPerMB = int64(1) << 20
	msPerHour  = int64(time.Hour / time.Millisecond)
	msPerDay   = 24 * msPerHour
	maxAmount  = int64(1e12)
	secretMask = "•••"

	defaultCrypto = "usdttrc20"
)

var (
	ErrBotNotFound = errors.New("bot not found")

	tokenPattern   = regexp.MustCompile(`^\d+:[A-Za-z0-9_-]{35}$`)
	channelPattern = regexp.MustCompile(`^@[A-Za-z][A-Za-z0-9_]{3,}$`)
	prefixPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{0,20}$`)
	codePattern    = regexp.MustCompile(`^[A-Z0-9_-]{2,32}$`)
	currencyFormat = regexp.MustCompile(`^[a-z0-9]{2,20}$`)
)

// Service is the API side: configuration, books and the operator's decisions.
type Service struct{}

// BotView is a bot with its secrets masked and its live state.
type BotView struct {
	model.ShopBot
	OwnerName string    `json:"ownerName" example:"reseller1"`
	Status    BotStatus `json:"status"`
}

func maskSecret(secret string) string {
	if secret == "" {
		return ""
	}
	return secretMask + secret[max(0, len(secret)-4):]
}

func loadBot(id int) (*model.ShopBot, error) {
	bot := &model.ShopBot{}
	err := database.GetDB().Where("id = ?", id).Take(bot).Error
	if database.IsNotFound(err) {
		return nil, ErrBotNotFound
	}
	return bot, err
}

// OwnsBot reports whether the restricted admin userID owns the bot.
func (s *Service) OwnsBot(userID, id int) (bool, error) {
	var n int64
	err := database.GetDB().Model(&model.ShopBot{}).Where("id = ? AND owner_id = ?", id, userID).Count(&n).Error
	return n == 1, err
}

// Bots lists every bot, or only ownerID's when it is not 0.
func (s *Service) Bots(ownerID int) ([]BotView, error) {
	tx := database.GetDB().Order("id")
	if ownerID != 0 {
		tx = tx.Where("owner_id = ?", ownerID)
	}
	var bots []model.ShopBot
	if err := tx.Find(&bots).Error; err != nil {
		return nil, err
	}
	var users []model.User
	if err := database.GetDB().Select("id", "username").Find(&users).Error; err != nil {
		return nil, err
	}
	names := make(map[int]string, len(users))
	for _, user := range users {
		names[user.Id] = user.Username
	}
	views := make([]BotView, 0, len(bots))
	for _, bot := range bots {
		view := BotView{ShopBot: bot, OwnerName: names[bot.OwnerId], Status: manager.status(bot.Id)}
		view.Token, view.ZarinpalKey, view.NowpaymentsKey = maskSecret(bot.Token), maskSecret(bot.ZarinpalKey), maskSecret(bot.NowpaymentsKey)
		views = append(views, view)
	}
	return views, nil
}

func parseChats(raw string) ([]int64, error) {
	var chats []int64
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a Telegram chat id", part)
		}
		chats = append(chats, id)
	}
	return chats, nil
}

func validateBot(tx *gorm.DB, bot *model.ShopBot) error {
	for _, field := range []*string{&bot.Name, &bot.Token, &bot.Support, &bot.Channel, &bot.CardNumber, &bot.CardHolder, &bot.ZarinpalKey, &bot.ZarinpalCallback, &bot.NowpaymentsKey, &bot.CryptoCurrency, &bot.ClientPrefix} {
		*field = strings.TrimSpace(*field)
	}
	switch {
	case bot.Name == "" || len(bot.Name) > 100:
		return errors.New("the bot needs a name of at most 100 bytes")
	case !tokenPattern.MatchString(bot.Token):
		return errors.New("the bot token is not valid; copy it from @BotFather")
	case bot.Language != "fa" && bot.Language != "en":
		return errors.New("the language must be fa or en")
	case !prefixPattern.MatchString(bot.ClientPrefix):
		return errors.New("the client prefix can have at most 20 letters, digits, - and _")
	case bot.Channel != "" && !channelPattern.MatchString(bot.Channel):
		return errors.New("the channel must look like @my_channel")
	case bot.LimitIp < 0 || bot.TestMB < 0 || bot.TestMB > 1<<20 || bot.TestHours < 0 || bot.TestHours > 24*365:
		return errors.New("a limit is out of range")
	case bot.ReferralPercent < 0 || bot.ReferralPercent > 100:
		return errors.New("the referral reward must be from 0 to 100 percent")
	case len(bot.Welcome) > 3000 || len(bot.Help) > 3000:
		return errors.New("the welcome and help texts can have at most 3000 bytes")
	case bot.UsdRate < 0 || bot.UsdRate > maxAmount:
		return errors.New("the dollar rate is out of range")
	}
	if bot.CryptoCurrency = strings.ToLower(bot.CryptoCurrency); bot.CryptoCurrency == "" {
		bot.CryptoCurrency = defaultCrypto
	}
	if bot.NowpaymentsKey != "" && (bot.UsdRate == 0 || !currencyFormat.MatchString(bot.CryptoCurrency)) {
		return errors.New("crypto payments need a dollar rate and a currency such as usdttrc20")
	}
	if bot.ZarinpalKey != "" {
		callback, err := url.Parse(bot.ZarinpalCallback)
		if err != nil || (callback.Scheme != "https" && callback.Scheme != "http") || callback.Host == "" {
			return errors.New("Zarinpal needs a return address on the domain you registered there") //nolint:staticcheck // a brand name
		}
	}
	chats, err := parseChats(bot.OperatorChats)
	if err != nil {
		return err
	}
	if bot.Enabled && len(chats) == 0 {
		return errors.New("give the Telegram id of the operator who confirms payments")
	}
	slices.Sort(bot.InboundIds)
	bot.InboundIds = slices.Compact(bot.InboundIds)
	if bot.Enabled {
		if _, err := sellableInbounds(tx, bot); err != nil {
			return err
		}
	}
	main, err := (&service.SettingService{}).GetTgBotToken()
	if err != nil {
		return err
	}
	var used int64
	if err := tx.Model(&model.ShopBot{}).Where("token = ? AND id <> ?", bot.Token, bot.Id).Count(&used).Error; err != nil {
		return err
	}
	if used > 0 || main == bot.Token {
		return errors.New("another bot of this panel already uses this token")
	}
	return nil
}

// sellableInbounds rechecks the owner on every sale: the main admin may have disabled the
// admin, or taken the permission or an inbound away, since the bot was saved.
func sellableInbounds(tx *gorm.DB, bot *model.ShopBot) ([]int, error) {
	if len(bot.InboundIds) == 0 {
		return nil, errors.New("the bot has no inbound to sell")
	}
	var known []int
	if err := tx.Model(&model.Inbound{}).Where("id IN ?", bot.InboundIds).Pluck("id", &known).Error; err != nil {
		return nil, err
	}
	if len(known) != len(bot.InboundIds) {
		return nil, errors.New("an inbound of this bot no longer exists")
	}
	if bot.OwnerId == 0 {
		return bot.InboundIds, nil
	}
	owner, err := botOwner(tx, bot)
	if err != nil {
		return nil, err
	}
	for _, id := range bot.InboundIds {
		if !slices.Contains(owner.InboundIds, id) {
			return nil, errors.New("an inbound of this bot is not available to its owner")
		}
	}
	return bot.InboundIds, nil
}

func botOwner(tx *gorm.DB, bot *model.ShopBot) (*model.User, error) {
	owner := &model.User{}
	if err := tx.Where("id = ?", bot.OwnerId).Limit(1).Find(owner).Error; err != nil {
		return nil, err
	}
	if !owner.Can(model.AdminPermShopBots) {
		return nil, errors.New("the owner of this bot may not run a shop")
	}
	return owner, nil
}

// SaveBot creates the bot for ownerID when its id is 0. A masked secret keeps the stored one.
func (s *Service) SaveBot(bot model.ShopBot, ownerID int) (int, error) {
	err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		if bot.Id == 0 {
			bot.OwnerId, bot.CreatedAt = ownerID, 0
			if err := validateBot(tx, &bot); err != nil {
				return err
			}
			return tx.Create(&bot).Error
		}
		stored := &model.ShopBot{}
		if err := tx.Where("id = ?", bot.Id).Take(stored).Error; err != nil {
			if database.IsNotFound(err) {
				return ErrBotNotFound
			}
			return err
		}
		bot.OwnerId, bot.CreatedAt = stored.OwnerId, stored.CreatedAt
		for sent, kept := range map[*string]string{&bot.Token: stored.Token, &bot.ZarinpalKey: stored.ZarinpalKey, &bot.NowpaymentsKey: stored.NowpaymentsKey} {
			if strings.HasPrefix(*sent, secretMask) {
				*sent = kept
			}
		}
		if err := validateBot(tx, &bot); err != nil {
			return err
		}
		return tx.Save(&bot).Error
	})
	if err == nil {
		manager.sync()
	}
	return bot.Id, err
}

// DeleteBot removes the bot with its shop records. The clients it sold keep working.
func (s *Service) DeleteBot(id int) error {
	manager.stopBot(id)
	err := database.GetDB().Transaction(func(tx *gorm.DB) error {
		var busy int64
		if err := tx.Model(&model.ShopOrder{}).Where("bot_id = ? AND status = ?", id, model.ShopOrderDelivering).Count(&busy).Error; err != nil {
			return err
		}
		if busy > 0 {
			return errors.New("an order is being delivered; try again in a moment")
		}
		for _, table := range []any{&model.ShopPlan{}, &model.ShopDiscount{}, &model.ShopCustomer{}, &model.ShopService{}, &model.ShopOrder{}, &model.ShopPayment{}, &model.ShopWalletEntry{}} {
			if err := tx.Where("bot_id = ?", id).Delete(table).Error; err != nil {
				return err
			}
		}
		return tx.Delete(&model.ShopBot{}, id).Error
	})
	manager.sync()
	return err
}

func (s *Service) Plans(botID int) ([]model.ShopPlan, error) {
	plans := []model.ShopPlan{}
	return plans, database.GetDB().Where("bot_id = ?", botID).Order("sort, id").Find(&plans).Error
}

func (s *Service) SavePlan(botID int, plan model.ShopPlan) (int, error) {
	bot, err := loadBot(botID)
	if err != nil {
		return 0, err
	}
	plan.BotId, plan.Name = botID, strings.TrimSpace(plan.Name)
	if plan.Name == "" || len(plan.Name) > 100 {
		return 0, errors.New("the plan needs a name of at most 100 bytes")
	}
	if plan.Price < 0 || plan.Price > maxAmount || plan.Days < 0 || plan.Days > 36500 || plan.TotalGB < 0 || plan.TotalGB > 1<<30 {
		return 0, errors.New("a number of this plan is out of range")
	}
	if plan.BillingPlanId != 0 {
		base, err := (&service.BillingService{}).PlanOnSale(plan.BillingPlanId)
		if err != nil {
			return 0, err
		}
		plan.Days, plan.TotalGB = base.Days, base.TotalGB
	}
	if err := (&service.BillingService{}).CheckSellable(bot.OwnerId, plan.TotalGB*bytesPerGB, int64(plan.Days)*msPerDay, plan.BillingPlanId); err != nil {
		return 0, err
	}
	return saveOwned(botID, plan.Id, &plan, &plan.Id)
}

// saveOwned creates the row, or replaces the one with this id if it belongs to the bot.
func saveOwned[T any](botID, id int, row *T, saved *int) (int, error) {
	db := database.GetDB()
	if id == 0 {
		err := db.Create(row).Error
		return *saved, err
	}
	result := db.Model(new(T)).Where("id = ? AND bot_id = ?", id, botID).Select("*").Omit("id", "bot_id", "used").Updates(row)
	if result.Error == nil && result.RowsAffected == 0 {
		return 0, errors.New("nothing with this id belongs to the bot")
	}
	return id, result.Error
}

func (s *Service) DeletePlan(botID, id int) error {
	return database.GetDB().Where("id = ? AND bot_id = ?", id, botID).Delete(&model.ShopPlan{}).Error
}

func (s *Service) Discounts(botID int) ([]model.ShopDiscount, error) {
	discounts := []model.ShopDiscount{}
	return discounts, database.GetDB().Where("bot_id = ?", botID).Order("id DESC").Find(&discounts).Error
}

func normalizeCode(code string) string { return strings.ToUpper(strings.TrimSpace(code)) }

func (s *Service) SaveDiscount(botID int, discount model.ShopDiscount) (int, error) {
	if _, err := loadBot(botID); err != nil {
		return 0, err
	}
	discount.BotId, discount.Code, discount.Used = botID, normalizeCode(discount.Code), 0
	switch {
	case !codePattern.MatchString(discount.Code):
		return 0, errors.New("the code needs 2 to 32 letters, digits, - or _")
	case discount.Percent < 1 || discount.Percent > 100:
		return 0, errors.New("the discount must be from 1 to 100 percent")
	case discount.MaxUses < 0 || discount.ExpiresAt < 0:
		return 0, errors.New("a limit is out of range")
	}
	var taken int64
	if err := database.GetDB().Model(&model.ShopDiscount{}).Where("bot_id = ? AND code = ? AND id <> ?", botID, discount.Code, discount.Id).Count(&taken).Error; err != nil {
		return 0, err
	}
	if taken > 0 {
		return 0, errors.New("this code already exists")
	}
	return saveOwned(botID, discount.Id, &discount, &discount.Id)
}

func (s *Service) DeleteDiscount(botID, id int) error {
	return database.GetDB().Where("id = ? AND bot_id = ?", id, botID).Delete(&model.ShopDiscount{}).Error
}
