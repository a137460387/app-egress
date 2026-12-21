# AppEgress 托盘常驻与登录自启 设计规格

日期：2026-12-22　状态：待用户审阅　基线：main @ fb596a2（MVP 已合并）

## 1. 目标

- 新子命令 `appegress tray -c <config>`：托盘图标常驻 + 代理同进程运行；登录 Windows 后自动启动（可选开关）。
- 无需管理员；不改动现有 run / setup-iface / init-firefox 行为。
- 解决 MVP 遗留：代理进程依附会话后台任务，重启/会话结束即消失。

## 2. 非目标

- 无人登录运行（服务/任务计划）、托盘内改网卡/端口、配置写回、多实例、IPv6、UDP。
- fallback 开关仅运行时生效（本次会话），不写回 config.yaml。

## 3. 架构

- 依赖新增仅 `github.com/energye/systray`（getlantern/systray 维护分支，Windows 纯 Go 无 cgo）。
- `internal/tray`：systray.Run 回调内建菜单；代理以现有 `proxy.Server` 同进程 goroutine 启动。
- 菜单四项：
  1. **状态行**（禁用项，仅显示）：每 30s 探测一次，文案 `代理:<IP> 系统:<IP>`；代理探测失败显示 `代理:拒绝/断线`；系统探测失败显示 `系统:断线`。探测复用 dialer（经代理出口=绑手机网卡直连探测，等价于代理出口）与默认 dialer。
  2. **fallback 开关**（勾选项）：翻转 `Server.Fallback`（改为 `atomic.Bool`，config 初值载入）；仅运行时生效。
  3. **开机自启开关**（勾选项）：reg.exe 写/删 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 值 `AppEgress` = `"<exe绝对路径>" tray -c "<config绝对路径>"`；启动时读该值是否存在决定勾选态。
  4. **退出**：取消代理 ctx、systray.Quit。
- 单实例：`CreateMutexW` 命名互斥体 `Local\AppEgress-Tray`；已存在则提示并退出（exit 1）。
- 图标：`go:embed assets/tray.ico`（自制 16/32px，scripts/gen_icon.py 生成）。
- 自启默认不写注册表；菜单勾一次才持久。

## 4. 错误处理

- 探测失败：状态行显示断线/拒绝，不弹窗、不回退改变路由。
- reg.exe 失败：菜单项旁日志 + 状态行提示 `自启:写入失败`，勾选态回滚。
- 双开：MessageBox/控制台提示后 exit 1。
- 配置错误：沿用 run 的启动即退出语义。

## 5. 测试

- 单测：注册表读写（参数化测试键 `Software\AppEgressTest`，用后删除）；互斥体二次获取失败；fallback atomic 翻转。
- 真机验收：tray 启动见图标与状态行；勾自启→注销重登→托盘自动出现；退出→1080 不再监听；双开被拒；fallback 勾选后断共享火狐回 WiFi（运行时生效）。

## 6. 交付

`internal/tray/`、`internal/autostart/`（reg 读写）、`assets/tray.ico`、`scripts/gen_icon.py`、main.go tray case、README 增补、规格本文。