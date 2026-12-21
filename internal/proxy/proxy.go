package proxy

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"appegress/internal/dialer"
	"appegress/internal/socks5"
)

type Server struct {
	Listen   string
	Egress   *dialer.Egress
	Fallback bool
	Log      *log.Logger
}

func (s *Server) Serve(ctx context.Context) error {
	listen := s.Listen
	if host, port, err := net.SplitHostPort(listen); err == nil && host == "localhost" {
		listen = net.JoinHostPort("127.0.0.1", port) // 用户裁决: localhost 归一化, 保证仅绑 127.0.0.1
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	go func() {
		<-ctx.Done()
		ln.Close()
	}()
	s.Log.Printf("listening %s egress iface %s", listen, s.Egress.Iface)
	for {
		c, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
				return err
			}
		}
		go s.handle(c)
	}
}

type counted struct {
	net.Conn
	n atomic.Int64
}

func (c *counted) Read(p []byte) (int, error) { n, e := c.Conn.Read(p); c.n.Add(int64(n)); return n, e }
func (c *counted) Write(p []byte) (int, error) {
	n, e := c.Conn.Write(p)
	c.n.Add(int64(n))
	return n, e
}

// closeWrite 半关闭: 保留对向数据流, 避免截断依赖半关闭的协议
func closeWrite(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		tc.CloseWrite()
	} else {
		c.Close()
	}
}

func (s *Server) handle(client net.Conn) {
	defer client.Close()
	client.SetDeadline(time.Now().Add(30 * time.Second))
	methods, err := socks5.ReadGreeting(client)
	if err != nil || len(methods) == 0 {
		return
	}
	hasNoAuth := false
	for _, m := range methods {
		if m == socks5.MethodNoAuth {
			hasNoAuth = true
		}
	}
	if !hasNoAuth {
		client.Write([]byte{5, 0xFF})
		return
	}
	if err := socks5.SelectMethod(client, socks5.MethodNoAuth); err != nil {
		return
	}
	req, err := socks5.ReadRequest(client)
	if err != nil {
		rep := byte(socks5.RepGeneralFail)
		switch {
		case errors.Is(err, socks5.ErrCmdNotSupported):
			rep = socks5.RepCmdNotSupported
		case errors.Is(err, socks5.ErrAddrNotSupported):
			rep = socks5.RepAddrNotSupported
		}
		socks5.Reply(client, rep)
		return
	}
	if req.Host == "" {
		socks5.Reply(client, socks5.RepAddrNotSupported)
		return
	}
	target := net.JoinHostPort(req.Host, strconv.Itoa(int(req.Port))) // IPv6 安全; vet 指出 %s:%d 对 IPv6 无效
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	up, err := s.Egress.Dial(ctx, "tcp", target)
	cancel()
	egressLabel := s.Egress.Iface
	if err != nil && s.Fallback {
		s.Log.Printf("FALLBACK %s via default route: %v", target, err)
		up, err = net.DialTimeout("tcp", target, 15*time.Second)
		egressLabel = "default(WiFi)"
	}
	if err != nil {
		s.Log.Printf("REFUSE %s via %s: %v", target, s.Egress.Iface, err)
		socks5.Reply(client, socks5.RepGeneralFail)
		return
	}
	defer up.Close()
	if err := socks5.Reply(client, socks5.RepSuccess); err != nil {
		return
	}
	client.SetDeadline(time.Time{})
	up.SetDeadline(time.Time{})
	cc, uc := &counted{Conn: client}, &counted{Conn: up}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); io.Copy(uc, cc); closeWrite(up) }()
	go func() { defer wg.Done(); io.Copy(cc, uc); closeWrite(client) }()
	wg.Wait()
	s.Log.Printf("OK %s via %s bytes=%d/%d", target, egressLabel, cc.n.Load(), uc.n.Load())
}
