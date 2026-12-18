package router

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type inboundResp struct {
	ID        uint   `json:"id"`
	Port      uint16 `json:"port"`
	Enabled   bool   `json:"enabled"`
	Transport struct {
		Type string `json:"type"`
		Path string `json:"path"`
	} `json:"transport"`
	Security struct {
		Reality *struct {
			PublicKey string `json:"public_key"`
		} `json:"reality"`
	} `json:"security"`
	Settings map[string]any `json:"settings"`
}

const realityKey = "2KZ1yDEEAxPdETnRKTOy1yGjPRF9MKaypgGrxlvtUlk"

// inboundBody 生成一个 VLESS + REALITY 入站，port 和 enabled 可变
func inboundBody(port string, enabled bool) string {
	e := "false"
	if enabled {
		e = "true"
	}
	return `{"port":` + port + `,"enabled":` + e + `,"remark":" 主入站 ","protocol":"vless","core":"xray",
		"transport":{"type":"tcp","path":"/ignored"},
		"security":{"type":"reality","reality":{"target":"www.example.com:443","server_names":["www.example.com"],"private_key":"` + realityKey + `","short_ids":[""]}},
		"settings":{"flow":"xtls-rprx-vision"}}`
}

func TestInboundCRUD(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)

	if w := do(r, "GET", "/api/proxy/capabilities", "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("未登录读取支持矩阵: 期望 401，得到 %d", w.Code)
	}
	caps := decode[struct {
		Matrix []struct{ Protocol, Core string } `json:"matrix"`
	}](t, do(r, "GET", "/api/proxy/capabilities", "", h).Body.Bytes())
	if len(caps.Matrix) != 4 {
		t.Fatalf("支持矩阵应有 4 个组合，得到 %d", len(caps.Matrix))
	}
	kp := decode[struct {
		PrivateKey string `json:"private_key"`
		PublicKey  string `json:"public_key"`
	}](t, do(r, "POST", "/api/proxy/reality-keypair", "", h).Body.Bytes())
	if len(kp.PrivateKey) != 43 || len(kp.PublicKey) != 43 {
		t.Fatalf("密钥对: %+v", kp)
	}

	for _, path := range []string{"/api/nodes/999/inbounds", "/api/nodes/abc/inbounds"} {
		if w := do(r, "GET", path, "", h); w.Code != http.StatusNotFound {
			t.Fatalf("GET %s: 期望 404，得到 %d", path, w.Code)
		}
		if w := do(r, "POST", path, inboundBody("443", true), h); w.Code != http.StatusNotFound {
			t.Fatalf("POST %s: 期望 404，得到 %d", path, w.Code)
		}
	}

	a := decode[nodeResp](t, do(r, "POST", "/api/nodes", `{"name":"a","address":"x"}`, h).Body.Bytes())
	b := decode[nodeResp](t, do(r, "POST", "/api/nodes", `{"name":"b","address":"x"}`, h).Body.Bytes())
	base := "/api/nodes/" + itoa(a.ID) + "/inbounds"

	for name, body := range map[string]string{
		"端口超范围": inboundBody("70000", true),
		"端口为 0": inboundBody("0", true),
		"未知协议":  strings.Replace(inboundBody("443", true), `"protocol":"vless"`, `"protocol":"tuic"`, 1),
		"未知内核":  strings.Replace(inboundBody("443", true), `"core":"xray"`, `"core":"v2ray"`, 1),
		"备注过长":  strings.Replace(inboundBody("443", true), ` 主入站 `, strings.Repeat("备", 256), 1),
		"不是对象":  `[]`,
	} {
		if w := do(r, "POST", base, body, h); w.Code != http.StatusBadRequest {
			t.Fatalf("%s: 期望 400，得到 %d %s", name, w.Code, w.Body)
		}
	}

	w := do(r, "POST", base, inboundBody("443", false), h)
	in := decode[inboundResp](t, w.Body.Bytes())
	if w.Code != http.StatusOK || in.Enabled || in.Transport.Type != "tcp" || in.Transport.Path != "" ||
		in.Security.Reality == nil || in.Security.Reality.PublicKey == "" || in.Settings["flow"] != "xtls-rprx-vision" {
		t.Fatalf("创建入站（停用、丢弃无关字段、带公钥）: %d %s", w.Code, w.Body)
	}
	if w := do(r, "POST", base, inboundBody("443", true), h); w.Code != http.StatusConflict {
		t.Fatalf("同节点端口重复: 期望 409，得到 %d", w.Code)
	}
	if w := do(r, "POST", "/api/nodes/"+itoa(b.ID)+"/inbounds", inboundBody("443", true), h); w.Code != http.StatusOK {
		t.Fatalf("不同节点可用同一端口: %d %s", w.Code, w.Body)
	}
	second := decode[inboundResp](t, do(r, "POST", base, inboundBody("8443", true), h).Body.Bytes())

	if w := do(r, "PUT", "/api/inbounds/"+itoa(second.ID), inboundBody("443", true), h); w.Code != http.StatusConflict {
		t.Fatalf("改成已占用端口: 期望 409，得到 %d", w.Code)
	}
	if w := do(r, "PUT", "/api/inbounds/"+itoa(in.ID), inboundBody("443", true), h); w.Code != http.StatusOK || !decode[inboundResp](t, w.Body.Bytes()).Enabled {
		t.Fatalf("保持原端口修改: %d %s", w.Code, w.Body)
	}
	for _, path := range []string{"/api/inbounds/999", "/api/inbounds/0", "/api/inbounds/x"} {
		if w := do(r, "PUT", path, inboundBody("1", true), h); w.Code != http.StatusNotFound {
			t.Fatalf("PUT %s: 期望 404，得到 %d", path, w.Code)
		}
		if w := do(r, "DELETE", path, "", h); w.Code != http.StatusNotFound {
			t.Fatalf("DELETE %s: 期望 404，得到 %d", path, w.Code)
		}
	}

	list := decode[[]inboundResp](t, do(r, "GET", base, "", h).Body.Bytes())
	if len(list) != 2 || list[0].ID != in.ID || list[1].Port != 8443 {
		t.Fatalf("入站列表: %+v", list)
	}
	// 节点的协议：已启用入站的协议去重，按协议表顺序；停用的不算
	vmess := `{"port":9000,"enabled":true,"protocol":"vmess","core":"xray","transport":{"type":"tcp"},"security":{"type":"none"}}`
	trojan := `{"port":9001,"enabled":false,"protocol":"trojan","core":"xray","transport":{"type":"tcp"},"security":{"type":"none"}}`
	for _, body := range []string{vmess, trojan} {
		if w := do(r, "POST", base, body, h); w.Code != http.StatusOK {
			t.Fatalf("创建入站: %d %s", w.Code, w.Body)
		}
	}
	nodes := decode[[]struct {
		ID        uint     `json:"id"`
		Protocols []string `json:"protocols"`
	}](t, do(r, "GET", "/api/nodes", "", h).Body.Bytes())
	if len(nodes) != 2 || strings.Join(nodes[0].Protocols, ",") != "vless,vmess" || strings.Join(nodes[1].Protocols, ",") != "vless" {
		t.Fatalf("节点协议: %+v", nodes)
	}

	if w := do(r, "DELETE", "/api/inbounds/"+itoa(second.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("删除入站: %d", w.Code)
	}

	// 删除节点时一并删除其入站
	if w := do(r, "DELETE", "/api/nodes/"+itoa(a.ID), "", h); w.Code != http.StatusOK {
		t.Fatalf("删除节点: %d", w.Code)
	}
	if w := do(r, "PUT", "/api/inbounds/"+itoa(in.ID), inboundBody("443", true), h); w.Code != http.StatusNotFound {
		t.Fatalf("节点删除后其入站应不存在: 期望 404，得到 %d", w.Code)
	}
}

