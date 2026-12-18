package engine

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	gonet "net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	xcore "github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/infra/conf/serial"
	"github.com/xtls/xray-core/transport/internet"

	"x-ui/core"
	"x-ui/proxy"
)

const sni = "example.com"

var (
	userA = proxy.NodeUser{ID: 1, UUID: "11111111-1111-4111-8111-111111111111"}
	userB = proxy.NodeUser{ID: 2, UUID: "22222222-2222-4222-8222-222222222222"}
	userC = proxy.NodeUser{ID: 3, UUID: "33333333-3333-4333-8333-333333333333"}

	testCert proxy.Certificate
	certPin  string
	realityK proxy.RealityKeyPair

	// 目标服务器：明文 TCP、TLS 1.3、UDP 回显
	rawAddr, tlsAddr, udpAddr net.Destination
)

func TestMain(t *testing.M) {
	// 客户端、入站和目标都在 127.0.0.1 上，测试中只禁止 ::1
	internet.UseAlternativeSystemDialer(guardedDialer{blocked: func(ip netip.Addr) bool { return ip == netip.IPv6Loopback() }})
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{sni}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, key.Public(), key)
	must(err)
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	must(err)
	testCert = proxy.Certificate{
		ID:      3,
		CertPEM: string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		KeyPEM:  string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})),
	}
	sum := sha256.Sum256(der)
	certPin = hex.EncodeToString(sum[:])
	realityK, err = proxy.NewRealityKeyPair()
	must(err)

	plain, err := gonet.Listen("tcp", "127.0.0.1:0")
	must(err)
	secure, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
		MinVersion:   tls.VersionTLS13, NextProtos: []string{"h2", "http/1.1"},
	})
	must(err)
	for _, l := range []gonet.Listener{plain, secure} {
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				go serve(c)
			}
		}()
	}
	pc, err := gonet.ListenPacket("udp", "127.0.0.1:0")
	must(err)
	go func() {
		b := make([]byte, 65536)
		for {
			n, from, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			_, _ = pc.WriteTo(b[:n], from)
		}
	}()
	rawAddr, tlsAddr, udpAddr = net.DestinationFromAddr(plain.Addr()), net.DestinationFromAddr(secure.Addr()), net.DestinationFromAddr(pc.LocalAddr())
	os.Exit(t.Run())
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// serve 循环处理请求：16 字节头（上行、下行字节数），读完上行后写下行
func serve(c gonet.Conn) {
	defer c.Close()
	for {
		var head [16]byte
		if _, err := io.ReadFull(c, head[:]); err != nil {
			return
		}
		if _, err := io.CopyN(io.Discard, c, int64(binary.BigEndian.Uint64(head[:]))); err != nil {
			return
		}
		if _, err := io.CopyN(c, pattern{}, int64(binary.BigEndian.Uint64(head[8:]))); err != nil {
			return
		}
	}
}

type pattern struct{}

func (pattern) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0x5a
	}
	return len(p), nil
}

// transfer 发起一次请求并校验内容。Xray 的连接不支持 SetDeadline，超时靠关闭连接
func transfer(c gonet.Conn, up, down int, timeout time.Duration) error {
	defer time.AfterFunc(timeout, func() { c.Close() }).Stop()
	var head [16]byte
	binary.BigEndian.PutUint64(head[:], uint64(up))
	binary.BigEndian.PutUint64(head[8:], uint64(down))
	if _, err := c.Write(head[:]); err != nil {
		return fmt.Errorf("写请求头: %w", err)
	}
	if _, err := io.CopyN(c, pattern{}, int64(up)); err != nil {
		return fmt.Errorf("上行: %w", err)
	}
	buf := make([]byte, 32<<10)
	for got := 0; got < down; {
		n, err := c.Read(buf[:min(len(buf), down-got)])
		if bytes.Count(buf[:n], []byte{0x5a}) != n {
			return fmt.Errorf("第 %d 字节附近内容不对", got)
		}
		if got += n; err != nil && got < down {
			return fmt.Errorf("收到 %d 字节后: %w", got, err)
		}
	}
	return nil
}

// ping 在短时间内走通一次小请求
func ping(c gonet.Conn) error { return transfer(c, 100, 100, 3*time.Second) }

// combo 是一种入站配置加上客户端是否开启多路复用
type combo struct {
	name string
	in   proxy.Inbound
	mux  bool
}

func (c combo) vision() bool {
	var s proxy.VLESSSettings
	_ = json.Unmarshal(c.in.Settings, &s)
	return s.Flow == proxy.FlowVision
}

func (c combo) ss() proxy.ShadowsocksSettings {
	var s proxy.ShadowsocksSettings
	_ = json.Unmarshal(c.in.Settings, &s)
	return s
}

