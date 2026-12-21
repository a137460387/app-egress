# AppEgress MVP Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 交付 Go 单二进制 `appegress.exe`：火狐经本地 SOCKS5 走手机 USB 共享网卡，系统其余流量走 WiFi，手机换 IP 自愈、断线绝不回退。

**Architecture:** 单进程多 listener；每连接按网卡名解析出口 IPv4 与接口索引，`net.Dialer{LocalAddr}` + `IP_UNICAST_IF` 双保险拨号，SOCKS5(RFC1928 NO-AUTH+CONNECT) 接入，双向 `io.Copy` 转发。子命令 `setup-iface`（管理员调跃点+重连 WLAN+复测出口）与 `init-firefox`（写/撤 profile user.js）。

**Tech Stack:** Go 1.26.1（windows/amd64）、标准库 + `gopkg.in/yaml.v3`、PowerShell/netsh（仅 setup-iface）。

## Global Constraints

- 平台 Windows 10/11 x64；产物单二进制 `appegress.exe`；无驱动、代理常驻无需管理员；`setup-iface` 需一次管理员。
- 监听仅绑定 `127.0.0.1`，不对外网开放。
- 网卡消失/解析失败：返回 SOCKS5 失败并记日志，**绝不回退 WiFi**。
- 一切按**网卡名**定位出口，不写死 IP（手机共享子网随机）。
- 验收以出口公网 IP 为准；托盘图标不作为验收依据。
- 依赖仅 `gopkg.in/yaml.v3`；`GOPROXY=https://goproxy.cn,direct`（已配置）。
- 规格：`docs/superpowers/specs/2026-12-21-app-egress-design.md`；临时验证脚本 `scripts/socks5_phone.py`、`scripts/spike_unicast_if.py` 保留作对照。
- TDD：先失败测试再实现；每任务结束提交。

## File Structure

- `go.mod` — module appegress
- `main.go` — 子命令分发：run / setup-iface / init-firefox / version
- `internal/config/config.go` — YAML 加载与校验
- `internal/iface/iface.go` — 网卡名 → IPv4 + 接口索引
- `internal/socks5/socks5.go` — 协议读写纯函数
- `internal/dialer/dialer.go` — 出口绑定拨号
- `internal/proxy/proxy.go` — listener、转发、日志、拒绝语义
- `internal/firefox/firefox.go` — 默认 profile 定位、user.js 写/撤
- `internal/setupiface/setupiface.go` — 跃点、WLAN 重连、出口复测
- `config.example.yaml`、`README.md`、`scripts/verify.ps1`
- 测试：各包 `_test.go` 同目录

---

### Task 1: 脚手架与配置解析

**Files:**
- Create: `go.mod`, `internal/config/config.go`, `internal/config/config_test.go`

**Interfaces:**
- Produces: `config.Load(path string) (*config.Config, error)`；`config.Config{Listeners []Listener}`；`config.Listener{Listen, Iface, Protocol string}`

- [ ] **Step 1: 初始化模块**

```bash
cd /d/code/Ai/app-egress
go mod init appegress
go get gopkg.in/yaml.v3@v3.0.1
```

- [ ] **Step 2: 写失败测试** `internal/config/config_test.go`

```go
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

func TestLoadRejects(t *testing.T) {
	bad := []string{
		"", // 无 listener
		"listeners:\n  - listen: 0.0.0.0:1080\n    iface: x\n    protocol: socks5\n", // 非回环监听
		"listeners:\n  - listen: 127.0.0.1:1080\n    iface: \"\"\n    protocol: socks5\n", // 空网卡
		"listeners:\n  - listen: 127.0.0.1:1080\n    iface: x\n    protocol: http\n", // 不支持协议
		"listeners:\n  - listen: 127.0.0.1\n    iface: x\n    protocol: socks5\n", // 缺端口
	}
	for i, s := range bad {
		if _, err := Load(write(t, s)); err == nil {
			t.Fatalf("case %d: expected error", i)
		}
	}
}
```

- [ ] **Step 3: 运行确认失败**

Run: `go test ./internal/config/`
Expected: FAIL（Load 未定义）

- [ ] **Step 4: 实现** `internal/config/config.go`

