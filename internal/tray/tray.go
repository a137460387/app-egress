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
	return strings.TrimSpace(string(b))
}

func Run(cfg *config.Config, cfgPath string, icon []byte, logger *log.Logger) error {
	ctx, cancel := context.WithCancel(context.Background())
	ok, err := acquireSingleInstance()
	if err != nil {
		cancel()
		return err
	}
	if !ok {
		cancel()
		return fmt.Errorf("AppEgress tray 已在运行")
	}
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

		refresh := func() {
			mStatus.SetTitle(fmt.Sprintf("代理:%s 系统:%s", probe(viaPhone), probe(direct)))
		}
		go refresh()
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
				case <-quitCh:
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
