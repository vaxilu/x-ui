package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"x-ui/proxy"
	"x-ui/server/config"
	"x-ui/server/supervisor"
)

// 版本号决定假程序的行为：含 crash 的启动后立即退出，含 wrong 的报告错误的版本
func script(version string) string {
	body, shown := "exec sleep 60", version
	if strings.Contains(version, "crash") {
		body = "exit 3"
	}
	if strings.Contains(version, "wrong") {
		shown = "0"
	}
	return fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = -version ]; then echo %s; exit; fi\n%s\n", shown, body)
}

type fixture struct {
	*Updater
	dir       string
	downloads atomic.Int32
	delayed   atomic.Int32
}

// installed 为空表示还没有安装内核
func newFixture(t *testing.T, version, installed string) *fixture {
	f := &fixture{dir: t.TempDir()}
	mux := http.NewServeMux()
	// 版本含 missing 时返回 404
	mux.HandleFunc("/{repo}/releases/download/{version}/{file}", func(w http.ResponseWriter, r *http.Request) {
		f.downloads.Add(1)
		repo, version := r.PathValue("repo"), r.PathValue("version")
		name, ok := map[string]string{"x-ui": "x-ui-server", "x-ui-xray": "x-ui-xray"}[repo]
		if !ok || r.PathValue("file") != name+"-linux-"+runtime.GOARCH+".tar.gz" || strings.Contains(version, "missing") {
			http.NotFound(w, r)
			return
		}
		gz := gzip.NewWriter(w)
		tw := tar.NewWriter(gz)
		b := script(version)
		_ = tw.WriteHeader(&tar.Header{Name: name + "/" + name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(b))})
		_, _ = tw.Write([]byte(b))
		_ = tw.Close()
		_ = gz.Close()
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	write := func(name, version string) string {
		p := filepath.Join(f.dir, name)
		if err := os.WriteFile(p, []byte(script(version)), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	exe := write("x-ui-server", version)
	if installed != "" {
		write("x-ui-xray", installed)
	}
	s := supervisor.New(proxy.Xray, f.dir, f.dir, config.Config{PanelURL: "http://p", Token: "t"})
	f.Updater = New(version, exe, map[proxy.Core]*supervisor.Supervisor{proxy.Xray: s})
	f.owner = srv.URL
	f.delay = func() time.Duration { f.delayed.Add(1); return 0 }

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return f
}

func (f *fixture) content(name string) string {
	b, _ := os.ReadFile(filepath.Join(f.dir, name))
	return string(b)
}

func target(server, core string) proxy.ReportResponse {
	return proxy.ReportResponse{Version: server, Cores: map[proxy.Core]string{proxy.Xray: core}}
}

func TestUpdateCoreOnly(t *testing.T) {
	for name, c := range map[string]struct {
		installed, want string
		delayed         int32
	}{
		"升级":   {"1.0", "1.1", 1},
		"降级":   {"1.1", "1.0", 1},
		"首次安装": {"", "1.0", 0},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, "1.0", c.installed)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan bool, 1)
			go func() { done <- f.Run(ctx) }()
			f.SetTarget(target("1.0", c.want))
			for end := time.Now().Add(10 * time.Second); f.content("x-ui-xray") != script(c.want); time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("没有换上指定的内核")
				}
			}
			cancel()
			if <-done {
				t.Fatal("只更新内核时服务端不应重启")
			}
			if f.delayed.Load() != c.delayed || f.downloads.Load() != 1 {
				t.Fatalf("随机等待 %d 次、下载 %d 次", f.delayed.Load(), f.downloads.Load())
			}
		})
	}
}

func TestNothingToUpdate(t *testing.T) {
	for name, r := range map[string]proxy.ReportResponse{
		"版本相同":       target("1.0", "1.1"),
		"没有指定内核":     {Version: "1.0"},
		"面板是开发构建":    target(DevVersion, "1.1"),
		"旧面板不返回版本":   {},
		"版本号能改变下载路径": target("../../evil/x", "1/../2"),
	} {
		f := newFixture(t, "1.0", "1.1")
		f.SetTarget(r)
		if replaced, err := f.check(context.Background()); replaced || err != nil || f.Failed() || f.downloads.Load() != 0 || f.delayed.Load() != 0 {
			t.Errorf("%s: 不应有动作: %v %v", name, replaced, err)
		}
	}
	f := New(DevVersion, "", nil)
	if f.SetTarget(target("1.0", "1.0")); len(f.changed) != 0 {
		t.Error("开发构建的服务端不应更新")
	}
}

func TestCrashingCoreIsRolledBackOnce(t *testing.T) {
	f := newFixture(t, "1.0", "1.0")
	f.SetTarget(target("1.0", "1.1-crash"))
	// 第二次检查时不应再下载
	for range 2 {
		if replaced, err := f.check(context.Background()); replaced || err != nil || !f.Failed() || f.downloads.Load() != 1 {
			t.Fatalf("应标记失败且不重试: %v %v，下载 %d 次", replaced, err, f.downloads.Load())
		}
		if f.content("x-ui-xray") != script("1.0") {
			t.Fatal("应换回旧内核")
		}
	}
	f.SetTarget(target("1.0", "1.0"))
	if _, err := f.check(context.Background()); err != nil || f.Failed() {
		t.Fatalf("改回能用的版本后应清除失败: %v", err)
	}
}

func TestUpdateServer(t *testing.T) {
	f := newFixture(t, "1.0", "1.0")
	f.SetTarget(target("1.1", "1.1"))
	if replaced, err := f.check(context.Background()); !replaced || err != nil {
		t.Fatalf("替换服务端后应要求重新执行: %v", err)
	}
	if f.content("x-ui-server") != script("1.1") || f.content("x-ui-xray") != script("1.0") {
		t.Fatal("应先只替换服务端，内核由新的服务端更新")
	}
}

func TestBadDownloadKeepsCurrent(t *testing.T) {
	for _, version := range []string{"1.1-missing", "1.1-wrong"} {
		t.Run(version, func(t *testing.T) {
			f := newFixture(t, "1.0", "1.0")
			f.SetTarget(target(version, version))
			replaced, err := f.check(context.Background())
			if replaced || err == nil || !f.Failed() || f.delayed.Load() != 1 {
				t.Fatalf("应报告失败并稍后重试: %v %v", replaced, err)
			}
			if f.content("x-ui-server") != script("1.0") || f.content("x-ui-xray") != script("1.0") {
				t.Fatal("下载失败时不应替换程序")
			}
			if left, _ := filepath.Glob(filepath.Join(f.dir, "*.new")); len(left) > 0 {
				t.Fatalf("留下了临时文件: %v", left)
			}
		})
	}
}
