// Package supervisor 启动内核程序，并在它退出后重新拉起
package supervisor

import (
	"context"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"x-ui/proxy"
	"x-ui/server/config"
	"x-ui/server/report"
)

const (
	// 连续运行满这个时长才算稳定，重新从最短间隔开始退避
	stableAfter = time.Minute
	stopTimeout = 10 * time.Second
)

// Supervisor 守护一个内核进程
type Supervisor struct {
	core    proxy.Core
	path    string
	env     []string
	backoff report.Backoff
	// 发出 SIGTERM 后等待退出的时长，超过则强制结束
	stopTimeout time.Duration
	// wait 等待 d 或 ctx 结束；测试中替换以跳过真实等待
	wait func(ctx context.Context, d time.Duration)
}

// New 守护 binDir 下的 x-ui-<core>，内核的数据放在 configDir/<core>
func New(core proxy.Core, binDir, configDir string, cfg config.Config) *Supervisor {
	return &Supervisor{
		core: core,
		path: filepath.Join(binDir, "x-ui-"+string(core)),
		// 通过环境变量传令牌，命令行参数会出现在 ps 中
		env: append(os.Environ(),
			"XUI_PANEL_URL="+cfg.PanelURL,
			"XUI_TOKEN="+cfg.Token,
			"XUI_DATA_DIR="+filepath.Join(configDir, string(core)),
		),
		backoff:     report.Backoff{Min: time.Second, Max: time.Minute},
		stopTimeout: stopTimeout,
		wait: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		},
	}
}

// Run 让内核一直运行，直到 ctx 结束；返回时内核已退出
func (s *Supervisor) Run(ctx context.Context) {
	for ctx.Err() == nil {
		started := time.Now()
		err := s.runOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= stableAfter {
			s.backoff.Reset()
		}
		d := s.backoff.Next()
		log.Printf("内核 %s 已退出，%v 后重新启动: %v", s.core, d, err)
		s.wait(ctx, d)
	}
}

// runOnce 启动内核并等它退出；ctx 结束时先发 SIGTERM，超时后强制结束
func (s *Supervisor) runOnce(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, s.path)
	cmd.Env = s.env
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = s.stopTimeout
	return cmd.Run()
}
