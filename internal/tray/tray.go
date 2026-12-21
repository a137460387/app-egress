package tray

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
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
	k32          = syscall.NewLazyDLL("kernel32.dll")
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

func probe(client *http.Client, failText string) string {
	resp, err := client.Get("https://ip.sb")
	if err != nil {
		return failText
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64))
	if err != nil || resp.StatusCode != 200 {
		return failText
	}
	return strings.TrimSpace(string(b))
}

func Run(cfg *config.Config, cfgPath string, icon []byte, logger *log.Logger) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ok, err := acquireSingleInstance()
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("AppEgress tray 已在运行")
	}
	var servers []*proxy.Server
	var wg sync.WaitGroup
	serveErr := make(chan error, len(cfg.Listeners)) // 每个 listener 至多报错一次, 发送永不阻塞
	for _, l := range cfg.Listeners {
		s := &proxy.Server{Listen: l.Listen, Egress: &dialer.Egress{Iface: l.Iface}, Log: logger}
		s.Fallback.Store(l.Fallback)
		servers = append(servers, s)
	}
	applyFallback := func(on bool) {
		for _, s := range servers {
			s.Fallback.Store(on)
		}
	}

	viaPhone := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DialContext: (&dialer.Egress{Iface: cfg.Listeners[0].Iface}).Dial,
	}}
	// 显式 Proxy: nil, 不吃 HTTP(S)_PROXY 环境变量
	direct := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil}}

	onReady := func() {
		systray.SetIcon(icon)
		systray.SetTitle("AppEgress")
		systray.SetTooltip("AppEgress: 火狐走手机, 其余走 WiFi")
		mStatus := systray.AddMenuItem("探测中...", "出口状态")
		mStatus.Disable()
		mFallback := systray.AddMenuItemCheckbox("手机不可用时回退默认路由", "仅本次会话", cfg.Listeners[0].Fallback)
		mAuto := systray.AddMenuItemCheckbox("登录时自启", "HKCU Run", false)
		if on, err := autostart.Enabled(); err != nil {
			logger.Printf("autostart enabled: %v", err)
		} else if on {
			mAuto.Check()
		}
		systray.AddSeparator()
		mQuit := systray.AddMenuItem("退出", "停止代理并退出")

		// energye/systray v1.0.3 无 ClickedCh, 用 Click 回调桥接;
		// 回调在 UI 线程同步执行, 故用缓冲通道+非阻塞发送避免卡死消息循环。
		notify := func(ch chan struct{}) func() {
			return func() {
				select {
				case ch <- struct{}{}:
				default:
				}
			}
		}
		fallbackCh := make(chan struct{}, 1)
		autoCh := make(chan struct{}, 1)
		quitCh := make(chan struct{}, 1)
		mFallback.Click(notify(fallbackCh))
		mAuto.Click(notify(autoCh))
		mQuit.Click(notify(quitCh))

		// 状态行只由下方 refresh goroutine 写; 自启失败提示经 hintCh 转发,
		// 避免两个 goroutine 并发 SetTitle 同一菜单项。
		hintCh := make(chan string, 1)
		notifyHint := func(h string) {
			select {
			case hintCh <- h:
			default:
			}
		}
		refresh := func() string {
			s := fmt.Sprintf("代理:%s 系统:%s", probe(viaPhone, "拒绝/断线"), probe(direct, "断线"))
			mStatus.SetTitle(s)
			return s
		}
		go func() {
			status := refresh() // 初始 refresh 与周期 refresh 同 goroutine, 消除写竞态
			t := time.NewTicker(30 * time.Second)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					status = refresh()
				case h := <-hintCh:
					mStatus.SetTitle(status + h) // 下次 refresh 覆盖
				}
			}
		}()
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-fallbackCh:
					if mFallback.Checked() {
						mFallback.Uncheck()
					} else {
						mFallback.Check()
					}
					applyFallback(mFallback.Checked())
				case <-autoCh:
					if mAuto.Checked() {
						if err := autostart.Disable(); err != nil {
							logger.Printf("autostart disable: %v", err)
							mAuto.Check()
							notifyHint(" 自启:写入失败")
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
							notifyHint(" 自启:写入失败")
						} else {
							mAuto.Check()
						}
					}
				case <-quitCh:
					cancel()
					systray.Quit()
					return
				}
			}
		}()

		// 窗口与菜单就绪后再起 listener; Serve 出错则 cancel+Quit 并把错误传回 Run,
		// 不留菜单全死的僵尸图标。启动在 onReady 内, Quit 必然发生在窗口创建之后。
		for _, s := range servers {
			wg.Add(1)
			go func(s *proxy.Server) {
				defer wg.Done()
				if err := s.Serve(ctx); err != nil {
					logger.Printf("listener %s: %v", s.Listen, err)
					serveErr <- err
					cancel()
					systray.Quit()
				}
			}(s)
		}
	}
	onExit := func() { cancel() }
	systray.Run(onReady, onExit)
	wg.Wait()
	select {
	case err := <-serveErr:
		return err
	default:
		return nil
	}
}
