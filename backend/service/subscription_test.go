package service

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
	"gorm.io/gorm"

	"x-ui/backend/model"
	"x-ui/proxy"
)

const testUUID = "3f2a0a52-6f0e-4c57-9b7c-0d6c2f7e5a11"

// testReality 的短 ID 看起来像科学计数法，YAML 里没有引号会被当成数字
func testReality(t *testing.T) (*proxy.Reality, string) {
	t.Helper()
	pair, err := proxy.NewRealityKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	return &proxy.Reality{Target: "www.example.com:443", ServerNames: []string{"www.example.com", "b.example.com"}, PrivateKey: pair.PrivateKey, ShortIDs: []string{"12345678e1", "ab"}}, pair.PublicKey
}

func testEndpoint(t *testing.T, p proxy.Protocol, tr proxy.Transport, s proxy.Security, settings string) *endpoint {
	t.Helper()
	in := proxy.Inbound{Port: 443, Protocol: p, Core: proxy.Xray, Transport: tr, Security: s, Settings: json.RawMessage(settings)}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	e, err := newEndpoint(model.Node{Name: "香港 #1", Address: "2001:db8::1"}, &InboundRecord{Inbound: in}, testUUID)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func tlsSecurity(alpn ...string) proxy.Security {
	return proxy.Security{Type: proxy.SecurityTLS, TLS: &proxy.TLS{CertificateID: 1, ServerName: "a.example.com", ALPN: alpn}}
}

func TestShareLinks(t *testing.T) {
	reality, publicKey := testReality(t)
	ws := proxy.Transport{Type: proxy.WebSocket, Path: "/a?ed=1&b=中", Host: "cdn.example.com"}
	none := proxy.Security{Type: proxy.SecurityNone}

	e := testEndpoint(t, proxy.VLESS, proxy.Transport{Type: proxy.TCP}, proxy.Security{Type: proxy.SecurityReality, Reality: reality}, `{"flow":"xtls-rprx-vision"}`)
	checkLink(t, e.link(), "vless", testUUID, "香港 #1 VLESS", url.Values{
		"encryption": {"none"}, "flow": {"xtls-rprx-vision"}, "type": {"tcp"}, "security": {"reality"},
		"sni": {"www.example.com"}, "fp": {"chrome"}, "pbk": {publicKey}, "sid": {"12345678e1"},
	})

	e = testEndpoint(t, proxy.VLESS, proxy.Transport{Type: proxy.XHTTP, Path: "/x", Mode: "packet-up"}, tlsSecurity("h2", "http/1.1"), `{}`)
	checkLink(t, e.link(), "vless", testUUID, "香港 #1 VLESS", url.Values{
		"encryption": {"none"}, "type": {"xhttp"}, "path": {"/x"}, "mode": {"packet-up"},
		"security": {"tls"}, "sni": {"a.example.com"}, "fp": {"chrome"}, "alpn": {"h2,http/1.1"},
	})

	e = testEndpoint(t, proxy.Trojan, ws, tlsSecurity("h2"), `{}`)
	checkLink(t, e.link(), "trojan", testUUID, "香港 #1 Trojan", url.Values{
		"type": {"ws"}, "path": {ws.Path}, "host": {ws.Host}, "security": {"tls"}, "sni": {"a.example.com"}, "fp": {"chrome"},
	})

	e = testEndpoint(t, proxy.Trojan, proxy.Transport{Type: proxy.GRPC, ServiceName: "svc"}, none, `{}`)
	checkLink(t, e.link(), "trojan", testUUID, "香港 #1 Trojan", url.Values{"type": {"grpc"}, "serviceName": {"svc"}, "security": {"none"}})

	e = testEndpoint(t, proxy.Shadowsocks, proxy.Transport{Type: proxy.TCP}, none, `{"method":"aes-128-gcm"}`)
	checkLink(t, e.link(), "ss", base64.RawURLEncoding.EncodeToString([]byte("aes-128-gcm:"+testUUID)), "香港 #1 Shadowsocks", url.Values{})

	// 服务端密钥含 + 和 /
	key := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("\xfb\xef\xff", 5) + "\xfb"))
	settings := `{"method":"2022-blake3-aes-128-gcm","password":"` + key + `"}`
	e = testEndpoint(t, proxy.Shadowsocks, proxy.Transport{Type: proxy.TCP}, none, settings)
	link := e.link()
	checkLink(t, link, "ss", "2022-blake3-aes-128-gcm", "香港 #1 Shadowsocks", url.Values{})
	user, _, _ := strings.Cut(strings.TrimPrefix(link, "ss://"), "@")
	if !strings.ContainsAny(key, "+") || !strings.ContainsAny(key, "/") || strings.ContainsAny(user, "+/=") || strings.Count(user, ":") != 1 {
		t.Errorf("密码应全部做百分号编码: %s", user)
	}
	u, _ := url.Parse(link)
	if password, _ := u.User.Password(); password != key+":"+e.ss.UserPassword(testUUID) {
		t.Errorf("密码应为 服务端密钥:用户密钥，得到 %s", password)
	}

	if link := testEndpoint(t, proxy.Shadowsocks, ws, none, `{"method":"aes-128-gcm"}`).link(); link != "" {
		t.Errorf("Shadowsocks 的非 TCP 传输没有通用链接，得到 %s", link)
	}
}

