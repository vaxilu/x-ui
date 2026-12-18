package report

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"x-ui/server/panel"
)

const token = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestRunWaits(t *testing.T) {
	statuses := []int{200, 400, 401, 401, 401, 500, 500, 200, 502, 401}
	want := []time.Duration{
		interval,         // 200 正常周期
		interval,         // 400 不退避
		30 * time.Second, // 401 退避从 30 秒起翻倍
		time.Minute,
		2 * time.Minute,
		5 * time.Second, // 5xx 退避从 5 秒起翻倍
		10 * time.Second,
		interval, // 成功后复位
		5 * time.Second,
		30 * time.Second,
	}

	var calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.URL.Path != "/api/server/report" ||
			req.Header.Get("Authorization") != "Bearer "+token ||
			req.Header.Get("Content-Type") != "application/json" {
			t.Errorf("请求不对: %s %s %v", req.Method, req.URL.Path, req.Header)
		}
		var body panel.Report
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil || body.ServerVersion != "test" || body.System.MemTotal == 0 {
			t.Errorf("请求体不对: %+v %v", body, err)
		}
		w.WriteHeader(statuses[calls])
		w.Write([]byte(`{"msg":"x","data":null}`))
		calls++
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := New(panel.New(srv.URL, token), "test")
	var got []time.Duration
	r.sleep = func(_ context.Context, d time.Duration) error {
		got = append(got, d)
		if len(got) == len(statuses) {
			cancel()
			return context.Canceled
		}
		return nil
	}
	r.Run(ctx)

	if len(got) != len(want) {
		t.Fatalf("等待了 %d 次，应为 %d 次: %v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 次上报（状态码 %d）后等待 %v，应为 %v", i+1, statuses[i], got[i], want[i])
		}
	}
}

func TestRunNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := New(panel.New(srv.URL, token), "test")
	var got []time.Duration
	r.sleep = func(_ context.Context, d time.Duration) error {
		got = append(got, d)
		if len(got) == 2 {
			cancel()
			return context.Canceled
		}
		return nil
	}
	r.Run(ctx)
	if len(got) != 2 || got[0] != 5*time.Second || got[1] != 10*time.Second {
		t.Fatalf("网络错误应按 5 秒起翻倍退避，实际 %v", got)
	}
}
