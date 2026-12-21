package config

import (
	"fmt"
	"net"
	"os"

	"gopkg.in/yaml.v3"
)

type Listener struct {
	Listen   string `yaml:"listen"`
	Iface    string `yaml:"iface"`
	Protocol string `yaml:"protocol"`
	Fallback bool   `yaml:"fallback"`
}

type Config struct {
	Listeners []Listener `yaml:"listeners"`
}

func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := yaml.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("yaml: %w", err)
	}
	if len(c.Listeners) == 0 {
		return nil, fmt.Errorf("no listeners")
	}
	for i, l := range c.Listeners {
		if l.Protocol != "socks5" {
			return nil, fmt.Errorf("listener %d: protocol must be socks5", i)
		}
		if l.Iface == "" {
			return nil, fmt.Errorf("listener %d: iface required", i)
		}
		host, port, err := net.SplitHostPort(l.Listen)
		if err != nil || port == "" {
			return nil, fmt.Errorf("listener %d: listen must be host:port", i)
		}
		if host != "127.0.0.1" && host != "localhost" {
			return nil, fmt.Errorf("listener %d: only 127.0.0.1 allowed", i)
		}
	}
	return &c, nil
}
