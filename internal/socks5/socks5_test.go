package socks5

import (
	"bytes"
	"errors"
	"testing"
)

func TestGreeting(t *testing.T) {
	m, err := ReadGreeting(bytes.NewReader([]byte{5, 2, 0, 2}))
	if err != nil || len(m) != 2 || m[0] != 0 {
		t.Fatalf("m=%v err=%v", m, err)
	}
	if _, err := ReadGreeting(bytes.NewReader([]byte{4, 1, 0})); err == nil {
		t.Fatal("expected version error")
	}
}

func TestSelectMethod(t *testing.T) {
	var b bytes.Buffer
	if err := SelectMethod(&b, MethodNoAuth); err != nil || !bytes.Equal(b.Bytes(), []byte{5, 0}) {
		t.Fatalf("b=%v err=%v", b.Bytes(), err)
	}
}

func TestReadRequestDomain(t *testing.T) {
	in := []byte{5, CmdConnect, 0, 3, 5}
	in = append(in, []byte("ip.sb")...)
	in = append(in, 0x01, 0xbb) // 443
	r, err := ReadRequest(bytes.NewReader(in))
	if err != nil || r.Host != "ip.sb" || r.Port != 443 || r.Cmd != CmdConnect {
		t.Fatalf("r=%+v err=%v", r, err)
	}
}

func TestReadRequestIPv4(t *testing.T) {
	in := []byte{5, CmdConnect, 0, 1, 1, 2, 3, 4, 0x00, 0x50}
	r, err := ReadRequest(bytes.NewReader(in))
	if err != nil || r.Host != "1.2.3.4" || r.Port != 80 {
		t.Fatalf("r=%+v err=%v", r, err)
	}
}

func TestReadRequestBad(t *testing.T) {
	if _, err := ReadRequest(bytes.NewReader([]byte{5, 2, 0, 1, 1, 2, 3, 4, 0, 80})); err == nil {
		t.Fatal("expected cmd error")
	}
	if _, err := ReadRequest(bytes.NewReader([]byte{5, 1, 0, 9, 0})); err == nil {
		t.Fatal("expected atyp error")
	}
}

func TestReadRequestTypedErrors(t *testing.T) {
	_, err := ReadRequest(bytes.NewReader([]byte{5, 2, 0, 1, 1, 2, 3, 4, 0, 80}))
	if !errors.Is(err, ErrCmdNotSupported) {
		t.Fatalf("cmd err=%v", err)
	}
	_, err = ReadRequest(bytes.NewReader([]byte{5, 1, 0, 9, 0}))
	if !errors.Is(err, ErrAddrNotSupported) {
		t.Fatalf("atyp err=%v", err)
	}
}

func TestReply(t *testing.T) {
	var b bytes.Buffer
	if err := Reply(&b, RepSuccess); err != nil {
		t.Fatal(err)
	}
	want := []byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}
	if !bytes.Equal(b.Bytes(), want) {
		t.Fatalf("got %v", b.Bytes())
	}
}
