package web

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestServer 同一端口上 HTTP 和 HTTPS 同时可用，一直不发数据的连接被关闭且不影响其他请求
func TestServer(t *testing.T) {
	sample := httptest.NewUnstartedServer(nil)
	sample.StartTLS()
	cert, client := sample.TLS.Certificates[0], sample.Client()
	sample.Close()

	var enabled atomic.Bool
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	s := &Server{
		HeaderTimeout: 500 * time.Millisecond,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			host, _, _ := net.SplitHostPort(r.RemoteAddr)
			_, _ = io.WriteString(w, strings.Join([]string{scheme, host, string(body)}, " "))
		}),
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			if !enabled.Load() {
				return nil, errors.New("没有启用")
			}
			return &cert, nil
		},
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(l) }()

	post := func(url string) (string, error) {
		resp, err := client.Post(url, "text/plain", strings.NewReader("hi"))
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return string(b), err
	}

	var silent []net.Conn
	for range 20 {
		c, err := net.Dial("tcp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		silent = append(silent, c)
	}
	if got, err := post("http://" + addr); err != nil || got != "http 127.0.0.1 hi" {
		t.Fatalf("HTTP: %q %v", got, err)
	}
	if _, err := post("https://" + addr); err == nil {
		t.Fatal("没有启用时 HTTPS 应失败")
	}
	enabled.Store(true)
	if got, err := post("https://" + addr); err != nil || got != "https 127.0.0.1 hi" {
		t.Fatalf("HTTPS: %q %v", got, err)
	}
	if _, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}); err == nil {
		t.Fatal("不应接受 TLS 1.1")
	}
	h2, err := tls.Dial("tcp", addr, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{"h2", "http/1.1"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := h2.ConnectionState().NegotiatedProtocol; got != "h2" {
		t.Fatalf("应支持 HTTP/2: %q", got)
	}
	h2.Close()
	for _, c := range silent {
		_ = c.SetReadDeadline(time.Now().Add(3 * time.Second))
		if _, err := c.Read(make([]byte, 1)); err != io.EOF {
			t.Fatalf("不发数据的连接应被关闭: %v", err)
		}
	}
	l.Close()
	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("关闭监听后 Serve 应返回")
	}
}
