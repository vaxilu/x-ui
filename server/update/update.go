// Package update 把节点服务端和内核换成面板要求的版本
package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"math/rand/v2"
	"net/http"
	"os"
	"path"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"x-ui/proxy"
	"x-ui/server/report"
	"x-ui/server/supervisor"
)

// DevVersion 是没有指定版本的开发构建，不参与自动更新
const DevVersion = "dev"

const (
	// 服务端在仓库 x-ui 发布，内核在 x-ui-<内核名> 发布
	owner = "https://github.com/vaxilu"
	// 更新前随机等待，避免全部节点同时断线
	maxDelay = time.Minute
	// 程序解压后的大小上限
	maxBinary = 200 << 20
)

type Updater struct {
	version string
	exe     string
	cores   map[proxy.Core]*supervisor.Supervisor
	owner   string
	http    *http.Client
	backoff report.Backoff
	// 随机等待的时长；测试中替换
	delay func() time.Duration

	mu sync.Mutex
	// 面板最近一次答复
	target proxy.ReportResponse
	// target 有变化时收到通知
	changed chan struct{}
	failed  atomic.Bool
	// 换上后无法稳定运行的内核版本。再试会反复断线，所以在面板的要求变化或服务端重启前不再换上
	bad map[proxy.Core]string
}

// New 的 exe 是服务端程序自身的路径，version 是它的版本
func New(version, exe string, cores map[proxy.Core]*supervisor.Supervisor) *Updater {
	return &Updater{
		version: version,
		exe:     exe,
		cores:   cores,
		owner:   owner,
		http:    &http.Client{Timeout: 10 * time.Minute},
		backoff: report.Backoff{Min: time.Minute, Max: time.Hour},
		delay:   func() time.Duration { return rand.N(maxDelay) },
		changed: make(chan struct{}, 1),
		bad:     make(map[proxy.Core]string),
	}
}

// SetTarget 设置面板要求的版本。开发构建的服务端不更新任何程序
func (u *Updater) SetTarget(r proxy.ReportResponse) {
	if u.version == DevVersion {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if r.Version == u.target.Version && maps.Equal(r.Cores, u.target.Cores) {
		return
	}
	u.target = r
	select {
	case u.changed <- struct{}{}:
	default:
	}
}

// Failed 报告最近一次更新服务端或内核是否失败
func (u *Updater) Failed() bool {
	return u.failed.Load()
}

// Run 在面板要求的版本变化时更新程序，直到 ctx 结束。
// 服务端程序已被替换时返回 true，调用方应重新执行自身
func (u *Updater) Run(ctx context.Context) bool {
	var retry <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return false
		case <-u.changed:
			u.backoff.Reset()
			clear(u.bad)
		case <-retry:
		}
		retry = nil
		replaced, err := u.check(ctx)
		if replaced {
			return true
		}
		if err != nil && ctx.Err() == nil {
			d := u.backoff.Next()
			log.Printf("更新失败，%v 后重试: %v", d, err)
			retry = time.After(d)
		}
	}
}

// check 检查并更新一次，返回服务端是否已被替换；返回的错误值得重试
func (u *Updater) check(ctx context.Context) (bool, error) {
	u.mu.Lock()
	target := u.target
	u.mu.Unlock()

	// 换掉运行中的程序前只等待一次；首次安装内核时没有代理在运行，不需要等待
	waited := false
	wait := func() error {
		if waited {
			return nil
		}
		waited = true
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(u.delay()):
			return nil
		}
	}

	var errs []error
	failed := false
	// 面板是开发构建时没有对应的发布版本
	if v := target.Version; v != u.version && v != DevVersion && proxy.ValidVersion(v) {
		err := wait()
		if err == nil {
			err = u.replaceServer(ctx, v)
		}
		if err == nil {
			log.Printf("服务端由 %s 换成 %s，重新启动", u.version, v)
			return true, nil
		}
		failed = true
		errs = append(errs, fmt.Errorf("服务端 %s: %w", v, err))
	}
	// 按固定顺序逐个处理，不同时中断多个内核
	for _, core := range proxy.Cores {
		s, want := u.cores[core], target.Cores[core]
		if s == nil || !proxy.ValidVersion(want) {
			continue
		}
		if u.bad[core] == want {
			failed = true
			continue
		}
		// 现有程序无法运行时按没有安装处理
		current, _ := s.Version(ctx)
		if current == want {
			continue
		}
		if current != "" {
			if err := wait(); err != nil {
				return false, err
			}
		}
		if err := u.replaceCore(ctx, core, s, want); err != nil {
			failed = true
			errs = append(errs, fmt.Errorf("内核 %s %s: %w", core, want, err))
		}
		failed = failed || u.bad[core] == want
	}
	if ctx.Err() == nil {
		u.failed.Store(failed)
	}
	return false, errors.Join(errs...)
}

func (u *Updater) replaceServer(ctx context.Context, version string) error {
	file, err := u.download(ctx, "x-ui", "x-ui-server", version, u.exe)
	if err != nil {
		return err
	}
	return os.Rename(file, u.exe)
}

// replaceCore 换上内核的指定版本，换上后无法运行的记入 bad
func (u *Updater) replaceCore(ctx context.Context, core proxy.Core, s *supervisor.Supervisor, version string) error {
	name := "x-ui-" + string(core)
	file, err := u.download(ctx, name, name, version, s.Path())
	if err != nil {
		return err
	}
	log.Printf("换上内核 %s %s", core, version)
	if err := s.Install(ctx, file); err != nil && ctx.Err() == nil {
		log.Printf("内核 %s %s 无法使用，不再重试: %v", core, version, err)
		u.bad[core] = version
	}
	return nil
}

// download 从 repo 下载程序 name 的指定版本，放在 dst 旁边并确认能运行，返回文件路径
func (u *Updater) download(ctx context.Context, repo, name, version, dst string) (string, error) {
	url := fmt.Sprintf("%s/%s/releases/download/%s/%s-linux-%s.tar.gz", u.owner, repo, version, name, runtime.GOARCH)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := u.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载 %s: %s", url, resp.Status)
	}
	file := dst + ".new"
	if err := u.extract(resp.Body, name, file); err != nil {
		os.Remove(file)
		return "", fmt.Errorf("解压 %s: %w", url, err)
	}
	got, err := supervisor.BinaryVersion(ctx, file)
	if err == nil && got != version {
		err = fmt.Errorf("版本是 %q，应为 %q", got, version)
	}
	if err != nil {
		os.Remove(file)
		return "", err
	}
	return file, nil
}

// extract 从 tar.gz 中取出名为 name 的文件写到 dst
func (u *Updater) extract(r io.Reader, name, dst string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("没有 %s", name)
		}
		if err != nil {
			return err
		}
		if h.Typeflag != tar.TypeReg || path.Base(h.Name) != name {
			continue
		}
		if h.Size > maxBinary {
			return fmt.Errorf("%s 过大", name)
		}
		f, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		if err == nil {
			// 替换后断电时不留下不完整的程序
			err = f.Sync()
		}
		return errors.Join(err, f.Close())
	}
}
