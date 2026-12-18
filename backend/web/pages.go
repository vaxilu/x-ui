// Package web 提供面板的网页，并在同一个端口上同时提供 HTTP 和 HTTPS
package web

import (
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/gin-gonic/gin"

	"x-ui/backend/view"
)

const assetsDir = "assets/"

// 登录凭据在 localStorage 里，不允许执行页面自带文件以外的脚本；组件库会写行内样式
const contentSecurityPolicy = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; " +
	"object-src 'none'; base-uri 'none'; frame-ancestors 'none'"

// Pages 处理没有匹配到接口的请求
type Pages struct {
	files fs.FS
}

// NewPages 的 files 为 nil 时不提供网页，所有请求都返回 404
func NewPages(files fs.FS) *Pages {
	return &Pages{files: files}
}

func (p *Pages) Serve(c *gin.Context) {
	name := p.lookup(c.Request)
	if name == "" {
		view.Fail(c, http.StatusNotFound, "接口不存在")
		return
	}
	h := c.Writer.Header()
	// assets 里的文件名含内容哈希，内容不会变；其余文件每次都要确认是不是最新
	if strings.HasPrefix(name, assetsDir) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	http.ServeFileFS(c.Writer, c.Request, p.files, name)
}

// lookup 返回请求对应的文件名，没有时返回空串。页面路径由前端路由处理，对应 index.html
func (p *Pages) lookup(r *http.Request) string {
	if p.files == nil || r.Method != http.MethodGet && r.Method != http.MethodHead {
		return ""
	}
	if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
		return ""
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if info, err := fs.Stat(p.files, name); err == nil && !info.IsDir() {
		return name
	}
	// 升级后旧页面会请求已经不存在的脚本，返回 index.html 会变成难以理解的脚本错误
	if strings.HasPrefix(name+"/", assetsDir) {
		return ""
	}
	return "index.html"
}
