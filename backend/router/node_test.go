package router

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"x-ui/proxy"
)

func login(t *testing.T, r *gin.Engine, password string) map[string]string {
	t.Helper()
	w := do(r, "POST", "/api/login", `{"username":"admin","password":"`+password+`"}`, nil)
	var resp struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || resp.Data.Token == "" {
		t.Fatalf("登录失败: %d %s", w.Code, w.Body)
	}
	return map[string]string{"Authorization": "Bearer " + resp.Data.Token}
}

type nodeResp struct {
	ID             uint    `json:"id"`
	Name           string  `json:"name"`
	Token          string  `json:"token"`
	Online         bool    `json:"online"`
	ReportedAt     *string `json:"reported_at"`
	UpdateFailed   bool    `json:"update_failed"`
	InstallVersion string  `json:"install_version"`
	XrayVersion    string  `json:"xray_version"`
	System         *struct {
		CPU float64 `json:"cpu"`
	} `json:"system"`
}

func decode[T any](t *testing.T, body []byte) T {
	t.Helper()
	var resp struct {
		Data T `json:"data"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("解析响应: %v %s", err, body)
	}
	return resp.Data
}

func TestNodeCRUD(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)

	if w := do(r, "GET", "/api/nodes", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录列出节点: 期望 401，得到 %d", w.Code)
	}

	for _, body := range []string{
		``, `[]`, `{"name":"a"}`, `{"name":"  ","address":"x"}`, `{"name":1,"address":"x"}`,
		`{"name":"` + strings.Repeat("节", 256) + `","address":"x"}`,
	} {
		if w := do(r, "POST", "/api/nodes", body, h); w.Code != http.StatusBadRequest {
			t.Fatalf("创建节点 %.40q: 期望 400，得到 %d", body, w.Code)
		}
	}

	w := do(r, "POST", "/api/nodes", `{"name":" 东京 01 ","address":"203.0.113.10","remark":"`+strings.Repeat("备", 255)+`"}`, h)
	if w.Code != http.StatusOK {
		t.Fatalf("创建节点: 期望 200，得到 %d %s", w.Code, w.Body)
	}
	a := decode[nodeResp](t, w.Body.Bytes())
	if a.Name != "东京 01" || len(a.Token) != 64 || a.Online || a.ReportedAt != nil || a.System != nil {
		t.Fatalf("创建结果不符: %+v", a)
	}

	if w := do(r, "POST", "/api/nodes", `{"name":"东京 01","address":"x"}`, h); w.Code != http.StatusConflict {
		t.Fatalf("重名创建: 期望 409，得到 %d", w.Code)
	}
	b := decode[nodeResp](t, do(r, "POST", "/api/nodes", `{"name":"新加坡","address":"sg.example.com"}`, h).Body.Bytes())
	if w := do(r, "PUT", "/api/nodes/"+itoa(b.ID), `{"name":"东京 01","address":"x"}`, h); w.Code != http.StatusConflict {
		t.Fatalf("改成已有名称: 期望 409，得到 %d", w.Code)
	}
	if w := do(r, "PUT", "/api/nodes/"+itoa(b.ID), `{"name":"新加坡","address":"sg2.example.com"}`, h); w.Code != http.StatusOK {
		t.Fatalf("名称不变只改地址: 期望 200，得到 %d %s", w.Code, w.Body)
	}
	if body := do(r, "GET", "/api/nodes", "", h).Body.String(); strings.Contains(body, a.Token) {
		t.Fatal("节点列表不应返回令牌")
	}

	for _, path := range []string{"/api/nodes/999", "/api/nodes/abc", "/api/nodes/0", "/api/nodes/-1", "/api/nodes/99999999999"} {
		if w := do(r, "GET", path, "", h); w.Code != http.StatusNotFound {
			t.Fatalf("GET %s: 期望 404，得到 %d", path, w.Code)
		}
	}
	for _, req := range [][2]string{{"PUT", `{"name":"x","address":"x"}`}, {"DELETE", ""}} {
		if w := do(r, req[0], "/api/nodes/999", req[1], h); w.Code != http.StatusNotFound {
			t.Fatalf("%s 不存在的节点: 期望 404，得到 %d", req[0], w.Code)
		}
	}
	if w := do(r, "POST", "/api/nodes/999/token", "", h); w.Code != http.StatusNotFound {
		t.Fatalf("重置不存在节点的令牌: 期望 404，得到 %d", w.Code)
	}

	if w := do(r, "DELETE", "/api/nodes/"+itoa(b.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("删除节点: 期望 200，得到 %d", w.Code)
	}
	if w := do(r, "GET", "/api/nodes/"+itoa(b.ID), "", h); w.Code != http.StatusNotFound {
		t.Fatalf("删除后查询: 期望 404，得到 %d", w.Code)
	}
}

func TestServerReport(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)
	node := decode[nodeResp](t, do(r, "POST", "/api/nodes", `{"name":"东京","address":"x"}`, h).Body.Bytes())
	auth := map[string]string{"Authorization": "Bearer " + node.Token}
	report := `{"server_version":"0.1.0","system":{"cpu":12.5,"mem_used":1,"mem_total":2,"disk_used":3,"disk_total":4,"net_up":5,"net_down":6,"uptime":7}}`

	for name, hdr := range map[string]map[string]string{
		"无令牌":     nil,
		"管理员 JWT": h,
		"错误令牌":    {"Authorization": "Bearer " + strings.Repeat("0", 64)},
		"大写令牌":    {"Authorization": "Bearer " + strings.ToUpper(node.Token)},
		"无前缀":     {"Authorization": node.Token},
	} {
		if w := do(r, "POST", "/api/server/report", report, hdr); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s上报: 期望 401，得到 %d", name, w.Code)
		}
	}
	for _, body := range []string{
		``, `{}`, `{"server_version":"0.1.0"}`, `{"system":{"cpu":-1}}`, `{"system":{"cpu":101}}`,
		`{"system":{"mem_used":-1}}`, `{"server_version":"` + strings.Repeat("v", 65) + `","system":{}}`,
	} {
		if w := do(r, "POST", "/api/server/report", body, auth); w.Code != http.StatusBadRequest {
			t.Fatalf("上报 %.40q: 期望 400，得到 %d", body, w.Code)
		}
	}

	w := do(r, "POST", "/api/server/report", strings.Replace(report, "{", `{"update_failed":true,`, 1), auth)
	if w.Code != http.StatusOK {
		t.Fatalf("上报: 期望 200，得到 %d %s", w.Code, w.Body)
	}
	if got := decode[proxy.ReportResponse](t, w.Body.Bytes()).Version; got != testVersion {
		t.Fatalf("应返回面板的版本，实际 %q", got)
	}
	if node.InstallVersion != testVersion {
		t.Fatalf("安装命令的版本应为 %s，实际 %q", testVersion, node.InstallVersion)
	}
	list := decode[[]nodeResp](t, do(r, "GET", "/api/nodes", "", h).Body.Bytes())
	if len(list) != 1 || !list[0].Online || list[0].ReportedAt == nil || list[0].System == nil || list[0].System.CPU != 12.5 || !list[0].UpdateFailed {
		t.Fatalf("上报后列表状态不符: %+v", list)
	}

	newToken := decode[nodeResp](t, do(r, "POST", "/api/nodes/"+itoa(node.ID)+"/token", "", h).Body.Bytes()).Token
	if w := do(r, "POST", "/api/server/report", report, auth); w.Code != http.StatusUnauthorized {
		t.Fatalf("重置后旧令牌上报: 期望 401，得到 %d", w.Code)
	}
	if w := do(r, "POST", "/api/server/report", report, map[string]string{"Authorization": "Bearer " + newToken}); w.Code != http.StatusOK {
		t.Fatalf("新令牌上报: 期望 200，得到 %d", w.Code)
	}

	do(r, "DELETE", "/api/nodes/"+itoa(node.ID), "", h)
	if w := do(r, "POST", "/api/server/report", report, map[string]string{"Authorization": "Bearer " + newToken}); w.Code != http.StatusUnauthorized {
		t.Fatalf("删除后上报: 期望 401，得到 %d", w.Code)
	}
}

func TestXrayVersion(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)
	create := func(name, version string) nodeResp {
		w := do(r, "POST", "/api/nodes", `{"name":"`+name+`","address":"x","xray_version":"`+version+`"}`, h)
		if w.Code != http.StatusOK {
			t.Fatalf("创建节点: %d %s", w.Code, w.Body)
		}
		return decode[nodeResp](t, w.Body.Bytes())
	}
	// 节点下次上报时得到的内核版本
	target := func(n nodeResp) string {
		w := do(r, "POST", "/api/server/report", `{"system":{}}`, map[string]string{"Authorization": "Bearer " + n.Token})
		return decode[proxy.ReportResponse](t, w.Body.Bytes()).Cores[proxy.Xray]
	}
	a, b, c := create("a", "1.0.0"), create("b", " 1.0.0 "), create("c", "")
	if a.XrayVersion != "1.0.0" || target(a) != "1.0.0" || target(b) != "1.0.0" || target(c) != "" {
		t.Fatalf("下发的内核版本不对: %q %q %q", target(a), target(b), target(c))
	}

	for _, body := range []string{
		``, `{}`, `{"node_ids":[],"version":"1.1.0"}`, `{"node_ids":[1],"version":""}`, `{"node_ids":[1],"version":"../x"}`, `{"node_ids":["1"],"version":"1.1.0"}`,
	} {
		if w := do(r, "PUT", "/api/nodes/xray-version", body, h); w.Code != http.StatusBadRequest {
			t.Errorf("批量指定 %q: 期望 400，得到 %d", body, w.Code)
		}
	}
	if w := do(r, "PUT", "/api/nodes/"+itoa(a.ID), `{"name":"a","address":"x","xray_version":"1/2"}`, h); w.Code != http.StatusBadRequest {
		t.Errorf("修改为不合法的版本: 期望 400，得到 %d", w.Code)
	}
	if w := do(r, "PUT", "/api/nodes/xray-version", `{"node_ids":[`+itoa(a.ID)+`,`+itoa(c.ID)+`,999],"version":"1.1.0"}`, h); w.Code != http.StatusOK {
		t.Fatalf("批量指定: %d %s", w.Code, w.Body)
	}
	if target(a) != "1.1.0" || target(b) != "1.0.0" || target(c) != "1.1.0" {
		t.Fatalf("只应改动选中的节点: %q %q %q", target(a), target(b), target(c))
	}
	if w := do(r, "PUT", "/api/nodes/xray-version", `{}`, nil); w.Code != http.StatusUnauthorized {
		t.Errorf("未登录批量指定: 期望 401，得到 %d", w.Code)
	}
	if w := do(r, "GET", "/api/cores/xray/versions", "", h); w.Code != http.StatusBadGateway {
		t.Errorf("连不上 GitHub: 期望 502，得到 %d", w.Code)
	}
}

func itoa(id uint) string {
	return strconv.FormatUint(uint64(id), 10)
}
