package proxy

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
)

func TestMatrix(t *testing.T) {
	for _, c := range []struct {
		p    Protocol
		core Core
		ok   bool
	}{
		{VLESS, Xray, true}, {"hysteria2", Xray, false}, {VMess, "sing-box", false},
	} {
		if _, ok := Lookup(c.p, c.core); ok != c.ok {
			t.Errorf("%s/%s 支持=%v，期望 %v", c.p, c.core, ok, c.ok)
		}
	}
	ss, _ := Lookup(Shadowsocks, Xray)
	if !slices.Contains(ss.Options.Methods, "2022-blake3-aes-128-gcm") || len(ssAEADMethods) != 3 {
		t.Errorf("Xray 应支持 SS 2022，且不能改动共享的 AEAD 列表: %v", ss.Options.Methods)
	}
}

const testKey = "2KZ1yDEEAxPdETnRKTOy1yGjPRF9MKaypgGrxlvtUlk"

func reality() Security {
	return Security{Type: SecurityReality, Reality: &Reality{
		Target: "www.example.com:443", ServerNames: []string{" www.example.com "}, PrivateKey: testKey, ShortIDs: []string{"", "AB12"},
	}}
}

func tls() Security {
	return Security{Type: SecurityTLS, TLS: &TLS{CertificateID: 1, ServerName: "A.example.com", ALPN: []string{"h2", "h2"}}}
}

func TestNormalize(t *testing.T) {
	vision := json.RawMessage(`{"flow":"xtls-rprx-vision"}`)
	cases := []struct {
		name  string
		in    Inbound
		field string // 为空表示应通过
	}{
		{"VLESS REALITY Vision", Inbound{Port: 443, Protocol: VLESS, Core: Xray, Transport: Transport{Type: TCP}, Security: reality(), Settings: vision}, ""},
		{"端口为 0", Inbound{Protocol: VMess, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityNone}}, "port"},
		{"监听地址不是 IP", Inbound{Port: 1, Listen: "localhost", Protocol: VMess, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityNone}}, "listen"},
		{"未知协议", Inbound{Port: 1, Protocol: "socks", Core: Xray}, "protocol"},
		{"未知内核", Inbound{Port: 1, Protocol: VMess, Core: "sing-box"}, "core"},
		{"Trojan 不支持 REALITY", Inbound{Port: 1, Protocol: Trojan, Core: Xray, Transport: Transport{Type: TCP}, Security: reality()}, "security.type"},
		{"REALITY 不能用 WebSocket", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: WebSocket, Path: "/ws"}, Security: reality()}, "security.type"},
		{"Vision 不能用 WebSocket", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: WebSocket, Path: "/ws"}, Security: tls(), Settings: vision}, "settings.flow"},
		{"Vision 需要安全层", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityNone}, Settings: vision}, "settings.flow"},
		{"WebSocket 路径缺少 /", Inbound{Port: 1, Protocol: VMess, Core: Xray, Transport: Transport{Type: WebSocket, Path: "ws"}, Security: Security{Type: SecurityNone}}, "transport.path"},
		{"gRPC 缺少服务名", Inbound{Port: 1, Protocol: VMess, Core: Xray, Transport: Transport{Type: GRPC}, Security: Security{Type: SecurityNone}}, "transport.service_name"},
		{"XHTTP 模式不支持", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: XHTTP, Path: "/x", Mode: "x"}, Security: Security{Type: SecurityNone}}, "transport.mode"},
		{"TLS 缺少配置", Inbound{Port: 1, Protocol: Trojan, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityTLS}}, "security.tls"},
		{"TLS 未选证书", Inbound{Port: 1, Protocol: Trojan, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityTLS, TLS: &TLS{ServerName: "a.com"}}}, "security.tls.certificate_id"},
		{"TLS ALPN 不支持", Inbound{Port: 1, Protocol: Trojan, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityTLS, TLS: &TLS{CertificateID: 1, ServerName: "a.com", ALPN: []string{"spdy"}}}}, "security.tls.alpn"},
		{"REALITY 目标缺少端口", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityReality, Reality: &Reality{Target: "a.com", ServerNames: []string{"a.com"}, PrivateKey: testKey, ShortIDs: []string{""}}}}, "security.reality.target"},
		{"REALITY 私钥不对", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityReality, Reality: &Reality{Target: "a.com:443", ServerNames: []string{"a.com"}, PrivateKey: "abc", ShortIDs: []string{""}}}}, "security.reality.private_key"},
		{"REALITY short ID 长度为奇数", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityReality, Reality: &Reality{Target: "a.com:443", ServerNames: []string{"a.com"}, PrivateKey: testKey, ShortIDs: []string{"abc"}}}}, "security.reality.short_ids"},
		{"REALITY short ID 超过 16 位", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityReality, Reality: &Reality{Target: "a.com:443", ServerNames: []string{"a.com"}, PrivateKey: testKey, ShortIDs: []string{"0123456789abcdef01"}}}}, "security.reality.short_ids"},
		{"SS AEAD", Inbound{Port: 1, Protocol: Shadowsocks, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityNone}, Settings: json.RawMessage(`{"method":"aes-256-gcm"}`)}, ""},
		{"SS AEAD 不需要密钥", Inbound{Port: 1, Protocol: Shadowsocks, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityNone}, Settings: json.RawMessage(`{"method":"aes-256-gcm","password":"x"}`)}, "settings.password"},
		{"SS 2022 密钥长度", Inbound{Port: 1, Protocol: Shadowsocks, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityNone}, Settings: json.RawMessage(`{"method":"2022-blake3-aes-256-gcm","password":"AAAAAAAAAAAAAAAAAAAAAA=="}`)}, "settings.password"},
		{"SS 2022", Inbound{Port: 1, Protocol: Shadowsocks, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityNone}, Settings: json.RawMessage(`{"method":"2022-blake3-aes-128-gcm","password":"AAAAAAAAAAAAAAAAAAAAAA=="}`)}, ""},
		{"settings 不是对象", Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: TCP}, Security: Security{Type: SecurityNone}, Settings: json.RawMessage(`[]`)}, "settings"},
	}
	for _, c := range cases {
		err := c.in.Normalize()
		var e *Error
		switch {
		case c.field == "" && err != nil:
			t.Errorf("%s: 期望通过，得到 %v", c.name, err)
		case c.field != "" && (!errors.As(err, &e) || e.Field != c.field):
			t.Errorf("%s: 期望字段 %s 出错，得到 %v", c.name, c.field, err)
		}
	}
}

