package controller

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"x-ui/backend/view"
	"x-ui/proxy"
)

type ProxyController struct{}

func NewProxyController() *ProxyController {
	return &ProxyController{}
}

func (p *ProxyController) Capabilities(c *gin.Context) {
	view.OK(c, proxy.GetCapabilities())
}

func (p *ProxyController) RealityKeyPair(c *gin.Context) {
	kp, err := proxy.NewRealityKeyPair()
	if err != nil {
		_ = c.Error(err)
		view.Fail(c, http.StatusInternalServerError, "服务器错误")
		return
	}
	view.OK(c, kp)
}