```go
package config

import (
	"fmt"
	"net"
	"os"

	"gopkg.in/yaml.v3"
)

type Listener struct {
	Listen   string `yaml:"listen"`
	Iface    string `yaml:"iface"`
	Protocol string `yaml:"protocol"`
}

type Config struct {
	Listeners []Listener `yaml:"listeners"`
}

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("yaml: %w", err)
	}
	if len(c.Listeners) == 0 {
		return nil, fmt.Errorf("no listeners")
	}
	for i, l := range c.Listeners {
		if l.Protocol != "socks5" {
			return nil, fmt.Errorf("listener %d: protocol must be socks5", i)
		}
		if l.Iface == "" {
			return nil, fmt.Errorf("listener %d: iface required", i)
		}
		host, port, err := net.SplitHostPort(l.Listen)
		if err != nil || port == "" {
			return nil, fmt.Errorf("listener %d: listen must be host:port", i)
		}
		if host != "127.0.0.1" && host != "localhost" {
			return nil, fmt.Errorf("listener %d: only 127.0.0.1 allowed", i)
		}
	}
	return &c, nil
}
```

- [ ] **Step 5: 运行确认通过**

Run: `go test ./internal/config/`
Expected: PASS

- [ ] **Step 6: 提交**

```bash
git add go.mod go.sum internal/config
git commit -m "feat: config load and validation"
```

---

### Task 2: 网卡解析器

**Files:**
- Create: `internal/iface/iface.go`, `internal/iface/iface_test.go`

**Interfaces:**
- Produces: `iface.Resolve(name string) (ip net.IP, index int, err error)`

- [ ] **Step 1: 写失败测试** `internal/iface/iface_test.go`

```go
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
```

- [ ] **Step 2: 运行确认失败**

Run: `go test ./internal/iface/`
Expected: FAIL（Resolve 未定义）

- [ ] **Step 3: 实现** `internal/iface/iface.go`

```go
package iface

import (
	"fmt"
	"net"
)

// Resolve 按 Windows 网卡友好名返回当前 IPv4 与接口索引。
// 每次调用都重新枚举, 以跟随手机换 IP / 网卡重连。
func Resolve(name string) (net.IP, int, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, 0, err
	}
	for _, i := range ifs {
		if i.Name != name || i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil || ipnet.IP.IsLinkLocalUnicast() {
				continue
			}
			return ipnet.IP.To4(), i.Index, nil
		}
	}
	return nil, 0, fmt.Errorf("iface %q: no usable IPv4 (down or absent)", name)
}
```

- [ ] **Step 4: 运行确认通过**

Run: `go test ./internal/iface/`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/iface
git commit -m "feat: resolve iface name to IPv4 and index per call"
```

---

### Task 3: SOCKS5 协议层

**Files:**
- Create: `internal/socks5/socks5.go`, `internal/socks5/socks5_test.go`

**Interfaces:**
- Produces: `socks5.ReadGreeting(io.Reader) ([]byte, error)`；`socks5.SelectMethod(io.Writer, byte) error`；`socks5.Request{Cmd byte; Host string; Port uint16}`；`socks5.ReadRequest(io.Reader) (*Request, error)`；`socks5.Reply(io.Writer, byte) error`；常量 `CmdConnect=1`、`RepSuccess=0`、`RepGeneralFail=1`、`RepCmdNotSupported=7`、`MethodNoAuth=0`

- [ ] **Step 1: 写失败测试** `internal/socks5/socks5_test.go`

```go
package socks5

import (
	"bytes"
	"errors"
	"testing"
)

func TestGreeting(t *testing.T) {
	m, err := ReadGreeting(bytes.NewReader([]byte{5, 2, 0, 2}))
	if err != nil || len(m) != 2 || m[0] != 0 {
		t.Fatalf("m=%v err=%v", m, err)
	}
	if _, err := ReadGreeting(bytes.NewReader([]byte{4, 1, 0})); err == nil {
		t.Fatal("expected version error")
	}
}

func TestSelectMethod(t *testing.T) {
	var b bytes.Buffer
	if err := SelectMethod(&b, MethodNoAuth); err != nil || !bytes.Equal(b.Bytes(), []byte{5, 0}) {
		t.Fatalf("b=%v err=%v", b.Bytes(), err)
	}
}

