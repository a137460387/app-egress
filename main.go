package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"

	"appegress/internal/config"
	"appegress/internal/dialer"
	"appegress/internal/firefox"
	"appegress/internal/proxy"
	"appegress/internal/setupiface"
	"appegress/internal/tray"
)

const version = "0.1.0"

//go:embed assets/tray.ico
var trayIcon []byte

// trayLogger 同时写 stdout 与 %AppData%\AppEgress\tray.log, 便于 autostart 无窗口时的排障
func trayLogger() *log.Logger {
	std := log.New(os.Stdout, "", log.LstdFlags)
	d, err := os.UserConfigDir()
	if err != nil {
		return std
	}
	dir := filepath.Join(d, "AppEgress")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return std
	}
	f, err := os.OpenFile(filepath.Join(dir, "tray.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return std
	}
	return log.New(io.MultiWriter(os.Stdout, f), "", log.LstdFlags)
}

func main() {
	cmd := "run"
	if len(os.Args) > 1 && len(os.Args[1]) > 0 && os.Args[1][0] != '-' {
		cmd = os.Args[1]
		os.Args = append(os.Args[:1], os.Args[2:]...)
	}
	switch cmd {
	case "run":
		run()
	case "tray":
		fs := flag.NewFlagSet("tray", flag.ExitOnError)
		cfgPath := fs.String("c", "config.yaml", "config file")
		fs.Parse(os.Args[1:])
		cfg, err := config.Load(*cfgPath)
		logger := trayLogger()
		logger.Printf("tray starting: %s", *cfgPath)
		if err != nil {
			logger.Fatalf("config: %v", err)
		}
		if err := tray.Run(cfg, *cfgPath, trayIcon, logger); err != nil {
			logger.Fatalf("tray exited: %v", err)
		}
		logger.Printf("tray stopped cleanly")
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
	case "init-firefox":
		fs := flag.NewFlagSet("init-firefox", flag.ExitOnError)
		port := fs.Int("port", 1080, "socks port")
		remove := fs.Bool("remove", false, "remove user.js")
		pac := fs.Bool("pac", false, "PAC fail-open mode")
		fs.Parse(os.Args[1:])
		base := filepath.Join(os.Getenv("APPDATA"), "Mozilla", "Firefox")
		dir, err := firefox.DefaultProfileDir(base)
		if err != nil {
			log.Fatal(err)
		}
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
				err = firefox.WritePACUserJS(dir, (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(pacPath)}).String())
			}
		} else {
			err = firefox.WriteUserJS(dir, *port)
		}
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("profile %s: user.js %s; 重启火狐生效", dir, map[bool]string{true: "removed", false: "written"}[*remove])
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
			s := &proxy.Server{Listen: l.Listen, Egress: &dialer.Egress{Iface: l.Iface}, Log: logger}
			s.Fallback.Store(l.Fallback)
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
