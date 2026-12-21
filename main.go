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