func TestReadRequestDomain(t *testing.T) {
	in := []byte{5, CmdConnect, 0, 3, 5}
	in = append(in, []byte("ip.sb")...)
	in = append(in, 0x01, 0xbb) // 443
	r, err := ReadRequest(bytes.NewReader(in))
	if err != nil || r.Host != "ip.sb" || r.Port != 443 || r.Cmd != CmdConnect {
		t.Fatalf("r=%+v err=%v", r, err)
	}
}

func TestReadRequestIPv4(t *testing.T) {
	in := []byte{5, CmdConnect, 0, 1, 1, 2, 3, 4, 0x00, 0x50}
	r, err := ReadRequest(bytes.NewReader(in))
	if err != nil || r.Host != "1.2.3.4" || r.Port != 80 {
		t.Fatalf("r=%+v err=%v", r, err)
	}
}

func TestReadRequestBad(t *testing.T) {
	if _, err := ReadRequest(bytes.NewReader([]byte{5, 2, 0, 1, 1, 2, 3, 4, 0, 80})); err == nil {
		t.Fatal("expected cmd error")
	}
	if _, err := ReadRequest(bytes.NewReader([]byte{5, 1, 0, 9, 0})); err == nil {
		t.Fatal("expected atyp error")
	}
}

func TestReadRequestTypedErrors(t *testing.T) {
	_, err := ReadRequest(bytes.NewReader([]byte{5, 2, 0, 1, 1, 2, 3, 4, 0, 80}))
	if !errors.Is(err, ErrCmdNotSupported) {
		t.Fatalf("cmd err=%v", err)
	}
	_, err = ReadRequest(bytes.NewReader([]byte{5, 1, 0, 9, 0}))
	if !errors.Is(err, ErrAddrNotSupported) {
		t.Fatalf("atyp err=%v", err)
	}
}

func TestReply(t *testing.T) {
	var b bytes.Buffer
	if err := Reply(&b, RepSuccess); err != nil {
		t.Fatal(err)
	}
	want := []byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	if !bytes.Equal(b.Bytes(), want) {
		t.Fatalf("got %v", b.Bytes())
	}
}
```

- [ ] **Step 2: 运行确认失败**

Run: `go test ./internal/socks5/`
Expected: FAIL（符号未定义）

- [ ] **Step 3: 实现** `internal/socks5/socks5.go`

```go
package socks5

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
)

const (
	MethodNoAuth       = 0
	CmdConnect         = 1
	RepSuccess         = 0
	RepGeneralFail     = 1
	RepCmdNotSupported = 7
	RepAddrNotSupported = 8
)

var (
	ErrCmdNotSupported  = errors.New("socks5: command not supported")
	ErrAddrNotSupported = errors.New("socks5: address type not supported")
)

type Request struct {
	Cmd  byte
	Host string
	Port uint16
}

