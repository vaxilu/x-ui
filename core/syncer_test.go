package core

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"x-ui/proxy"
)

type fakeEngine struct {
	applied []proxy.NodeConfig
	fail    map[uint]error
}

func (e *fakeEngine) Apply(cfg proxy.NodeConfig) map[uint]error {
	e.applied = append(e.applied, cfg)
	return e.fail
}
func (e *fakeEngine) Close() error { return nil }

// panel 按顺序用 replies 应答，并记录收到的请求
type panel struct {
	*httptest.Server
	got     []proxy.SyncRequest
	replies []reply
}

type reply struct {
	status int
	data   proxy.SyncResponse
}

func newPanel(t *testing.T, replies ...reply) *panel {
	p := &panel{replies: replies}
	p.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/server/cores/xray/sync" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("请求不对: %s %s %v", r.Method, r.URL.Path, r.Header)
		}
		var req proxy.SyncRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		rep := p.replies[len(p.got)]
		p.got = append(p.got, req)
		w.WriteHeader(rep.status)
		_ = json.NewEncoder(w).Encode(map[string]any{"msg": "x", "data": rep.data})
	}))
	t.Cleanup(p.Close)
	return p
}

func newTestSyncer(t *testing.T, url string) (*syncer, *fakeEngine) {
	e := &fakeEngine{}
	return newSyncer(newClient(url, "tok", proxy.Xray), e, NewLimiter(), "v", filepath.Join(t.TempDir(), "config.json")), e
}

var (
	userA  = proxy.NodeUser{ID: 1, UUID: "a"}
	config = proxy.NodeConfig{Inbounds: []proxy.NodeInbound{{ID: 12}}, Users: []proxy.NodeUser{userA}}
)

func same(rev string) reply { return reply{200, proxy.SyncResponse{Revision: rev}} }

func TestTrafficResend(t *testing.T) {
	p := newPanel(t, reply{200, proxy.SyncResponse{Revision: "r1", Config: &config}}, reply{status: 502}, same("r1"), same("r1"), reply{status: 400}, same("r1"))
	s, _ := newTestSyncer(t, p.URL)
	ctx := context.Background()
	send := func(n int) {
		t.Helper()
		if n > 0 {
			sess := accept(t, s.limiter, userA, "1.1.1.1", func() {})
			if err := sess.Up(ctx, n); err != nil {
				t.Fatal(err)
			}
			sess.Close()
		}
		_ = s.sync(ctx)
	}
	send(0)
	send(10)
	send(3) // 重发上一批，新的 3 字节留到下一批
	send(0)
	send(5) // 400，丢弃
	send(0)

	up := func(i int) int64 {
		if len(p.got[i].Traffic) == 0 {
			return 0
		}
		return p.got[i].Traffic[0].Up
	}
	for i, want := range []int64{0, 10, 10, 3, 5, 0} {
		if up(i) != want || (want == 0) != (p.got[i].Batch == "") {
			t.Errorf("第 %d 次上报流量 %d（批次 %q），应为 %d", i+1, up(i), p.got[i].Batch, want)
		}
	}
	if p.got[1].Batch != p.got[2].Batch || p.got[2].Batch == p.got[3].Batch {
		t.Error("重发时批次不变，新的一批要换编号")
	}
	if p.got[0].Revision != "" || p.got[1].Revision != "r1" || len(p.got[1].Online) != 1 {
		t.Errorf("版本或在线 IP 不对: %+v", p.got[:2])
	}
}

func TestFlushResendsThenReportsRest(t *testing.T) {
	p := newPanel(t, reply{status: 500}, same("r"), same("r"))
	s, _ := newTestSyncer(t, p.URL)
	s.limiter.Update(config.Users)
	sess := accept(t, s.limiter, userA, "1.1.1.1", func() {})
	_ = sess.Up(context.Background(), 10)
	_ = s.sync(context.Background())
	_ = sess.Up(context.Background(), 3)
	if err := s.flush(); err != nil {
		t.Fatal(err)
	}
	if len(p.got) != 3 || p.got[1].Traffic[0].Up != 10 || p.got[2].Traffic[0].Up != 3 || p.got[2].Online != nil {
		t.Fatalf("退出前应先重发 10 字节，再报 3 字节，且不再占用在线 IP: %+v", p.got)
	}
}