func checkLink(t *testing.T, link, scheme, user, name string, query url.Values) {
	t.Helper()
	u, err := url.Parse(link)
	if err != nil {
		t.Fatalf("%s: %v", link, err)
	}
	if u.Scheme != scheme || u.User.Username() != user || u.Host != "[2001:db8::1]:443" || u.Fragment != name || !reflect.DeepEqual(u.Query(), query) {
		t.Errorf("链接解析结果不符: %s\n参数 %v\n期望 %v", link, u.Query(), query)
	}
}

func TestVMessLink(t *testing.T) {
	for _, c := range []struct {
		tr   proxy.Transport
		s    proxy.Security
		want map[string]any
	}{
		{proxy.Transport{Type: proxy.GRPC, ServiceName: "svc"}, tlsSecurity("h2"), map[string]any{
			"net": "grpc", "type": "gun", "host": "", "path": "svc", "tls": "tls", "sni": "a.example.com", "fp": "chrome"}},
		{proxy.Transport{Type: proxy.XHTTP, Path: "/x", Host: "h.example.com", Mode: "stream-up"}, tlsSecurity("h3"), map[string]any{
			"net": "xhttp", "type": "stream-up", "host": "h.example.com", "path": "/x", "tls": "tls", "sni": "a.example.com", "fp": "chrome", "alpn": "h3"}},
		{proxy.Transport{Type: proxy.HTTPUpgrade, Path: "/u"}, proxy.Security{Type: proxy.SecurityNone}, map[string]any{
			"net": "httpupgrade", "type": "none", "host": "", "path": "/u", "tls": ""}},
	} {
		link := testEndpoint(t, proxy.VMess, c.tr, c.s, `{}`).link()
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(link, "vmess://"))
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		for k, v := range map[string]any{"v": "2", "ps": "香港 #1 VMess", "add": "2001:db8::1", "port": 443.0, "id": testUUID, "aid": 0.0, "scy": "auto"} {
			c.want[k] = v
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n得到 %v\n期望 %v", c.tr.Type, got, c.want)
		}
	}
}

// TestFormatSupport 逐个检查协议、传输、安全层的组合在各格式中是否输出
func TestFormatSupport(t *testing.T) {
	reality, _ := testReality(t)
	securities := []proxy.Security{{Type: proxy.SecurityNone}, tlsSecurity(), {Type: proxy.SecurityReality, Reality: reality}}
	transports := []proxy.Transport{
		{Type: proxy.TCP}, {Type: proxy.WebSocket, Path: "/"}, {Type: proxy.HTTPUpgrade, Path: "/"}, {Type: proxy.GRPC, ServiceName: "s"}, {Type: proxy.XHTTP, Path: "/"},
	}
	for _, p := range proxy.Protocols {
		settings := `{}`
		if p == proxy.Shadowsocks {
			settings = `{"method":"aes-256-gcm"}`
		}
		for _, tr := range transports {
			for _, s := range securities {
				in := proxy.Inbound{Port: 1, Protocol: p, Core: proxy.Xray, Transport: tr, Security: s, Settings: json.RawMessage(settings)}
				if in.Normalize() != nil {
					continue
				}
				e := testEndpoint(t, p, tr, s, settings)
				ssOK := p != proxy.Shadowsocks || tr.Type == proxy.TCP && s.Type == proxy.SecurityNone
				clash := ssOK && (p != proxy.Trojan || s.Type != proxy.SecurityNone) && (tr.Type != proxy.XHTTP || p == proxy.VLESS)
				for f, want := range map[SubscriptionFormat]bool{
					FormatLinks:   ssOK,
					FormatClash:   clash,
					FormatStash:   clash && tr.Type != proxy.HTTPUpgrade,
					FormatSingBox: ssOK && tr.Type != proxy.XHTTP,
				} {
					if e.supports(f) != want {
						t.Errorf("%s + %s + %s 在 %s 中应为 %v", p, tr.Type, s.Type, f, want)
					}
				}
			}
		}
	}
}

