// Package proxy 定义与内核无关的入站配置、协议与内核的支持矩阵，以及配置校验。
// 面板和内核程序共用这里的定义，保证两边的校验规则一致。
package proxy

// Protocol 是客户端与节点之间的代理协议
type Protocol string

const (
	VLESS       Protocol = "vless"
	VMess       Protocol = "vmess"
	Trojan      Protocol = "trojan"
	Shadowsocks Protocol = "shadowsocks"
)

var Protocols = []Protocol{VLESS, VMess, Trojan, Shadowsocks}

// Core 是实际运行代理的内核
type Core string

const (
	Xray Core = "xray"
)

var Cores = []Core{Xray}

type TransportType string

const (
	TCP         TransportType = "tcp"
	WebSocket   TransportType = "ws"
	GRPC        TransportType = "grpc"
	HTTPUpgrade TransportType = "httpupgrade"
	XHTTP       TransportType = "xhttp"
)

// allowsReality 判断传输方式能否使用 REALITY，由 REALITY 的实现决定
func (t TransportType) allowsReality() bool {
	switch t {
	case TCP, GRPC, XHTTP:
		return true
	case WebSocket, HTTPUpgrade:
		return false
	}
	return false
}

type SecurityType string

const (
	SecurityNone    SecurityType = "none"
	SecurityTLS     SecurityType = "tls"
	SecurityReality SecurityType = "reality"
)

const (
	FlowNone   = ""
	FlowVision = "xtls-rprx-vision"
)

var (
	ssAEADMethods = []string{"aes-128-gcm", "aes-256-gcm", "chacha20-ietf-poly1305"}
	// ss2022KeyLen 是 Shadowsocks 2022 各加密方式的密钥字节数；协议规定 chacha20 不支持多用户，所以不收录
	ss2022KeyLen = map[string]int{
		"2022-blake3-aes-128-gcm": 16,
		"2022-blake3-aes-256-gcm": 32,
	}
	ss2022Methods = []string{"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm"}
	xhttpModes    = []string{"auto", "packet-up", "stream-up", "stream-one"}
	tlsALPNs      = []string{"h2", "http/1.1", "h3"}
)
