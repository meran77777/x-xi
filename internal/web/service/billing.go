package service

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/xray"
)

// maxBillingAmount keeps every sum exact in the browser too.
const maxBillingAmount = int64(1e15)

// BillingService manages plans, prices and payments; sales are recorded by ClientService.
type BillingService struct{}

// BillingAccountView is an account with its owner's name and lifetime totals.
type BillingAccountView struct {
	model.BillingAccount
	Username string `json:"username" example:"reseller1"`
	Sales    int64  `json:"sales" example:"1500000"`
	Payments int64  `json:"payments" example:"1750000"`
}

type BillingAccountRequest struct {
	Billed      bool  `json:"billed" example:"true"`
	CustomSales bool  `json:"customSales" example:"true"`
	PricePerGB  int64 `json:"pricePerGB" example:"2000"`
	PricePerDay int64 `json:"pricePerDay" example:"500"`
	DebtLimit   int64 `json:"debtLimit" example:"100000"`
}

// BillingEntryRequest books money: a payment is positive, an adjustment has either sign.
type BillingEntryRequest struct {
	Kind   string `json:"kind" example:"payment"`
	Amount int64  `json:"amount" example:"500000"`
	Note   string `json:"note" example:"card to card, 1234"`
}

type BillingTransactionPage struct {
	Items    []model.BillingTransaction `json:"items"`
	Total    int64                      `json:"total" example:"1"`
	Page     int                        `json:"page" example:"1"`
	PageSize int                        `json:"pageSize" example:"25"`
}

type BillingTransactionParams struct {
	Page     int    `form:"page"`
	PageSize int    `form:"pageSize"`
	UserId   int    `form:"userId"`
	Kind     string `form:"kind"`
	Search   string `form:"search"`
}

func billingAccount(tx *gorm.DB, userID int) (*model.BillingAccount, error) {
	account := &model.BillingAccount{}
	if err := tx.Where("user_id = ?", userID).Limit(1).Find(account).Error; err != nil {
		return nil, err
	}
	account.UserId = userID
	return account, nil
}

func adminUsername(tx *gorm.DB, userID int) (string, error) {
	var user model.User
	err := tx.Select("username").Where("id = ? AND role <> ?", userID, model.UserRoleOwner).Take(&user).Error
	if database.IsNotFound(err) {
		return "", errors.New("admin not found")
	}
	return user.Username, err
}

func (s *BillingService) Account(userID int) (*BillingAccountView, error) {
	views, err := s.accounts(userID)
	if err != nil {
		return nil, err
	}
	if len(views) == 0 {
		return nil, errors.New("admin not found")
	}
	return &views[0], nil
}

func (s *BillingService) Accounts() ([]BillingAccountView, error) { return s.accounts(0) }

func (s *BillingService) accounts(userID int) ([]BillingAccountView, error) {
	db := database.GetDB()
	users := db.Model(&model.User{}).Where("role <> ?", model.UserRoleOwner).Order("id")
	stored := db.Model(&model.BillingAccount{})
	sums := db.Model(&model.BillingTransaction{}).Select("user_id, kind, SUM(amount) AS amount").Group("user_id, kind")
	if userID != 0 {
		users, stored, sums = users.Where("id = ?", userID), stored.Where("user_id = ?", userID), sums.Where("user_id = ?", userID)
	}
	var admins []model.User
	if err := users.Find(&admins).Error; err != nil {
		return nil, err
	}
	var rows []model.BillingAccount
	if err := stored.Find(&rows).Error; err != nil {
		return nil, err
	}
	var totals []struct {
		UserId int
		Kind   string
		Amount int64
	}
	if err := sums.Scan(&totals).Error; err != nil {
		return nil, err
	}
	views := make([]BillingAccountView, len(admins))
	byUser := make(map[int]*BillingAccountView, len(admins))
	for i, admin := range admins {
		views[i].UserId, views[i].Username = admin.Id, admin.Username
		byUser[admin.Id] = &views[i]
	}
	for _, row := range rows {
		if view := byUser[row.UserId]; view != nil {
			view.BillingAccount = row
		}
	}
	for _, total := range totals {
		view := byUser[total.UserId]
		if view == nil {
			continue
		}
		switch total.Kind {
		case model.BillingKindCreate, model.BillingKindRenew:
			view.Sales -= total.Amount
		case model.BillingKindPayment:
			view.Payments += total.Amount
		}
	}
	return views, nil
}

