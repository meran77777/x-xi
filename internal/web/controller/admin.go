package controller

import (
	"errors"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/mhsanaei/3x-ui/v3/internal/database/model"
	"github.com/mhsanaei/3x-ui/v3/internal/web/service/panel"
	"github.com/mhsanaei/3x-ui/v3/internal/web/session"
)

// AdminController manages restricted admins. Only the main admin reaches /admins,
// because restrictedAdminRules does not list it.
type AdminController struct {
	adminService panel.AdminService
}

func NewAdminController(api *gin.RouterGroup) *AdminController {
	a := &AdminController{}
	g := api.Group("/admins")
	g.GET("/list", a.list)
	g.POST("/add", a.add)
	g.POST("/update/:id", a.update)
	g.POST("/del/:id", a.del)
	g.POST("/assignClients/:id", a.assignClients)
	api.POST("/account/password", a.changePassword)
	return a
}

func (a *AdminController) list(c *gin.Context) {
	admins, err := a.adminService.List()
	jsonObj(c, admins, err)
}

func (a *AdminController) add(c *gin.Context) {
	var req panel.AdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonObj(c, nil, err)
		return
	}
	id, err := a.adminService.Create(req)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsgObj(c, I18nWeb(c, "pages.admins.saved"), gin.H{"id": id}, nil)
}

func adminID(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id < 0 {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("invalid admin id"))
		return 0, false
	}
	return id, true
}

func (a *AdminController) update(c *gin.Context) {
	id, ok := adminID(c)
	if !ok {
		return
	}
	var req panel.AdminRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		jsonObj(c, nil, err)
		return
	}
	a.finish(c, a.adminService.Update(id, req))
}

func (a *AdminController) finish(c *gin.Context, err error) {
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	jsonMsg(c, I18nWeb(c, "pages.admins.saved"), nil)
}

func (a *AdminController) del(c *gin.Context) {
	if id, ok := adminID(c); ok {
		a.finish(c, a.adminService.Delete(id))
	}
}

func (a *AdminController) assignClients(c *gin.Context) {
	id, ok := adminID(c)
	if !ok {
		return
	}
	var body struct {
		Emails []string `json:"emails" binding:"required,min=1"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonObj(c, nil, err)
		return
	}
	missing, err := a.adminService.AssignClients(id, body.Emails)
	if err != nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), err)
		return
	}
	notifyClientsChanged()
	jsonMsgObj(c, I18nWeb(c, "pages.admins.saved"), gin.H{"missing": missing}, nil)
}

func (a *AdminController) changePassword(c *gin.Context) {
	user := restrictedUser(c)
	if user == nil {
		jsonMsg(c, I18nWeb(c, "somethingWentWrong"), errors.New("the main admin changes the password in the security settings"))
		return
	}
	var body struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := c.ShouldBindJSON(&body); err != nil {
		jsonObj(c, nil, err)
		return
	}
	epoch, err := a.adminService.ChangePassword(user, body.OldPassword, body.NewPassword)
	if err == nil {
		err = session.SetLoginUser(c, &model.User{Id: user.Id, LoginEpoch: epoch})
	}
	a.finish(c, err)
}
