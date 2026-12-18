package router

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"

	"x-ui/backend/model"
	"x-ui/backend/service"
)

const testVersion = "1.2.3"

func newTestRouter(t *testing.T) (*gin.Engine, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "test.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&model.User{}, &model.Plan{}, &model.PlanGroup{}, &model.Setting{}, &model.Node{}, &model.NodeGroup{}, &model.NodeGroupMember{}, &model.CoreBatch{}, &model.Inbound{}, &model.DNSAccount{}, &model.Certificate{}); err != nil {
		t.Fatal(err)
	}
	users, err := service.NewUserService(db, func() time.Time { return time.Now().UTC() })
	if err != nil {
		t.Fatal(err)
	}
	password, err := users.EnsureAdmin()
	if err != nil {
		t.Fatal(err)
	}
	coreStatus, webCert := service.NewCoreStatusStore(), service.NewWebCertificate(db, time.Now)
	r, err := New(Deps{
		Users:      users,
		Tokens:     service.NewTokenService([]byte("0123456789abcdef0123456789abcdef"), time.Hour),
		Limiter:    service.NewLoginLimiter(2, time.Minute, time.Minute),
		Nodes:      service.NewNodeService(db),
		Groups:     service.NewNodeGroupService(db),
		Plans:      service.NewPlanService(db, time.Now),
		Inbounds:   service.NewInboundService(db),
		DNS:        service.NewDNSAccountService(db),
		Certs:      service.NewCertificateService(db, service.NewCertWorker(db, nil, time.Now), time.Now),
		NodeStatus: service.NewNodeStatusStore(),
		CoreSync:   service.NewCoreSyncService(db, users, coreStatus),
		CoreStatus: coreStatus,
		// 没有程序监听的地址，用来测试连不上 GitHub
		CoreReleases: service.NewCoreReleaseService("http://127.0.0.1:1", time.Now),
		Subs:         service.NewSubscriptionService(db, users),
		Settings:     service.NewSettingService(db, webCert, time.Now),
		WebCert:      webCert,
		Version:      testVersion,
		Pages:        fstest.MapFS{"index.html": {Data: []byte("<html>")}, "assets/a-1.js": {Data: []byte("js")}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, password
}

func do(r *gin.Engine, method, path, body string, header map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestLoginFlow(t *testing.T) {
	r, password := newTestRouter(t)

	if w := do(r, "GET", "/api/me", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("不带 token 访问 /api/me: 期望 401，得到 %d", w.Code)
	}
	if w := do(r, "POST", "/api/login", `{"username":"admin"}`, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("缺少密码: 期望 400，得到 %d", w.Code)
	}

	w := do(r, "POST", "/api/login", `{"username":"admin","password":"`+password+`"}`, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("登录: 期望 200，得到 %d %s", w.Code, w.Body)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Fatal("登录不应再下发 cookie")
	}
	var resp struct {
		Data struct {
			Token    string `json:"token"`
			Username string `json:"username"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Data.Token == "" || resp.Data.Username != "admin" {
		t.Fatalf("登录响应应包含 token 和用户名: %s", w.Body)
	}

	w = do(r, "GET", "/api/me", "", map[string]string{"Authorization": "Bearer " + resp.Data.Token})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"username":"admin"`) {
		t.Fatalf("/api/me: %d %s", w.Code, w.Body)
	}

	for name, header := range map[string]string{
		"缺少 Bearer 前缀": resp.Data.Token,
		"token 被篡改":    "Bearer " + resp.Data.Token + "x",
	} {
		if w := do(r, "GET", "/api/me", "", map[string]string{"Authorization": header}); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s: 期望 401，得到 %d", name, w.Code)
		}
	}
}

func TestNotFoundAndBodyLimit(t *testing.T) {
	r, _ := newTestRouter(t)
	for _, path := range []string{"/api", "/api/nope", "/assets/nope.js"} {
		w := do(r, "GET", path, "", nil)
		if w.Code != http.StatusNotFound || !strings.HasPrefix(w.Body.String(), `{"msg":`) {
			t.Fatalf("%s: 期望 JSON 格式的 404，得到 %d %s", path, w.Code, w.Body)
		}
	}
	big := `{"username":"` + strings.Repeat("a", 2<<20) + `","password":"x"}`
	if w := do(r, "POST", "/api/login", big, nil); w.Code != http.StatusBadRequest {
		t.Fatalf("超过上限的请求体: 期望 400，得到 %d", w.Code)
	}
}

func TestLoginLockout(t *testing.T) {
	r, password := newTestRouter(t)
	for i := range 2 {
		if w := do(r, "POST", "/api/login", `{"username":"admin","password":"wrong"}`, nil); w.Code != http.StatusUnauthorized {
			t.Fatalf("第 %d 次错误密码: 期望 401，得到 %d", i+1, w.Code)
		}
	}
	body := `{"username":"admin","password":"` + password + `"}`
	if w := do(r, "POST", "/api/login", body, nil); w.Code != http.StatusTooManyRequests {
		t.Fatalf("锁定后即使密码正确也应拒绝: 期望 429，得到 %d", w.Code)
	}
	if w := do(r, "POST", "/api/login", body, map[string]string{"X-Forwarded-For": "10.0.0.1"}); w.Code != http.StatusTooManyRequests {
		t.Fatalf("伪造 X-Forwarded-For 不应绕过锁定: 期望 429，得到 %d", w.Code)
	}
}