func billingAmountInRange(amounts ...int64) error {
	for _, amount := range amounts {
		if amount < 0 || amount > maxBillingAmount/1000 {
			return errors.New("the amount is out of range")
		}
	}
	return nil
}

// SaveAccount changes the prices and leaves the balance alone.
func (s *BillingService) SaveAccount(userID int, req BillingAccountRequest) error {
	if err := billingAmountInRange(req.PricePerGB, req.PricePerDay, req.DebtLimit); err != nil {
		return err
	}
	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		if _, err := adminUsername(tx, userID); err != nil {
			return err
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"billed", "custom_sales", "price_per_gb", "price_per_day", "debt_limit"}),
		}).Create(&model.BillingAccount{
			UserId: userID, Billed: req.Billed, CustomSales: req.CustomSales,
			PricePerGB: req.PricePerGB, PricePerDay: req.PricePerDay, DebtLimit: req.DebtLimit,
		}).Error
	})
}

func (s *BillingService) AddEntry(userID int, req BillingEntryRequest, actor string) error {
	switch req.Kind {
	case model.BillingKindPayment:
		if req.Amount <= 0 {
			return errors.New("a payment must be more than zero")
		}
	case model.BillingKindAdjustment:
		if req.Amount == 0 {
			return errors.New("the amount cannot be zero")
		}
	default:
		return fmt.Errorf("unknown entry kind %q", req.Kind)
	}
	if err := billingAmountInRange(max(req.Amount, -req.Amount)); err != nil {
		return err
	}
	return database.GetDB().Transaction(func(tx *gorm.DB) error {
		username, err := adminUsername(tx, userID)
		if err != nil {
			return err
		}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&model.BillingAccount{UserId: userID}).Error; err != nil {
			return err
		}
		if err := tx.Model(&model.BillingAccount{}).Where("user_id = ?", userID).
			UpdateColumn("balance", gorm.Expr("balance + ?", req.Amount)).Error; err != nil {
			return err
		}
		account, err := billingAccount(tx, userID)
		if err != nil {
			return err
		}
		return tx.Create(&model.BillingTransaction{
			At: time.Now().UnixMilli(), UserId: userID, Username: username, Kind: req.Kind,
			Amount: req.Amount, Balance: account.Balance, Note: strings.TrimSpace(req.Note), Actor: actor,
		}).Error
	})
}

func (s *BillingService) Transactions(params BillingTransactionParams) (*BillingTransactionPage, error) {
	page, size := max(params.Page, 1), params.PageSize
	if size <= 0 {
		size = clientPageDefaultSize
	}
	size = min(size, clientPageMaxSize)
	tx := database.GetDB().Model(&model.BillingTransaction{})
	if params.UserId != 0 {
		tx = tx.Where("user_id = ?", params.UserId)
	}
	if params.Kind != "" {
		tx = tx.Where("kind = ?", params.Kind)
	}
	if needle := strings.TrimSpace(params.Search); needle != "" {
		parts, args := clientTextSearch(caseVariants(needle), []string{"username", "email", "plan", "note"})
		tx = tx.Where("("+strings.Join(parts, " OR ")+")", args...)
	}
	out := &BillingTransactionPage{Items: []model.BillingTransaction{}, Page: page, PageSize: size}
	if err := tx.Session(&gorm.Session{}).Count(&out.Total).Error; err != nil {
		return nil, err
	}
	return out, tx.Order("id DESC").Offset((page - 1) * size).Limit(size).Find(&out.Items).Error
}

