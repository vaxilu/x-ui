package router

import (
	"net/http"
	"strings"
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

func TestSubscriptionTemplates(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)
	const path = "/api/subscription-templates"
	for _, c := range []struct {
		method, path, body string
		auth               bool
		want               int
	}{
		{"GET", path, "", false, http.StatusUnauthorized},
		{"PUT", path + "/clash", `{"content":""}`, false, http.StatusUnauthorized},
		{"PUT", path + "/links", `{"content":"a: 1"}`, true, http.StatusNotFound},
		{"PUT", path + "/clash", `{}`, true, http.StatusBadRequest},
		{"PUT", path + "/clash", `{"content":1}`, true, http.StatusBadRequest},
		{"PUT", path + "/clash", `{"content":"a: ["}`, true, http.StatusBadRequest},
		{"PUT", path + "/clash", `{"content":"` + strings.Repeat("x", 70000) + `"}`, true, http.StatusRequestEntityTooLarge},
		{"PUT", path + "/clash", `{"content":"` + strings.Repeat("x", 2<<20) + `"}`, true, http.StatusRequestEntityTooLarge},
		{"PUT", path + "/clash", `{"content":"mode: rule"}`, true, http.StatusOK},
		{"PUT", path + "/stash", `{"content":""}`, true, http.StatusOK},
	} {
		headers := h
		if !c.auth {
			headers = nil
		}
		if w := do(r, c.method, c.path, c.body, headers); w.Code != c.want {
			t.Errorf("%s %s %.40s: 期望 %d，得到 %d", c.method, c.path, c.body, c.want, w.Code)
		}
	}
	templates := decode[[]struct {
		Format  string `json:"format"`
		Content string `json:"content"`
	}](t, do(r, "GET", path, "", h).Body.Bytes())
	if len(templates) != 3 || templates[0].Content != "mode: rule" || templates[1].Content == "" || templates[2].Format != "sing-box" {
		t.Errorf("模板: %+v", templates)
	}
}
