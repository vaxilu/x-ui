package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/xtls/xray-core/common/protocol"
	xcore "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	"github.com/xtls/xray-core/proxy/shadowsocks"
	"github.com/xtls/xray-core/proxy/trojan"
	vlessin "github.com/xtls/xray-core/proxy/vless/inbound"
	vmessin "github.com/xtls/xray-core/proxy/vmess/inbound"

	"x-ui/proxy"
)

type object = map[string]any

// inboundSpec 是一个入站除用户以外的全部配置
type inboundSpec struct {
	In proxy.NodeInbound
	// 安全层不是 TLS 时为零值
	Cert proxy.Certificate
	ss   proxy.ShadowsocksSettings
	vl   proxy.VLESSSettings
}

func newInboundSpec(in proxy.NodeInbound, certs []proxy.Certificate) (*inboundSpec, error) {
	if err := in.Normalize(); err != nil {
		return nil, err
	}
	s := &inboundSpec{In: in}
	if tls := in.Security.TLS; tls != nil {
		i := slices.IndexFunc(certs, func(c proxy.Certificate) bool { return c.ID == tls.CertificateID })
		if i < 0 || certs[i].CertPEM == "" {
			return nil, errors.New("证书尚未签发")
		}
		s.Cert = certs[i]
	}
	var err error
	switch in.Protocol {
	case proxy.VLESS:
		err = json.Unmarshal(in.Settings, &s.vl)
	case proxy.Shadowsocks:
		err = json.Unmarshal(in.Settings, &s.ss)
	case proxy.VMess, proxy.Trojan:
	}
	return s, err
}

// equal 判断除用户以外的配置是否相同
func (s *inboundSpec) equal(o *inboundSpec) bool {
	a, errA := json.Marshal(s)
	b, errB := json.Marshal(o)
	return errA == nil && errB == nil && bytes.Equal(a, b)
}

// userListFrozen 表示运行中不能增删用户。Shadowsocks 2022 认证后按用户在列表中的位置取用户，
// 握手期间列表变化会把流量记到其他用户名下，或因越界使进程崩溃
func (s *inboundSpec) userListFrozen() bool {
	return s.In.Protocol == proxy.Shadowsocks && s.ss.Is2022()
}

