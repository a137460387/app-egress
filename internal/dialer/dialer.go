package dialer

import (
	"context"
	"math/bits"
	"net"
	"syscall"

	"appegress/internal/iface"
)

const ipUnicastIf = 31 // Winsock IP_UNICAST_IF (ws2ipdef.h)

type Egress struct {
	Iface string
}

// Dial 绑定出口网卡源 IP 并设 IP_UNICAST_IF 双保险。
// 解析或拨号失败直接返回错误, 绝不回退其他网卡。
func (e *Egress) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	ip, idx, err := iface.Resolve(e.Iface)
	if err != nil {
		return nil, err
	}
	d := net.Dialer{
		LocalAddr: &net.TCPAddr{IP: ip},
		Control: func(network, address string, c syscall.RawConn) error {
			var sockErr error
			err := c.Control(func(fd uintptr) {
				// IP_UNICAST_IF 要求网络字节序的接口索引
				v := int(bits.ReverseBytes32(uint32(idx)))
				sockErr = syscall.SetsockoptInt(syscall.Handle(fd), syscall.IPPROTO_IP, ipUnicastIf, v)
			})
			if err != nil {
				return err
			}
			return sockErr
		},
	}
	return d.DialContext(ctx, network, addr)
}