func TestCreateNodeWithInbounds(t *testing.T) {
	r, password := newTestRouter(t)
	h := login(t, r, password)
	vmess := `{"port":9000,"enabled":true,"protocol":"vmess","core":"xray","transport":{"type":"tcp"},"security":{"type":"none"}}`
	nodeBody := func(name string, inbounds ...string) string {
		return `{"name":"` + name + `","address":"x","inbounds":[` + strings.Join(inbounds, ",") + `]}`
	}
	countNodes := func() int {
		return len(decode[[]nodeResp](t, do(r, "GET", "/api/nodes", "", h).Body.Bytes()))
	}

	// 任何一个入站有误时节点也不创建，错误指明第几个
	for _, c := range []struct{ body, want string }{
		{nodeBody("a", inboundBody("443", true), inboundBody("443", true)), "第 2 个协议"},
		{nodeBody("a", vmess, `{"port":0,"protocol":"vless","core":"xray","transport":{"type":"tcp"},"security":{"type":"none"}}`), "第 2 个协议"},
		{nodeBody("a", tlsInboundBody(444, 99, "a.example.com")), "第 1 个协议"},
	} {
		w := do(r, "POST", "/api/nodes", c.body, h)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), c.want) {
			t.Fatalf("%s: 期望 400 且提示 %s，得到 %d %s", c.body, c.want, w.Code, w.Body)
		}
	}
	if n := countNodes(); n != 0 {
		t.Fatalf("入站有误时不应创建节点，现有 %d 个", n)
	}

	w := do(r, "POST", "/api/nodes", nodeBody("a", inboundBody("443", true), vmess), h)
	node := decode[struct {
		ID        uint     `json:"id"`
		Token     string   `json:"token"`
		Protocols []string `json:"protocols"`
	}](t, w.Body.Bytes())
	if w.Code != http.StatusOK || node.Token == "" || strings.Join(node.Protocols, ",") != "vless,vmess" {
		t.Fatalf("创建节点和入站: %d %s", w.Code, w.Body)
	}
	list := decode[[]inboundResp](t, do(r, "GET", "/api/nodes/"+strconv.Itoa(int(node.ID))+"/inbounds", "", h).Body.Bytes())
	if len(list) != 2 || list[0].Security.Reality == nil || list[0].Security.Reality.PublicKey == "" {
		t.Fatalf("节点的入站: %+v", list)
	}

	if w := do(r, "POST", "/api/nodes", nodeBody("a"), h); w.Code != http.StatusConflict {
		t.Fatalf("名称重复: 期望 409，得到 %d", w.Code)
	}
	if w := do(r, "POST", "/api/nodes", `{"name":"b","address":"x"}`, h); w.Code != http.StatusOK {
		t.Fatalf("不带入站创建节点: %d %s", w.Code, w.Body)
	}
}