func inboundOf(p proxy.Protocol, t proxy.TransportType, s proxy.SecurityType, settings any) proxy.Inbound {
	in := proxy.Inbound{Listen: "127.0.0.1", Protocol: p, Core: proxy.Xray, Transport: proxy.Transport{Type: t}, Security: proxy.Security{Type: s}}
	switch t {
	case proxy.TCP:
	case proxy.WebSocket, proxy.HTTPUpgrade, proxy.XHTTP:
		in.Transport.Path = "/p"
	case proxy.GRPC:
		in.Transport.ServiceName = "g"
	}
	switch s {
	case proxy.SecurityNone:
	case proxy.SecurityTLS:
		in.Security.TLS = &proxy.TLS{CertificateID: testCert.ID, ServerName: sni}
	case proxy.SecurityReality:
		in.Security.Reality = &proxy.Reality{Target: tlsAddr.NetAddr(), ServerNames: []string{sni}, PrivateKey: realityK.PrivateKey, ShortIDs: []string{"ab"}}
	}
	in.Settings, _ = json.Marshal(settings)
	return in
}

func ss2022(keyLen int) proxy.ShadowsocksSettings {
	return proxy.ShadowsocksSettings{
		Method:   map[int]string{16: "2022-blake3-aes-128-gcm", 32: "2022-blake3-aes-256-gcm"}[keyLen],
		Password: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, keyLen)),
	}
}

func combos() []combo {
	vision, none := proxy.VLESSSettings{Flow: proxy.FlowVision}, object{}
	aead := proxy.ShadowsocksSettings{Method: "aes-128-gcm"}
	list := []combo{
		{name: "vless-reality-vision", in: inboundOf(proxy.VLESS, proxy.TCP, proxy.SecurityReality, vision)},
		{name: "vless-tls-vision", in: inboundOf(proxy.VLESS, proxy.TCP, proxy.SecurityTLS, vision)},
		{name: "vless-tcp", in: inboundOf(proxy.VLESS, proxy.TCP, proxy.SecurityNone, none)},
		{name: "vless-ws-tls", in: inboundOf(proxy.VLESS, proxy.WebSocket, proxy.SecurityTLS, none)},
		{name: "vless-grpc-tls", in: inboundOf(proxy.VLESS, proxy.GRPC, proxy.SecurityTLS, none)},
		{name: "vless-httpupgrade", in: inboundOf(proxy.VLESS, proxy.HTTPUpgrade, proxy.SecurityNone, none)},
		{name: "vless-xhttp-reality", in: inboundOf(proxy.VLESS, proxy.XHTTP, proxy.SecurityReality, none)},
		{name: "vless-xhttp-h3", in: inboundOf(proxy.VLESS, proxy.XHTTP, proxy.SecurityTLS, none)},
		{name: "vless-tcp-mux", in: inboundOf(proxy.VLESS, proxy.TCP, proxy.SecurityNone, none), mux: true},
		{name: "vmess-tcp", in: inboundOf(proxy.VMess, proxy.TCP, proxy.SecurityNone, none)},
		{name: "vmess-ws-mux", in: inboundOf(proxy.VMess, proxy.WebSocket, proxy.SecurityNone, none), mux: true},
		{name: "trojan-tls", in: inboundOf(proxy.Trojan, proxy.TCP, proxy.SecurityTLS, none)},
		{name: "ss-aead", in: inboundOf(proxy.Shadowsocks, proxy.TCP, proxy.SecurityNone, aead)},
		{name: "ss2022-128", in: inboundOf(proxy.Shadowsocks, proxy.TCP, proxy.SecurityNone, ss2022(16))},
		{name: "ss2022-256", in: inboundOf(proxy.Shadowsocks, proxy.TCP, proxy.SecurityNone, ss2022(32))},
	}
	for i := range list {
		list[i].in.Port = freePort()
		if list[i].name == "vless-xhttp-h3" {
			list[i].in.Security.TLS.ALPN = []string{"h3"}
		}
	}
	return list
}

