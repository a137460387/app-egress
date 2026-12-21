# AppEgress

Windows 按应用选出口网卡：火狐走手机 USB 共享（手机卡流量），系统其余走 WiFi。
原理与验收证据见 `docs/superpowers/specs/2026-12-21-app-egress-design.md`。

## 使用
1. 手机开 USB 网络共享；`Get-NetAdapter` 记下 Remote NDIS 网卡名（如 "以太网 9"）。
2. 管理员 PowerShell：`.\appegress.exe setup-iface -phone "以太网 9" -wlan WLAN`
3. 复制 `config.example.yaml` 为 `config.yaml`，改 iface；运行 `.\appegress.exe -c config.yaml`
4. `.\appegress.exe init-firefox`；完全重启火狐。
5. 验收：`powershell -File scripts/verify.ps1`（两出口 IP 必须不同）；火狐 ip.cn=手机IP，Edge=WiFi IP。

## 托盘常驻与登录自启
`.\appegress.exe tray -c config.yaml`：托盘图标 + 同进程代理。菜单：出口状态行（30s 刷新）、
fallback 开关（仅本次会话）、登录时自启开关（写 HKCU Run，勾一次持久）、退出。
单实例：重复启动会被拒绝。退出托盘即停止代理。

## PAC 直连回退（可选，fail-open）
`.\appegress.exe init-firefox -pac` 后重启火狐：代理不可达（退出托盘/崩溃）时火狐自动直连 WiFi。
代价：任何代理故障都暴露 WiFi IP；Firefox 对不可达代理有重试冷却，代理恢复后最长 30 分钟才回手机出口。
恢复 fail-closed：`.\appegress.exe init-firefox`（手动 SOCKS）后重启火狐；恢复直连（无代理）：`-remove` 后重启火狐。

## 行为约定
- 手机换 IP：每连接按网卡名重解析，自愈，无需重启。
- 手机断线/网卡消失：默认配置下火狐连接被拒绝，**绝不回退 WiFi**；系统 WiFi 不受影响。
- `fallback` 为 listener 级配置，默认 `false`；设为 `true` 时手机不可用会回退默认路由（WiFi）并暴露其 IP，仅在明确接受该泄漏风险时开启。
- 托盘图标可能仍显示有线（NLA 显示偏好），**不作验收依据，以出口 IP 为准**。
- 恢复直连：`.\appegress.exe init-firefox -remove` 后重启火狐。
- 跃点设置跟网卡名存；若手机网卡被重新枚举为新名字，重跑 setup-iface。

## 构建
Go 1.26+：`go build -o appegress.exe .`；测试 `go test ./...`
