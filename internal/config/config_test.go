package config

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "c.yaml")
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadValid(t *testing.T) {
	c, err := Load(write(t, "listeners:\n  - listen: 127.0.0.1:1080\n    iface: \"以太网 9\"\n    protocol: socks5\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Listeners) != 1 || c.Listeners[0].Iface != "以太网 9" || c.Listeners[0].Listen != "127.0.0.1:1080" {
		t.Fatalf("bad parse: %+v", c)
	}
}

func TestLoadFallback(t *testing.T) {
	c, err := Load(write(t, "listeners:\n  - listen: 127.0.0.1:1080\n    iface: x\n    protocol: socks5\n    fallback: true\n"))
	if err != nil || !c.Listeners[0].Fallback {
		t.Fatalf("fallback parse: %+v err=%v", c, err)
	}
	c2, err := Load(write(t, "listeners:\n  - listen: 127.0.0.1:1080\n    iface: x\n    protocol: socks5\n"))
	if err != nil || c2.Listeners[0].Fallback {
		t.Fatalf("default must be false: %+v err=%v", c2, err)
	}
}

func TestLoadRejects(t *testing.T) {
	bad := []string{
		"", // 无 listener
		"listeners:\n  - listen: 0.0.0.0:1080\n    iface: x\n    protocol: socks5\n",      // 非回环监听
		"listeners:\n  - listen: 127.0.0.1:1080\n    iface: \"\"\n    protocol: socks5\n", // 空网卡
		"listeners:\n  - listen: 127.0.0.1:1080\n    iface: x\n    protocol: http\n",      // 不支持协议
		"listeners:\n  - listen: 127.0.0.1\n    iface: x\n    protocol: socks5\n",         // 缺端口
	}
	for i, s := range bad {
		if _, err := Load(write(t, s)); err == nil {
			t.Fatalf("case %d: expected error", i)
		}
	}
}