func readExact(r io.Reader, n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

func ReadGreeting(r io.Reader) ([]byte, error) {
	h, err := readExact(r, 2)
	if err != nil {
		return nil, err
	}
	if h[0] != 5 {
		return nil, fmt.Errorf("bad version %d", h[0])
	}
	return readExact(r, int(h[1]))
}

func SelectMethod(w io.Writer, method byte) error {
	_, err := w.Write([]byte{5, method})
	return err
}

func ReadRequest(r io.Reader) (*Request, error) {
	h, err := readExact(r, 4)
	if err != nil {
		return nil, err
	}
	if h[0] != 5 {
		return nil, fmt.Errorf("bad version %d", h[0])
	}
	if h[1] != CmdConnect {
		return nil, fmt.Errorf("%w: %d", ErrCmdNotSupported, h[1])
	}
	var host string
	switch h[3] {
	case 1:
		b, err := readExact(r, 4)
		if err != nil {
			return nil, err
		}
		host = net.IP(b).String()
	case 3:
		l, err := readExact(r, 1)
		if err != nil {
			return nil, err
		}
		b, err := readExact(r, int(l[0]))
		if err != nil {
			return nil, err
		}
		host = string(b)
	case 4:
		b, err := readExact(r, 16)
		if err != nil {
			return nil, err
		}
		host = net.IP(b).String()
	default:
		return nil, fmt.Errorf("%w: %d", ErrAddrNotSupported, h[3])
	}
	p, err := readExact(r, 2)
	if err != nil {
		return nil, err
	}
	return &Request{Cmd: h[1], Host: host, Port: binary.BigEndian.Uint16(p)}, nil
}

func Reply(w io.Writer, rep byte) error {
	_, err := w.Write([]byte{5, rep, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}
```

- [ ] **Step 4: 运行确认通过**

Run: `go test ./internal/socks5/`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/socks5
git commit -m "feat: socks5 greeting/request/reply codec"
```

---

### Task 4: 出口绑定拨号器

**Files:**
- Create: `internal/dialer/dialer.go`, `internal/dialer/dialer_test.go`

**Interfaces:**
- Consumes: `iface.Resolve(name) (net.IP, int, error)`
- Produces: `dialer.Egress{Iface string}`；`(*Egress).Dial(ctx context.Context, network, addr string) (net.Conn, error)`；语义=任何解析/拨号失败直接返回错误（无独立哨兵符号）

- [ ] **Step 1: 写失败测试** `internal/dialer/dialer_test.go`

```go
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
```

- [ ] **Step 2: 运行确认失败**

Run: `go test ./internal/dialer/`
Expected: FAIL（Egress 未定义）

- [ ] **Step 3: 实现** `internal/dialer/dialer.go`

```go
package dialer

import (
	"context"
	"math/bits"
	"net"
	"syscall"

)

const ipUnicastIf = 31 // Winsock IP_UNICAST_IF (ws2ipdef.h)

type Egress struct {
	Iface string
}

// Dial 绑定出口网卡源 IP 并设 IP_UNICAST_IF 双保险。
// 解析或拨号失败直接返回错误, 绝不回退其他网卡。
func (e *Egress) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	ip, idx, err := iface.Resolve(e.Iface)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: ip},
		Control: func(network, address string, c syscall.RawConn) error {
			var sockErr error
			err := c.Control(func(fd uintptr) {
				// IP_UNICAST_IF 要求网络字节序的接口索引
				v := int(bits.ReverseBytes32(uint32(idx)))
				sockErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, ipUnicastIf, v)
			})
			if err != nil {
				return err
			}
			return sockErr
		},
	}
	return d.DialContext(ctx, network, addr)
}
```

- [ ] **Step 4: 运行确认通过**

Run: `go test ./internal/dialer/`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/dialer
git commit -m "feat: egress dialer binds source IP and IP_UNICAST_IF"
```

---

### Task 5: 代理服务器（转发/拒绝/日志）

**Files:**
- Create: `internal/proxy/proxy.go`, `internal/proxy/proxy_test.go`
- Modify: `internal/config/config.go`（Listener 加 `Fallback bool`）、`internal/config/config_test.go`

**Interfaces:**
- Consumes: `socks5.*`（Task 3）、`dialer.Egress.Dial`（Task 4）、`config.Listener{Listen, Iface, Protocol string; Fallback bool}`
- Produces: `proxy.Server{Listen string; Egress *dialer.Egress; Fallback bool; Log *log.Logger}`；`(*Server).Serve(ctx context.Context) error`

- [ ] **Step 0: config 加 fallback 字段（用户裁决 2026-12-22）**

`internal/config/config.go` 的 Listener 结构改为：

```go
type Listener struct {
	Listen   string `yaml:"listen"`
	Iface    string `yaml:"iface"`
	Protocol string `yaml:"protocol"`
	Fallback bool   `yaml:"fallback"`
}
```

`internal/config/config_test.go` 追加：

```go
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
```

Run: `go test ./internal/config/` → 先 FAIL（字段不存在）后 PASS。

- [ ] **Step 1: 写失败测试** `internal/proxy/proxy_test.go`

```go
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
	s := &Server{Listen: addr, Egress: &dialer.Egress{Iface: "no-such-iface-xyz"}, Fallback: true, Log: log.New(io.Discard, "", 0)}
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
```

- [ ] **Step 2: 运行确认失败**

Run: `go test ./internal/proxy/`
Expected: FAIL（Server 未定义）

- [ ] **Step 3: 实现** `internal/proxy/proxy.go`

```go
package proxy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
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

func (c *counted) Read(p []byte) (int, error)  { n, e := c.Conn.Read(p); c.n.Add(int64(n)); return n, e }
func (c *counted) Write(p []byte) (int, error) { n, e := c.Conn.Write(p); c.n.Add(int64(n)); return n, e }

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
	target := fmt.Sprintf("%s:%d", req.Host, req.Port)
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
```

- [ ] **Step 4: 运行确认通过**

Run: `go test ./internal/proxy/`
Expected: PASS（两个用例）

- [ ] **Step 5: 提交**

```bash
git add internal/proxy
git commit -m "feat: socks5 proxy server with refuse-on-iface-missing and conn log"
```

---

### Task 6: CLI run 与示例配置

**Files:**
- Create: `main.go`, `config.example.yaml`

**Interfaces:**
- Consumes: `config.Load`、`proxy.Server.Serve`
- Produces: `appegress.exe -c <yaml>` 默认 run；`appegress.exe version`

- [ ] **Step 1: 写示例配置** `config.example.yaml`

```yaml
# 出口网卡名用 Get-NetAdapter 查看; 手机 USB 共享通常为 "以太网 N"(Remote NDIS)
listeners:
  - listen: 127.0.0.1:1080
    iface: "以太网 9"
    protocol: socks5
    fallback: false   # true=手机不可用时回退WiFi(会暴露WiFi IP); 默认断网保护

```

- [ ] **Step 2: 实现** `main.go`

```go
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"

	"appegress/internal/config"
	"appegress/internal/dialer"
	"appegress/internal/proxy"
)

const version = "0.1.0"

func main() {
	cmd := "run"
	if len(os.Args) > 1 && len(os.Args[1]) > 0 && os.Args[1][0] != '-' {
		cmd = os.Args[1]
		os.Args = append(os.Args[:1], os.Args[2:]...)
	}
	switch cmd {
	case "run":
		run()
	case "version":
		fmt.Println("appegress", version)
	default:
		fmt.Fprintln(os.Stderr, "unknown command:", cmd)
		os.Exit(2)
	}
}

func run() {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	cfgPath := fs.String("c", "config.yaml", "config file")
	fs.Parse(os.Args[1:])
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	logger := log.New(os.Stdout, "", log.LstdFlags)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var failed atomic.Bool
	var wg sync.WaitGroup
	for _, l := range cfg.Listeners {
		wg.Add(1)
		go func(l config.Listener) {
			defer wg.Done()
			s := &proxy.Server{Listen: l.Listen, Egress: &dialer.Egress{Iface: l.Iface}, Fallback: l.Fallback, Log: logger}
			if err := s.Serve(ctx); err != nil {
				logger.Printf("listener %s: %v", l.Listen, err)
				failed.Store(true)
				stop()
			}
		}(l)
	}
	wg.Wait()
	if failed.Load() {
		os.Exit(1)
	}
}
```

- [ ] **Step 3: 构建并冒烟**

```bash
go build -o appegress.exe .
./appegress.exe version
```
Expected: `appegress 0.1.0`

- [ ] **Step 4: 真机冒烟（需手机共享在线）**

```bash
cp config.example.yaml config.yaml   # 按实际网卡名改 iface
./appegress.exe -c config.yaml     # 前台运行, 另开终端:
curl -s --socks5-hostname 127.0.0.1:1080 https://ip.sb   # 应=手机公网IP
curl -s https://ip.sb                                    # 应=WiFi公网IP
```
Expected: 两 IP 不同；Ctrl+C 退出干净。

- [ ] **Step 5: 提交**

```bash
git add main.go config.example.yaml
git commit -m "feat: CLI run with multi-listener and example config"
```

---

### Task 7: setup-iface 子命令（管理员）

**Files:**
- Create: `internal/setupiface/setupiface.go`
- Modify: `main.go`（case 分支）

**Interfaces:**
- Consumes: `dialer.Egress.Dial`（复测出口）
- Produces: `setupiface.Run(phoneIface, wlanIface string, log *log.Logger) error`

- [ ] **Step 1: 实现** `internal/setupiface/setupiface.go`

```go
package setupiface

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"appegress/internal/dialer"
)

func sh(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return string(out), err
}

func ps(script string) (string, error) {
	return sh("powershell", "-NoProfile", "-Command", script)
}

func currentSSID() (string, error) {
	out, err := sh("netsh", "wlan", "show", "interfaces")
	if err != nil {
		return "", err
	}
	m := regexp.MustCompile(`(?m)^\s*SSID\s*[:：]\s*(.+?)\s*$`).FindStringSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("no SSID found (WLAN not connected?)")
	}
	return strings.TrimSpace(m[1]), nil
}

