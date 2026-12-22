package controller

import (
	"errors"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// BillingController serves the admins' accounts. A restricted admin reads its own one;
// prices, plans and payments belong to the main admin.
type BillingController struct {
	billingService service.BillingService
}

func NewBillingController(g *gin.RouterGroup) *BillingController {
	a := &BillingController{}
	g.GET("/account", a.account)
	g.GET("/plans", a.plans)
	g.GET("/transactions", a.transactions)
	g.GET("/accounts", a.accounts)
	g.POST("/accounts/:id", a.saveAccount)
	g.POST("/accounts/:id/entry", a.addEntry)
	g.POST("/plans/add", a.addPlan)
	g.POST("/plans/update/:id", a.updatePlan)
	g.POST("/plans/del/:id", a.deletePlan)
	return a
}

func (a *BillingController) account(c *gin.Context) {
	userID := restrictedUserID(c)
	if userID == 0 {
		jsonObj(c, nil, errors.New("the main admin has no billing account"))
		return
	}
	account, err := a.billingService.Account(userID)
	jsonObj(c, account, err)
}

func (a *BillingController) plans(c *gin.Context) {
	plans, err := a.billingService.Plans(restrictedUser(c) != nil)
	jsonObj(c, plans, err)
}

func (a *BillingController) transactions(c *gin.Context) {
	var params service.BillingTransactionParams
	if err := c.ShouldBindQuery(&params); err != nil {
		jsonObj(c, nil, err)
		return
	}
	if userID := restrictedUserID(c); userID != 0 {
		params.UserId = userID
	}
	page, err := a.billingService.Transactions(params)
	jsonObj(c, page, err)
}

func (a *BillingController) accounts(c *gin.Context) {
	accounts, err := a.billingService.Accounts()
	jsonObj(c, accounts, err)
}

func (a *BillingController) finish(c *gin.Context, err error) {
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.admins.saved"), nil)
}

func (a *BillingController) saveAccount(c *gin.Context) {
	id, ok := adminID(c)
	if !ok {
		return
	}
	var req service.BillingAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonObj(c, nil, err)
		return
	}
	a.finish(c, a.billingService.SaveAccount(id, req))
}

func (a *BillingController) addEntry(c *gin.Context) {
	id, ok := adminID(c)
	if !ok {
		return
	}
	var req service.BillingEntryRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonObj(c, nil, err)
		return
	}
	actor := ""
	if user := session.GetLoginUser(c); user != nil {
		actor = user.Username
	}
	a.finish(c, a.billingService.AddEntry(id, req, actor))
}

func planID(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("invalid plan id"))
		return 0, false
	}
	return id, true
}

func (a *BillingController) savePlan(c *gin.Context, id int) {
	var plan model.BillingPlan
	if err := c.ShouldBindJSON(&plan); err != nil {
		jsonObj(c, nil, err)
		return
	}
	plan.Id = id
	id, err := a.billingService.SavePlan(plan)
	if err != nil {
		a.finish(c, err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.admins.saved"), gin.H{"id": id}, nil)
}

func (a *BillingController) addPlan(c *gin.Context) { a.savePlan(c, 0) }

func (a *BillingController) updatePlan(c *gin.Context) {
	id, ok := planID(c)
	if ok {
		a.savePlan(c, id)
	}
}

func (a *BillingController) deletePlan(c *gin.Context) {
	if id, ok := planID(c); ok {
		a.finish(c, a.billingService.DeletePlan(id))
	}
}
