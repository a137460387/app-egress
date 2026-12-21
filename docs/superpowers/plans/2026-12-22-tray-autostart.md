# Tray + Logon Autostart Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 新增 `appegress tray` 子命令：托盘常驻 + 同进程代理 + 登录自启开关，解决代理进程依附会话、重启即消失的问题。

**Architecture:** `internal/autostart` 用 reg.exe 读写 HKCU Run 键；`internal/proxy.Server.Fallback` 改 atomic.Bool 支持运行时翻转；`internal/tray` 用 energye/systray 建四项菜单（状态行/fallback/自启/退出）+ 命名互斥体单实例；main.go go:embed 图标并加 tray case。

**Tech Stack:** Go 1.26.1、github.com/energye/systray（唯一新增依赖）、reg.exe、kernel32 CreateMutexW。

## Global Constraints

- 规格：`docs/superpowers/specs/2026-12-22-tray-autostart-design.md`；基线 main @ 8abe4ba。
- 无需管理员；不改动 run / setup-iface / init-firefox 行为。
- fallback 开关仅运行时生效，不写回 config.yaml。
- 自启默认不写注册表；菜单勾一次才持久；值名 `AppEgress`，键 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`。
- 单实例互斥体 `Local\AppEgress-Tray`；双开提示后 exit 1。
- 监听仅 127.0.0.1；默认绝不回退；按网卡名定位不写死 IP。
- TDD；每任务提交；gofmt 干净、末尾换行。
- 托盘交互真机验收由协调者+用户执行；子代理只做 build/单测，不启动 tray 进程、不监听 1080（live 代理占用）、不改真实注册表 Run 键（单测只用测试键）。

## File Structure

- `internal/autostart/autostart.go` + `_test.go` — reg 读写（键参数化）
- `internal/proxy/proxy.go`、`proxy_test.go`、`main.go` — Fallback 改 atomic.Bool
- `internal/tray/tray.go` + `_test.go` — 菜单/探测/单实例
- `scripts/gen_icon.py`、`assets/tray.ico` — 图标生成与产物
- `main.go` — embed + tray case
- `README.md` — tray 用法增补

---

### Task 1: autostart 注册表读写

**Files:**
- Create: `internal/autostart/autostart.go`, `internal/autostart/autostart_test.go`

**Interfaces:**
- Produces: `autostart.Enabled() (bool, error)`；`autostart.Enable(exePath, cfgPath string) error`；`autostart.Disable() error`；内部 `enabledKey(key string) (bool, error)`、`enableKey(key, exe, cfg string) error`、`disableKey(key string) error`；常量 `ValueName = "AppEgress"`、`RunKey = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"`

- [ ] **Step 1: 写失败测试** `internal/autostart/autostart_test.go`

```go
package autostart

import "testing"

const testKey = `Software\AppEgressTest`

func TestEnableDisableRoundTrip(t *testing.T) {
	defer disableKey(testKey)
	if err := enableKey(testKey, `C:\x\appegress.exe`, `C:\x\config.yaml`); err != nil {
		t.Fatal(err)
	}
	on, err := enabledKey(testKey)
	if err != nil || !on {
		t.Fatalf("on=%v err=%v", on, err)
	}
	if err := disableKey(testKey); err != nil {
		t.Fatal(err)
	}
	on, err = enabledKey(testKey)
	if err != nil || on {
		t.Fatalf("after disable on=%v err=%v", on, err)
	}
}

func TestDisableIdempotent(t *testing.T) {
	if err := disableKey(testKey); err != nil {
		t.Fatal(err)
	}
	if err := disableKey(testKey); err != nil {
		t.Fatal(err)
	}
}
```

- [ ] **Step 2: 运行确认失败**

Run: `go test ./internal/autostart/`
Expected: FAIL（符号未定义）

- [ ] **Step 3: 实现** `internal/autostart/autostart.go`