func egressIP(client *http.Client) (string, error) {
	resp, err := client.Get("https://ip.sb")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	return strings.TrimSpace(string(b)), err
}

// Run 调跃点 -> 重连 WLAN(刷新栈选路) -> 复测双出口。需管理员。
func Run(phoneIface, wlanIface string, logger *log.Logger) error {
	ssid, err := currentSSID()
	if err != nil {
		return err
	}
	for _, script := range []string{
		fmt.Sprintf(`Set-NetIPInterface -InterfaceAlias '%s' -InterfaceMetric 500`, phoneIface),
		fmt.Sprintf(`Set-NetIPInterface -InterfaceAlias '%s' -InterfaceMetric 10`, wlanIface),
	} {
		if out, err := ps(script); err != nil {
			return fmt.Errorf("%s: %v\n%s (需管理员 PowerShell)", script, err, out)
		}
	}
	logger.Printf("metrics set: %s=500 %s=10", phoneIface, wlanIface)
	// 实测陷阱: 改跃点后栈可能仍用旧选路, 必须重连 WLAN
	if out, err := sh("netsh", "interface", "set", "interface", wlanIface, "admin=disable"); err != nil {
		return fmt.Errorf("disable wlan: %v\n%s", err, out)
	}
	time.Sleep(3 * time.Second)
	if out, err := sh("netsh", "interface", "set", "interface", wlanIface, "admin=enable"); err != nil {
		return fmt.Errorf("enable wlan: %v\n%s", err, out)
	}
	time.Sleep(5 * time.Second)
	if out, err := sh("netsh", "wlan", "connect", "name="+ssid); err != nil {
		return fmt.Errorf("wlan connect: %v\n%s", err, out)
	}
	time.Sleep(8 * time.Second)

	direct := &http.Client{Timeout: 15 * time.Second}
	viaPhone := &http.Client{Timeout: 15 * time.Second, Transport: &http.Transport{
		DialContext: (&dialer.Egress{Iface: phoneIface}).Dial,
	}}
	w, err := egressIP(direct)
	if err != nil {
		return fmt.Errorf("direct egress check: %w", err)
	}
	p, err := egressIP(viaPhone)
	if err != nil {
		return fmt.Errorf("phone egress check: %w", err)
	}
	logger.Printf("egress direct(WiFi)=%s phone=%s", w, p)
	if w == p {
		return fmt.Errorf("两条出口相同(%s): 跃点未生效或手机无网, 请检查", w)
	}
	return nil
}
```

- [ ] **Step 2: 接入 main.go**

在 `main.go` switch 中加：

```go
	case "setup-iface":
		fs := flag.NewFlagSet("setup-iface", flag.ExitOnError)
		phone := fs.String("phone", "", "phone NDIS iface name")
		wlan := fs.String("wlan", "WLAN", "wifi iface name")
		fs.Parse(os.Args[1:])
		if *phone == "" {
			log.Fatal("-phone required")
		}
		if err := setupiface.Run(*phone, *wlan, log.New(os.Stdout, "", log.LstdFlags)); err != nil {
			log.Fatal(err)
		}
