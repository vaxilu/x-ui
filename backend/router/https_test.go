package router

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPS(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)
	id := decode[certResp](t, do(r, "POST", "/api/certificates", uploadBody(t, "web", "panel.example.com"), h).Body.Bytes()).ID
	settings := func(certID uint) string { return fmt.Sprintf(`{"timezone":"UTC","certificate_id":%d}`, certID) }
	// 经过 TLS 的请求
	secure := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.TLS = &tls.ConnectionState{}
		for k, v := range h {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	if w := do(r, "PUT", "/api/settings", settings(id+1), h); w.Code != http.StatusBadRequest {
		t.Fatalf("证书不存在: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/nodes", "", nil); w.Code != http.StatusOK {
		t.Fatalf("没有启用时不应重定向: %d", w.Code)
	}
	if w := do(r, "PUT", "/api/settings", settings(id), h); w.Code != http.StatusOK {
		t.Fatalf("启用: %d %s", w.Code, w.Body)
	}

	for _, c := range []struct{ method, target, want string }{
		{"GET", "http://panel.example.com:54321/nodes?page=2", "https://panel.example.com:54321/nodes?page=2"},
		{"POST", "http://192.0.2.1:54321/api/server/report", "https://192.0.2.1:54321/api/server/report"},
		{"POST", "http://a.example.com:1/api/server/cores/xray/sync", "https://a.example.com:1/api/server/cores/xray/sync"},
		{"GET", "http://a.example.com:1/api/sub/abc%2Fd?format=clash", "https://a.example.com:1/api/sub/abc%2Fd?format=clash"},
		{"GET", "http://a.example.com:1/api/nodes", "https://a.example.com:1/api/nodes"},
		{"GET", "http://a.example.com/", "https://a.example.com:80/"},
		{"GET", "http://[2001:db8::1]/", "https://[2001:db8::1]:80/"},
		{"GET", "http://[2001:db8::1]:8443//evil.example.net/x", "https://[2001:db8::1]:8443//evil.example.net/x"},
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(c.method, c.target, nil))
		if w.Code != http.StatusTemporaryRedirect || w.Header().Get("Location") != c.want {
			t.Errorf("%s %s: %d %q", c.method, c.target, w.Code, w.Header().Get("Location"))
		}
	}
	if w := secure("GET", "/nodes", ""); w.Code != http.StatusOK {
		t.Fatalf("HTTPS 请求不应重定向: %d", w.Code)
	}
	if w := secure("DELETE", fmt.Sprintf("/api/certificates/%d", id), ""); w.Code != http.StatusConflict {
		t.Fatalf("使用中的证书: 期望 409，得到 %d", w.Code)
	}

	if w := secure("PUT", "/api/settings", settings(0)); w.Code != http.StatusOK {
		t.Fatalf("关闭: %d %s", w.Code, w.Body)
	}
	if w := do(r, "GET", "/nodes", "", nil); w.Code != http.StatusOK {
		t.Fatalf("关闭后应立即恢复: %d", w.Code)
	}
	if w := do(r, "DELETE", fmt.Sprintf("/api/certificates/%d", id), "", h); w.Code != http.StatusOK {
		t.Fatalf("关闭后可以删除证书: %d %s", w.Code, w.Body)
	}
}

func TestPagesCompressed(t *testing.T) {
	r, password := newTestRouter(t)
	gz := map[string]string{"Accept-Encoding": "gzip"}
	if w := do(r, "GET", "/assets/a-1.js", "", gz); w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("页面文件应压缩: %d %v", w.Code, w.Header())
	}
	gz["Authorization"] = login(t, r, password)["Authorization"]
	if w := do(r, "GET", "/api/nodes", "", gz); w.Code != http.StatusOK || w.Header().Get("Content-Encoding") != "" {
		t.Fatalf("接口不应压缩: %d %v", w.Code, w.Header())
	}
}

// TestPasswordChangeRevokesLogin 修改密码后之前的登录失效，其他管理员不受影响
func TestPasswordChangeRevokesLogin(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)
	w := do(r, "POST", "/api/users", `{"username":"bob","role":"admin","enabled":true,"password":"bobpassword"}`, h)
	id := decode[certResp](t, w.Body.Bytes()).ID
	if id == 0 {
		t.Fatalf("新建管理员: %d %s", w.Code, w.Body)
	}
	signIn := func(password string) map[string]string {
		w := do(r, "POST", "/api/login", `{"username":"bob","password":"`+password+`"}`, nil)
		token := decode[struct {
			Token string `json:"token"`
		}](t, w.Body.Bytes()).Token
		return map[string]string{"Authorization": "Bearer " + token}
	}
	update := func(body string) {
		if w := do(r, "PUT", fmt.Sprintf("/api/users/%d", id), body, h); w.Code != http.StatusOK {
			t.Fatalf("修改用户: %d %s", w.Code, w.Body)
		}
	}
	expect := func(name string, header map[string]string, code int) {
		if w := do(r, "GET", "/api/me", "", header); w.Code != code {
			t.Fatalf("%s: 期望 %d，得到 %d", name, code, w.Code)
		}
	}
	bob := signIn("bobpassword")
	update(`{"username":"bob","role":"admin","enabled":true,"remark":"x"}`)
	expect("没有改密码", bob, http.StatusOK)
	update(`{"username":"bob","role":"admin","enabled":true,"password":"newpassword"}`)
	expect("改密码后的旧登录", bob, http.StatusUnauthorized)
	expect("新密码登录", signIn("newpassword"), http.StatusOK)
	expect("其他管理员", h, http.StatusOK)
}