```go
package autostart

import (
	"fmt"
	"os/exec"
)

const (
	RunKey    = `Software\Microsoft\Windows\CurrentVersion\Run`
	ValueName = "AppEgress"
)

func reg(args ...string) error {
	out, err := exec.Command("reg", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("reg %v: %v\n%s", args, err, out)
	}
	return nil
}

func isNotFound(err error) bool {
	ee, ok := err.(*exec.ExitError)
	return ok && ee.ExitCode() == 1
}

func enabledKey(key string) (bool, error) {
	err := reg("query", `HKCU\`+key, "/v", ValueName)
	if err == nil {
		return true, nil
	}
	if isNotFound(err) {
		return false, nil
	}
	return false, err
}

func enableKey(key, exe, cfg string) error {
	val := fmt.Sprintf(`"%s" tray -c "%s"`, exe, cfg)
	return reg("add", `HKCU\`+key, "/v", ValueName, "/t", "REG_SZ", "/d", val, "/f")
}

func disableKey(key string) error {
	err := reg("delete", `HKCU\`+key, "/v", ValueName, "/f")
	if isNotFound(err) {
		return nil
	}
	return err
}

func Enabled() (bool, error)          { return enabledKey(RunKey) }
func Enable(exe, cfg string) error    { return enableKey(RunKey, exe, cfg) }
func Disable() error                  { return disableKey(RunKey) }
```

- [ ] **Step 4: 运行确认通过**

Run: `go test ./internal/autostart/ -count=1`
Expected: PASS（测试键用后删除，不碰真实 Run 键）

- [ ] **Step 5: 提交**

```bash
git add internal/autostart
git commit -m "feat: logon autostart via HKCU Run key (reg.exe, parameterized key)"
```

---

### Task 2: Server.Fallback 改 atomic.Bool

**Files:**
- Modify: `internal/proxy/proxy.go`（Server 结构、handle 读取）、`internal/proxy/proxy_test.go`（fallback 用例）、`main.go`（run 装配）

**Interfaces:**
- Produces: `proxy.Server.Fallback` 类型 `atomic.Bool`（`Store(bool)` / `Load() bool`）；其余字段不变

- [ ] **Step 1: 改测试为先红** `internal/proxy/proxy_test.go`

把 `TestProxyFallbackWhenIfaceMissing` 中构造改为：

```go
	s := &Server{Listen: addr, Egress: &dialer.Egress{Iface: "no-such-iface-xyz"}, Log: log.New(io.Discard, "", 0)}
	s.Fallback.Store(true)
```

（删除原构造里的 `Fallback: true` 字段字面量。）

- [ ] **Step 2: 运行确认失败**

Run: `go test ./internal/proxy/`
Expected: FAIL（atomic.Bool 无 Store / 字段类型不符）

- [ ] **Step 3: 实现修改**

`internal/proxy/proxy.go`：import 加 `"sync/atomic"`；结构改：

```go
type Server struct {
	Listen   string
	Egress   *dialer.Egress
	Fallback atomic.Bool
	Log      *log.Logger
}
```

handle 中 `if err != nil && s.Fallback {` 改 `if err != nil && s.Fallback.Load() {`。

`main.go` run 装配处：

```go
			s := &proxy.Server{Listen: l.Listen, Egress: &dialer.Egress{Iface: l.Iface}, Log: logger}
			s.Fallback.Store(l.Fallback)
```

- [ ] **Step 4: 运行确认通过**

Run: `go test ./... -count=1`
Expected: 全绿

- [ ] **Step 5: 提交**

```bash
git add internal/proxy main.go
git commit -m "feat: runtime-toggleable fallback via atomic.Bool"
```

---

### Task 3: 图标生成与 tray 包

**Files:**
- Create: `scripts/gen_icon.py`, `assets/tray.ico`, `internal/tray/tray.go`, `internal/tray/tray_test.go`
- Modify: `go.mod`（加 energye/systray）

**Interfaces:**
- Consumes: `config.Config/Listener`、`proxy.Server`（Fallback atomic）、`dialer.Egress.Dial`、`autostart.Enabled/Enable/Disable`
- Produces: `tray.Run(cfg *config.Config, cfgPath string, icon []byte, logger *log.Logger) error`；`tray.acquireSingleInstance() (bool, error)`

- [ ] **Step 1: 加依赖**

```bash
go get github.com/energye/systray@latest
```

- [ ] **Step 2: 写图标生成脚本** `scripts/gen_icon.py`