```

并 import `appegress/internal/setupiface`。

- [ ] **Step 3: 构建**

Run: `go build -o appegress.exe .`
Expected: 成功

- [ ] **Step 4: 真机验证（管理员 PowerShell）**

```powershell
.\appegress.exe setup-iface -phone "以太网 9" -wlan WLAN
```
Expected: 日志 `egress direct(WiFi)=<宽带IP> phone=<手机IP>` 且两者不同；托盘图标不作依据。

- [ ] **Step 5: 提交**

```bash
git add internal/setupiface main.go
git commit -m "feat: setup-iface sets metrics, reconnects WLAN, verifies both egresses"
```

---

### Task 8: init-firefox 子命令（user.js 写/撤）

**Files:**
- Create: `internal/firefox/firefox.go`, `internal/firefox/firefox_test.go`
- Modify: `main.go`（case 分支）

**Interfaces:**
- Produces: `firefox.DefaultProfileDir(base string) (string, error)`；`firefox.WriteUserJS(dir string, port int) error`；`firefox.RemoveUserJS(dir string) error`；常量 `firefox.UserJSName = "user.js"`

- [ ] **Step 1: 写失败测试** `internal/firefox/firefox_test.go`

```go
package firefox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultProfileDir(t *testing.T) {
	base := t.TempDir()
	os.MkdirAll(filepath.Join(base, "Profiles", "abc.default-release"), 0o755)
	os.WriteFile(filepath.Join(base, "installs.ini"), []byte("[X]\nDefault=Profiles/abc.default-release\nLocked=1\n"), 0o644)
	got, err := DefaultProfileDir(base)
	if err != nil || filepath.Base(got) != "abc.default-release" {
		t.Fatalf("got=%q err=%v", got, err)
	}
}

