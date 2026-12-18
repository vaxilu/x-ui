package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"x-ui/backend/service"
	"x-ui/backend/view"
)

type CoreController struct {
	releases *service.CoreReleaseService
}

func NewCoreController(releases *service.CoreReleaseService) *CoreController {
	return &CoreController{releases: releases}
}

// Versions 返回可以安装的 Xray 内核版本；连不上 GitHub 时返回 502
func (cc *CoreController) Versions(c *gin.Context) {
	v, err := cc.releases.Versions(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		view.Fail(c, http.StatusBadGateway, "获取内核版本失败")
		return
	}
	view.OK(c, v)
}
