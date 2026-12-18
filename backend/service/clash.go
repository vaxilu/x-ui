package service

import (
	"go.yaml.in/yaml/v3"

	"x-ui/proxy"
)

// object 是输出到客户端配置里的对象
type object = map[string]any

// proxyGroup 是客户端里供用户选择节点的分组。节点名总含空格，不会与它重名
const proxyGroup = "Proxy"

// encodeClash 生成 mihomo 的配置，内网地址直连，其余走代理。端口、DNS、TUN 由客户端决定
func encodeClash(endpoints []*endpoint, stash bool) ([]byte, error) {
	proxies := make([]object, len(endpoints))
	names := make([]string, len(endpoints))
	for i, e := range endpoints {
		proxies[i], names[i] = e.clash(stash), e.Name
	}
	return yaml.Marshal(struct {
		Proxies     []object `yaml:"proxies"`
		ProxyGroups []object `yaml:"proxy-groups"`
		Rules       []string `yaml:"rules"`
	}{
		Proxies:     proxies,
		ProxyGroups: []object{{"name": proxyGroup, "type": "select", "proxies": names}},
		Rules: []string{
			"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
			"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
			"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
			"IP-CIDR,169.254.0.0/16,DIRECT,no-resolve",
			"IP-CIDR6,::1/128,DIRECT,no-resolve",
			"IP-CIDR6,fc00::/7,DIRECT,no-resolve",
			"IP-CIDR6,fe80::/10,DIRECT,no-resolve",
			"MATCH," + proxyGroup,
		},
	})
}

// clash 返回 mihomo 的节点配置，stash 为 true 时按 Stash 调整；客户端不支持时返回 nil
func (e *endpoint) clash(stash bool) object {
	p := object{"name": e.Name, "server": e.Address, "port": e.Port, "udp": true}
	switch e.Protocol {
	case proxy.VLESS:
		p["type"], p["uuid"], p["packet-encoding"] = "vless", e.UUID, "xudp"
		if e.flow != "" {
			p["flow"] = e.flow
		}
	case proxy.VMess:
		p["type"], p["uuid"], p["packet-encoding"] = "vmess", e.UUID, "xudp"
		p["alterId"], p["cipher"] = 0, "auto"
	case proxy.Trojan:
		// mihomo 的 Trojan 总是使用 TLS
		if e.Security.Type == proxy.SecurityNone {
			return nil
		}
		p["type"], p["password"] = "trojan", e.UUID
	case proxy.Shadowsocks:
		if !e.plainTCP() {
			return nil
		}
		p["type"], p["cipher"], p["password"] = "ss", e.ss.Method, e.ssPassword()
		return p
	}

	t := e.Transport
	switch t.Type {
	case proxy.TCP:
	case proxy.WebSocket, proxy.HTTPUpgrade:
		ws := object{"path": t.Path}
		if t.Host != "" {
			ws["headers"] = object{"Host": t.Host}
		}
		if t.Type == proxy.HTTPUpgrade {
			if stash {
				return nil
			}
			ws["v2ray-http-upgrade"] = true
		}
		p["network"], p["ws-opts"] = "ws", ws
	case proxy.GRPC:
		p["network"], p["grpc-opts"] = "grpc", object{"grpc-service-name": t.ServiceName}
	case proxy.XHTTP:
		if e.Protocol != proxy.VLESS {
			return nil
		}
		xhttp := object{"path": t.Path, "mode": t.Mode}
		if t.Host != "" {
			xhttp["host"] = t.Host
		}
		p["network"], p["xhttp-opts"] = "xhttp", xhttp
	}

	if e.Security.Type == proxy.SecurityNone {
		return p
	}
	p["tls"], p["client-fingerprint"] = true, clientFingerprint
	if e.Protocol != proxy.Trojan {
		p["servername"] = e.serverName()
	}
	if e.Protocol == proxy.Trojan || stash {
		p["sni"] = e.serverName()
	}
	if alpn := e.alpn(); len(alpn) > 0 {
		p["alpn"] = alpn
	}
	if sum := e.certSHA256(); sum != "" {
		if stash {
			p["server-cert-fingerprint"] = sum
		} else {
			p["fingerprint"] = sum
		}
	}
	if r := e.Security.Reality; r != nil {
		p["reality-opts"] = object{"public-key": e.publicKey, "short-id": r.ShortIDs[0]}
	}
	return p
}