```python
"""生成 assets/tray.ico: 16/32px 32bpp, 橙底白色斜杠(示意分流)。"""
import struct
import os

def bmp(size):
    px = bytearray()
    for y in range(size):
        for x in range(size):
            diag = abs(x - y) <= max(1, size // 8)
            r, g, b = (255, 255, 255) if diag else (255, 199, 44)
            px += bytes((b, g, r, 255))
    mask = bytes(((size + 31) // 32) * 4 * size)
    hdr = struct.pack('<IiiHHIIiiII', 40, size, size * 2, 1, 32, 0,
                      len(px) + len(mask), 0, 0, 0, 0)
    return hdr + bytes(px) + mask

sizes = [16, 32]
imgs = [bmp(s) for s in sizes]
out = struct.pack('<HHH', 0, 1, len(sizes))
off = 6 + 16 * len(sizes)
for s, im in zip(sizes, imgs):
    out += struct.pack('<BBBBHHII', s % 256, s % 256, 0, 0, 1, 32, len(im), off)
    off += len(im)
out += b''.join(imgs)
os.makedirs('assets', exist_ok=True)
open('assets/tray.ico', 'wb').write(out)
print('wrote assets/tray.ico', len(out), 'bytes')
```

Run: `python -I scripts/gen_icon.py`（在仓库根执行）
Expected: `wrote assets/tray.ico ... bytes`

- [ ] **Step 3: 写失败测试** `internal/tray/tray_test.go`

```go
package tray

import "testing"

func TestSingleInstance(t *testing.T) {
	ok, err := acquireSingleInstance()
	if err != nil || !ok {
		t.Fatalf("first ok=%v err=%v", ok, err)
	}
	ok2, err := acquireSingleInstance()
	if err != nil {
		t.Fatal(err)
	}
	if ok2 {
		t.Fatal("second acquire must fail while first held")
	}
}
```

- [ ] **Step 4: 运行确认失败**

Run: `go test ./internal/tray/`
Expected: FAIL（符号未定义）

- [ ] **Step 5: 实现** `internal/tray/tray.go`

```go
package tray

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/energye/systray"

	"appegress/internal/autostart"
	"appegress/internal/config"
	"appegress/internal/dialer"
	"appegress/internal/proxy"
)

var (
	k32          = syscall.NewLazySystemDLL("kernel32.dll")
	createMutexW = k32.NewProc("CreateMutexW")
	heldMutex    uintptr // 进程生命周期持有, 不释放
)

func acquireSingleInstance() (bool, error) {
	name, err := syscall.UTF16PtrFromString(`Local\AppEgress-Tray`)
	if err != nil {
		return false, err
	}
	h, _, e := createMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return false, fmt.Errorf("CreateMutexW: %v", e)
	}
	heldMutex = h
	const errorAlreadyExists = 183
	return e != syscall.Errno(errorAlreadyExists), nil
}

func probe(client *http.Client) string {
	resp, err := client.Get("https://ip.sb")
	if err != nil {
		return "断线"
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil || resp.StatusCode != 200 {
		return "断线"
	}
	return string(b)
}

func Run(cfg *config.Config, cfgPath string, icon []byte, logger *log.Logger) error {
	ok, err := acquireSingleInstance()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("AppEgress tray 已在运行")
	}
	ctx, cancel := context.WithCancel(context.Background())
	var servers []*proxy.Server
	var wg sync.WaitGroup
	for _, l := range cfg.Listeners {
		s := &proxy.Server{Listen: l.Listen, Egress: &dialer.Egress{Iface: l.Iface}, Log: logger}
		s.Fallback.Store(l.Fallback)
		servers = append(servers, s)
		wg.Add(1)
		go func(s *proxy.Server) {
			defer wg.Done()
			if err := s.Serve(ctx); err != nil {
				logger.Printf("listener %s: %v", s.Listen, err)
				cancel()
			}
		}(s)
	}
	applyFallback := func(on bool) {
		for _, s := range servers {
			s.Fallback.Store(on)
		}
	}

	viaPhone := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DialContext: (&dialer.Egress{Iface: cfg.Listeners[0].Iface}).Dial,
	}}
	direct := &http.Client{Timeout: 10 * time.Second}

	onReady := func() {
		systray.SetIcon(icon)
		systray.SetTitle("AppEgress")
		systray.SetTooltip("AppEgress: 火狐走手机, 其余走 WiFi")
		mStatus := systray.AddMenuItem("探测中...", "出口状态")
		mStatus.Disable()
		mFallback := systray.AddMenuItemCheckbox("手机不可用时回退默认路由", "仅本次会话", cfg.Listeners[0].Fallback)
		mAuto := systray.AddMenuItemCheckbox("登录时自启", "HKCU Run", false)
		if on, err := autostart.Enabled(); err == nil && on {
			mAuto.Check()
		}
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("退出", "停止代理并退出")

		refresh := func() {
			mStatus.SetTitle(fmt.Sprintf("代理:%s 系统:%s", probe(viaPhone), probe(direct)))
		}
		refresh()
		go func() {
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					refresh()
				}
			}
		}()
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-mFallback.ClickedCh:
					if mFallback.Checked() {
						mFallback.Uncheck()
					} else {
						mFallback.Check()
					}
					applyFallback(mFallback.Checked())
				case <-mAuto.ClickedCh:
					if mAuto.Checked() {
						if err := autostart.Disable(); err != nil {
							logger.Printf("autostart disable: %v", err)
							mAuto.Check()
						} else {
							mAuto.Uncheck()
						}
					} else {
						exe, err := os.Executable()
						if err != nil {
							logger.Printf("executable: %v", err)
							continue
						}
						cfgAbs, err := filepath.Abs(cfgPath)
						if err != nil {
							logger.Printf("cfg abs: %v", err)
							continue
						}
						if err := autostart.Enable(exe, cfgAbs); err != nil {
							logger.Printf("autostart enable: %v", err)
						} else {
							mAuto.Check()
						}
					}
				case <-mQuit.ClickedCh:
					cancel()
					systray.Quit()
					return
				}
			}
		}()
	}
	onExit := func() { cancel() }
	systray.Run(onReady, onExit)
	wg.Wait()
	return nil
}
```

