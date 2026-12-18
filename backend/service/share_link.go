package service

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"

	"x-ui/backend/model"
	"x-ui/proxy"
)

// clientFingerprint 是客户端模拟的 TLS 指纹
const clientFingerprint = "chrome"

// endpoint 是一个用户连接一个入站所需的全部信息
type endpoint struct {
	proxy.Inbound
	Name    string
	Address string
	UUID    string
	// 不受客户端信任的叶子证书，证书受信任时为 nil
	Untrusted *x509.Certificate

	flow string
	ss   proxy.ShadowsocksSettings
	// REALITY 公钥，其他安全层为空
	publicKey string
}

func newEndpoint(node model.Node, r *InboundRecord, uuid string) (*endpoint, error) {
	e := &endpoint{Inbound: r.Inbound, Address: node.Address, UUID: uuid}
	if host, err := idna.Lookup.ToASCII(node.Address); err == nil {
		e.Address = host
	}
	var label string
	var err error
	switch r.Protocol {
	case proxy.VLESS:
		label = "VLESS"
		var settings proxy.VLESSSettings
		err = json.Unmarshal(r.Settings, &settings)
		e.flow = settings.Flow
	case proxy.VMess:
		label = "VMess"
	case proxy.Trojan:
		label = "Trojan"
	case proxy.Shadowsocks:
		label = "Shadowsocks"
		err = json.Unmarshal(r.Settings, &e.ss)
	}
	if err != nil {
		return nil, err
	}
	if r.Remark != "" {
		label = r.Remark
	}
	e.Name = node.Name + " " + label
	if r.Security.Reality != nil {
		e.publicKey, err = r.Security.Reality.PublicKey()
	}
	return e, err
}

func (e *endpoint) supports(f SubscriptionFormat) bool {
	switch f {
	case FormatLinks:
		return e.link() != ""
	case FormatClash:
		return e.clash(false) != nil
	case FormatStash:
		return e.clash(true) != nil
	case FormatSingBox:
		return e.singBox() != nil
	default:
		return false
	}
}

// plainTCP 判断是否为不加 TLS 的 TCP。Shadowsocks 的其他组合要靠插件才能表示，没有通用写法
func (e *endpoint) plainTCP() bool {
	return e.Transport.Type == proxy.TCP && e.Security.Type == proxy.SecurityNone
}

// serverName 返回 TLS 或 REALITY 的 SNI，没有安全层时为空
func (e *endpoint) serverName() string {
	switch e.Security.Type {
	case proxy.SecurityTLS:
		return e.Security.TLS.ServerName
	case proxy.SecurityReality:
		return e.Security.Reality.ServerNames[0]
	case proxy.SecurityNone:
	}
	return ""
}

// alpn 返回客户端要使用的 ALPN，为空时由客户端按传输方式选择。WebSocket、HTTPUpgrade 只能用 http/1.1，
// gRPC 只能用 h2，照搬服务端的列表会让部分客户端协商出错误的协议
func (e *endpoint) alpn() []string {
	if e.Security.TLS == nil {
		return nil
	}
	switch e.Transport.Type {
	case proxy.TCP, proxy.XHTTP:
		return e.Security.TLS.ALPN
	case proxy.WebSocket, proxy.HTTPUpgrade, proxy.GRPC:
	}
	return nil
}

// certSHA256 返回不受信任的证书的 SHA-256 指纹，证书受信任时为空
func (e *endpoint) certSHA256() string {
	if e.Untrusted == nil {
		return ""
	}
	sum := sha256.Sum256(e.Untrusted.Raw)
	return hex.EncodeToString(sum[:])
}

func (e *endpoint) ssPassword() string {
	password := e.ss.UserPassword(e.UUID)
	if e.ss.Is2022() {
		return e.ss.Password + ":" + password
	}
	return password
}

