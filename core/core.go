// Package core 是各内核程序共用的部分：与面板同步、配置缓存、限速、设备数限制和流量统计
package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"x-ui/proxy"
)

// Engine 是对一个具体内核的封装。方法由 Run 串行调用，不要求并发安全
type Engine interface {
	// Apply 把内核切换到 cfg：
	//   - 入站自身配置或证书变化时只重建该入站，其他入站的连接不受影响；
	//   - 只有用户变化时，不断开其他用户的连接；
	//   - 入站被删除，或因自身配置、证书变化而重建后，断开它原有的连接；
	//   - cfg 中没有入站或没有用户时停止全部监听。
	// 某个入站失败不影响其余入站，返回值为失败的入站 ID 及原因。cfg 不变时重复调用会重试失败的入站
	Apply(cfg proxy.NodeConfig) map[uint]error

	// Close 停止全部入站并断开连接
	Close() error
}

const (
	envPanelURL = "XUI_PANEL_URL"
	envToken    = "XUI_TOKEN"
	envDataDir  = "XUI_DATA_DIR"
)

// Run 读取环境变量，按同步接口的约定驱动 Engine，直到收到退出信号
func Run(name proxy.Core, version string, newEngine func(*Limiter) (Engine, error)) error {
	url, token, dir := os.Getenv(envPanelURL), os.Getenv(envToken), os.Getenv(envDataDir)
	for env, v := range map[string]string{envPanelURL: url, envToken: token, envDataDir: dir} {
		if v == "" {
			return fmt.Errorf("缺少环境变量 %s，内核应由节点服务端启动", env)
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	limiter := NewLimiter()
	engine, err := newEngine(limiter)
	if err != nil {
		return fmt.Errorf("启动 %s: %w", name, err)
	}
	log.Printf("内核 %s %s 启动，面板地址 %s", name, version, url)
	s := newSyncer(newClient(url, token, name), engine, limiter, version, filepath.Join(dir, "config.json"))
	s.run(ctx)
	err = engine.Close()
	return errors.Join(err, s.flush())
}
