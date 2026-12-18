package router

import (
	"net/http"
	"testing"
)

func TestSettings(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)
	for _, method := range []string{"GET", "PUT"} {
		if w := do(r, method, "/api/settings", `{"timezone":"UTC"}`, nil); w.Code != http.StatusUnauthorized {
			t.Errorf("%s 未登录: 期望 401，得到 %d", method, w.Code)
		}
	}
	for _, body := range []string{``, `{}`, `{"timezone":1}`, `{"timezone":"Nope"}`} {
		if w := do(r, "PUT", "/api/settings", body, h); w.Code != http.StatusBadRequest {
			t.Errorf("%s: 期望 400，得到 %d", body, w.Code)
		}
	}
	if w := do(r, "PUT", "/api/settings", `{"timezone":"Asia/Shanghai","jwt_secret":"x"}`, h); w.Code != http.StatusOK {
		t.Fatalf("保存: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/api/settings", "", h); w.Body.String() != `{"data":{"timezone":"Asia/Shanghai","certificate_id":0}}` {
		t.Errorf("只应返回可修改的设置: %s", w.Body)
	}
}
