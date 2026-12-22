package service

import (
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/mhsanaei/3x-ui/v3/internal/database"
	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
)

const (
	bytesPerGB  = int64(1) << 30
	msPerDay    = int64(24 * time.Hour / time.Millisecond)
	unlimited   = int64(-1)
	maxPlanDays = 36500
	maxPlanGB   = int64(1) << 30
)

var (
	ErrInsufficientCredit = errors.New("not enough credit in your account")
	ErrPlanRequired       = errors.New("your account can only sell the defined plans")
	ErrUnlimitedNotPriced = errors.New("your account cannot sell unlimited traffic or time; set both limits or choose a plan")
	ErrBilledSchedule     = errors.New("your account cannot use automatic renewal or traffic reset; renew the client instead")
	ErrBilledReset        = errors.New("your account cannot reset traffic for free; renew the client instead")
)

// clientSale is the quota and time one write adds to a client.
type clientSale struct {
	before, after *model.ClientRecord // before is nil for a new client
	bytes         int64
	duration      int64
	plan          string
	price         int64
}

func (c *clientSale) kind() string {
	if c.before == nil {
		return model.BillingKindCreate
	}
	return model.BillingKindRenew
}

// clientTimeLeft reads an expiry: negative is a duration that starts on first use.
func clientTimeLeft(expiry, now int64) int64 {
	switch {
	case expiry == 0:
		return unlimited
	case expiry < 0:
		return -expiry
	default:
		return max(expiry-now, 0)
	}
}

func soldAmount(before, after int64) int64 {
	switch {
	case before == unlimited:
		return 0
	case after == unlimited:
		return unlimited
	default:
		return max(after-before, 0)
	}
}

func quotaLimit(total int64) int64 {
	if total <= 0 {
		return unlimited
	}
	return total
}

func newClientSale(before, after *model.ClientRecord, now int64) *clientSale {
	sale := &clientSale{before: before, after: after}
	var quota, left int64
	if before != nil {
		quota, left = quotaLimit(before.TotalGB), clientTimeLeft(before.ExpiryTime, now)
	}
	sale.bytes = soldAmount(quota, quotaLimit(after.TotalGB))
	sale.duration = soldAmount(left, clientTimeLeft(after.ExpiryTime, now))
	if before != nil && sale.bytes == 0 && sale.duration == 0 {
		return nil
	}
	return sale
}

// proratedPrice rounds up, so no slicing of a sale makes it cheaper.
func proratedPrice(rate, amount, unit int64) (int64, error) {
	if rate == 0 || amount == 0 {
		return 0, nil
	}
	if amount == unlimited {
		return 0, ErrUnlimitedNotPriced
	}
	price := new(big.Int).Mul(big.NewInt(rate), big.NewInt(amount))
	price.Add(price, big.NewInt(unit-1)).Div(price, big.NewInt(unit))
	if !price.IsInt64() || price.Int64() > maxBillingAmount {
		return 0, errors.New("the price of this sale is too large")
	}
	return price.Int64(), nil
}

func (c *clientSale) setPrice(account *model.BillingAccount, plan *model.BillingPlan) error {
	if plan != nil {
		c.plan = plan.Name
	}
	switch {
	case !account.Billed:
		return nil
	case plan != nil:
		c.price = plan.Price
		return nil
	case !account.CustomSales:
		return ErrPlanRequired
	}
	traffic, err := proratedPrice(account.PricePerGB, c.bytes, bytesPerGB)
	if err != nil {
		return err
	}
	period, err := proratedPrice(account.PricePerDay, c.duration, msPerDay)
	if err != nil {
		return err
	}
	c.price = traffic + period
	return nil
}

// addsSchedule reports a new or widened schedule that would hand out quota or time by itself.
func addsSchedule(before, after *model.ClientRecord) bool {
	if before == nil {
		before = &model.ClientRecord{}
	}
	renews := after.Reset > 0 || after.ResetDay > 0 || after.ResetWeekday > 0
	resets := after.TrafficReset != "" && after.TrafficReset != "never"
	return (renews && (after.Reset != before.Reset || after.ResetDay != before.ResetDay || after.ResetWeekday != before.ResetWeekday || after.ResetMax != before.ResetMax)) ||
		(resets && (after.TrafficReset != before.TrafficReset || after.TrafficResetDay != before.TrafficResetDay))
}

type clientChange struct{ before, after *model.ClientRecord }

