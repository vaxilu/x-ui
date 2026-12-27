package controller

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"x-ui/backend/service"
	"x-ui/backend/view"
)

type SettingController struct {
	settings *service.SettingService
}

func NewSettingController(settings *service.SettingService) *SettingController {
	return &SettingController{settings: settings}
}

func (s *SettingController) Get(c *gin.Context) {
	s.respond(c)(s.settings.Get())
}

func (s *SettingController) Update(c *gin.Context) {
	var in service.Settings
	if err := c.ShouldBindJSON(&in); err != nil {
		view.Fail(c, http.StatusBadRequest, service.ErrSettingInvalid.Error())
		return
	}
	s.respond(c)(s.settings.Update(in))
}

func (s *SettingController) respond(c *gin.Context) func(service.Settings, error) {
	return func(settings service.Settings, err error) {
		switch {
		case errors.Is(err, service.ErrSubscriptionNameInvalid), errors.Is(err, service.ErrSettingInvalid), errors.Is(err, service.ErrSettingCertificate):
			view.Fail(c, http.StatusBadRequest, err.Error())
		case err != nil:
			_ = c.Error(err)
			view.Fail(c, http.StatusInternalServerError, "服务器错误")
		default:
			view.OK(c, settings)
		}
	}
}