func TestCacheAndUnauthorized(t *testing.T) {
	p := newPanel(t, reply{200, proxy.SyncResponse{Revision: "r1", Config: &config}})
	s, _ := newTestSyncer(t, p.URL)
	if err := s.sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(s.cachePath); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("应写入仅自己可读的缓存: %v %v", st, err)
	}

	// 面板先不可用，再报令牌失效
	p2 := newPanel(t, reply{status: 503}, reply{status: 401}, reply{status: 401})
	s2, e2 := newTestSyncer(t, p2.URL)
	s2.cachePath = s.cachePath
	var waits []time.Duration
	ctx, cancel := context.WithCancel(context.Background())
	s2.sleep = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		switch len(waits) {
		case 1:
			if len(e2.applied) != 1 || len(e2.applied[0].Inbounds) != 1 {
				t.Errorf("面板不可用时应按缓存运行: %+v", e2.applied)
			}
			accept(t, s2.limiter, userA, "1.1.1.1", func() {})
		case 3:
			cancel()
		}
		return ctx.Err()
	}
	s2.run(ctx)
	if p2.got[0].Revision != "r1" || p2.got[2].Revision != "" {
		t.Errorf("上报的版本不对: %q %q", p2.got[0].Revision, p2.got[2].Revision)
	}
	if len(e2.applied) != 2 || len(e2.applied[1].Inbounds) != 0 {
		t.Errorf("令牌失效后应停止全部入站一次: %+v", e2.applied)
	}
	if _, err := s2.limiter.Accept(userA.Key(), ip("1.1.1.1"), nil); !errors.Is(err, ErrUnknownUser) {
		t.Errorf("令牌失效后应拒绝用户: %v", err)
	}
	if _, err := os.Stat(s.cachePath); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("令牌失效后应删除缓存: %v", err)
	}
}

func TestRetryFailedInbounds(t *testing.T) {
	p := newPanel(t, reply{200, proxy.SyncResponse{Revision: "r1", Config: &config}}, same("r1"), same("r1"))
	s, e := newTestSyncer(t, p.URL)
	e.fail = map[uint]error{12: errors.New("端口 443 已被占用")}
	_ = s.sync(context.Background())
	e.fail = nil
	_ = s.sync(context.Background())
	_ = s.sync(context.Background())
	if len(e.applied) != 2 {
		t.Fatalf("有失败的入站时应重试，恢复后不再重复应用，共应用 %d 次", len(e.applied))
	}
	if got := p.got[1].Errors; len(got) != 1 || got[0].InboundID != 12 || len(p.got[2].Errors) != 0 {
		t.Fatalf("失败原因应在下次上报，恢复后清空: %v %v", got, p.got[2].Errors)
	}
}

func TestNextBackoff(t *testing.T) {
	s, _ := newTestSyncer(t, "")
	netErr := errors.New("x")
	for i, c := range []struct {
		err  error
		want time.Duration
	}{
		{netErr, 5 * time.Second}, {netErr, 10 * time.Second}, {netErr, 20 * time.Second}, {netErr, 40 * time.Second}, {netErr, time.Minute}, {netErr, time.Minute},
		{nil, syncInterval},
		{errUnauthorized, 30 * time.Second}, {errUnauthorized, time.Minute}, {errBadRequest, syncInterval}, {netErr, 5 * time.Second},
	} {
		if got := s.next(c.err); got != c.want {
			t.Fatalf("第 %d 次等待 %v，应为 %v", i+1, got, c.want)
		}
	}
}
