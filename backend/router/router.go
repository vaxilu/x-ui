package router

import (
	"io/fs"
	"strings"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"

	"x-ui/backend/controller"
	"x-ui/backend/middleware"
	"x-ui/backend/service"
	"x-ui/backend/web"
)

type Deps struct {
	Users        *service.UserService
	Tokens       *service.TokenService
	Limiter      *service.LoginLimiter
	Nodes        *service.NodeService
	Groups       *service.NodeGroupService
	Plans        *service.PlanService
	Inbounds     *service.InboundService
	DNS          *service.DNSAccountService
	Certs        *service.CertificateService
	NodeStatus   *service.NodeStatusStore
	CoreSync     *service.CoreSyncService
	CoreStatus   *service.CoreStatusStore
	CoreReleases *service.CoreReleaseService
	Subs         *service.SubscriptionService
	Settings     *service.SettingService
	WebCert      *service.WebCertificate
	// 面板的版本
	Version string
	// 网页文件，为 nil 时只提供接口
	Pages fs.FS
}

// subPath 后面是订阅令牌
const subPath = "/api/sub/"

func New(d Deps) (*gin.Engine, error) {
	r := gin.New()
	// 订阅令牌在路径里，等同于凭据，不能写进访问日志
	skipLog := func(c *gin.Context) bool { return strings.HasPrefix(c.Request.URL.Path, subPath) }
	r.Use(gin.LoggerWithConfig(gin.LoggerConfig{Skip: skipLog}), gin.Recovery(), middleware.RedirectHTTPS(d.WebCert))
	// 不信任任何代理头，否则 X-Forwarded-For 可被伪造来绕过登录失败限制
	if err := r.SetTrustedProxies(nil); err != nil {
		return nil, err
	}

	auth := controller.NewAuthController(d.Users, d.Tokens, d.Limiter)
	requireLogin := middleware.NewAuth(d.Users, d.Tokens).RequireLogin

	api := r.Group("/api")
	admin := api.Group("", middleware.BodyLimit(1<<20))
	admin.POST("/login", auth.Login)

	authed := admin.Group("", requireLogin)
	authed.GET("/me", auth.Me)

	settings := controller.NewSettingController(d.Settings)
	authed.GET("/settings", settings.Get)
	authed.PUT("/settings", settings.Update)

	nodes := controller.NewNodeController(d.Nodes, d.NodeStatus, d.CoreStatus, d.Version)
	authed.GET("/nodes", nodes.List)
	authed.POST("/nodes", nodes.Create)
	authed.GET("/nodes/:id", nodes.Get)
	authed.PUT("/nodes/:id", nodes.Update)
	authed.PUT("/nodes/xray-version", nodes.SetXrayVersion)
	authed.DELETE("/nodes/:id", nodes.Delete)
	authed.POST("/nodes/:id/token", nodes.ResetToken)

	authed.GET("/cores/xray/versions", controller.NewCoreController(d.CoreReleases).Versions)

	groups := controller.NewNodeGroupController(d.Groups)
	authed.GET("/groups", groups.List)
	authed.POST("/groups", groups.Create)
	authed.PUT("/groups/:id", groups.Update)
	authed.DELETE("/groups/:id", groups.Delete)

	plans := controller.NewPlanController(d.Plans)
	authed.GET("/plans", plans.List)
	authed.POST("/plans", plans.Create)
	authed.PUT("/plans/:id", plans.Update)
	authed.DELETE("/plans/:id", plans.Delete)

	subs := controller.NewSubscriptionController(d.Subs)
	r.GET(subPath+":token", subs.Content)
	authed.GET("/subscription-templates", subs.Templates)
	authed.PUT("/subscription-templates/:format", subs.UpdateTemplate)
	authed.GET("/users/:id/subscription", subs.Get)
	authed.POST("/users/:id/subscription/reset", subs.Reset)

	users := controller.NewUserController(d.Users)
	authed.GET("/users", users.List)
	authed.POST("/users", users.Create)
	authed.PUT("/users/:id", users.Update)
	authed.DELETE("/users/:id", users.Delete)
	authed.POST("/users/:id/uuid", users.ResetUUID)
	authed.POST("/users/:id/traffic/reset", users.ResetTraffic)

	inbounds := controller.NewInboundController(d.Inbounds)
	authed.GET("/nodes/:id/inbounds", inbounds.List)
	authed.POST("/nodes/:id/inbounds", inbounds.Create)
	authed.PUT("/inbounds/:id", inbounds.Update)
	authed.DELETE("/inbounds/:id", inbounds.Delete)

	dns := controller.NewDNSAccountController(d.DNS)
	authed.GET("/dns/providers", dns.Providers)
	authed.GET("/dns/accounts", dns.List)
	authed.POST("/dns/accounts", dns.Create)
	authed.PUT("/dns/accounts/:id", dns.Update)
	authed.DELETE("/dns/accounts/:id", dns.Delete)

	certs := controller.NewCertificateController(d.Certs)
	authed.GET("/certificates", certs.List)
	authed.POST("/certificates", certs.Create)
	authed.PUT("/certificates/:id", certs.Update)
	authed.POST("/certificates/:id/renew", certs.Renew)
	authed.DELETE("/certificates/:id", certs.Delete)

	proxyAPI := controller.NewProxyController()
	authed.GET("/proxy/capabilities", proxyAPI.Capabilities)
	authed.POST("/proxy/reality-keypair", proxyAPI.RealityKeyPair)

	server := controller.NewServerController(d.NodeStatus, d.CoreSync, d.Version)
	// 内核一次上报全部用户的流量和在线 IP，用户多时超过 1 MB；令牌在读取请求体之前校验
	nodeAPI := api.Group("/server", middleware.NewNodeAuth(d.Nodes).RequireNode, middleware.BodyLimit(16<<20))
	nodeAPI.POST("/report", server.Report)
	nodeAPI.POST("/cores/:core/sync", server.SyncCore)

	r.NoRoute(gzip.Gzip(gzip.DefaultCompression), web.NewPages(d.Pages).Serve)

	return r, nil
}
