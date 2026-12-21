# AppEgress 设计规格（MVP）

日期：2026-12-21　状态：临时链路已端到端验证，待 Go 正式实现

## 1. 目标

- Windows 电脑：系统与其余应用走 WiFi；**火狐（默认 profile，全部窗口含隐私窗口）的浏览器流量走红米 K20 Pro 的 USB 网络共享**（手机卡流量）。
- 手机飞行模式切换 IP 时，仅火狐出口变化，本机 WiFi 不受影响。
- 形态：Go 单二进制 CLI + YAML 配置；无驱动、不改路由表。代理常驻无需管理员；**初始化调接口跃点需一次管理员权限**。
- 实测依据（2026-12-21）：USB 共享后「以太网 9」(Remote NDIS) 跃点 25 < WLAN 30，系统默认出口被切到手机（托盘图标随之变有线）。必须把 NDIS 跃点调高（如 500）、WLAN 调低（如 10），默认路由才留在 WiFi。

## 2. 非目标（二期再做）

- 透明按进程分流（WinDivert/WFP）、UDP/QUIC 代理、托盘 GUI、配置热加载、per-listener DNS、多应用规则。
- WiFi→手机自动故障切换（failover）：默认不做。WiFi **掉线**时 Windows 原生会切到手机默认路由（OS 行为，非本项目保证）；WiFi **连着但无网**时不保证切换。二期做可选开关：探测 WiFi 无网→临时调高 WLAN 跃点，恢复后切回；需管理员，且全机走手机会耗流量，故必须显式开启。
- 不做「仅隐私窗口走手机」：已查证火狐隐私窗口与普通窗口同 profile、同网络栈，仅任务栏 AUMID 分组不同（firefox 源码 `widget/windows/WinTaskbar.cpp` 的 `;PrivateBrowsingAUMID` 后缀），网络层不可区分。

## 3. 架构

组件（单进程 `appegress.exe`）：

1. **config**：YAML，`listeners` 列表，每项 `{listen, iface, protocol: socks5}`；`iface` 用 Windows 网卡名（如「以太网 4」，即手机 Remote NDIS 网卡）。
2. **iface 解析器**：每次新连接按网卡名解析当前 IPv4（`net.Interfaces`）；解析不到 → 拒绝该连接。
3. **SOCKS5 服务端**：RFC1928，NO-AUTH + CONNECT；域名由代理侧解析（走系统 DNS）。
4. **出口拨号器**：`net.Dialer{LocalAddr: 手机网卡IP}`，并在 `Control` 中设 `IP_UNICAST_IF` 双保险（是否必需由 spike 定）。
5. **转发与日志**：双向 `io.Copy`；每连接记录时间/目标/出口 IP/字节数。
6. **`setup-iface` 子命令（一次性，需管理员）**：`Set-NetIPInterface` 把手机 NDIS 网卡跃点设 500、WLAN 设 10；**随后重连 WLAN 并复测默认出口**（见 §4 陷阱）；打印前后默认路由供核对。手机共享子网随机（实测网关 <手机网关-1>，非传统 192.168.42.x），故一切按**网卡名**定位，不写死 IP。

数据流：火狐 → `127.0.0.1:1080`（SOCKS5）→ 代理拨号（绑手机 IP）→ 手机 NDIS 网卡 → 运营商网络。

## 4. 核心前提（已验证，2026-12-21）

结论：**绑定源 IP 即可强制出口网卡**，`IP_UNICAST_IF` 同样有效，作双保险。
证据（`scripts/spike_unicast_if.py`，WiFi 为默认出口时）：

| 拨号方式 | 公网出口 |
|---|---|
| 直连 | <WiFi公网IP>（WiFi 宽带） |
| 仅绑手机 IP <手机网卡IP-1> | <手机公网IP-A>（手机电信卡） |
| 仅 `IP_UNICAST_IF`=29 | <手机公网IP-A> |
| 两者叠加 | <手机公网IP-A> |

**实测陷阱**：`Set-NetIPInterface` 改跃点后路由表数值立即正确，但 TCP/IP 栈可能仍按旧选路转发（本次实测跃点 10/500 后默认出口仍为手机）；**重连 WLAN（disable/enable 后 `netsh wlan connect`）才生效**。`setup-iface` 必须包含 WLAN 重连与出口复测，不能只改跃点。

## 5. 火狐侧配置（已实施并验证）

方式：向当前 profile（`installs.ini` 的 Default，实测 `<profile目录>`）写 `user.js`，重启火狐生效；删除 user.js 再重启即恢复直连。正式 Go 版提供 `init-firefox` 子命令自动写/撤。
写入项：`network.proxy.type=1`、`socks=127.0.0.1`、`socks_port=1080`、`socks_version=5`、`socks_remote_dns=true`、`media.peerconnection.enabled=false`、`network.http.http3.enabled=false`。
已确认无扩展持 proxy 权限抢占配置。覆盖范围：浏览器内全部窗口（含隐私窗口）。火狐进程内不走代理的系统级调用不在保证范围。

## 6. 错误处理

- 网卡消失/IP 变化：每连接重解析；无 IP → 默认返回 SOCKS5 失败并记日志，**绝不回退 WiFi**（断网保护）。
- **可配置回退（用户裁决 2026-12-22）**：listener 级 `fallback: true` 时，手机不可用（解析或拨号失败）改直连 WiFi 并记 WARN 日志；默认 `false`。开启即接受暴露 WiFi IP。临时脚本已实现并实测（`scripts/socks5_phone.py ... fallback`）。
- 拨号失败/超时：返回 SOCKS5 错误码后关闭连接。
- 配置错误（端口占用、配置格式错误）：启动即报错退出。iface 不存在或消失不在启动期校验：监听照常建立，按连接拒绝（自愈设计，支持后插手机）。
- 监听仅绑定 `127.0.0.1`，不对外网开放。

## 7. 测试

- **端到端实测（2026-12-21，用户截图确认）**：Edge 出口 `<WiFi公网IP>`（WiFi）与火狐出口 `<手机公网IP-A>`（手机）同时成立；链路 = `scripts/socks5_phone.py`（临时）+ profile `user.js`。
- 单测：SOCKS5 握手/CONNECT/错误码；iface 解析逻辑。
- 集成（需真机+手机）：`curl --socks5` 与直连各取公网 IP 对比；`setup-iface` 后直连出口仍为 WiFi（托盘图标不变）；飞行模式换 IP 后出口跟随；拔线期间火狐断网且系统 WiFi 正常。
- 无手机环境：用 `netsh` 给 loopback/网卡加辅助 IP，验证绑定与拒绝逻辑。
- **托盘图标不作为验收依据**：实测默认出口为 WiFi 时 NLA 仍显示有线图标（NDIS 被识别为以太网类的显示偏好，与真实出口解耦；机制为推断，现象已实测）。验收一律以出口公网 IP 为准。

## 8. 交付物

`D:\code\Ai\app-egress`：Go 源码、`config.example.yaml`、README（火狐配置与验证步骤）、`scripts/verify.ps1`。

## 9. 相关开源（2026-12-21 经 GitHub API 查证）

intermux（23★，Windows 版 beta）、proxifyre（1750★，AGPL-3.0）、antlane（69★）、netch（18008★）、WinDivert（3391★）。
定位差异：Windows 上稳定的「按应用直接绑网卡」仍是空档；MVP 先以代理式交付可用能力。