// client 启动一个连到 port 的 Xray 客户端
func (c combo) client(t testing.TB, u proxy.NodeUser, port int) *xcore.Instance {
	t.Helper()
	var settings object
	server := object{"address": "127.0.0.1", "port": port}
	switch c.in.Protocol {
	case proxy.VLESS, proxy.VMess:
		user := object{"id": u.UUID}
		if c.in.Protocol == proxy.VLESS {
			user["encryption"] = "none"
			if c.vision() {
				user["flow"] = proxy.FlowVision
			}
		}
		server["users"] = []object{user}
		settings = object{"vnext": []object{server}}
	case proxy.Trojan:
		server["password"] = u.UUID
		settings = object{"servers": []object{server}}
	case proxy.Shadowsocks:
		ss := c.ss()
		server["method"], server["password"] = ss.Method, ss.UserPassword(u.UUID)
		if ss.Is2022() {
			server["password"] = ss.Password + ":" + ss.UserPassword(u.UUID)
		}
		settings = object{"servers": []object{server}}
	}
	tr := c.in.Transport
	stream := object{"network": tr.Type}
	switch tr.Type {
	case proxy.TCP:
	case proxy.WebSocket:
		// 客户端伪造来源 IP，入站不应采信
		stream["wsSettings"] = object{"path": tr.Path, "headers": object{"X-Forwarded-For": "9.9.9.9"}}
	case proxy.HTTPUpgrade:
		stream["httpupgradeSettings"] = object{"path": tr.Path, "headers": object{"X-Forwarded-For": "9.9.9.9"}}
	case proxy.XHTTP:
		stream["xhttpSettings"] = object{"path": tr.Path, "mode": "auto", "headers": object{"X-Forwarded-For": "9.9.9.9"}}
	case proxy.GRPC:
		stream["grpcSettings"] = object{"serviceName": tr.ServiceName}
	}
	switch c.in.Security.Type {
	case proxy.SecurityNone:
	case proxy.SecurityTLS:
		tlsSettings := object{"serverName": sni, "pinnedPeerCertSha256": certPin, "fingerprint": "chrome"}
		if alpn := c.in.Security.TLS.ALPN; alpn != nil {
			tlsSettings["alpn"] = alpn
		}
		stream["security"], stream["tlsSettings"] = "tls", tlsSettings
	case proxy.SecurityReality:
		stream["security"], stream["realitySettings"] = "reality", object{"serverName": sni, "password": realityK.PublicKey, "shortId": "ab", "fingerprint": "chrome"}
	}
	out := object{"protocol": c.in.Protocol, "settings": settings, "streamSettings": stream}
	if c.mux {
		out["mux"] = object{"enabled": true, "concurrency": 8, "xudpConcurrency": 8}
	}
	b, err := json.Marshal(object{"log": object{"loglevel": "none", "access": "none"}, "outbounds": []object{out}})
	must(err)
	conf, err := serial.DecodeJSONConfig(bytes.NewReader(b))
	if err != nil {
		t.Fatal("客户端配置: ", err)
	}
	cfg, err := conf.Build()
	if err != nil {
		t.Fatal("客户端配置: ", err)
	}
	x, err := xcore.New(cfg)
	if err != nil {
		t.Fatal("客户端: ", err)
	}
	if err := x.Start(); err != nil {
		t.Fatal("客户端: ", err)
	}
	t.Cleanup(func() { x.Close() })
	return x
}

// dial 通过客户端连接目标服务器，Vision 需要内层也是 TLS 1.3
func (c combo) dial(x *xcore.Instance) (gonet.Conn, error) {
	dest := rawAddr
	if c.vision() {
		dest = tlsAddr
	}
	conn, err := xcore.Dial(context.Background(), x, dest)
	if err != nil {
		return nil, err
	}
	if c.vision() {
		tc := tls.Client(conn, &tls.Config{ServerName: sni, InsecureSkipVerify: true})
		// Reality 启动后的首次握手要等目标站点探测
		defer time.AfterFunc(10*time.Second, func() { conn.Close() }).Stop()
		if err := tc.Handshake(); err != nil {
			conn.Close()
			return nil, fmt.Errorf("内层 TLS: %w", err)
		}
		conn = tc
	}
	// 先来回两次小请求：Vision 读到恰好完整的 TLS 记录才切换直接拷贝；
	// Trojan 客户端的请求头和首包共用 8KB 缓冲，首包过大会失败
	for range 2 {
		if err := transfer(conn, 0, 1, 10*time.Second); err != nil {
			conn.Close()
			return nil, err
		}
	}
	return conn, nil
}

func (c combo) mustDial(t testing.TB, x *xcore.Instance) gonet.Conn {
	t.Helper()
	conn, err := c.dial(x)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}

// freePort 返回 TCP 和 UDP 都空闲的端口
func freePort() uint16 {
	for {
		l, err := gonet.Listen("tcp", "127.0.0.1:0")
		must(err)
		defer l.Close()
		pc, err := gonet.ListenPacket("udp", l.Addr().String())
		if err == nil {
			pc.Close()
			return uint16(l.Addr().(*gonet.TCPAddr).Port)
		}
	}
}

// node 是被测的内核：按 core 的顺序先更新 Limiter 再更新 Engine
type node struct {
	*Engine
	limiter *core.Limiter
}

func newNode(t testing.TB) *node {
	t.Helper()
	l := core.NewLimiter()
	e, err := New(l)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return &node{e, l}
}

func (n *node) apply(inbounds []proxy.NodeInbound, users ...proxy.NodeUser) map[uint]error {
	n.limiter.Update(users)
	return n.Apply(proxy.NodeConfig{Inbounds: inbounds, Certificates: []proxy.Certificate{testCert}, Users: users})
}

func (n *node) mustApply(t testing.TB, inbounds []proxy.NodeInbound, users ...proxy.NodeUser) {
	t.Helper()
	if errs := n.apply(inbounds, users...); len(errs) > 0 {
		t.Fatalf("应用配置失败: %v", errs)
	}
}