- [ ] **Step 6: 运行确认通过**

Run: `go test ./internal/tray/ -count=1` 与 `go build ./...`
Expected: PASS / 构建成功（不运行 tray）

- [ ] **Step 7: 提交**

```bash
git add go.mod go.sum scripts/gen_icon.py assets/tray.ico internal/tray
git commit -m "feat: tray resident with status/fallback/autostart/quit menu and single instance"
```

---

### Task 4: main 接线、README 与验收

**Files:**
- Modify: `main.go`（embed + tray case）、`README.md`

**Interfaces:**
- Consumes: `tray.Run(cfg, cfgPath, icon, logger)`

- [ ] **Step 1: main.go 接线**

import 加 `_ "embed"`；包级：

```go
//go:embed assets/tray.ico
var trayIcon []byte
```

switch 加：

```go
	case "tray":
		fs := flag.NewFlagSet("tray", flag.ExitOnError)
		cfgPath := fs.String("c", "config.yaml", "config file")
		fs.Parse(os.Args[1:])
		cfg, err := config.Load(*cfgPath)
		if err != nil {
			log.Fatalf("config: %v", err)
		}
		if err := tray.Run(cfg, *cfgPath, trayIcon, log.New(os.Stdout, "", log.LstdFlags)); err != nil {
			log.Fatal(err)
		}
```

import `appegress/internal/tray`。

- [ ] **Step 2: README 增补**

在「使用」节后加：

```markdown
## 托盘常驻与登录自启
`.\appegress.exe tray -c config.yaml`：托盘图标 + 同进程代理。菜单：出口状态行（30s 刷新）、
fallback 开关（仅本次会话）、登录时自启开关（写 HKCU Run，勾一次持久）、退出。
单实例：重复启动会被拒绝。退出托盘即停止代理。
```

- [ ] **Step 3: 构建与单测**

Run: `go build -o appegress.exe . && go test ./... -count=1`
Expected: 成功 / 全绿（不启动 tray、不碰 1080）

- [ ] **Step 4: 提交**

```bash
git add main.go README.md
git commit -m "feat: tray subcommand wiring and README"
```

- [ ] **Step 5: 真机验收（协调者+用户执行，子代理跳过）**

1. 停 live 代理后启动 `.\appegress.exe tray -c config.yaml`：托盘见图标，状态行显示两出口 IP。
2. 再开一个 tray：被拒 exit 1。
3. 勾「登录时自启」→ `reg query HKCU\Software\Microsoft\Windows\CurrentVersion\Run /v AppEgress` 有值；注销重登→托盘自动出现；取消勾选→值消失。
4. 勾 fallback 后关手机共享：火狐回 WiFi；取消勾选再关：火狐断网不泄漏。
5. 退出托盘：1080 不再监听（curl 连接失败）。