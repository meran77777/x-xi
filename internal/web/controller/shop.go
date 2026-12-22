package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/shop"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// ShopController manages the Telegram shop bots. A restricted admin reaches only its own.
type ShopController struct {
	shop shop.Service
}

func NewShopController(g *gin.RouterGroup) *ShopController {
	a := &ShopController{}
	g.GET("", a.bots)
	g.POST("/add", a.addBot)
	g.POST("/update/:id", a.updateBot)
	g.POST("/del/:id", a.deleteBot)
	g.GET("/:id/plans", a.plans)
	g.POST("/:id/plans/add", a.savePlan)
	g.POST("/:id/plans/update/:item", a.savePlan)
	g.POST("/:id/plans/del/:item", a.deletePlan)
	g.GET("/:id/discounts", a.discounts)
	g.POST("/:id/discounts/add", a.saveDiscount)
	g.POST("/:id/discounts/update/:item", a.saveDiscount)
	g.POST("/:id/discounts/del/:item", a.deleteDiscount)
	g.GET("/:id/orders", a.orders)
	g.POST("/:id/orders/resolve/:item", a.resolveOrder)
	g.GET("/:id/payments", a.payments)
	g.GET("/:id/payments/receipt/:item", a.receipt)
	g.POST("/:id/payments/approve/:item", a.approve)
	g.POST("/:id/payments/reject/:item", a.reject)
	g.GET("/:id/customers", a.customers)
	g.POST("/:id/customers/wallet/:item", a.adjustWallet)
	g.POST("/:id/customers/block/:item", a.blockCustomer)
	g.GET("/:id/wallet", a.wallet)
	g.GET("/:id/report", a.report)
	g.POST("/:id/broadcast", a.broadcast)
	return a
}

// ids reads the bot and, on routes that name one, the item; it answers a bad request itself.
func (a *ShopController) ids(c *gin.Context) (bot, item int, ok bool) {
	bot, err := strconv.Atoi(c.Param("id"))
	if err == nil && c.Param("item") != "" {
		item, err = strconv.Atoi(c.Param("item"))
	}
	if err != nil || bot <= 0 || item < 0 {
		a.done(c, errors.New("invalid id"))
		return 0, 0, false
	}
	return bot, item, true
}

func (a *ShopController) done(c *gin.Context, err error) {
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.admins.saved"), nil)
}

func (a *ShopController) created(c *gin.Context, id int, err error) {
	jsonMsgObj(c, I18nWeb(c, map[bool]string{true: "pages.admins.saved", false: "somethingWentWrong"}[err == nil]), gin.H{"id": id}, err)
}

func shopActor(c *gin.Context) string {
	if user := session.GetLoginUser(c); user != nil {
		return user.Username
	}
	return c.GetString("api_token_name")
}

func (a *ShopController) bots(c *gin.Context) {
	bots, err := a.shop.Bots(restrictedUserID(c))
	jsonObj(c, bots, err)
}

func (a *ShopController) addBot(c *gin.Context) {
	var bot model.ShopBot
	if err := c.ShouldBindJSON(&bot); err != nil {
		a.done(c, err)
		return
	}
	bot.Id = 0
	id, err := a.shop.SaveBot(bot, restrictedUserID(c))
	a.created(c, id, err)
}

func (a *ShopController) updateBot(c *gin.Context) {
	id, _, ok := a.ids(c)
	if !ok {
		return
	}
	var bot model.ShopBot
	if err := c.ShouldBindJSON(&bot); err != nil {
		a.done(c, err)
		return
	}
	bot.Id = id
	_, err := a.shop.SaveBot(bot, 0)
	a.done(c, err)
}

func (a *ShopController) deleteBot(c *gin.Context) {
	if id, _, ok := a.ids(c); ok {
		a.done(c, a.shop.DeleteBot(id))
	}
}

func (a *ShopController) plans(c *gin.Context) {
	if bot, _, ok := a.ids(c); ok {
		plans, err := a.shop.Plans(bot)
		jsonObj(c, plans, err)
	}
}

func (a *ShopController) savePlan(c *gin.Context) {
	bot, item, ok := a.ids(c)
	if !ok {
		return
	}
	var plan model.ShopPlan
	if err := c.ShouldBindJSON(&plan); err != nil {
		a.done(c, err)
		return
	}
	plan.Id = item
	id, err := a.shop.SavePlan(bot, plan)
	a.created(c, id, err)
}

