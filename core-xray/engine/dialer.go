package engine

import (
	"context"
	"fmt"
	"net/netip"
	"syscall"
	"time"

	"github.com/xtls/xray-core/common/net"
	"github.com/xtls/xray-core/transport/internet"
)

var (
	thisNetwork = netip.MustParsePrefix("0.0.0.0/8")
	// 运营商级 NAT 的共享地址，也被云厂商用作内网和元数据服务的地址
	sharedNetwork = netip.MustParsePrefix("100.64.0.0/10")
)

func init() {
	internet.UseAlternativeSystemDialer(guardedDialer{blocked: isInternal})
}

// isInternal 判断 ip 是否为节点本机或内网地址
func isInternal(ip netip.Addr) bool {
	ip = ip.Unmap()
	return !ip.IsGlobalUnicast() || ip.IsPrivate() || thisNetwork.Contains(ip) || sharedNetwork.Contains(ip)
}

// guardedDialer 代替 Xray 的系统拨号器，不连接 blocked 认定的地址。
// 在域名解析之后检查，解析到内网的域名同样被拒绝。Reality 连接伪装目标时不经过这里
type guardedDialer struct {
	blocked func(netip.Addr) bool
}

func (d guardedDialer) Dial(ctx context.Context, src net.Address, dest net.Destination, sockopt *internet.SocketConfig) (net.Conn, error) {
	if dest.Network == net.Network_UDP {
		conn, err := (&internet.DefaultSystemDialer{}).Dial(ctx, src, dest, sockopt)
		if err != nil {
			return nil, err
		}
		pc, ok := conn.(*internet.PacketConnWrapper)
		if !ok {
			conn.Close()
			return nil, fmt.Errorf("无法检查 %T 的目标地址", conn)
		}
		pc.PacketConn = guardedPacketConn{pc.PacketConn, d}
		return pc, nil
	}
	// 除 Control 外与 Xray 的默认拨号器一致；Xray 自己的拨号回调出错时只记日志，不会阻止连接
	dialer := net.Dialer{
		Timeout:         16 * time.Second,
		KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 45 * time.Second, Interval: 45 * time.Second, Count: -1},
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			if d.blocked(ap.Addr()) {
				return fmt.Errorf("不允许访问内网地址 %s", ap.Addr())
			}
			return nil
		},
	}
	return dialer.DialContext(ctx, "tcp", dest.NetAddr())
}

func (d guardedDialer) DestIpAddress() net.IP { return nil }

// guardedPacketConn 丢弃发往受限地址的包。一个 UDP 会话可以发往多个地址，所以逐包检查，
// 并且不返回错误：WebRTC 等程序会同时尝试内网和公网地址，报错会断开整个会话
type guardedPacketConn struct {
	net.PacketConn
	d guardedDialer
}

func (c guardedPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	u, ok := addr.(*net.UDPAddr)
	if !ok || c.d.blocked(u.AddrPort().Addr()) {
		return len(p), nil
	}
	return c.PacketConn.WriteTo(p, addr)
}
