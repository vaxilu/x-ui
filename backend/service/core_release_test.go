package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

func TestCoreVersions(t *testing.T) {
	latest, list, calls := "", "", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		body := list
		if r.URL.Path == "/releases/latest" {
			body = latest
		}
		if body == "" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	now := time.Now()
	s := NewCoreReleaseService(srv.URL+"/releases", func() time.Time { return now })
	get := func() (CoreVersions, error) { return s.Versions(context.Background()) }

	if _, err := get(); err == nil {
		t.Fatal("还没有发布过时应报错")
	}
	// 撤回到 1.0.0 后，最新版不是列表里的第一个；不合法的标签不能选
	latest, list = `{"tag_name":"1.0.0"}`, `[{"tag_name":"1.1.0"},{"tag_name":"a/b"},{"tag_name":"1.0.0"}]`
	v, err := get()
	if err != nil || v.Latest != "1.0.0" || !slices.Equal(v.Versions, []string{"1.1.0", "1.0.0"}) {
		t.Fatalf("上次失败的结果不应缓存，实际 %+v %v", v, err)
	}
	// 最新版早于最近的 30 个时也要能选
	latest = `{"tag_name":"0.9.0"}`
	n := calls
	if v, _ := get(); v.Latest != "1.0.0" || calls != n {
		t.Fatalf("缓存期内不应再请求，实际 %+v", v)
	}
	now = now.Add(coreReleaseCache)
	if v, _ := get(); v.Latest != "0.9.0" || !slices.Contains(v.Versions, "0.9.0") {
		t.Fatalf("缓存过期后应重新查询，实际 %+v", v)
	}
}