func (a *ShopController) deletePlan(c *gin.Context) {
	if bot, item, ok := a.ids(c); ok {
		a.done(c, a.shop.DeletePlan(bot, item))
	}
}

func (a *ShopController) discounts(c *gin.Context) {
	if bot, _, ok := a.ids(c); ok {
		discounts, err := a.shop.Discounts(bot)
		jsonObj(c, discounts, err)
	}
}

func (a *ShopController) saveDiscount(c *gin.Context) {
	bot, item, ok := a.ids(c)
	if !ok {
		return
	}
	var discount model.ShopDiscount
	if err := c.ShouldBindJSON(&discount); err != nil {
		a.done(c, err)
		return
	}
	discount.Id = item
	id, err := a.shop.SaveDiscount(bot, discount)
	a.created(c, id, err)
}

func (a *ShopController) deleteDiscount(c *gin.Context) {
	if bot, item, ok := a.ids(c); ok {
		a.done(c, a.shop.DeleteDiscount(bot, item))
	}
}

func shopList[T any](a *ShopController, c *gin.Context, list func(int, shop.ListParams) (*T, error)) {
	bot, _, ok := a.ids(c)
	if !ok {
		return
	}
	var params shop.ListParams
	if err := c.ShouldBindQuery(&params); err != nil {
		jsonObj(c, nil, err)
		return
	}
	page, err := list(bot, params)
	jsonObj(c, page, err)
}

func (a *ShopController) orders(c *gin.Context)    { shopList(a, c, a.shop.Orders) }
func (a *ShopController) payments(c *gin.Context)  { shopList(a, c, a.shop.Payments) }
func (a *ShopController) customers(c *gin.Context) { shopList(a, c, a.shop.Customers) }
func (a *ShopController) wallet(c *gin.Context)    { shopList(a, c, a.shop.Wallet) }

func (a *ShopController) resolveOrder(c *gin.Context) {
	bot, item, ok := a.ids(c)
	if !ok {
		return
	}
	var req shop.ResolveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.done(c, err)
		return
	}
	a.done(c, a.shop.ResolveOrder(bot, int64(item), req.Delivered, shopActor(c)))
}

func (a *ShopController) receipt(c *gin.Context) {
	bot, item, ok := a.ids(c)
	if !ok {
		return
	}
	data, err := a.shop.Receipt(c.Request.Context(), bot, int64(item))
	if err != nil {
		jsonObj(c, nil, err)
		return
	}
	// A customer chose this file: only ever show it as a picture.
	contentType := http.DetectContentType(data)
	if !strings.HasPrefix(contentType, "image/") {
		jsonObj(c, nil, errors.New("the receipt is not a picture"))
		return
	}
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "private, no-store")
	c.Data(http.StatusOK, contentType, data)
}

func (a *ShopController) approve(c *gin.Context) { a.decide(c, true) }
func (a *ShopController) reject(c *gin.Context)  { a.decide(c, false) }

func (a *ShopController) decide(c *gin.Context, approve bool) {
	if bot, item, ok := a.ids(c); ok {
		a.done(c, a.shop.Decide(bot, int64(item), approve, shopActor(c)))
	}
}

func (a *ShopController) adjustWallet(c *gin.Context) {
	bot, item, ok := a.ids(c)
	if !ok {
		return
	}
	var req shop.AdjustRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.done(c, err)
		return
	}
	a.done(c, a.shop.AdjustWallet(bot, item, req, shopActor(c)))
}

func (a *ShopController) blockCustomer(c *gin.Context) {
	bot, item, ok := a.ids(c)
	if !ok {
		return
	}
	var req shop.BlockRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.done(c, err)
		return
	}
	a.done(c, a.shop.BlockCustomer(bot, item, req.Blocked))
}

func (a *ShopController) report(c *gin.Context) {
	if bot, _, ok := a.ids(c); ok {
		report, err := a.shop.Report(bot)
		jsonObj(c, report, err)
	}
}

func (a *ShopController) broadcast(c *gin.Context) {
	bot, _, ok := a.ids(c)
	if !ok {
		return
	}
	var req shop.BroadcastRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		a.done(c, err)
		return
	}
	a.done(c, a.shop.Broadcast(bot, req.Text))
}
