package dialer

import (
	"context"
	"net"
	"testing"
	"time"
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

func TestDialViaLoopback(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			c.Close()
		}
	}()
	e := &Egress{Iface: loopbackName(t)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := e.Dial(ctx, "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	if !c.LocalAddr().(*net.TCPAddr).IP.IsLoopback() {
		t.Fatalf("source not bound to loopback iface: %v", c.LocalAddr())
	}
	c.Close()
}

func TestDialMissingIfaceFails(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			c.Close()
		}
	}()
	e := &Egress{Iface: "no-such-iface-xyz"}
	if _, err := e.Dial(context.Background(), "tcp", ln.Addr().String()); err == nil {
		t.Fatal("expected error against LIVE listener, must not fall back")
	}
}
