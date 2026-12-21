package iface

import (
	"net"
	"testing"
)

func firstUpIPv4(t *testing.T) string {
	t.Helper()
	ifs, err := net.Interfaces()
	if err != nil {
		t.Fatal(err)
	}
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.To4() != nil {
				return i.Name
			}
		}
	}
	t.Skip("no up interface with IPv4")
	return ""
}

func TestResolveExisting(t *testing.T) {
	name := firstUpIPv4(t)
	ip, idx, err := Resolve(name)
	if err != nil || ip.To4() == nil || idx <= 0 {
		t.Fatalf("resolve %q: ip=%v idx=%d err=%v", name, ip, idx, err)
	}
}

func TestResolveMissing(t *testing.T) {
	if _, _, err := Resolve("no-such-iface-xyz"); err == nil {
		t.Fatal("expected error for missing iface")
	}
}
