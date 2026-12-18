package main

import (
	"context"
	"flag"
	"fmt"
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
	"x-ui/server/update"
)

// Version 在发布构建时用 -ldflags "-X main.Version=..." 覆盖
var Version = update.DevVersion

func main() {
	dir := flag.String("dir", config.DefaultDir, "配置目录")
	showVersion := flag.Bool("version", false, "输出版本号后退出")
	flag.Parse()
	if *showVersion {
		fmt.Println(Version)
		return
	}

	cfg, err := config.Load(*dir)
	if err != nil {
		log.Fatalf("加载配置失败: %v", err)
	}
	log.Printf("x-ui 节点服务端 %s 启动，配置目录 %s，面板地址 %s", Version, *dir, cfg.PanelURL)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 程序被替换后系统返回的路径会变，所以先取得
	exe, err := os.Executable()
	if err != nil {
		log.Fatal(err)
	}
	var wg sync.WaitGroup
	cores := make(map[proxy.Core]*supervisor.Supervisor, len(proxy.Cores))
	for _, core := range proxy.Cores {
		cores[core] = supervisor.New(core, filepath.Dir(exe), *dir, cfg)
		wg.Go(func() { cores[core].Run(ctx) })
	}
	updater := update.New(Version, exe, cores)
	wg.Go(func() { report.New(panel.New(cfg.PanelURL, cfg.Token), Version, updater).Run(ctx) })

	if updater.Run(ctx) && ctx.Err() == nil {
		env := os.Environ()
		for _, s := range cores {
			if v := s.Handoff(); v != "" {
				env = append(env, v)
			}
		}
		log.Fatalf("重新启动失败: %v", syscall.Exec(exe, os.Args, env))
	}
	wg.Wait()
	log.Print("已退出")
}
