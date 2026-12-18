package router

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

type subResp struct {
	Token string `json:"token"`
}

func TestSubscription(t *testing.T) {
	var logs bytes.Buffer
	old := gin.DefaultWriter
	gin.DefaultWriter = &logs
	t.Cleanup(func() { gin.DefaultWriter = old })

	r, password := newTestRouter(t)
	h := login(t, r, password)
	post := func(path, body string) uint {
		t.Helper()
		w := do(r, "POST", path, body, h)
		if w.Code != http.StatusOK {
			t.Fatalf("POST %s: %d %s", path, w.Code, w.Body)
		}
		return decode[struct {
			ID uint `json:"id"`
		}](t, w.Body.Bytes()).ID
	}
	group := post("/api/groups", `{"name":"g"}`)
	limited := post("/api/plans", `{"name":"限量","group_ids":[`+itoa(group)+`],"traffic_limit":1000}`)
	unlimited := post("/api/plans", `{"name":"不限","group_ids":[`+itoa(group)+`]}`)
	post("/api/nodes", `{"name":"n","address":"x","group_ids":[`+itoa(group)+`],"inbounds":[`+inboundBody("8443", true)+`]}`)
	a := post("/api/users", `{"username":"a","role":"user","enabled":true,"plan_id":`+itoa(limited)+`,"expire_at":"2100-01-01T00:00:00Z"}`)
	b := post("/api/users", `{"username":"b","role":"user","enabled":true,"plan_id":`+itoa(unlimited)+`}`)

	if w := do(r, "GET", "/api/users/"+itoa(a)+"/subscription", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录: 期望 401，得到 %d", w.Code)
	}
	if w := do(r, "GET", "/api/users/999/subscription", "", h); w.Code != http.StatusNotFound {
		t.Fatalf("用户不存在: 期望 404，得到 %d", w.Code)
	}
	get := func(id uint) subResp {
		t.Helper()
		return decode[subResp](t, do(r, "GET", "/api/users/"+itoa(id)+"/subscription", "", h).Body.Bytes())
	}
	sub := get(a)
	if sub.Token == "" {
		t.Fatalf("订阅: %+v", sub)
	}

	path := "/api/sub/" + sub.Token
	for ua, contentType := range map[string]string{
		"v2rayN/7.0":            "text/plain; charset=utf-8",
		"":                      "text/plain; charset=utf-8",
		"clash-verge/v2.4.0":    "text/yaml; charset=utf-8",
		"mihomo/1.19":           "text/yaml; charset=utf-8",
		"Stash/3.6.0 Clash/1.9": "text/yaml; charset=utf-8",
		"SFA (sing-box 1.14.0)": "application/json; charset=utf-8",
		"HiddifyNext/4.0 (android) like ClashMeta v2ray sing-box": "application/json; charset=utf-8",
	} {
		w := do(r, "GET", path, "", map[string]string{"User-Agent": ua})
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != contentType {
			t.Errorf("%q: %d %s，期望 %s", ua, w.Code, w.Header().Get("Content-Type"), contentType)
		}
	}
	w := do(r, "GET", path+"?format=links", "", map[string]string{"User-Agent": "clash"})
	if body, err := base64.StdEncoding.DecodeString(w.Body.String()); err != nil || !strings.HasPrefix(string(body), "vless://") {
		t.Fatalf("format 参数应优先于 User-Agent: %v %s", err, w.Body)
	}
	if got := w.Header().Get("Subscription-Userinfo"); got != "upload=0; download=0; total=1000; expire=4102444800" {
		t.Errorf("流量和到期时间: %s", got)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("订阅不应被缓存")
	}
	w = do(r, "GET", "/api/sub/"+get(b).Token, "", nil)
	if got := w.Header().Get("Subscription-Userinfo"); got != "upload=0; download=0" {
		t.Errorf("不限流量和时间: %s", got)
	}

	if w := do(r, "GET", path+"?format=nope", "", nil); w.Code != http.StatusBadRequest {
		t.Errorf("未知格式: 期望 400，得到 %d", w.Code)
	}
	if w := do(r, "GET", "/api/sub/nope", "", nil); w.Code != http.StatusNotFound || !strings.HasPrefix(w.Body.String(), `{"msg":`) {
		t.Errorf("无效令牌: %d %s", w.Code, w.Body)
	}
	do(r, "POST", path, "", nil)
	do(r, "GET", path+"/extra", "", nil)

	reset := decode[subResp](t, do(r, "POST", "/api/users/"+itoa(a)+"/subscription/reset", "", h).Body.Bytes())
	if reset.Token == "" || reset.Token == sub.Token {
		t.Fatalf("重置后令牌应变化: %+v", reset)
	}
	if w := do(r, "GET", path, "", nil); w.Code != http.StatusNotFound {
		t.Fatalf("旧地址: 期望 404，得到 %d", w.Code)
	}
	if !strings.Contains(logs.String(), "/api/users") || strings.Contains(logs.String(), sub.Token) {
		t.Fatalf("访问日志不应含订阅令牌: %s", logs.String())
	}
}