func TestDefaultProfileDirMissing(t *testing.T) {
	if _, err := DefaultProfileDir(t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
}

func TestWriteRemoveUserJS(t *testing.T) {
	dir := t.TempDir()
	if err := WriteUserJS(dir, 1080); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, UserJSName))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	for _, want := range []string{`network.proxy.type", 1`, `socks_port", 1080`, `socks_remote_dns", true`, `media.peerconnection.enabled", false`, `network.http.http3.enabled", false`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s", want)
		}
	}
	if err := RemoveUserJS(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, UserJSName)); !os.IsNotExist(err) {
		t.Fatal("user.js should be gone")
	}
}
```

- [ ] **Step 2: 运行确认失败**

Run: `go test ./internal/firefox/`
Expected: FAIL（符号未定义）

- [ ] **Step 3: 实现** `internal/firefox/firefox.go`

```go
package firefox

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const UserJSName = "user.js"

// DefaultProfileDir 读 installs.ini 的 Default=Profiles/xxx (base 为 %APPDATA%\Mozilla\Firefox)
func DefaultProfileDir(base string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(base, "installs.ini"))
	if err != nil {
		return "", err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Default=Profiles/") {
			return filepath.Join(base, filepath.FromSlash(strings.TrimPrefix(line, "Default="))), nil
		}
	}
	return "", fmt.Errorf("no Default=Profiles/ entry in installs.ini")
}

func WriteUserJS(dir string, port int) error {
	content := fmt.Sprintf(`// AppEgress: 火狐全部流量走本地 SOCKS5 -> 手机 USB 共享网卡
// 删除本文件并重启火狐即恢复直连 (或 appegress init-firefox -remove)
user_pref("network.proxy.type", 1);
user_pref("network.proxy.socks", "127.0.0.1");
user_pref("network.proxy.socks_port", %d);
user_pref("network.proxy.socks_version", 5);
user_pref("network.proxy.socks_remote_dns", true);
user_pref("media.peerconnection.enabled", false);
user_pref("network.http.http3.enabled", false);
`, port)
	return os.WriteFile(filepath.Join(dir, UserJSName), []byte(content), 0o644)
}

func RemoveUserJS(dir string) error {
	err := os.Remove(filepath.Join(dir, UserJSName))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}
