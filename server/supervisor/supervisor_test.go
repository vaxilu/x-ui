package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
	if stage := os.Getenv("FAKE_SERVER"); stage != "" && filepath.Base(os.Args[0]) != "x-ui-xray" {
		fakeServer(stage)
		return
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

// fakeServer 充当服务端：old 启动内核后重新执行自身成为 new，new 接管内核后停止它
func fakeServer(stage string) {
	bin, conf := os.Getenv("FAKE_BIN"), os.Getenv("FAKE_CONF")
	s := New(proxy.Xray, bin, conf, config.Config{PanelURL: "http://p", Token: "secret"})
	switch stage {
	case "old":
		go s.Run(context.Background())
		for {
			if b, _ := os.ReadFile(filepath.Join(conf, "xray", "ready")); len(b) > 0 {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		os.Setenv("FAKE_SERVER", "new")
		panic(syscall.Exec(os.Args[0], os.Args, append(os.Environ(), s.Handoff())))
	case "new":
		if s.process == nil || os.Getenv(s.handoffEnv()) != "" {
			panic("没有接管内核")
		}
		fmt.Println(s.process.Pid)
		// 刚接管就收到停止信号时也要停掉内核
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_ = s.runOnce(ctx)
	}
}

func TestHandoff(t *testing.T) {
	s, data := newTest(t, "graceful")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe)
	cmd.Env = append(os.Environ(), "FAKE_SERVER=old", "FAKE_BIN="+filepath.Dir(s.path), "FAKE_CONF="+filepath.Dir(data))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	started, _ := os.ReadFile(filepath.Join(data, "ready"))
	cleaned, _ := os.ReadFile(filepath.Join(data, "cleaned"))
	if len(started) == 0 || !strings.Contains(string(out), string(started)) || string(cleaned) != string(started) {
		t.Fatalf("应一直是同一个内核并由新服务端正常停止：启动 %s，停止 %s，输出 %s", started, cleaned, out)
	}
}

// 交接期间内核已退出，或进程号属于别的进程时，应照常启动新的内核
func TestAdoptIgnoresForeignProcess(t *testing.T) {
	for _, pid := range []string{"", "x", "-1", strconv.Itoa(os.Getppid())} {
		t.Setenv("XUI_HANDOFF_xray", pid)
		if s, _ := newTest(t, "graceful"); s.process != nil {
			t.Errorf("不应接管 %q", pid)
		}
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

// install 写出一个版本为 version 的假内核并安装；body 是启动后执行的 shell 命令
func install(t *testing.T, ctx context.Context, s *Supervisor, version, body string) error {
	t.Helper()
	src := s.path + ".new"
	script := "#!/bin/sh\nif [ \"$1\" = -version ]; then echo " + version + "; exit; fi\necho " + version + " >>\"$XUI_DATA_DIR/started\"\n" + body + "\n"
	if err := os.WriteFile(src, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return s.Install(ctx, src)
}

func TestInstall(t *testing.T) {
	s, data := newTest(t, "crash")
	if err := os.Remove(s.path); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	const serve = "exec sleep 60"
	for _, step := range []struct {
		version, body, want string
		ok                  bool
	}{
		{"1.0", "exit 3", "1.0", false}, // 没有旧的可换
		{"1.1", serve, "1.1", true},
		{"1.2", "exit 3", "1.1", false}, // 换回 1.1
		{"1.0", serve, "1.0", true},     // 降级
	} {
		// 系统首次执行新文件可能较慢，预期会退出的要等足时间
		s.trialTime = time.Minute
		if step.ok {
			s.trialTime = 100 * time.Millisecond
		}
		if err := install(t, ctx, s, step.version, step.body); (err == nil) != step.ok {
			t.Fatalf("安装 %s: %v", step.version, err)
		}
		if v, err := s.Version(ctx); v != step.want || err != nil {
			t.Fatalf("安装 %s 后磁盘上是 %q，应为 %s: %v", step.version, v, step.want, err)
		}
		if _, err := os.Stat(s.path + ".old"); err == nil {
			t.Fatalf("安装 %s 后留下了旧程序", step.version)
		}
		// 最后启动的应是磁盘上的版本
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
			b, _ := os.ReadFile(filepath.Join(data, "started"))
			if f := strings.Fields(string(b)); len(f) > 0 && f[len(f)-1] == step.want {
				break
			}
			if time.Now().After(end) {
				t.Fatalf("安装 %s 后 %s 没有运行: %s", step.version, step.want, b)
			}
		}
	}
}