// Plans returns every plan, or only the ones on sale.
func (s *BillingService) Plans(onSale bool) ([]model.BillingPlan, error) {
	plans := []model.BillingPlan{}
	tx := database.GetDB().Order("id")
	if onSale {
		tx = tx.Where("enabled = ?", true)
	}
	return plans, tx.Find(&plans).Error
}

// PlanOnSale returns the plan unless it was deleted or taken off sale.
func (s *BillingService) PlanOnSale(id int) (*model.BillingPlan, error) { return activePlan(id) }

func activePlan(id int) (*model.BillingPlan, error) {
	plan := &model.BillingPlan{}
	err := database.GetDB().Where("id = ? AND enabled = ?", id, true).Take(plan).Error
	if database.IsNotFound(err) {
		return nil, errors.New("this plan is not on sale")
	}
	return plan, err
}

// SavePlan creates the plan when its id is 0. Recorded sales keep the name and price they had.
func (s *BillingService) SavePlan(plan model.BillingPlan) (int, error) {
	plan.Name = strings.TrimSpace(plan.Name)
	if plan.Name == "" || len(plan.Name) > 200 {
		return 0, errors.New("the plan needs a name of at most 200 bytes")
	}
	if plan.Days < 0 || plan.Days > maxPlanDays || plan.TotalGB < 0 || plan.TotalGB > maxPlanGB {
		return 0, errors.New("the days or the traffic are out of range")
	}
	if err := billingAmountInRange(plan.Price); err != nil {
		return 0, err
	}
	db := database.GetDB()
	if plan.Id == 0 {
		err := db.Create(&plan).Error
		return plan.Id, err
	}
	saved := db.Model(&model.BillingPlan{}).Where("id = ?", plan.Id).
		Select("name", "days", "total_gb", "price", "enabled").Updates(&plan)
	if saved.Error == nil && saved.RowsAffected == 0 {
		return 0, errors.New("plan not found")
	}
	return plan.Id, saved.Error
}

func (s *BillingService) DeletePlan(id int) error {
	return database.GetDB().Delete(&model.BillingPlan{}, id).Error
}

// CheckSellable reports why userID's account could not sell these limits, before a shop
// offers them. Credit is not checked: it changes until the sale.
func (s *BillingService) CheckSellable(userID int, quota, period int64, planID int) error {
	if userID == 0 {
		return nil
	}
	account, err := billingAccount(database.GetDB(), userID)
	if err != nil {
		return err
	}
	var plan *model.BillingPlan
	if planID != 0 {
		if plan, err = activePlan(planID); err != nil {
			return err
		}
	}
	return newClientSale(nil, &model.ClientRecord{TotalGB: quota, ExpiryTime: -period}, 0).setPrice(account, plan)
}

func attachedClientIDs(emails []string) (map[int]bool, error) {
	attached := make(map[int]bool, len(emails))
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var ids []int
		if err := database.GetDB().Table("client_inbounds ci").Joins("JOIN clients c ON c.id = ci.client_id").
			Where("c.email IN ?", batch).Distinct().Pluck("c.id", &ids).Error; err != nil {
			return nil, err
		}
		for _, id := range ids {
			attached[id] = true
		}
	}
	return attached, nil
}

func clientUsage(emails []string) (map[string]int64, error) {
	db := database.GetDB()
	used := make(map[string]int64, len(emails))
	for _, batch := range chunkStrings(emails, sqlInChunk) {
		var rows []xray.ClientTraffic
		if err := db.Where("email IN ?", batch).Find(&rows).Error; err != nil {
			return nil, err
		}
		overlayGlobalTrafficValues(db, rows)
		for _, row := range rows {
			used[row.Email] = row.Up + row.Down
		}
	}
	return used, nil
}