// quoteSales prices what the changes sell and refuses what the account may not sell.
func (s *ClientService) quoteSales(tx *gorm.DB, changes []clientChange) (*model.BillingAccount, []*clientSale, int64, error) {
	account, err := billingAccount(tx, s.OwnerUserID)
	if err != nil {
		return nil, nil, 0, err
	}
	now := time.Now().UnixMilli()
	var sales []*clientSale
	var total int64
	for _, change := range changes {
		if account.Billed && addsSchedule(change.before, change.after) {
			return nil, nil, 0, ErrBilledSchedule
		}
		sale := newClientSale(change.before, change.after, now)
		if sale == nil {
			continue
		}
		if err := sale.setPrice(account, s.planByEmail[planKey(change.after.Email)]); err != nil {
			return nil, nil, 0, err
		}
		sales = append(sales, sale)
		if total += sale.price; total > maxBillingAmount {
			return nil, nil, 0, errors.New("the price of this sale is too large")
		}
	}
	return account, sales, total, nil
}

func insufficientCredit(account *model.BillingAccount, price int64) error {
	return fmt.Errorf("%w: the price is %d and %d is available", ErrInsufficientCredit, price, account.Balance+account.DebtLimit)
}

// checkSales refuses an unaffordable request as a whole, before any inbound is written.
func (s *ClientService) checkSales(changes []clientChange) error {
	if s.OwnerUserID == 0 || len(changes) == 0 {
		return nil
	}
	account, _, total, err := s.quoteSales(database.GetDB(), changes)
	if err != nil {
		return err
	}
	if total > 0 && account.Balance+account.DebtLimit < total {
		return insufficientCredit(account, total)
	}
	return nil
}

// recordSales charges the changes in the transaction that writes them, so a client is
// never extended without its line in the account, nor charged for a write that failed.
func (s *ClientService) recordSales(tx *gorm.DB, changes []clientChange) error {
	if s.OwnerUserID == 0 || len(changes) == 0 {
		return nil
	}
	account, sales, total, err := s.quoteSales(tx, changes)
	if err != nil || len(sales) == 0 {
		return err
	}
	if total > 0 {
		charged := tx.Model(&model.BillingAccount{}).
			Where("user_id = ? AND balance + debt_limit >= ?", s.OwnerUserID, total).
			UpdateColumn("balance", gorm.Expr("balance - ?", total))
		if charged.Error != nil {
			return charged.Error
		}
		if charged.RowsAffected == 0 {
			return insufficientCredit(account, total)
		}
		if account, err = billingAccount(tx, s.OwnerUserID); err != nil {
			return err
		}
	}
	username, err := adminUsername(tx, s.OwnerUserID)
	if err != nil {
		return err
	}
	balance := account.Balance + total
	rows := make([]model.BillingTransaction, 0, len(sales))
	for _, sale := range sales {
		balance -= sale.price
		rows = append(rows, model.BillingTransaction{
			At: time.Now().UnixMilli(), UserId: s.OwnerUserID, Username: username, Actor: username,
			Kind: sale.kind(), Amount: -sale.price, Balance: balance,
			ClientId: sale.after.Id, Email: sale.after.Email, Plan: sale.plan, Bytes: sale.bytes, Duration: sale.duration,
		})
	}
	return tx.CreateInBatches(rows, 100).Error
}

