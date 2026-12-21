# PAC Fail-open Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `init-firefox -pac` 写 PAC（`SOCKS5 127.0.0.1:<port>; DIRECT`）+ PAC 版 user.js，使代理进程不可达时火狐自动直连 WiFi。

**Architecture:** internal/firefox 增 PAC 读写与 PAC 版 user.js；main init-firefox 加 `-pac`；`-remove` 同删 PAC；README 标明 30 分钟重试冷却与泄漏代价。

**Tech Stack:** Go 标准库；规格 docs/superpowers/specs/2026-12-22-pac-failopen-design.md。

## Global Constraints

- 默认仍 fail-closed（手动 SOCKS）；PAC 为显式 `-pac` 选择。
- PAC 关键字必须 `SOCKS5`（MDN 取证 Firefox 扩展支持）；回退链 `; DIRECT`。
- 不碰用户真实 %APPDATA% 火狐目录（单测 TempDir）；不启动 tray/不绑 1080/不改注册表。
- TDD；每任务提交；gofmt（索引 LF 为准）、末尾换行。

---

### Task 1: firefox PAC 读写

**Files:**
- Modify: `internal/firefox/firefox.go`, `internal/firefox/firefox_test.go`

**Interfaces:**
- Produces: `firefox.PACPath() (string, error)`；`firefox.WritePACAt(path string, port int) error`；`firefox.WritePACUserJS(dir, pacURL string) error`；`firefox.RemovePAC() error`；常量 `PACName = "proxy.pac"`

- [ ] **Step 1: 写失败测试**（追加到 firefox_test.go）

```go
func TestWritePACAtContent(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "proxy.pac")
	if err := WritePACAt(p, 1080); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, "SOCKS5 127.0.0.1:1080; DIRECT") || !strings.Contains(s, "function FindProxyForURL(url, host)") {
		t.Fatalf("pac content: %s", s)
	}
}

func TestWritePACUserJSPrefs(t *testing.T) {
	dir := t.TempDir()
	if err := WritePACUserJS(dir, "file:///C:/Users/x/AppData/Roaming/AppEgress/proxy.pac"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, UserJSName))
	s := string(b)
	for _, want := range []string{`network.proxy.type", 2`, `network.proxy.autoconfig_url", "file:///C:/Users/x/AppData/Roaming/AppEgress/proxy.pac"`, `media.peerconnection.enabled", false`, `network.http.http3.enabled", false`} {
		if !strings.Contains(s, want) {
			t.Fatalf("missing %s", want)
		}
	}
}

func TestRemovePACIdempotent(t *testing.T) {
	if err := RemovePAC(); err != nil {
		t.Fatal(err)
	}
	if err := RemovePAC(); err != nil {
		t.Fatal(err)
	}
}
```

注意：TestRemovePACIdempotent 会删真实 PACPath（若存在）——改为参数化：给 RemovePAC 加内部 `removePACAt(path string) error`，测试只调 removePACAt(TempDir 路径) 两次；导出 RemovePAC 调用 PACPath+removePACAt。测试据此调整（不碰真实路径）。

- [ ] **Step 2: 运行确认失败**

Run: `go test ./internal/firefox/`
Expected: FAIL（符号未定义）

- [ ] **Step 3: 实现**（追加到 firefox.go）

```go
const PACName = "proxy.pac"

func PACPath() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, "AppEgress", PACName), nil
}

func WritePACAt(path string, port int) error {
	content := fmt.Sprintf("function FindProxyForURL(url, host) {\n  return \"SOCKS5 127.0.0.1:%d; DIRECT\";\n}\n", port)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(content), 0o644)
}

func WritePACUserJS(dir, pacURL string) error {
	content := fmt.Sprintf(`// AppEgress: PAC fail-open (代理不可达时直连, 会暴露 WiFi IP)
// 删除本文件并重启火狐即恢复直连 (或 appegress init-firefox -remove)
user_pref("network.proxy.type", 2);
user_pref("network.proxy.autoconfig_url", "%s");
user_pref("media.peerconnection.enabled", false);
user_pref("network.http.http3.enabled", false);
`, pacURL)
	return os.WriteFile(filepath.Join(dir, UserJSName), []byte(content), 0o644)
}

func removePACAt(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func RemovePAC() error {
	p, err := PACPath()
	if err != nil {
		return err
	}
	return removePACAt(p)
}
```

- [ ] **Step 4: 运行确认通过**

Run: `go test ./internal/firefox/ -count=1`
Expected: PASS

- [ ] **Step 5: 提交**

```bash
git add internal/firefox
git commit -m "feat: PAC fail-open write/remove and PAC-mode user.js"
```

---

### Task 2: main 接线、README 与验收

**Files:**
- Modify: `main.go`, `README.md`

- [ ] **Step 1: main.go init-firefox case 加 -pac**

flag 加 `pac := fs.Bool("pac", false, "PAC fail-open mode")`；写入分支：

```go
		if *remove {
			err = firefox.RemoveUserJS(dir)
			if err == nil {
				err = firefox.RemovePAC()
			}
		} else if *pac {
			var pacPath string
			pacPath, err = firefox.PACPath()
			if err == nil {
				err = firefox.WritePACAt(pacPath, *port)
			}
			if err == nil {
				err = firefox.WritePACUserJS(dir, "file:///"+filepath.ToSlash(pacPath))
			}
		} else {
			err = firefox.WriteUserJS(dir, *port)
		}
```

（替换现有 if *remove / else 两分支；日志行保留。）

- [ ] **Step 2: README 增补**

```markdown
## PAC 直连回退（可选，fail-open）
`.\appegress.exe init-firefox -pac` 后重启火狐：代理不可达（退出托盘/崩溃）时火狐自动直连 WiFi。
代价：任何代理故障都暴露 WiFi IP；Firefox 对不可达代理有重试冷却，代理恢复后最长 30 分钟才回手机出口。
恢复 fail-closed：`.\appegress.exe init-firefox`（手动 SOCKS）或 `-remove` 后重启火狐。
```

- [ ] **Step 3: 构建与测试**

Run: `go build -o appegress.exe . && go test ./... -count=1`
Expected: 成功/全绿（驻留态 tray 测试 Skip）；删除 appegress.exe~ 残留。

- [ ] **Step 4: 提交**

```bash
git add main.go README.md
git commit -m "feat: init-firefox -pac wiring and README fail-open caveats"
```

- [ ] **Step 5: 真机验收（协调者+用户，子代理跳过）**

1. `init-firefox -pac` + 重启火狐 → ip.cn = 手机 IP。
2. 退出托盘 → 火狐加载 ip.cn = WiFi IP 且不报代理错误。
3. 重起托盘 → 火狐回手机 IP（允许 ≤30min 冷却；若冷却期内仍 WiFi 属预期，记录）。