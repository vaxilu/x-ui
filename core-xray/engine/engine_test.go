package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	gonet "net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	xcore "github.com/xtls/xray-core/core"

	"x-ui/proxy"
)

// TestMatrixLoads 支持矩阵里的每种组合都能被 Xray 加载
func TestMatrixLoads(t *testing.T) {
	var ins []proxy.NodeInbound
	add := func(in proxy.Inbound) {
		in.Port = freePort()
		ins = append(ins, proxy.NodeInbound{ID: uint(len(ins) + 1), Inbound: in})
	}
	for _, s := range proxy.GetCapabilities().Matrix {
		for _, tr := range s.Transports {
			for _, sec := range s.Securities {
				if sec == proxy.SecurityReality && (tr == proxy.WebSocket || tr == proxy.HTTPUpgrade) {
					continue
				}
				for _, flow := range s.Options.Flows {
					if flow == proxy.FlowVision && (tr != proxy.TCP || sec == proxy.SecurityNone) {
						continue
					}
					add(inboundOf(s.Protocol, tr, sec, proxy.VLESSSettings{Flow: flow}))
				}
				for _, method := range s.Options.Methods {
					st := proxy.ShadowsocksSettings{Method: method}
					if st.Is2022() {
						if strings.Contains(method, "128") {
							st = ss2022(16)
						} else {
							st = ss2022(32)
						}
						if st.Method != method {
							t.Fatalf("测试没有覆盖加密方式 %s", method)
						}
					}
					add(inboundOf(s.Protocol, tr, sec, st))
				}
				if s.Options.Flows == nil && s.Options.Methods == nil {
					add(inboundOf(s.Protocol, tr, sec, object{}))
				}
			}
		}
	}
	n := newNode(t)
	for id, err := range n.apply(ins, userA, userB) {
		b, _ := json.Marshal(ins[id-1])
		t.Errorf("%s: %v", b, err)
	}
	if len(n.running) != len(ins) {
		t.Fatalf("应运行 %d 个入站，实际 %d 个", len(ins), len(n.running))
	}
	// 没有用户时不能监听：Shadowsocks 会退化为只认服务端密钥的单用户模式
	n.mustApply(t, ins)
	for _, in := range ins {
		if c, err := gonet.Dial("tcp", gonet.JoinHostPort("127.0.0.1", itoa(in.Port))); err == nil {
			c.Close()
			t.Fatalf("没有用户时 %s 仍在监听", in.Protocol)
		}
	}
}

func itoa(p uint16) string { b, _ := json.Marshal(p); return string(b) }

// TestTransfer 用真实客户端走通各种组合，检查流量计数、来源 IP 和限速
func TestTransfer(t *testing.T) {
	for _, c := range combos() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			n := newNode(t)
			ins := []proxy.NodeInbound{{ID: 1, Inbound: c.in}}
			n.mustApply(t, ins, userA, userB)
			x := c.client(t, userA, int(c.in.Port))
			conn := c.mustDial(t, x)
			const up, down = 3 << 20, 5 << 20
			n.limiter.TakeTraffic()
			if err := transfer(conn, up, down, 10*time.Second); err != nil {
				t.Fatal(err)
			}
			got := n.limiter.TakeTraffic()
			// Vision 计入内层 TLS 的记录头
			ok := func(got, want int64) bool { return got >= want && got <= want*101/100+1000 }
			if len(got) != 1 || got[0].UserID != userA.ID || !ok(got[0].Up, up) || !ok(got[0].Down, down) {
				t.Fatalf("TCP 流量计数不对: %+v", got)
			}

			pc, err := xcore.DialUDP(context.Background(), x)
			if err != nil {
				t.Fatal(err)
			}
			defer pc.Close()
			defer time.AfterFunc(10*time.Second, func() { pc.Close() }).Stop()
			b := make([]byte, 2048)
			for range 20 {
				if _, err := pc.WriteTo(b[:1000], udpAddr.RawNetAddr()); err != nil {
					t.Fatal("UDP 写: ", err)
				}
				if n, _, err := pc.ReadFrom(b); err != nil || n != 1000 {
					t.Fatal("UDP 读: ", n, err)
				}
			}
			got = n.limiter.TakeTraffic()
			if len(got) != 1 || got[0].Up < 20000 || got[0].Up > 22000 || got[0].Down < 20000 || got[0].Down > 22000 {
				t.Fatalf("UDP 流量计数不对: %+v", got)
			}
			if o := n.limiter.Online(); len(o) != 1 || len(o[0].IPs) != 1 || o[0].IPs[0].String() != "127.0.0.1" {
				t.Fatalf("来源 IP 不对（不应采信客户端的请求头）: %v", o)
			}

			// 1 MB/s，对已有连接立即生效
			limited := userA
			limited.SpeedMbps = 8
			n.mustApply(t, ins, limited, userB)
			start := time.Now()
			if err := transfer(conn, 500_000, 1_000_000, 10*time.Second); err != nil {
				t.Fatal(err)
			}
			if d := time.Since(start); d < 1200*time.Millisecond || d > 2500*time.Millisecond {
				t.Fatalf("上传 0.5 MB 再下载 1 MB，限速 1 MB/s 应约用 1.3 秒，实际 %v", d)
			}
		})
	}
}