// build 用 Xray 自己的解析器生成入站配置，users 不能为空：Shadowsocks 没有用户时会变成单用户模式
func (s *inboundSpec) build(tag string, users []proxy.NodeUser) (*xcore.InboundHandlerConfig, error) {
	clients := make([]object, len(users))
	for i, u := range users {
		clients[i] = s.client(u)
	}
	settings := object{"clients": clients}
	switch s.In.Protocol {
	case proxy.VLESS:
		settings["decryption"] = "none"
	case proxy.Shadowsocks:
		settings["network"] = "tcp,udp"
		if s.ss.Is2022() {
			settings["method"], settings["password"] = s.ss.Method, s.ss.Password
		}
	case proxy.VMess, proxy.Trojan:
	}
	b, err := json.Marshal(object{"inbounds": []object{{
		"tag": tag, "listen": s.listen(), "port": s.In.Port, "protocol": s.In.Protocol,
		"settings": settings, "streamSettings": s.stream(),
	}}})
	if err != nil {
		return nil, err
	}
	c, err := serial.DecodeJSONConfig(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	return c.InboundConfigs[0].Build()
}

func (s *inboundSpec) client(u proxy.NodeUser) object {
	c := object{"email": u.Key()}
	switch s.In.Protocol {
	case proxy.VLESS:
		c["id"], c["flow"] = u.UUID, s.vl.Flow
	case proxy.VMess:
		c["id"] = u.UUID
	case proxy.Trojan:
		c["password"] = u.UUID
	case proxy.Shadowsocks:
		c["password"] = s.ss.UserPassword(u.UUID)
		if !s.ss.Is2022() {
			c["method"] = s.ss.Method
		}
	}
	return c
}

// xrayUsers 返回 users 在 Xray 中的表示，用于运行中添加用户
func (s *inboundSpec) xrayUsers(tag string, users []proxy.NodeUser) ([]*protocol.User, error) {
	cfg, err := s.build(tag, users)
	if err != nil {
		return nil, err
	}
	settings, err := cfg.ProxySettings.GetInstance()
	if err != nil {
		return nil, err
	}
	switch c := settings.(type) {
	case *vlessin.Config:
		return c.Clients, nil
	case *vmessin.Config:
		return c.User, nil
	case *trojan.ServerConfig:
		return c.Users, nil
	case *shadowsocks.ServerConfig:
		return c.Users, nil
	default:
		return nil, fmt.Errorf("%T 不支持在运行中添加用户", settings)
	}
}

func (s *inboundSpec) stream() object {
	t := s.In.Transport
	out := object{
		"network": t.Type,
		// Xray 默认采信客户端发来的 X-Forwarded-For，可以伪造来源 IP 绕过设备数限制。
		// 设为不合法的头名后，没有请求能满足采信条件
		"sockopt": object{"trustedXForwardedFor": []string{" "}},
	}
	switch t.Type {
	case proxy.TCP:
	case proxy.WebSocket:
		out["wsSettings"] = object{"path": t.Path, "host": t.Host}
	case proxy.HTTPUpgrade:
		out["httpupgradeSettings"] = object{"path": t.Path, "host": t.Host}
	case proxy.XHTTP:
		out["xhttpSettings"] = object{"path": t.Path, "host": t.Host, "mode": t.Mode}
	case proxy.GRPC:
		out["grpcSettings"] = object{"serviceName": t.ServiceName}
	}
	sec := s.In.Security
	switch sec.Type {
	case proxy.SecurityNone:
	case proxy.SecurityTLS:
		out["security"] = "tls"
		out["tlsSettings"] = object{
			"alpn": sec.TLS.ALPN,
			"certificates": []object{{
				"certificate": strings.Split(strings.TrimSpace(s.Cert.CertPEM), "\n"),
				"key":         strings.Split(strings.TrimSpace(s.Cert.KeyPEM), "\n"),
			}},
		}
	case proxy.SecurityReality:
		out["security"] = "reality"
		out["realitySettings"] = object{
			"target": sec.Reality.Target, "serverNames": sec.Reality.ServerNames,
			"privateKey": sec.Reality.PrivateKey, "shortIds": sec.Reality.ShortIDs,
		}
	}
	return out
}

func (s *inboundSpec) listen() string {
	if s.In.Listen == "" {
		return "0.0.0.0"
	}
	return s.In.Listen
}

// http3 判断入站是否使用 HTTP/3，这时只监听 UDP
func (s *inboundSpec) http3() bool {
	tls := s.In.Security.TLS
	return s.In.Transport.Type == proxy.XHTTP && tls != nil && slices.Equal(tls.ALPN, []string{"h3"})
}

// networks 返回入站监听端口所用的网络
func (s *inboundSpec) networks() []string {
	if s.http3() {
		return []string{"udp"}
	}
	switch s.In.Protocol {
	case proxy.Shadowsocks:
		return []string{"tcp", "udp"}
	case proxy.VLESS, proxy.VMess, proxy.Trojan:
	}
	return []string{"tcp"}
}

// checkPort 试监听一次端口。Xray 监听时设置了 SO_REUSEPORT，端口被其他程序占用时可能不报错
func (s *inboundSpec) checkPort() error {
	addr := net.JoinHostPort(s.listen(), strconv.Itoa(int(s.In.Port)))
	for _, network := range s.networks() {
		var err error
		var l interface{ Close() error }
		if network == "udp" {
			l, err = net.ListenPacket(network, addr)
		} else {
			l, err = net.Listen(network, addr)
		}
		if errors.Is(err, syscall.EADDRINUSE) {
			return fmt.Errorf("端口 %d 已被占用", s.In.Port)
		}
		if err != nil {
			return err
		}
		if err := l.Close(); err != nil {
			return err
		}
	}
	return nil
}