func TestClientConfigs(t *testing.T) {
	reality, publicKey := testReality(t)
	certPEM, _ := selfSigned(t, []string{"a.example.com"}, nil, "ec")

	vless := testEndpoint(t, proxy.VLESS, proxy.Transport{Type: proxy.TCP}, proxy.Security{Type: proxy.SecurityReality, Reality: reality}, `{"flow":"xtls-rprx-vision"}`)
	trojan := testEndpoint(t, proxy.Trojan, proxy.Transport{Type: proxy.WebSocket, Path: "/ws", Host: "cdn.example.com"}, tlsSecurity("h2"), `{}`)
	block, _ := pem.Decode([]byte(certPEM))
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(block.Bytes)
	fingerprint := hex.EncodeToString(sum[:])
	trojan.Untrusted = leaf
	endpoints := []*endpoint{vless, trojan}

	for _, stash := range []bool{false, true} {
		format := FormatClash
		if stash {
			format = FormatStash
		}
		body, err := (&SubscriptionTemplate{Format: format, Content: clashTemplate}).encode(endpoints)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(body), `short-id: "12345678e1"`) {
			t.Errorf("看起来像数字的短 ID 应加引号:\n%s", body)
		}
		var cfg struct {
			Proxies []map[string]any `yaml:"proxies"`
			Groups  []struct {
				Name    string   `yaml:"name"`
				Proxies []string `yaml:"proxies"`
			} `yaml:"proxy-groups"`
			Rules []string `yaml:"rules"`
		}
		if err := yaml.Unmarshal(body, &cfg); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(cfg.Groups[1].Proxies, []string{vless.Name, trojan.Name}) || cfg.Rules[len(cfg.Rules)-1] != "MATCH,"+cfg.Groups[0].Name {
			t.Errorf("分组和规则: %+v %v", cfg.Groups, cfg.Rules)
		}
		opts := cfg.Proxies[0]["reality-opts"].(map[string]any)
		if opts["short-id"] != "12345678e1" || opts["public-key"] != publicKey || cfg.Proxies[0]["servername"] != "www.example.com" {
			t.Errorf("REALITY: %v", cfg.Proxies[0])
		}
		field, other := "fingerprint", "server-cert-fingerprint"
		if stash {
			field, other = other, field
		}
		p := cfg.Proxies[1]
		if p[field] != fingerprint || p[other] != nil || p["sni"] != "a.example.com" || p["alpn"] != nil {
			t.Errorf("Trojan（stash=%v）: %v", stash, p)
		}
	}

	body, err := (&SubscriptionTemplate{Format: FormatSingBox, Content: singBoxTemplate}).encode(endpoints)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Outbounds []struct {
			Tag       string   `json:"tag"`
			Outbounds []string `json:"outbounds"`
			TLS       struct {
				ALPN        []string `json:"alpn"`
				Certificate []string `json:"certificate"`
			} `json:"tls"`
		} `json:"outbounds"`
	}
	if err := json.Unmarshal(body, &cfg); err != nil {
		t.Fatal(err)
	}
	if o := cfg.Outbounds; len(o) != 5 || !slices.Equal(o[1].Outbounds, []string{o[3].Tag, o[4].Tag}) || o[4].TLS.ALPN != nil ||
		strings.Join(o[4].TLS.Certificate, "\n") != strings.TrimSpace(certPEM) {
		t.Errorf("sing-box 出站: %+v", o)
	}
}