// TestHotUpdate 增删用户和入站时，只断开该断开的连接
func TestHotUpdate(t *testing.T) {
	for _, c := range combos() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			n := newNode(t)
			main := proxy.NodeInbound{ID: 1, Inbound: c.in}
			other := proxy.NodeInbound{ID: 2, Inbound: inboundOf(proxy.VMess, proxy.TCP, proxy.SecurityNone, object{})}
			other.Port = freePort()
			otherCombo := combo{in: other.Inbound}
			port := int(c.in.Port)
			both := []proxy.NodeInbound{main, other}
			n.mustApply(t, both, userA, userB)

			ca, cb := c.client(t, userA, port), c.client(t, userB, port)
			connA, connB := c.mustDial(t, ca), c.mustDial(t, cb)
			connOther := otherCombo.mustDial(t, otherCombo.client(t, userA, int(other.Port)))
			alive := func(what string, conns ...gonet.Conn) {
				t.Helper()
				for i, conn := range conns {
					if err := ping(conn); err != nil {
						t.Fatalf("%s后第 %d 条连接不应断开: %v", what, i+1, err)
					}
				}
			}
			alive("建立", connA, connB, connOther)
			dead := func(what string, conn gonet.Conn) {
				t.Helper()
				if ping(conn) == nil {
					t.Fatalf("%s后连接应断开", what)
				}
			}
			refused := func(what string, u proxy.NodeUser) {
				t.Helper()
				if conn, err := c.dialOnce(c.client(t, u, port)); err == nil {
					conn.Close()
					t.Fatalf("%s后不应能连接", what)
				}
			}

			n.mustApply(t, both, userA, userB, userC)
			alive("添加用户", connA, connB, connOther)
			connC := c.mustDial(t, c.client(t, userC, port))

			n.mustApply(t, both, userA, userC)
			alive("删除用户 B ", connA, connC, connOther)
			dead("删除用户 B ", connB)
			refused("删除用户 B ", userB)

			rekeyed := userC
			rekeyed.UUID = "44444444-4444-4444-8444-444444444444"
			n.mustApply(t, both, userA, rekeyed)
			alive("重置用户 C 的凭据", connA, connOther)
			dead("重置用户 C 的凭据", connC)
			refused("重置用户 C 的凭据", userC)
			c.mustDial(t, c.client(t, rekeyed, port))

			// 入站自身配置变化：换端口
			oldPort := port
			main.Port = freePort()
			port = int(main.Port)
			both[0] = main
			n.mustApply(t, both, userA, rekeyed)
			alive("修改另一个入站", connOther)
			dead("入站换端口", connA)
			c.mustDial(t, c.client(t, userA, port))
			if conn, err := c.dialOnce(c.client(t, userA, oldPort)); err == nil {
				conn.Close()
				t.Fatal("换端口后旧端口不应能连接")
			}

			n.mustApply(t, both[1:], userA, rekeyed)
			alive("删除入站", connOther)
			refused("删除入站", userA)
		})
	}
}

// TestRestartH3 HTTP/3 入站在有连接时反复重启，端口不变也能立即恢复监听
func TestRestartH3(t *testing.T) {
	list := combos()
	c := list[slices.IndexFunc(list, func(c combo) bool { return c.name == "vless-xhttp-h3" })]
	n := newNode(t)
	for i := range 5 {
		c.in.Transport.Path = fmt.Sprintf("/p%d", i)
		n.mustApply(t, []proxy.NodeInbound{{ID: 1, Inbound: c.in}}, userA)
		// Xray 的 HTTP/3 客户端偶尔收不到第一个响应，重试一次
		x := c.client(t, userA, int(c.in.Port))
		conn, err := c.dial(x)
		if err != nil {
			conn = c.mustDial(t, x)
		}
		t.Cleanup(func() { conn.Close() })
	}
	n.mustApply(t, nil, userA)
	pc, err := gonet.ListenPacket("udp", gonet.JoinHostPort(c.in.Listen, strconv.Itoa(int(c.in.Port))))
	if err != nil {
		t.Fatal("停止入站后端口没有释放: ", err)
	}
	pc.Close()
}

// dialOnce 用于预期会失败的连接，不等很久
func (c combo) dialOnce(x *xcore.Instance) (gonet.Conn, error) {
	conn, err := xcore.Dial(context.Background(), x, rawAddr)
	if err != nil {
		return nil, err
	}
	return conn, transfer(conn, 0, 1, time.Second)
}

