package iface

import (
	"fmt"
	"net"
)

// Resolve 按 Windows 网卡友好名返回当前 IPv4 与接口索引。
// 每次调用都重新枚举, 以跟随手机换 IP / 网卡重连。
func Resolve(name string) (net.IP, int, error) {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil, 0, err
	}
	for _, i := range ifs {
		if i.Name != name || i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil || ipnet.IP.IsLinkLocalUnicast() {
				continue
			}
			return ipnet.IP.To4(), i.Index, nil
		}
	}
	return nil, 0, fmt.Errorf("iface %q: no usable IPv4 (down or absent)", name)
}