func planKey(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func (s *ClientService) sellPlan(email string, plan *model.BillingPlan) {
	if s.planByEmail == nil {
		s.planByEmail = map[string]*model.BillingPlan{}
	}
	s.planByEmail[planKey(email)] = plan
}

// applyPlans replaces the limits of each payload that names a plan with the plan's own.
func (s *ClientService) applyPlans(payloads []ClientCreatePayload) error {
	now := time.Now().UnixMilli()
	for i := range payloads {
		if payloads[i].PlanId == 0 {
			continue
		}
		plan, err := activePlan(payloads[i].PlanId)
		if err != nil {
			return err
		}
		client := &payloads[i].Client
		client.TotalGB = plan.TotalGB * bytesPerGB
		duration := int64(plan.Days) * msPerDay
		if client.ExpiryTime < 0 {
			client.ExpiryTime = -duration
		} else if client.ExpiryTime = 0; duration > 0 {
			client.ExpiryTime = now + duration
		}
		s.sellPlan(client.Email, plan)
	}
	return nil
}

// checkNewClients prices the payloads that name no stored client; the write prices the rest.
func (s *ClientService) checkNewClients(payloads []ClientCreatePayload) error {
	if s.OwnerUserID == 0 {
		return nil
	}
	changes := make([]clientChange, 0, len(payloads))
	for i := range payloads {
		taken, err := s.EmailExists(payloads[i].Client.Email)
		if err != nil {
			return err
		}
		if !taken {
			changes = append(changes, clientChange{after: payloads[i].Client.ToRecord()})
		}
	}
	return s.checkSales(changes)
}

// ClientRenewRequest sells more quota and time, from a plan or as free amounts.
type ClientRenewRequest struct {
	Emails  []string `json:"emails" example:"[\"alice@example.com\"]"`
	PlanId  int      `json:"planId" example:"1"`
	AddDays int      `json:"addDays" example:"30"`
	AddGB   int64    `json:"addGB" example:"50"`
}

// Renew extends clients from now or from their expiry, whichever is later, and adds quota
// on top of what is left. Switched-off clients that ran out are switched on again.
func (s *ClientService) Renew(inboundSvc *InboundService, req ClientRenewRequest) (BulkAdjustResult, bool, error) {
	emails := trimmedUniqueEmails(req.Emails)
	if len(emails) == 0 {
		return BulkAdjustResult{}, false, errors.New("no client was given")
	}
	var plan *model.BillingPlan
	if req.PlanId != 0 {
		var err error
		if plan, err = activePlan(req.PlanId); err != nil {
			return BulkAdjustResult{}, false, err
		}
		req.AddDays, req.AddGB = plan.Days, plan.TotalGB
		for _, email := range emails {
			s.sellPlan(email, plan)
		}
	} else if req.AddDays < 0 || req.AddGB < 0 || req.AddDays > maxPlanDays || req.AddGB > maxPlanGB || req.AddDays+int(req.AddGB) == 0 {
		return BulkAdjustResult{}, false, errors.New("give a plan, or days and GB to add")
	}
	return s.renewAll(inboundSvc, emails, req.AddGB*bytesPerGB, int64(req.AddDays)*msPerDay, plan != nil)
}

func (s *ClientService) renewAll(inboundSvc *InboundService, emails []string, quota, period int64, isPlan bool) (BulkAdjustResult, bool, error) {
	used, err := clientUsage(emails)
	if err != nil {
		return BulkAdjustResult{}, false, err
	}
	attached, err := attachedClientIDs(emails)
	if err != nil {
		return BulkAdjustResult{}, false, err
	}
	now := time.Now().UnixMilli()
	return s.bulkAdjust(inboundSvc, emails, nil, clientAdjustment{limits: func(rec *model.ClientRecord) (*bulkAdjustEntry, string) {
		if !attached[rec.Id] {
			return &bulkAdjustEntry{record: rec}, "the client is attached to no inbound"
		}
		return renewedLimits(rec, period, quota, isPlan, used[rec.Email], now)
	}})
}

// RenewLimits sells quota and time to one client the way a plan does: zero makes it
// unlimited. planID charges the account that plan's price instead of its rates.
func (s *ClientService) RenewLimits(inboundSvc *InboundService, email string, quota, period int64, planID int) (bool, error) {
	if planID != 0 {
		plan, err := activePlan(planID)
		if err != nil {
			return false, err
		}
		quota, period = plan.TotalGB*bytesPerGB, int64(plan.Days)*msPerDay
		s.sellPlan(email, plan)
	}
	result, needRestart, err := s.renewAll(inboundSvc, []string{email}, quota, period, true)
	if err == nil && result.Adjusted == 0 {
		err = errors.New("the client was not renewed")
		if len(result.Skipped) > 0 {
			err = errors.New(result.Skipped[0].Reason)
		}
	}
	return needRestart, err
}

func renewedLimits(rec *model.ClientRecord, period, quota int64, isPlan bool, used, now int64) (*bulkAdjustEntry, string) {
	entry := &bulkAdjustEntry{record: rec}
	switch {
	case isPlan && period == 0:
		entry.applyExpiry, entry.newExpiry = rec.ExpiryTime != 0, 0
	case period == 0:
	case rec.ExpiryTime < 0:
		entry.applyExpiry, entry.newExpiry = true, rec.ExpiryTime-period
	case rec.ExpiryTime > 0 || isPlan:
		entry.applyExpiry, entry.newExpiry = true, max(rec.ExpiryTime, now)+period
	}
	switch {
	case isPlan && quota == 0:
		entry.applyTotal, entry.newTotal = rec.TotalGB != 0, 0
	case quota == 0:
	case rec.TotalGB > 0 || isPlan:
		// Usage past the quota is not taken out of the new one.
		entry.applyTotal, entry.newTotal = true, max(rec.TotalGB, used)+quota
	}
	if !entry.applyExpiry && !entry.applyTotal {
		return entry, "the client is already unlimited"
	}
	return entry, ""
}
