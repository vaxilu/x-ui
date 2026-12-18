package supervisor

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"x-ui/proxy"
	"x-ui/server/config"
)

// 测试程序自己充当内核：FAKE_CORE 决定它的行为
func TestMain(m *testing.M) {
	dir := os.Getenv("XUI_DATA_DIR")
	mark := func(name string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
			panic(err)
		}
	}
	switch os.Getenv("FAKE_CORE") {
	case "":
		os.Exit(m.Run())
	case "crash":
		os.Exit(3)
	case "graceful":
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGTERM)
		mark("ready")
		<-ch
		mark("cleaned")
	case "stubborn":
		signal.Ignore(syscall.SIGTERM)
		mark("ready")
		select {}
	}
}

func newTest(t *testing.T, mode string) (*Supervisor, string) {
	t.Helper()
	t.Setenv("FAKE_CORE", mode)
	bin, conf := t.TempDir(), t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, filepath.Join(bin, "x-ui-xray")); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(conf, "xray")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	return New(proxy.Xray, bin, conf, config.Config{PanelURL: "http://p", Token: "secret"}), data
}

func TestRestartsWithBackoff(t *testing.T) {
	s, _ := newTest(t, "crash")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var waits []time.Duration
	s.wait = func(_ context.Context, d time.Duration) {
		if waits = append(waits, d); len(waits) == 3 {
			cancel()
		}
	}
	s.Run(ctx)
	if want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}; !slices.Equal(waits, want) {
		t.Fatalf("重启间隔 %v，应为 %v", waits, want)
	}
}

func TestMissingBinaryKeepsRetrying(t *testing.T) {
	s, _ := newTest(t, "crash")
	s.path += "-missing"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	n := 0
	s.wait = func(context.Context, time.Duration) {
		if n++; n == 2 {
			cancel()
		}
	}
	s.Run(ctx)
	if n != 2 {
		t.Fatalf("内核程序缺失时应继续重试，实际 %d 次", n)
	}
}

func TestStop(t *testing.T) {
	for mode, cleaned := range map[string]bool{"graceful": true, "stubborn": false} {
		t.Run(mode, func(t *testing.T) {
			s, data := newTest(t, mode)
			s.stopTimeout = 300 * time.Millisecond
			for _, v := range s.env {
				if strings.HasPrefix(v, "XUI_") && strings.HasSuffix(v, "=") {
					t.Fatalf("环境变量为空: %s", v)
				}
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan struct{})
			go func() { s.Run(ctx); close(done) }()
			var pid int
			for end := time.Now().Add(10 * time.Second); pid == 0; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("内核没有启动")
				}
				b, _ := os.ReadFile(filepath.Join(data, "ready"))
				pid, _ = strconv.Atoi(string(b))
			}
			cancel()
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("没有在期限内停止")
			}
			if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Fatalf("内核进程仍在: %v", err)
			}
			if _, err := os.Stat(filepath.Join(data, "cleaned")); (err == nil) != cleaned {
				t.Fatalf("是否正常清理应为 %v: %v", cleaned, err)
			}
		})
	}
}
