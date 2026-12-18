package web

import (
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

const (
	// 连接建立后多久没有发来数据就关闭，也是 TLS 握手和读取请求头的时限
	headerTimeout = 10 * time.Second
	idleTimeout   = 2 * time.Minute

	// TLS 连接的第一个字节：握手记录
	tlsHandshake = 0x16
)

// Server 在同一个端口上同时提供 HTTP 和 HTTPS，按连接的第一个字节区分
type Server struct {
	Handler http.Handler
	// 没有启用 HTTPS 时返回错误，TLS 握手随之失败
	GetCertificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
	// 为 0 时取 headerTimeout
	HeaderTimeout time.Duration
}

// Serve 一直运行到 l 关闭或出错
func (s *Server) Serve(l net.Listener) error {
	timeout := s.HeaderTimeout
	if timeout == 0 {
		timeout = headerTimeout
	}
	newServer := func() *http.Server {
		return &http.Server{Handler: s.Handler, ReadHeaderTimeout: timeout, IdleTimeout: idleTimeout}
	}
	plain, secure := newConnQueue(l.Addr()), newConnQueue(l.Addr())
	defer plain.Close()
	defer secure.Close()
	httpsServer := newServer()
	httpsServer.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: s.GetCertificate}

	errs := make(chan error, 3)
	go func() { errs <- newServer().Serve(plain) }()
	go func() { errs <- httpsServer.ServeTLS(secure, "", "") }()
	go func() { errs <- s.accept(l, plain, secure, timeout) }()
	return <-errs
}

// accept 接受连接并分给 plain 或 secure
func (s *Server) accept(l net.Listener, plain, secure *connQueue, timeout time.Duration) error {
	var delay time.Duration
	for {
		conn, err := l.Accept()
		if err != nil {
			// 文件描述符用完等临时错误，稍后会恢复
			var ne net.Error
			if errors.As(err, &ne) && ne.Temporary() {
				delay = min(max(delay*2, 5*time.Millisecond), time.Second)
				time.Sleep(delay)
				continue
			}
			return err
		}
		delay = 0
		go func() {
			first := make([]byte, 1)
			_ = conn.SetReadDeadline(time.Now().Add(timeout))
			if _, err := conn.Read(first); err != nil {
				conn.Close()
				return
			}
			_ = conn.SetReadDeadline(time.Time{})
			queue := plain
			if first[0] == tlsHandshake {
				queue = secure
			}
			queue.put(&peekedConn{Conn: conn, first: first})
		}()
	}
}

// peekedConn 把已经读出的第一个字节还给后面的读取
type peekedConn struct {
	net.Conn
	first []byte
}

func (c *peekedConn) Read(p []byte) (int, error) {
	if len(c.first) == 0 {
		return c.Conn.Read(p)
	}
	n := copy(p, c.first)
	c.first = c.first[n:]
	return n, nil
}

// CloseWrite 供 net/http 使用：先关闭写方向，客户端没发完请求体也能收到响应
func (c *peekedConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return nil
}

// connQueue 是从已接受的连接中取连接的 net.Listener
type connQueue struct {
	addr  net.Addr
	conns chan net.Conn
	done  chan struct{}
	stop  func()
}

func newConnQueue(addr net.Addr) *connQueue {
	done := make(chan struct{})
	return &connQueue{addr: addr, conns: make(chan net.Conn), done: done, stop: sync.OnceFunc(func() { close(done) })}
}

func (q *connQueue) put(c net.Conn) {
	select {
	case q.conns <- c:
	case <-q.done:
		c.Close()
	}
}

func (q *connQueue) Accept() (net.Conn, error) {
	select {
	case c := <-q.conns:
		return c, nil
	case <-q.done:
		return nil, net.ErrClosed
	}
}

func (q *connQueue) Close() error {
	q.stop()
	return nil
}

func (q *connQueue) Addr() net.Addr { return q.addr }
