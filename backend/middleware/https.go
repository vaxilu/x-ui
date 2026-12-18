package middleware

import (
	"net"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"x-ui/backend/service"
	"x-ui/backend/view"
)

// RedirectHTTPS 在启用 HTTPS 后把所有 HTTP 请求重定向到同一地址的 https://。
// 用 307：浏览器不会长期缓存，关闭 HTTPS 后还能打开面板；也保留请求方法和内容，节点的 POST 请求可以直接跟随
func RedirectHTTPS(cert *service.WebCertificate) gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.TLS != nil || !cert.Enabled() {
			c.Next()
			return
		}
		host := c.Request.Host
		if host == "" {
			view.Fail(c, http.StatusBadRequest, "缺少 Host")
			return
		}
		// 没写端口表示用的是 HTTP 默认端口，而 https:// 的默认端口不同
		if _, _, err := net.SplitHostPort(host); err != nil {
			host = net.JoinHostPort(strings.Trim(host, "[]"), "80")
		}
		c.Redirect(http.StatusTemporaryRedirect, "https://"+host+c.Request.URL.RequestURI())
		c.Abort()
	}
}
