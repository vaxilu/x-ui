package service

import (
	"encoding/json"
	"encoding/pem"
	"strings"

	"x-ui/proxy"
)

// encodeSingBox 生成 sing-box 1.12 及以上版本的完整配置，内网地址直连，其余走代理。
// sing-box 遇到未知字段会拒绝整份配置，只能使用 1.12 已有的字段
func encodeSingBox(endpoints []*endpoint) ([]byte, error) {
	names := make([]string, len(endpoints))
	outbounds := []object{
		{"type": "selector", "tag": proxyGroup, "outbounds": names},
		{"type": "direct", "tag": "direct"},
	}
	for i, e := range endpoints {
		names[i] = e.Name
		outbounds = append(outbounds, e.singBox())
	}
	return json.MarshalIndent(object{
		"dns": object{
			"servers": []object{
				{"type": "local", "tag": "local"},
				{"type": "tls", "tag": "remote", "server": "1.1.1.1", "detour": proxyGroup},
			},
			"final": "remote",
		},
		"inbounds": []object{{
			"type": "tun", "address": []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
			"auto_route": true, "strict_route": true,
		}},
		"outbounds": outbounds,
		"route": object{
			"rules": []object{
				{"action": "sniff"},
				{"protocol": "dns", "action": "hijack-dns"},
				{"ip_is_private": true, "outbound": "direct"},
			},
			"final": proxyGroup,
			// 节点地址是域名时用系统 DNS 解析，否则要先连上节点才能解析节点自己的地址
			"default_domain_resolver": "local",
			"auto_detect_interface":   true,
		},
	}, "", "  ")
}

// singBox 返回 sing-box 的出站配置，客户端不支持时返回 nil
func (e *endpoint) singBox() object {
	out := object{"tag": e.Name, "server": e.Address, "server_port": e.Port}
	switch e.Protocol {
	case proxy.VLESS:
		out["type"], out["uuid"], out["packet_encoding"] = "vless", e.UUID, "xudp"
		if e.flow != "" {
			out["flow"] = e.flow
		}
	case proxy.VMess:
		out["type"], out["uuid"], out["packet_encoding"] = "vmess", e.UUID, "xudp"
		out["security"], out["alter_id"] = "auto", 0
	case proxy.Trojan:
		out["type"], out["password"] = "trojan", e.UUID
	case proxy.Shadowsocks:
		if !e.plainTCP() {
			return nil
		}
		out["type"], out["method"], out["password"] = "shadowsocks", e.ss.Method, e.ssPassword()
		return out
	}

	t := e.Transport
	switch t.Type {
	case proxy.TCP:
	case proxy.WebSocket:
		ws := object{"type": "ws", "path": t.Path}
		if t.Host != "" {
			ws["headers"] = object{"Host": t.Host}
		}
		out["transport"] = ws
	case proxy.HTTPUpgrade:
		upgrade := object{"type": "httpupgrade", "path": t.Path}
		if t.Host != "" {
			upgrade["host"] = t.Host
		}
		out["transport"] = upgrade
	case proxy.GRPC:
		out["transport"] = object{"type": "grpc", "service_name": t.ServiceName}
	case proxy.XHTTP:
		return nil
	}

	if e.Security.Type == proxy.SecurityNone {
		return out
	}
	tls := object{
		"enabled": true, "server_name": e.serverName(),
		"utls": object{"enabled": true, "fingerprint": clientFingerprint},
	}
	if alpn := e.alpn(); len(alpn) > 0 {
		tls["alpn"] = alpn
	}
	if e.Untrusted != nil {
		block := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: e.Untrusted.Raw})
		tls["certificate"] = strings.Split(strings.TrimSpace(string(block)), "\n")
	}
	if r := e.Security.Reality; r != nil {
		tls["reality"] = object{"enabled": true, "public_key": e.publicKey, "short_id": r.ShortIDs[0]}
	}
	out["tls"] = tls
	return out
}