```

- [ ] **Step 4: 运行确认通过**

Run: `go test ./internal/firefox/`
Expected: PASS

- [ ] **Step 5: 接入 main.go**

```go
	case "init-firefox":
		fs := flag.NewFlagSet("init-firefox", flag.ExitOnError)
		port := fs.Int("port", 1080, "socks port")
		remove := fs.Bool("remove", false, "remove user.js")
		fs.Parse(os.Args[1:])
		base := filepath.Join(os.Getenv("APPDATA"), "Mozilla", "Firefox")
		dir, err := firefox.DefaultProfileDir(base)
		if err != nil {
			log.Fatal(err)
		}
		if *remove {
			err = firefox.RemoveUserJS(dir)
		} else {
			err = firefox.WriteUserJS(dir, *port)
		}
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("profile %s: user.js %s; 重启火狐生效", dir, map[bool]string{true: "removed", false: "written"}[*remove])
```

并 import `path/filepath`、`appegress/internal/firefox`。

- [ ] **Step 6: 真机验证**

```powershell
.\appegress.exe init-firefox -port 1080   # 然后完全重启火狐, ip.cn 应=手机IP
.\appegress.exe init-firefox -remove     # 重启后应=WiFi IP
```

- [ ] **Step 7: 提交**

```bash
git add internal/firefox main.go
git commit -m "feat: init-firefox writes/removes profile user.js"
```

---

### Task 9: 验收脚本、README 与端到端验收

**Files:**
- Create: `scripts/verify.ps1`, `README.md`

**Interfaces:**
- Consumes: 全部前述子命令

- [ ] **Step 1: 写** `scripts/verify.ps1`

```powershell
# 用法: powershell -File scripts/verify.ps1 [-Port 1080]
param([int]$Port = 1080)
$direct = (curl.exe -s --max-time 15 https://ip.sb).Trim()
$proxy  = (curl.exe -s --max-time 20 --socks5-hostname "127.0.0.1:$Port" https://ip.sb).Trim()
Write-Host "direct(WiFi) = $direct"
Write-Host "proxy(phone) = $proxy"
if (-not $direct -or -not $proxy) { Write-Error "empty response"; exit 1 }
if ($direct -eq $proxy) { Write-Error "SAME egress - split not working"; exit 1 }
Write-Host "OK: egress split verified"
```

- [ ] **Step 2: 写** `README.md`

```markdown
# AppEgress

Windows 按应用选出口网卡：火狐走手机 USB 共享（手机卡流量），系统其余走 WiFi。
原理与验收证据见 `docs/superpowers/specs/2026-12-21-app-egress-design.md`。

## 使用
1. 手机开 USB 网络共享；`Get-NetAdapter` 记下 Remote NDIS 网卡名（如 "以太网 9"）。
2. 管理员 PowerShell：`.\appegress.exe setup-iface -phone "以太网 9" -wlan WLAN`
3. 复制 `config.example.yaml` 为 `config.yaml`，改 iface；运行 `.\appegress.exe -c config.yaml`
4. `.\appegress.exe init-firefox`；完全重启火狐。
5. 验收：`powershell -File scripts/verify.ps1`（两出口 IP 必须不同）；火狐 ip.cn=手机IP，Edge=WiFi IP。

## 行为约定
- 手机换 IP：每连接按网卡名重解析，自愈，无需重启。
- 手机断线/网卡消失：火狐连接被拒绝，**绝不回退 WiFi**；系统 WiFi 不受影响。
- 托盘图标可能仍显示有线（NLA 显示偏好），**以出口 IP 为准**。
- 恢复直连：`.\appegress.exe init-firefox -remove` 后重启火狐。
- 跃点设置跟网卡名存；若手机网卡被重新枚举为新名字，重跑 setup-iface。

## 构建
Go 1.26+：`go build -o appegress.exe .`；测试 `go test ./...`
```

- [ ] **Step 3: 全量测试与构建**

Run: `go test ./... && go build -o appegress.exe .`
Expected: 全部 PASS，构建成功

- [ ] **Step 4: 端到端验收（真机+手机，逐项记录结果）**

1. `scripts/verify.ps1` → OK，两 IP 不同。
2. 火狐 ip.cn = 手机 IP；Edge ip.cn = WiFi IP（截图留证）。
3. 手机飞行模式开→关换 IP：等 10 秒后火狐刷新 ip.cn = 新手机 IP，无需重启代理；Edge 不变。
4. 拔 USB/关共享：火狐报错断网；`curl -s https://ip.sb` 仍 = WiFi IP（不泄漏）。
5. 恢复共享：火狐自动恢复 = 手机 IP。

- [ ] **Step 5: 提交**

```bash
git add scripts/verify.ps1 README.md
git commit -m "docs: README and egress verification script; MVP acceptance passed"
```