package service

import (
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"x-ui/proxy"
)

// singBoxGroup 是模板里的一个出站，只列出填入节点需要的字段。
// include、exclude 是模板的写法，不属于 sing-box 的配置
type singBoxGroup struct {
	Type      string   `json:"type"`
	Outbounds []string `json:"outbounds"`
	Include   string   `json:"include"`
	Exclude   string   `json:"exclude"`
}

// members 返回填入节点后的成员。include、exclude 可以写成 /正则/修饰符，不带斜杠时不区分大小写
func (g *singBoxGroup) members(names []string) ([]string, error) {
	var filter nodeFilter
	for _, p := range []struct {
		expr string
		list *[]*regexp.Regexp
	}{{g.Include, &filter.include}, {g.Exclude, &filter.exclude}} {
		if p.expr == "" {
			continue
		}
		m := delimitedPattern.FindStringSubmatch(p.expr)
		if m == nil {
			m = []string{"", p.expr, "i"}
		}
		re, err := filter.compile(m)
		if err != nil {
			return nil, err
		}
		*p.list = append(*p.list, re)
	}
	return filter.fill(g.Outbounds, names), nil
}

// fillSingBox 把节点填进 selector、urltest 出站，并追加到出站列表
func (t *SubscriptionTemplate) fillSingBox(nodes []object, names []string) ([]byte, error) {
	var typed struct {
		Outbounds []singBoxGroup `json:"outbounds"`
	}
	if err := json.Unmarshal([]byte(t.Content), &typed); err != nil {
		return nil, err
	}
	var cfg object
	// 数字原样输出，转成 float64 会丢失精度
	dec := json.NewDecoder(strings.NewReader(t.Content))
	dec.UseNumber()
	if err := dec.Decode(&cfg); err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, errors.New("最外层应为对象")
	}
	outbounds, _ := cfg["outbounds"].([]any)
	// 解码到结构体时键名不区分大小写，Outbounds 会被当作 outbounds
	if len(outbounds) != len(typed.Outbounds) {
		return nil, errors.New("outbounds 重复")
	}
	for i, item := range outbounds {
		out, ok := item.(object)
		if !ok {
			return nil, fmt.Errorf("第 %d 个出站应为对象", i+1)
		}
		g := typed.Outbounds[i]
		if g.Type != "selector" && g.Type != "urltest" {
			continue
		}
		members, err := g.members(names)
		if err != nil {
			return nil, err
		}
		out["outbounds"] = members
		delete(out, "include")
		delete(out, "exclude")
	}
	for _, n := range nodes {
		outbounds = append(outbounds, n)
	}
	cfg["outbounds"] = outbounds
	return json.MarshalIndent(cfg, "", "  ")
}

// singBox 返回 sing-box 的出站配置，客户端不支持时返回 nil。
// sing-box 遇到未知字段会拒绝整份配置，只能使用 1.12 已有的字段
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
