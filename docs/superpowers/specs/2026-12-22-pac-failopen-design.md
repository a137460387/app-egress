# AppEgress PAC 直连回退 设计规格

日期：2026-12-22　状态：用户已裁决（加 PAC 自动直连回退）　基线：feat/tray

## 1. 目标

火狐代理策略改为 PAC：`SOCKS5 127.0.0.1:<port>; DIRECT`。代理进程不可达（退出托盘/崩溃）时火狐自动直连 WiFi，不再报"代理服务器拒绝连接"。

## 2. 代价（用户已知悉）

- 任何代理故障都暴露 WiFi IP（断网保护失效），含手机断线且 fallback=false 的场景。
- Firefox 对不可达代理有重试冷却：代理恢复后最长 30 分钟才重新尝试（MDN PAC 文档），期间火狐继续直连。

## 3. 设计

- `internal/firefox` 新增：`PACPath() (string, error)`（`os.UserConfigDir()/AppEgress/proxy.pac`）、`WritePACAt(path string, port int) error`、`WritePACUserJS(dir, pacURL string) error`（`network.proxy.type=2` + `network.proxy.autoconfig_url=file:///<斜杠化绝对路径>` + 关 WebRTC/HTTP3）、`RemovePAC() error`（幂等）。
- PAC 内容固定：`function FindProxyForURL(url, host) { return "SOCKS5 127.0.0.1:<port>; DIRECT"; }`（SOCKS5 关键字经 MDN 取证为 Firefox 扩展支持）。
- `init-firefox` 加 `-pac` 开关：写 PAC + PAC 版 user.js；默认仍为手动 SOCKS（fail-closed）。`-remove` 同时删 user.js 与 PAC。
- 不改 tray/proxy/autostart。

## 4. 测试与验收

- 单测：PAC 内容含 `SOCKS5 127.0.0.1:<port>; DIRECT`；PAC user.js 含 type=2 与 autoconfig_url；RemovePAC 幂等（TempDir）。
- 真机：`init-firefox -pac` + 重启火狐→走手机；退出托盘→火狐直连 WiFi 不报错；重起托盘→火狐回手机（允许 ≤30min 冷却，README 标明）。