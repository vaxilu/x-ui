package engine

import (
	"errors"
	"net/netip"
	"strings"
	"sync"
	"syscall"

	"github.com/xtls/xray-core/common"
	"github.com/xtls/xray-core/transport/internet"
	"golang.org/x/sys/unix"
)

// udpSockets 记录 Xray 监听时打开的 UDP 套接字，键为端口。Xray 停止 HTTP/3 入站时只关闭 QUIC，
// 不关闭套接字，端口要到垃圾回收时才释放，期间无法重新监听
type udpSockets struct {
	mu sync.Mutex
	m  map[uint16]syscall.RawConn
}

var listening = udpSockets{m: make(map[uint16]syscall.RawConn)}

func init() {
	common.Must(internet.RegisterListenerController(listening.record))
}

func (s *udpSockets) record(network, address string, c syscall.RawConn) error {
	if !strings.HasPrefix(network, "udp") {
		return nil
	}
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[ap.Port()] = c
	return nil
}

// release 释放端口。描述符仍归 Go 的网络库所有，直接关闭后编号可能被别的连接复用，
// 所以换成一个没有绑定端口的套接字，留给垃圾回收去关闭
func (s *udpSockets) release(port uint16) error {
	s.mu.Lock()
	c := s.m[port]
	delete(s.m, port)
	s.mu.Unlock()
	if c == nil {
		return nil
	}
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	// 网络库要求描述符是非阻塞的
	if err := unix.SetNonblock(fd, true); err != nil {
		return err
	}
	var dupErr error
	err = c.Control(func(old uintptr) { dupErr = unix.Dup2(fd, int(old)) })
	return errors.Join(err, dupErr)
}
