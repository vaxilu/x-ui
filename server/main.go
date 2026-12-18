package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"

	"x-ui/proxy"
	"x-ui/server/config"
	"x-ui/server/panel"
	"x-ui/server/report"
	"x-ui/server/supervisor"
)

// Version 在发布构建时用 -ldflags "-X main.Version=..." 覆盖
var Version = "0.1.0"

func main() {
	dir := flag.String("dir", config.DefaultDir, "配置目录")
	flag.Parse()

	cfg, err := config.Load(*dir)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	log.Printf("x-ui 节点服务端 %s 启动，配置目录 %s，面板地址 %s", Version, *dir, cfg.PanelURL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	var cores sync.WaitGroup
	for _, core := range proxy.Cores {
		cores.Go(func() { supervisor.New(core, filepath.Dir(exe), *dir, cfg).Run(ctx) })
	}
	report.New(panel.New(cfg.PanelURL, cfg.Token), Version).Run(ctx)
	cores.Wait()
	log.Print("已退出")
}
