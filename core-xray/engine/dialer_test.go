package engine

import (
	"context"
	gonet "net"
	"net/netip"
	"testing"
	"time"

	"github.com/xtls/xray-core/common/net"
	xcore "github.com/xtls/xray-core/core"

	"x-ui/proxy"
)

func TestIsInternal(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1": true, "127.9.9.9": true, "::1": true, "::ffff:127.0.0.1": true,
		"0.0.0.0": true, "0.1.2.3": true, "::": true,
		"10.0.0.1": true, "172.16.0.1": true, "172.31.255.255": true, "192.168.1.1": true, "fd00::1": true, "::ffff:10.0.0.1": true,
		"169.254.169.254": true, "fe80::1": true, "100.100.100.200": true, "224.0.0.1": true, "255.255.255.255": true,
		"1.1.1.1": false, "172.32.0.1": false, "100.128.0.1": false, "2606:4700:4700::1111": false, "::ffff:8.8.8.8": false,
	} {
		if got := isInternal(netip.MustParseAddr(addr)); got != want {
			t.Errorf("%s: 得到 %v，应为 %v", addr, got, want)
		}
	}
}

// TestBlockedTarget 测试环境只禁止 ::1（见 TestMain），入站和其他目标在 127.0.0.1 上
func TestBlockedTarget(t *testing.T) {
	l, err := gonet.Listen("tcp", "[::1]:0")
	if err != nil {
		t.Skip("没有 IPv6 环回地址: ", err)
	}
	defer l.Close()
	reached := make(chan struct{}, 10)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			reached <- struct{}{}
			go serve(c)
		}
	}()
	blockedUDP, err := gonet.ListenPacket("udp", "[::1]:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blockedUDP.Close()
	go func() {
		b := make([]byte, 100)
		for {
			if _, _, err := blockedUDP.ReadFrom(b); err != nil {
				return
			}
			reached <- struct{}{}
		}
	}()

	c := combo{in: inboundOf(proxy.VLESS, proxy.TCP, proxy.SecurityNone, object{})}
	c.in.Port = freePort()
	n := newNode(t)
	n.mustApply(t, []proxy.NodeInbound{{ID: 1, Inbound: c.in}}, userA)
	x := c.client(t, userA, int(c.in.Port))
	port := net.Port(l.Addr().(*gonet.TCPAddr).Port)
	for _, host := range []string{"::1", "localhost"} {
		conn, err := xcore.Dial(context.Background(), x, net.TCPDestination(net.ParseAddress(host), port))
		if err != nil {
			t.Fatal(err)
		}
		if transfer(conn, 0, 1, 3*time.Second) == nil {
			t.Errorf("不应能通过 %s 访问受限地址", host)
		}
		conn.Close()
	}

	// 直接检查拨号器：同一个 UDP 会话里，发往受限地址的包被丢弃，其余照常
	d := guardedDialer{blocked: func(ip netip.Addr) bool { return ip.Unmap().IsLoopback() && ip.Is6() && !ip.Is4In6() }}
	conn, err := d.Dial(context.Background(), nil, udpAddr, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	defer time.AfterFunc(5*time.Second, func() { conn.Close() }).Stop()
	if _, err := conn.(gonet.PacketConn).WriteTo([]byte("x"), blockedUDP.LocalAddr()); err != nil {
		t.Fatalf("被丢弃的包不应报错: %v", err)
	}
	if _, err := conn.Write([]byte("y")); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 10)
	if n, err := conn.Read(b); err != nil || string(b[:n]) != "y" {
		t.Fatalf("其他地址应照常收发: %q %v", b[:n], err)
	}
	select {
	case <-reached:
		t.Fatal("受限地址收到了连接或数据")
	default:
	}
}

// TestDefaultBlocksLoopback 程序默认使用的规则禁止连接本机
func TestDefaultBlocksLoopback(t *testing.T) {
	d := guardedDialer{blocked: isInternal}
	if conn, err := d.Dial(context.Background(), nil, rawAddr, nil); err == nil {
		conn.Close()
		t.Fatal("应拒绝连接 127.0.0.1")
	}
}