func TestNormalizeCleansFields(t *testing.T) {
	in := Inbound{
		Port: 443, Listen: " ::1 ", Protocol: Shadowsocks, Core: Xray,
		Transport: Transport{Type: TCP, Path: "/ws"},
		Security:  Security{Type: SecurityTLS, TLS: tls().TLS, Reality: reality().Reality},
		Settings:  json.RawMessage(`{"method":"aes-128-gcm","unknown":1}`),
	}
	if err := in.Normalize(); err != nil {
		t.Fatal(err)
	}
	if in.Listen != "::1" || in.Transport != (Transport{Type: TCP}) || in.Security.Reality != nil || !slices.Equal(in.Security.TLS.ALPN, []string{"h2"}) || in.Security.TLS.ServerName != "a.example.com" {
		t.Fatalf("应去空白、丢弃无关字段、ALPN 去重、域名转小写: %+v %+v", in, in.Security.TLS)
	}
	if string(in.Settings) != `{"method":"aes-128-gcm","password":""}` {
		t.Fatalf("settings 应按协议结构重新编码: %s", in.Settings)
	}

	x := Inbound{Port: 1, Protocol: VLESS, Core: Xray, Transport: Transport{Type: XHTTP, Path: "/x", ServiceName: "s"}, Security: reality()}
	if err := x.Normalize(); err != nil {
		t.Fatal(err)
	}
	r := x.Security.Reality
	if x.Transport != (Transport{Type: XHTTP, Path: "/x", Mode: "auto"}) || r.ServerNames[0] != "www.example.com" || r.ShortIDs[1] != "ab12" || string(x.Settings) != `{"flow":""}` {
		t.Fatalf("XHTTP 默认模式、REALITY 字段整理: %+v %+v %s", x.Transport, r, x.Settings)
	}
}

func TestRealityKeyPair(t *testing.T) {
	kp, err := NewRealityKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	pub, err := (&Reality{PrivateKey: kp.PrivateKey}).PublicKey()
	if err != nil || pub != kp.PublicKey || len(kp.PrivateKey) != 43 {
		t.Fatalf("公钥应能由私钥推导: %+v %s %v", kp, pub, err)
	}
}
