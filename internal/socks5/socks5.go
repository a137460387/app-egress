package socks5

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
)

const (
	MethodNoAuth        = 0
	CmdConnect          = 1
	RepSuccess          = 0
	RepGeneralFail      = 1
	RepCmdNotSupported  = 7
	RepAddrNotSupported = 8
)

var (
	ErrCmdNotSupported  = errors.New("socks5: command not supported")
	ErrAddrNotSupported = errors.New("socks5: address type not supported")
)

type Request struct {
	Cmd  byte
	Host string
	Port uint16
}

func readExact(r io.Reader, n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

func ReadGreeting(r io.Reader) ([]byte, error) {
	h, err := readExact(r, 2)
	if err != nil {
		return nil, err
	}
	if h[0] != 5 {
		return nil, fmt.Errorf("bad version %d", h[0])
	}
	return readExact(r, int(h[1]))
}

func SelectMethod(w io.Writer, method byte) error {
	_, err := w.Write([]byte{5, method})
	return err
}

func ReadRequest(r io.Reader) (*Request, error) {
	h, err := readExact(r, 4)
	if err != nil {
		return nil, err
	}
	if h[0] != 5 {
		return nil, fmt.Errorf("bad version %d", h[0])
	}
	if h[1] != CmdConnect {
		return nil, fmt.Errorf("%w: %d", ErrCmdNotSupported, h[1])
	}
	var host string
	switch h[3] {
	case 1:
		b, err := readExact(r, 4)
		if err != nil {
			return nil, err
		}
		host = net.IP(b).String()
	case 3:
		l, err := readExact(r, 1)
		if err != nil {
			return nil, err
		}
		b, err := readExact(r, int(l[0]))
		if err != nil {
			return nil, err
		}
		host = string(b)
	case 4:
		b, err := readExact(r, 16)
		if err != nil {
			return nil, err
		}
		host = net.IP(b).String()
	default:
		return nil, fmt.Errorf("%w: %d", ErrAddrNotSupported, h[3])
	}
	p, err := readExact(r, 2)
	if err != nil {
		return nil, err
	}
	return &Request{Cmd: h[1], Host: host, Port: binary.BigEndian.Uint16(p)}, nil
}

func Reply(w io.Writer, rep byte) error {
	_, err := w.Write([]byte{5, rep, 0, 1, 0, 0, 0, 0, 0, 0})
	return err
}
