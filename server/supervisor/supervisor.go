// Package supervisor 启动内核程序，并在它退出后重新拉起
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	// 替换后的内核运行满这个时长才算可用
	trialTime time.Duration
	// 发出 SIGTERM 后等待退出的时长，超过则强制结束
	stopTimeout time.Duration
	// wait 等待 d 或 ctx 结束；测试中替换以跳过真实等待
	wait func(ctx context.Context, d time.Duration)

	mu sync.Mutex
	// 运行中的内核，没有运行时为 nil
	process *os.Process
	// 中断当前这一轮运行或等待
	interrupt context.CancelFunc
	// 试用中的新程序退出时收到通知
	trial chan error
}

// New 守护 binDir 下的 x-ui-<core>，内核的数据放在 configDir/<core>
func New(core proxy.Core, binDir, configDir string, cfg config.Config) *Supervisor {
	s := &Supervisor{
		core:        core,
		path:        filepath.Join(binDir, "x-ui-"+string(core)),
		backoff:     report.Backoff{Min: time.Second, Max: time.Minute},
		trialTime:   stableAfter,
		stopTimeout: stopTimeout,
		wait: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		},
	}
	s.adopt()
	// 通过环境变量传令牌，命令行参数会出现在 ps 中
	s.env = append(os.Environ(),
		"XUI_PANEL_URL="+cfg.PanelURL,
		"XUI_TOKEN="+cfg.Token,
		"XUI_DATA_DIR="+filepath.Join(configDir, string(core)),
	)
	return s
}

// Run 让内核一直运行，直到 ctx 结束；返回时内核已退出
func (s *Supervisor) Run(ctx context.Context) {
	for ctx.Err() == nil {
		runCtx, trial := s.begin(ctx)
		started := time.Now()
		err := s.runOnce(runCtx)
		if ctx.Err() != nil {
			return
		}
		if runCtx.Err() != nil {
			// 程序已被 Install 替换，立即用新的启动
			s.backoff.Reset()
			continue
		}
		if trial != nil {
			select {
			case trial <- err:
			default:
			}
		}
		if time.Since(started) >= stableAfter {
			s.backoff.Reset()
		}
		d := s.backoff.Next()
		log.Printf("内核 %s 已退出，%v 后重新启动: %v", s.core, d, err)
		s.wait(runCtx, d)
	}
}

// begin 开始一轮运行：替换程序会取消返回的 ctx；返回的 trial 不为 nil 时，这一轮运行的是试用中的程序
func (s *Supervisor) begin(ctx context.Context) (context.Context, chan error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.interrupt != nil {
		s.interrupt()
	}
	ctx, s.interrupt = context.WithCancel(ctx)
	return ctx, s.trial
}

// Install 用 src 替换内核程序并重启内核，src 须与内核程序在同一个文件系统。
// 新内核在 trialTime 内退出时换回旧的并返回错误；没有旧的可换时保留新的
func (s *Supervisor) Install(ctx context.Context, src string) error {
	old := s.path + ".old"
	if err := os.Remove(old); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	trial := make(chan error, 1)
	err := s.replace(trial, func() error {
		// 硬链接保留旧程序，path 始终存在，中途断电也不会缺文件
		if err := os.Link(s.path, old); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return os.Rename(src, s.path)
	})
	if err != nil {
		return err
	}
	defer os.Remove(old)

	timer := time.NewTimer(s.trialTime)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	case err = <-trial:
		err = fmt.Errorf("新的内核 %s 启动后退出: %v", s.core, err)
	}
	if _, statErr := os.Stat(old); errors.Is(statErr, fs.ErrNotExist) {
		return err
	}
	return errors.Join(err, s.replace(nil, func() error { return os.Rename(old, s.path) }))
}

// replace 执行 swap 替换程序文件，成功后中断当前这一轮，让内核用新文件启动
func (s *Supervisor) replace(trial chan error, swap func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := swap(); err != nil {
		return err
	}
	s.trial = trial
	if s.interrupt != nil {
		s.interrupt()
	}
	return nil
}

// Version 返回磁盘上内核程序的版本，程序不存在时返回空串
func (s *Supervisor) Version(ctx context.Context) (string, error) {
	if _, err := os.Stat(s.path); errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	return BinaryVersion(ctx, s.path)
}

// Path 是内核程序的路径
func (s *Supervisor) Path() string {
	return s.path
}

// BinaryVersion 运行 path -version 取得程序版本，同时确认它能在本机运行
func BinaryVersion(ctx context.Context, path string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "-version").Output()
	if err != nil {
		return "", fmt.Errorf("运行 %s -version: %w", path, err)
	}
	return strings.TrimSpace(string(out)), nil
}

// runOnce 启动内核（或接管已在运行的）并等它退出；ctx 结束时先发 SIGTERM，超时后强制结束
func (s *Supervisor) runOnce(ctx context.Context) error {
	p, err := s.start(ctx)
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() {
		st, err := p.Wait()
		if err == nil && !st.Success() {
			err = errors.New(st.String())
		}
		done <- err
	}()
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = p.Signal(syscall.SIGTERM)
		select {
		case err = <-done:
		case <-time.After(s.stopTimeout):
			_ = p.Kill()
			err = <-done
		}
	}
	s.mu.Lock()
	s.process = nil
	s.mu.Unlock()
	return err
}

// start 返回接管的内核，没有时启动新的。整个过程持有锁，Handoff 才不会漏掉刚启动的进程
func (s *Supervisor) start(ctx context.Context) (*os.Process, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// 接管的内核即使 ctx 已结束也要返回，由 runOnce 停止
	if s.process != nil {
		return s.process, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	cmd := exec.Command(s.path)
	cmd.Env = s.env
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s.process = cmd.Process
	return s.process, nil
}

// Handoff 用于服务端重新执行自身之前：返回一个环境变量，新的服务端据此接管运行中的内核，
// 内核不需要重启；内核没有运行时返回空串。调用后不再启动内核，调用方必须随即重新执行自身或退出
func (s *Supervisor) Handoff() string {
	s.mu.Lock()
	if s.process == nil {
		return ""
	}
	return s.handoffEnv() + "=" + strconv.Itoa(s.process.Pid)
}

func (s *Supervisor) handoffEnv() string {
	return "XUI_HANDOFF_" + string(s.core)
}

// adopt 接管上一个服务端交来的内核。重新执行后它仍是本进程的子进程；
// 已经退出，或进程号已不属于本进程的子进程时不接管，之后照常启动新的
func (s *Supervisor) adopt() {
	v := os.Getenv(s.handoffEnv())
	os.Unsetenv(s.handoffEnv())
	pid, err := strconv.Atoi(v)
	if err != nil || pid <= 0 {
		return
	}
	var ws syscall.WaitStatus
	if got, err := syscall.Wait4(pid, &ws, syscall.WNOHANG, nil); err != nil || got != 0 {
		return
	}
	if s.process, err = os.FindProcess(pid); err == nil {
		log.Printf("接管运行中的内核 %s", s.core)
	}
}