// link 返回分享链接，没有通用写法时返回空串
func (e *endpoint) link() string {
	switch e.Protocol {
	case proxy.VLESS:
		q := linkQuery{}
		q.add("encryption", "none")
		q.add("flow", e.flow)
		return e.uri("vless", e.UUID, e.streamQuery(q))
	case proxy.Trojan:
		return e.uri("trojan", e.UUID, e.streamQuery(linkQuery{}))
	case proxy.VMess:
		return e.vmessLink()
	case proxy.Shadowsocks:
		if !e.plainTCP() {
			return ""
		}
		user := base64.RawURLEncoding.EncodeToString([]byte(e.ss.Method + ":" + e.ssPassword()))
		if e.ss.Is2022() {
			// SIP002 规定 2022 的方法和密码不能用 base64，只能百分号编码
			user = e.ss.Method + ":" + escapeLink(e.ssPassword())
		}
		return e.uri("ss", user, nil)
	}
	return ""
}

func (e *endpoint) uri(scheme, user string, q linkQuery) string {
	link := scheme + "://" + user + "@" + net.JoinHostPort(e.Address, strconv.Itoa(int(e.Port)))
	if len(q) > 0 {
		link += "?" + strings.Join(q, "&")
	}
	return link + "#" + escapeLink(e.Name)
}

func (e *endpoint) streamQuery(q linkQuery) linkQuery {
	t := e.Transport
	q.add("type", string(t.Type))
	switch t.Type {
	case proxy.TCP:
	case proxy.WebSocket, proxy.HTTPUpgrade:
		q.add("path", t.Path)
		q.add("host", t.Host)
	case proxy.XHTTP:
		q.add("path", t.Path)
		q.add("host", t.Host)
		q.add("mode", t.Mode)
	case proxy.GRPC:
		q.add("serviceName", t.ServiceName)
	}
	q.add("security", string(e.Security.Type))
	q.add("sni", e.serverName())
	switch e.Security.Type {
	case proxy.SecurityNone:
	case proxy.SecurityTLS:
		q.add("fp", clientFingerprint)
		q.add("alpn", strings.Join(e.alpn(), ","))
		q.add("pcs", e.certSHA256())
	case proxy.SecurityReality:
		q.add("fp", clientFingerprint)
		q.add("pbk", e.publicKey)
		q.add("sid", e.Security.Reality.ShortIDs[0])
	}
	return q
}

// vmessLink 使用 v2rayN 的 base64 JSON 格式，支持它的客户端比 URL 格式多
func (e *endpoint) vmessLink() string {
	t := e.Transport
	v := struct {
		V    string `json:"v"`
		PS   string `json:"ps"`
		Add  string `json:"add"`
		Port uint16 `json:"port"`
		ID   string `json:"id"`
		Aid  int    `json:"aid"`
		Scy  string `json:"scy"`
		Net  string `json:"net"`
		Type string `json:"type"`
		Host string `json:"host"`
		Path string `json:"path"`
		TLS  string `json:"tls"`
		SNI  string `json:"sni,omitempty"`
		ALPN string `json:"alpn,omitempty"`
		FP   string `json:"fp,omitempty"`
		PCS  string `json:"pcs,omitempty"`
	}{
		V: "2", PS: e.Name, Add: e.Address, Port: e.Port, ID: e.UUID, Scy: "auto",
		Net: string(t.Type), Type: "none", Host: t.Host, Path: t.Path,
	}
	switch t.Type {
	case proxy.TCP, proxy.WebSocket, proxy.HTTPUpgrade:
	case proxy.XHTTP:
		v.Type = t.Mode
	case proxy.GRPC:
		v.Type, v.Path = "gun", t.ServiceName
	}
	if e.Security.TLS != nil {
		v.TLS, v.SNI, v.FP = "tls", e.serverName(), clientFingerprint
		v.ALPN, v.PCS = strings.Join(e.alpn(), ","), e.certSHA256()
	}
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // 只含字符串和整数，编码不会失败
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(b)
}

// linkQuery 是分享链接的查询参数，按添加顺序输出
type linkQuery []string

// add 添加参数；分享链接标准不允许空值，值为空时忽略
func (q *linkQuery) add(key, value string) {
	if value != "" {
		*q = append(*q, key+"="+escapeLink(value))
	}
}

// escapeLink 按 encodeURIComponent 的规则编码。url.QueryEscape 把空格写成 +，部分客户端不会还原
func escapeLink(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}