func TestUntrustedCert(t *testing.T) {
	certPEM, _ := selfSigned(t, []string{"a.example.com"}, nil, "ec") // 有效期为 2026-01-01 至 2026-04-01
	valid := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		now        time.Time
		source     CertSource
		serverName string
		want       bool
	}{
		"自签":   {valid, CertUpload, "a.example.com", true},
		"过期":   {valid.AddDate(1, 0, 0), CertUpload, "a.example.com", false},
		"域名不符": {valid, CertUpload, "b.example.com", false},
		"自动申请": {valid, CertACME, "a.example.com", false},
	} {
		s := &SubscriptionService{users: &UserService{now: func() time.Time { return c.now }}}
		got, err := s.untrusted(&model.Certificate{Source: string(c.source), CertPEM: certPEM}, c.serverName)
		if err != nil || (got != nil) != c.want {
			t.Errorf("%s: 期望 %v，得到 %v %v", name, c.want, got != nil, err)
		}
	}
}

type subFixture struct {
	db   *gorm.DB
	subs *SubscriptionService
	user *model.User
}

// newSubFixture 建一个用户，套餐含分组 1、2；节点 1 同时在两个分组，节点 2 在分组 2，节点 3 在套餐之外的分组 3
func newSubFixture(t *testing.T) *subFixture {
	t.Helper()
	db := newTestDB(t)
	users, err := NewUserService(db, func() time.Time { return time.Now().UTC() })
	if err != nil {
		t.Fatal(err)
	}
	plan := model.Plan{Name: "p"}
	create(t, db, &plan)
	create(t, db, &[]model.PlanGroup{{PlanID: plan.ID, GroupID: 1}, {PlanID: plan.ID, GroupID: 2}})
	create(t, db, &[]model.Node{{Name: "n1", Address: "a", Token: "1"}, {Name: "n2", Address: "b", Token: "2"}, {Name: "n3", Address: "c", Token: "3"}})
	create(t, db, &[]model.NodeGroupMember{{GroupID: 1, NodeID: 1}, {GroupID: 2, NodeID: 1}, {GroupID: 2, NodeID: 2}, {GroupID: 3, NodeID: 3}})
	r, err := users.Create(UserInput{Username: "a", Role: model.RoleUser, Enabled: true, PlanID: plan.ID})
	if err != nil {
		t.Fatal(err)
	}
	return &subFixture{db: db, subs: NewSubscriptionService(db, users), user: &r.User}
}

func create(t *testing.T, db *gorm.DB, v any) {
	t.Helper()
	if err := db.Create(v).Error; err != nil {
		t.Fatal(err)
	}
}

func (f *subFixture) inbound(t *testing.T, nodeID uint, port uint16, edit func(*InboundInput)) {
	t.Helper()
	in := InboundInput{Enabled: true, Inbound: proxy.Inbound{
		Port: port, Protocol: proxy.VLESS, Core: proxy.Xray, Transport: proxy.Transport{Type: proxy.TCP}, Security: proxy.Security{Type: proxy.SecurityNone},
	}}
	if edit != nil {
		edit(&in)
	}
	if err := in.normalize(); err != nil {
		t.Fatal(err)
	}
	row := model.Inbound{NodeID: nodeID}
	if err := in.apply(&row); err != nil {
		t.Fatal(err)
	}
	create(t, f.db, &row)
}

func TestSubscriptionScope(t *testing.T) {
	f := newSubFixture(t)
	create(t, f.db, &model.Certificate{Name: "c", Source: string(CertACME), Domains: `["a.example.com"]`})
	f.inbound(t, 2, 1, nil)
	f.inbound(t, 1, 1, nil)
	f.inbound(t, 1, 2, nil)
	f.inbound(t, 1, 3, func(in *InboundInput) { in.Remark = "备注" })
	f.inbound(t, 1, 4, func(in *InboundInput) { in.Enabled = false })
	f.inbound(t, 1, 5, func(in *InboundInput) { in.Listen = "127.0.0.2" })
	f.inbound(t, 1, 6, func(in *InboundInput) { in.Listen = "::1" })
	f.inbound(t, 1, 7, func(in *InboundInput) { in.Security = tlsSecurity() })
	f.inbound(t, 3, 1, nil)

	endpoints, err := f.subs.endpoints(f.user)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range endpoints {
		names = append(names, e.Name)
	}
	if want := []string{"n1 VLESS", "n1 VLESS 2", "n1 备注", "n2 VLESS"}; !slices.Equal(names, want) {
		t.Fatalf("得到 %v，期望 %v", names, want)
	}

	// 当前格式不支持的入站不输出；一个都不剩时返回错误
	if _, _, err := f.subs.Content(f.user.SubToken, FormatSingBox); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("1 = 1").Delete(&model.Inbound{}).Error; err != nil {
		t.Fatal(err)
	}
	f.inbound(t, 1, 1, func(in *InboundInput) { in.Transport = proxy.Transport{Type: proxy.XHTTP, Path: "/"} })
	if _, _, err := f.subs.Content(f.user.SubToken, FormatSingBox); !errors.Is(err, ErrSubscriptionUnavailable) {
		t.Fatalf("sing-box 没有可用入站: %v", err)
	}
	if body, _, err := f.subs.Content(f.user.SubToken, FormatLinks); err != nil || len(body) == 0 {
		t.Fatalf("通用格式应包含 XHTTP: %v", err)
	}
}

