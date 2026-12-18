package router

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"x-ui/proxy"
)

type syncResp struct {
	Revision string            `json:"revision"`
	Config   *proxy.NodeConfig `json:"config"`
}

func TestCoreSync(t *testing.T) {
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
	group, otherGroup := post("/api/groups", `{"name":"香港"}`), post("/api/groups", `{"name":"日本"}`)
	plan := post("/api/plans", `{"name":"基础","group_ids":[`+itoa(group)+`],"traffic_limit":1000,"speed_limit":50,"device_limit":2}`)
	otherPlan := post("/api/plans", `{"name":"日本","group_ids":[`+itoa(otherGroup)+`]}`)
	cert := post("/api/certificates", uploadBody(t, "c1", "a.example.com"))
	w := do(r, "POST", "/api/nodes", `{"name":"香港 01","address":"x","group_ids":[`+itoa(group)+`],"inbounds":[`+tlsInboundBody(443, cert, "a.example.com")+`,`+inboundBody("8443", false)+`]}`, h)
	node := decode[nodeResp](t, w.Body.Bytes())
	if node.Token == "" {
		t.Fatalf("创建节点: %d %s", w.Code, w.Body)
	}
	alice := post("/api/users", `{"username":"alice","role":"user","enabled":true,"plan_id":`+itoa(plan)+`}`)
	post("/api/users", `{"username":"disabled","role":"user","enabled":false,"plan_id":`+itoa(plan)+`}`)
	post("/api/users", `{"username":"elsewhere","role":"user","enabled":true,"plan_id":`+itoa(otherPlan)+`}`)

	auth := map[string]string{"Authorization": "Bearer " + node.Token}
	const path = "/api/server/cores/xray/sync"
	if w := do(r, "POST", path, `{}`, h); w.Code != http.StatusUnauthorized {
		t.Fatalf("管理员 JWT 不能调用: %d", w.Code)
	}
	if w := do(r, "POST", "/api/server/cores/nope/sync", `{}`, auth); w.Code != http.StatusNotFound {
		t.Fatalf("未知内核: 期望 404，得到 %d", w.Code)
	}
	for _, body := range []string{
		``, `[]`, `{"version":1}`, `{"version":"` + strings.Repeat("v", 65) + `"}`,
		`{"batch":"b"}`, `{"traffic":[{"user_id":1,"up":1}]}`,
		`{"batch":"b","traffic":[{"user_id":1,"up":-1}]}`, `{"batch":"b","traffic":[{"user_id":1,"up":9000000000000000000}]}`,
		`{"online":[{"user_id":1,"ips":["x"]}]}`,
	} {
		if w := do(r, "POST", path, body, auth); w.Code != http.StatusBadRequest {
			t.Fatalf("同步 %.50q: 期望 400，得到 %d", body, w.Code)
		}
	}
	sync := func(body string) syncResp {
		t.Helper()
		w := do(r, "POST", path, body, auth)
		if w.Code != http.StatusOK {
			t.Fatalf("同步: %d %s", w.Code, w.Body)
		}
		return decode[syncResp](t, w.Body.Bytes())
	}

	first := sync(`{"version":"0.1.0"}`)
	cfg := first.Config
	if cfg == nil || len(cfg.Inbounds) != 1 || cfg.Inbounds[0].Port != 443 || cfg.Inbounds[0].ID == 0 ||
		len(cfg.Certificates) != 1 || !strings.Contains(cfg.Certificates[0].KeyPEM, "PRIVATE KEY") {
		t.Fatalf("应只下发已启用的入站及其证书: %+v", cfg)
	}
	if len(cfg.Users) != 1 || cfg.Users[0].ID != alice || cfg.Users[0].UUID == "" || cfg.Users[0].SpeedMbps != 50 || cfg.Users[0].DeviceLimit != 2 {
		t.Fatalf("应只下发可用且套餐包含该节点的用户: %+v", cfg.Users)
	}
	if again := sync(`{"revision":"` + first.Revision + `"}`); again.Config != nil || again.Revision != first.Revision {
		t.Fatalf("内容没变时不应再下发: %+v", again)
	}

	traffic := func(batch, up string) string {
		return `{"revision":"` + first.Revision + `","batch":"` + batch + `","traffic":[{"user_id":` + itoa(alice) + `,"up":` + up + `,"down":100},{"user_id":999,"up":1,"down":1}]}`
	}
	used := func() (up, down int64) {
		t.Helper()
		list := decode[struct {
			Items []struct {
				ID          uint  `json:"id"`
				TrafficUp   int64 `json:"traffic_up"`
				TrafficDown int64 `json:"traffic_down"`
			} `json:"items"`
		}](t, do(r, "GET", "/api/users?q=alice", "", h).Body.Bytes())
		return list.Items[0].TrafficUp, list.Items[0].TrafficDown
	}
	sync(traffic("b1", "300"))
	sync(traffic("b1", "300"))
	if up, down := used(); up != 300 || down != 100 {
		t.Fatalf("重复的批次只应入账一次: %d %d", up, down)
	}
	if got := sync(traffic("b2", "500")); got.Config == nil || len(got.Config.Users) != 0 {
		t.Fatalf("恰好用完流量的用户应随即移出: %+v", got.Config)
	}

	sync(`{"errors":[{"inbound_id":7,"msg":"` + strings.Repeat("长", 600) + `"}]}`)
	w = do(r, "GET", "/api/nodes", "", h)
	var nodes struct {
		Data []struct {
			Cores []struct {
				Core   proxy.Core           `json:"core"`
				Online bool                 `json:"online"`
				Errors []proxy.InboundError `json:"errors"`
			} `json:"cores"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &nodes); err != nil || len(nodes.Data[0].Cores) != 1 {
		t.Fatalf("节点列表应带内核状态: %v %s", err, w.Body)
	}
	if c := nodes.Data[0].Cores[0]; c.Core != proxy.Xray || !c.Online || len(c.Errors) != 1 || len([]rune(c.Errors[0].Msg)) > 501 {
		t.Fatalf("内核状态不对: %+v", c)
	}

	// 超过管理接口的 1 MB 上限
	big := `{"version":"v","unknown":"` + strings.Repeat("a", 2<<20) + `"}`
	if w := do(r, "POST", path, big, auth); w.Code != http.StatusOK {
		t.Fatalf("2 MB 的同步请求应能处理: %d", w.Code)
	}
}
