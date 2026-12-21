package proxy

import (
	"bytes"
	"context"
	"io"
	"log"
	"net"
	"testing"
	"time"

	"appegress/internal/dialer"
)

func loopbackName(t *testing.T) string {
	t.Helper()
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagLoopback != 0 && i.Flags&net.FlagUp != 0 {
			return i.Name
		}
	}
	t.Skip("no loopback")
	return ""
}

// socksConnect 手动完成 SOCKS5 握手并返回代理连接
func socksConnect(t *testing.T, addr, host string, port uint16) net.Conn {
	t.Helper()
	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte{5, 1, 0})
	rep := make([]byte, 2)
	io.ReadFull(c, rep)
	if rep[1] != 0 {
		t.Fatalf("method select %v", rep)
	}
	req := []byte{5, 1, 0, 3, byte(len(host))}
	req = append(req, []byte(host)...)
	req = append(req, byte(port>>8), byte(port))
	c.Write(req)
	hdr := make([]byte, 10)
	io.ReadFull(c, hdr)
	if hdr[1] != 0 {
		c.Close()
		t.Fatalf("connect rep=%d", hdr[1])
	}
	return c
}

func TestProxyRelays(t *testing.T) {
	// 目标: 回显服务器
	tln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tln.Close()
	go func() {
		c, err := tln.Accept()
		if err != nil {
			return
		}
		io.Copy(c, c)
		c.Close()
	}()
	// 代理
	pln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Listen: pln.Addr().String(), Egress: &dialer.Egress{Iface: loopbackName(t)}, Log: log.New(io.Discard, "", 0)}
	pln.Close() // Serve 自己监听
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Serve(ctx)
	time.Sleep(200 * time.Millisecond)

	c := socksConnect(t, s.Listen, "127.0.0.1", uint16(tln.Addr().(*net.TCPAddr).Port))
	defer c.Close()
	c.Write([]byte("ping"))
	buf := make([]byte, 4)
	io.ReadFull(c, buf)
	if !bytes.Equal(buf, []byte("ping")) {
		t.Fatalf("echo=%q", buf)
	}
}

func TestProxyRefusesWhenIfaceMissing(t *testing.T) {
	pln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pln.Addr().String()
	pln.Close()
	s := &Server{Listen: addr, Egress: &dialer.Egress{Iface: "no-such-iface-xyz"}, Log: log.New(io.Discard, "", 0)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Serve(ctx)
	time.Sleep(200 * time.Millisecond)

	c, err := net.DialTimeout("tcp", addr, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	c.Write([]byte{5, 1, 0})
	io.ReadFull(c, make([]byte, 2))
	c.Write([]byte{5, 1, 0, 3, 5, 'i', 'p', '.', 's', 'b', 0x01, 0xbb})
	hdr := make([]byte, 10)
	io.ReadFull(c, hdr)
	if hdr[1] == 0 {
		t.Fatal("must refuse when iface missing, never fall back")
	}
}

func TestServeBindsIPv4ForLocalhost(t *testing.T) {
	s := &Server{Listen: "localhost:10809", Egress: &dialer.Egress{Iface: loopbackName(t)}, Log: log.New(io.Discard, "", 0)}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Serve(ctx)
	time.Sleep(200 * time.Millisecond)
	c, err := net.DialTimeout("tcp", "127.0.0.1:10809", 2*time.Second)
	if err != nil {
		t.Fatalf("localhost must bind 127.0.0.1: %v", err)
	}
	c.Close()
}

func TestProxyFallbackWhenIfaceMissing(t *testing.T) {
	tln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tln.Close()
	go func() {
		c, err := tln.Accept()
		if err == nil {
			io.Copy(c, c)
			c.Close()
		}
	}()
	pln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pln.Addr().String()
	pln.Close()
	s := &Server{Listen: addr, Egress: &dialer.Egress{Iface: "no-such-iface-xyz"}, Log: log.New(io.Discard, "", 0)}
	s.Fallback.Store(true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.Serve(ctx)
	time.Sleep(200 * time.Millisecond)

	c := socksConnect(t, addr, "127.0.0.1", uint16(tln.Addr().(*net.TCPAddr).Port))
	defer c.Close()
	c.Write([]byte("ping"))
	buf := make([]byte, 4)
	io.ReadFull(c, buf)
	if !bytes.Equal(buf, []byte("ping")) {
		t.Fatalf("fallback echo=%q", buf)
	}
}