// TestInboundErrors 出错的入站不影响其余入站，恢复后重试成功
func TestInboundErrors(t *testing.T) {
	busy, err := gonet.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	good := proxy.NodeInbound{ID: 1, Inbound: inboundOf(proxy.VMess, proxy.TCP, proxy.SecurityNone, object{})}
	good.Port = freePort()
	taken := proxy.NodeInbound{ID: 2, Inbound: good.Inbound}
	taken.Port = uint16(busy.Addr().(*gonet.TCPAddr).Port)
	noCert := proxy.NodeInbound{ID: 3, Inbound: inboundOf(proxy.Trojan, proxy.TCP, proxy.SecurityTLS, object{})}
	noCert.Port = freePort()
	noCert.Security.TLS.CertificateID = 99
	invalid := proxy.NodeInbound{ID: 4, Inbound: good.Inbound}
	invalid.Protocol = "socks"

	n := newNode(t)
	ins := []proxy.NodeInbound{good, taken, noCert, invalid}
	errs := n.apply(ins, userA)
	if len(errs) != 3 || !strings.Contains(errs[2].Error(), "已被占用") || errs[3].Error() != "证书尚未签发" || errs[4] == nil {
		t.Fatalf("失败原因不对: %v", errs)
	}
	conn := combo{in: good.Inbound}.mustDial(t, combo{in: good.Inbound}.client(t, userA, int(good.Port)))

	busy.Close()
	ins[2].Security.TLS.CertificateID = testCert.ID
	errs = n.apply(ins, userA)
	if len(errs) != 1 || errs[4] == nil {
		t.Fatalf("端口释放、证书签发后应能启动: %v", errs)
	}
	if err := ping(conn); err != nil {
		t.Fatalf("重试不应影响正常的入站: %v", err)
	}

	// 两个入站互换端口
	ins = []proxy.NodeInbound{good, taken}
	ins[0].Port, ins[1].Port = ins[1].Port, ins[0].Port
	n.mustApply(t, ins, userA)
}

// TestDeviceLimit 超出设备数时连接被拒绝
func TestDeviceLimit(t *testing.T) {
	c := combo{in: inboundOf(proxy.VLESS, proxy.TCP, proxy.SecurityNone, object{})}
	c.in.Port = freePort()
	u := userA
	u.DeviceLimit = 1
	n := newNode(t)
	n.mustApply(t, []proxy.NodeInbound{{ID: 1, Inbound: c.in}}, u)
	remote := proxy.UserOnline{UserID: u.ID}
	if err := json.Unmarshal([]byte(`["203.0.113.5"]`), &remote.IPs); err != nil {
		t.Fatal(err)
	}
	n.limiter.SetRemote([]proxy.UserOnline{remote})
	x := c.client(t, u, int(c.in.Port))
	if conn, err := c.dialOnce(x); err == nil {
		conn.Close()
		t.Fatal("其他节点已占用名额，应拒绝")
	}
	n.limiter.SetRemote(nil)
	c.mustDial(t, x)
}

// TestSS2022RemoveUserDuringHandshake Shadowsocks 2022 认证出用户后，要等后半段请求头到达才取用户。
// 中转只放行前 59 字节（salt 16、身份头 16、定长头 27），期间删除用户，再放行余下数据
func TestSS2022RemoveUserDuringHandshake(t *testing.T) {
	c := combo{in: inboundOf(proxy.Shadowsocks, proxy.TCP, proxy.SecurityNone, ss2022(16))}
	c.in.Port = freePort()
	ins := []proxy.NodeInbound{{ID: 1, Inbound: c.in}}
	for _, users := range [][]proxy.NodeUser{{userA, userB}, {userB, userA, userC}, {userA, userC, userB}} {
		n := newNode(t)
		n.mustApply(t, ins, users...)
		connA := c.mustDial(t, c.client(t, userA, int(c.in.Port)))

		ln, err := gonet.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		half, release := make(chan struct{}), make(chan struct{})
		go func() {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			defer in.Close()
			out, err := gonet.Dial("tcp", gonet.JoinHostPort("127.0.0.1", itoa(c.in.Port)))
			if err != nil {
				return
			}
			defer out.Close()
			go io.Copy(in, out)
			_, _ = io.CopyN(out, in, 59)
			close(half)
			<-release
			_, _ = io.Copy(out, in)
		}()
		result := make(chan error, 1)
		xb := c.client(t, userB, ln.Addr().(*gonet.TCPAddr).Port)
		go func() {
			conn, err := c.dialOnce(xb)
			if err == nil {
				conn.Close()
			}
			result <- err
		}()
		<-half
		time.Sleep(100 * time.Millisecond) // 等入站处理完已到达的部分
		n.limiter.TakeTraffic()
		rest := make([]proxy.NodeUser, 0, len(users))
		for _, u := range users {
			if u != userB {
				rest = append(rest, u)
			}
		}
		n.mustApply(t, ins, rest...)
		close(release)
		if err := <-result; err == nil {
			t.Fatal("握手期间被删除的用户不应连上")
		}
		if got := n.limiter.TakeTraffic(); got != nil {
			t.Fatalf("流量记到了其他用户名下: %+v", got)
		}
		if err := ping(connA); err != nil {
			t.Fatalf("其他用户的连接不应受影响: %v", err)
		}
		c.mustDial(t, c.client(t, userA, int(c.in.Port)))
		n.Close()
	}
}
