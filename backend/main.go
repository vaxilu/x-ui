package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"time"
	// 服务器上可能没有安装时区数据
	_ "time/tzdata"

	"github.com/gin-gonic/gin"

	"x-ui/backend/command"
	"x-ui/backend/config"
	"x-ui/backend/model"
	"x-ui/backend/router"
	"x-ui/backend/service"
	"x-ui/backend/web"
)

// Version 在发布构建时用 -ldflags "-X main.Version=..." 覆盖
var Version = "dev"

func main() {
	if len(os.Args) < 2 || os.Args[1] != "run" {
		os.Exit((&command.Runner{In: os.Stdin, Out: os.Stdout, Err: os.Stderr, Version: Version}).Run(os.Args[1:]))
	}
	flags := flag.NewFlagSet("run", flag.ExitOnError)
	flags.Usage = func() { fmt.Fprint(os.Stderr, command.Usage) }
	dir := flags.String("dir", config.DefaultDir, "")
	_ = flags.Parse(os.Args[2:])
	if flags.NArg() > 0 {
		flags.Usage()
		os.Exit(2)
	}
	gin.SetMode(gin.ReleaseMode)

	cfg, err := config.Load(*dir)
	if err != nil {
		log.Fatal(err)
	}
	db, err := cfg.DB.Open()
	if err != nil {
		log.Fatalf("打开数据库: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Plan{}, &model.PlanGroup{}, &model.Setting{}, &model.Node{}, &model.NodeGroup{}, &model.NodeGroupMember{}, &model.CoreBatch{}, &model.Inbound{}, &model.DNSAccount{}, &model.Certificate{}); err != nil {
		log.Fatalf("迁移数据库: %v", err)
	}

	// 证书的时间统一用 UTC 存储，sqlite 按字符串比较时间时才不受时区和夏令时影响
	utcNow := func() time.Time { return time.Now().UTC() }

	users, err := service.NewUserService(db, utcNow)
	if err != nil {
		log.Fatal(err)
	}
	password, err := users.EnsureAdmin()
	if err != nil {
		log.Fatal(err)
	}
	if password != "" {
		log.Printf("已创建初始账号 admin，密码: %s（只显示这一次）", password)
	}

	webCert := service.NewWebCertificate(db, utcNow)
	settings := service.NewSettingService(db, webCert, utcNow)
	secret, err := settings.JWTSecret()
	if err != nil {
		log.Fatalf("读取 JWT 密钥: %v", err)
	}

	worker := service.NewCertWorker(db, service.NewACMEIssuer(db, cfg.ACME.Directory), utcNow)
	go worker.Run(context.Background())
	go service.NewTrafficResetWorker(db, utcNow).Run(context.Background())

	coreStatus := service.NewCoreStatusStore()
	r, err := router.New(router.Deps{
		Users:        users,
		Tokens:       service.NewTokenService(secret, 7*24*time.Hour),
		Limiter:      service.NewLoginLimiter(5, 15*time.Minute, 15*time.Minute),
		Nodes:        service.NewNodeService(db),
		Groups:       service.NewNodeGroupService(db),
		Plans:        service.NewPlanService(db, utcNow),
		Inbounds:     service.NewInboundService(db),
		DNS:          service.NewDNSAccountService(db),
		Certs:        service.NewCertificateService(db, worker, utcNow),
		NodeStatus:   service.NewNodeStatusStore(),
		CoreSync:     service.NewCoreSyncService(db, users, coreStatus),
		CoreStatus:   coreStatus,
		CoreReleases: service.NewCoreReleaseService(service.XrayReleasesURL, time.Now),
		Subs:         service.NewSubscriptionService(db, users),
		Settings:     settings,
		WebCert:      webCert,
		Version:      Version,
		Pages:        web.Files(),
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("x-ui 面板 %s 启动，配置目录 %s，监听 %s", Version, cfg.Dir, cfg.Web.Listen)
	l, err := net.Listen("tcp", cfg.Web.Listen)
	if err != nil {
		log.Fatal(err)
	}
	if err := (&web.Server{Handler: r, GetCertificate: webCert.GetCertificate}).Serve(l); err != nil {
		log.Fatal(err)
	}
}
