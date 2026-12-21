package service

import (
	"errors"
	"fmt"

	"go.yaml.in/yaml/v3"

	"x-ui/proxy"
)

// object 是输出到客户端配置里的对象
type object = map[string]any

// clashGroup 是模板里的一个代理分组，只列出填入节点需要的字段
type clashGroup struct {
	Proxies           []string `yaml:"proxies"`
	IncludeAll        bool     `yaml:"include-all"`
	IncludeAllProxies bool     `yaml:"include-all-proxies"`
}

// members 返回填入节点后的成员：写成 /正则/ 的成员换成名称匹配的节点，没有这种成员时加入全部节点
func (g *clashGroup) members(names []string) ([]string, error) {
	var filter nodeFilter
	var fixed []string
	for _, p := range g.Proxies {
		m := delimitedPattern.FindStringSubmatch(p)
		if m == nil {
			fixed = append(fixed, p)
			continue
		}
		re, err := filter.compile(m)
		if err != nil {
			return nil, err
		}
		filter.include = append(filter.include, re)
	}
	return filter.fill(fixed, names), nil
}

// fillClash 在 YAML 节点树上修改，保留模板的键顺序：nameserver-policy 等配置按顺序匹配
func (t *SubscriptionTemplate) fillClash(nodes []object, names []string) ([]byte, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(t.Content), &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("最外层应为映射")
	}
	root := doc.Content[0]
	var cfg struct {
		Proxies []object     `yaml:"proxies"`
		Groups  []clashGroup `yaml:"proxy-groups"`
	}
	if err := root.Decode(&cfg); err != nil {
		return nil, err
	}
	if err := t.appendYAML(root, "proxies", nodes); err != nil {
		return nil, err
	}
	for i, group := range t.yamlField(root, "proxy-groups").Content {
		if group.Kind == yaml.AliasNode {
			group = group.Alias
		}
		if group.Kind != yaml.MappingNode {
			return nil, fmt.Errorf("第 %d 个分组应为映射", i+1)
		}
		g := cfg.Groups[i]
		// 这样的分组由客户端按 filter 加入节点
		if g.IncludeAll || g.IncludeAllProxies {
			continue
		}
		members, err := g.members(names)
		if err != nil {
			return nil, err
		}
		t.yamlField(group, "proxies").Content = nil
		if err := t.appendYAML(group, "proxies", members); err != nil {
			return nil, err
		}
	}
	return yaml.Marshal(&doc)
}

// yamlField 返回映射里 key 的值，没有时添加一个空值
func (*SubscriptionTemplate) yamlField(m *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == key {
			if v := m.Content[i+1]; v.Kind != yaml.AliasNode {
				return v
			}
			return m.Content[i+1].Alias
		}
	}
	v := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null"}
	m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: key}, v)
	return v
}

// appendYAML 在映射里 key 对应的列表末尾追加 items，值为空时视为空列表
func (t *SubscriptionTemplate) appendYAML(m *yaml.Node, key string, items any) error {
	var list yaml.Node
	if err := list.Encode(items); err != nil {
		return err
	}
	v := t.yamlField(m, key)
	*v = yaml.Node{Kind: yaml.SequenceNode, Anchor: v.Anchor, Content: append(v.Content, list.Content...)}
	return nil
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
