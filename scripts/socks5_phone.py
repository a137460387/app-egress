"""临时验证链路: 最小 SOCKS5 代理, 出口绑定手机网卡。
用法: python -I socks5_phone.py <网卡名> [port] [fallback]
仅监听 127.0.0.1; 出口 IP 按网卡名解析, 绑定/拨号失败时自动重解析(应对手机换 IP)。
带 fallback 参数时: 手机不可用则回退直连(WiFi), 会暴露 WiFi IP; 不带则断网保护。"""
import re
import socket
import struct
import subprocess
import sys
import threading

IFACE = sys.argv[1]
PORT = int(sys.argv[2]) if len(sys.argv) > 2 else 1080
FALLBACK = len(sys.argv) > 3 and sys.argv[3] == 'fallback'
_IP = None
_LOCK = threading.Lock()
FALLBACK_CONNS = []  # 空窗期建立的回退隧道; 手机恢复后主动掐断, 迫使客户端重建连接


def resolve_ip(force=False):
    global _IP
    with _LOCK:
        if _IP and not force:
            return _IP
        out = subprocess.run(
            ['netsh', 'interface', 'ipv4', 'show', 'addresses', f'name={IFACE}'],
            capture_output=True, text=True, errors='replace').stdout
        m = re.search(r'(?:IP 地址|IP Address)\s*[:：]\s*(\d{1,3}(?:\.\d{1,3}){3})', out)
        if not m or m.group(1).startswith('169.254.'):
            raise ConnectionError(f'iface {IFACE} has no usable IPv4')
        _IP = m.group(1)
        return _IP


def dial(host, port):
    last = None
    for attempt in range(2):
        out = socket.socket()
        out.settimeout(15)
        try:
            out.bind((resolve_ip(force=attempt > 0), 0))  # 核心: 绑手机网卡源 IP
            out.connect((host, port))
            out.settimeout(None)
            return out
        except OSError as e:
            last = e
            out.close()
            if getattr(e, 'winerror', None) not in (10049, 10051, 10060, 10065):
                raise
    raise last


def relay(a, b):
    try:
        while True:
            data = a.recv(65536)
            if not data:
                break
            b.sendall(data)
    except OSError:
        pass
    finally:
        for s in (a, b):
            try:
                s.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass


def read_exact(s, n):
    buf = b''
    while len(buf) < n:
        chunk = s.recv(n - len(buf))
        if not chunk:
            raise ConnectionError('eof')
        buf += chunk
    return buf


def handle(client):
    out = None
    try:
        ver, nmethods = read_exact(client, 2)
        read_exact(client, nmethods)
        client.sendall(b'\x05\x00')  # NO AUTH
        ver, cmd, _, atyp = read_exact(client, 4)
        if ver != 5 or cmd != 1:
            client.sendall(b'\x05\x07\x00\x01' + b'\x00' * 6)
            return
        if atyp == 1:
            host = socket.inet_ntoa(read_exact(client, 4))
        elif atyp == 3:
            ln = read_exact(client, 1)[0]
            host = read_exact(client, ln).decode()
        elif atyp == 4:
            host = socket.inet_ntop(socket.AF_INET6, read_exact(client, 16))
        else:
            client.sendall(b'\x05\x08\x00\x01' + b'\x00' * 6)
            return
        port = struct.unpack('!H', read_exact(client, 2))[0]
        try:
            out = dial(host, port)
        except Exception as e:
            if not FALLBACK:
                raise
            print(f'[fallback->WiFi] {type(e).__name__}: {e}', flush=True)
            out = socket.socket()
            out.settimeout(15)
            out.connect((host, port))
            out.settimeout(None)
            FALLBACK_CONNS.append((client, out))
        else:
            while FALLBACK_CONNS:
                fc, fu = FALLBACK_CONNS.pop()
                print('[kill stale fallback tunnel]', flush=True)
                for s in (fc, fu):
                    try:
                        s.close()
                    except OSError:
                        pass
        client.sendall(b'\x05\x00\x00\x01' + socket.inet_aton('0.0.0.0') + struct.pack('!H', 0))
        t = threading.Thread(target=relay, args=(client, out), daemon=True)
        t.start()
        relay(out, client)
        t.join(timeout=5)
    except Exception as e:
        print(f'[err] {type(e).__name__}: {e}', flush=True)
        try:
            client.sendall(b'\x05\x01\x00\x01' + b'\x00' * 6)
        except OSError:
            pass
    finally:
        for s in (client, out):
            if s:
                try:
                    s.close()
                except OSError:
                    pass


if __name__ == '__main__':
    srv = socket.socket()
    srv.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
    srv.bind(('127.0.0.1', PORT))
    srv.listen(128)
    print(f'socks5 on 127.0.0.1:{PORT}, egress iface {IFACE}, fallback={FALLBACK}', flush=True)
    while True:
        c, _ = srv.accept()
        threading.Thread(target=handle, args=(c,), daemon=True).start()