func TestSubscriptionStatus(t *testing.T) {
	f := newSubFixture(t)
	f.inbound(t, 1, 1, nil)
	content := func() error {
		_, _, err := f.subs.Content(f.user.SubToken, FormatLinks)
		return err
	}
	if err := content(); err != nil {
		t.Fatal(err)
	}
	past := time.Now().UTC().Add(-time.Hour)
	for name, fields := range map[string]map[string]any{
		"已禁用": {"enabled": false},
		"无套餐": {"plan_id": 0},
		"已到期": {"expire_at": past},
	} {
		reset := map[string]any{"enabled": true, "plan_id": f.user.PlanID, "expire_at": nil}
		if err := f.db.Model(f.user).Updates(fields).Error; err != nil {
			t.Fatal(err)
		}
		if err := content(); !errors.Is(err, ErrSubscriptionUnavailable) {
			t.Errorf("%s: %v", name, err)
		}
		if err := f.db.Model(&model.User{ID: f.user.ID}).Updates(reset).Error; err != nil {
			t.Fatal(err)
		}
		f.user.PlanID = reset["plan_id"].(uint)
	}
	if err := f.db.Model(&model.Plan{ID: f.user.PlanID}).Update("traffic_limit", 10).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.User{ID: f.user.ID}).Update("traffic_up", 10).Error; err != nil {
		t.Fatal(err)
	}
	if err := content(); !errors.Is(err, ErrSubscriptionUnavailable) {
		t.Errorf("流量用完: %v", err)
	}
	for _, token := range []string{"", "nope"} {
		if _, _, err := f.subs.Content(token, FormatLinks); !errors.Is(err, ErrSubscriptionNotFound) {
			t.Errorf("令牌 %q: %v", token, err)
		}
	}
}

func TestSubscriptionReset(t *testing.T) {
	f := newSubFixture(t)
	f.inbound(t, 1, 1, nil)
	r, err := f.subs.users.ResetUUID(f.user.ID)
	if err != nil || r.UUID == f.user.UUID || r.SubToken != f.user.SubToken {
		t.Fatalf("重置 UUID 不应更换令牌: %+v %v", r, err)
	}
	token, err := f.subs.Reset(f.user.ID)
	if err != nil || token == f.user.SubToken {
		t.Fatalf("重置订阅地址应更换令牌: %v", err)
	}
	if _, user, err := f.subs.Content(token, FormatLinks); err != nil || user.UUID == r.UUID {
		t.Fatalf("重置订阅地址应同时更换 UUID: %v", err)
	}
	if _, _, err := f.subs.Content(f.user.SubToken, FormatLinks); !errors.Is(err, ErrSubscriptionNotFound) {
		t.Fatalf("旧令牌应失效: %v", err)
	}
}

// TestFillSubTokens 已有多个用户的库加列后，每个用户都有不同的令牌
func TestFillSubTokens(t *testing.T) {
	db := newTestDB(t)
	if err := db.Migrator().DropColumn(&model.User{}, "sub_token"); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		create(t, db.Omit("SubToken"), &model.User{Username: fmt.Sprint(i), UUID: fmt.Sprint(i), Role: model.RoleUser})
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatal(err)
	}
	users, err := NewUserService(db, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := users.EnsureAdmin(); err != nil {
		t.Fatal(err)
	}
	var tokens []string
	if err := db.Model(&model.User{}).Pluck("sub_token", &tokens).Error; err != nil {
		t.Fatal(err)
	}
	slices.Sort(tokens)
	if len(slices.Compact(tokens)) != 3 || len(tokens[0]) != 64 {
		t.Fatalf("令牌: %v", tokens)
	}
}
