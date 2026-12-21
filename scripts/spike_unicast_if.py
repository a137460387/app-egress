"""Spike: 验证 Windows 下强制出口网卡的可行手段。
用法: python -I spike_unicast_if.py <phone_ip> <ifindex>
对比四种拨号方式的公网出口 IP。"""
import socket
import ssl
import struct
import sys

IP_UNICAST_IF = 31  # Winsock ws2ipdef.h
HOST = 'ip.sb'  # curl UA 时纯文本返回公网 IP
sys.stdout.reconfigure(encoding='utf-8', errors='replace')


def fetch(bind_ip=None, ifindex=None):
    s = socket.socket()
    s.settimeout(15)
    try:
        if ifindex is not None:
            # MSDN: IP_UNICAST_IF 的值为网络字节序的接口索引
            s.setsockopt(socket.IPPROTO_IP, IP_UNICAST_IF,
                         struct.pack('=I', socket.htonl(ifindex)))
        if bind_ip:
            s.bind((bind_ip, 0))
        s.connect((HOST, 443))
        ss = ssl.create_default_context().wrap_socket(s, server_hostname=HOST)
        ss.sendall(b'GET / HTTP/1.0\r\nHost: ' + HOST.encode() + b'\r\nUser-Agent: curl/8.0\r\n\r\n')
        data = b''
        while True:
            chunk = ss.recv(4096)
            if not chunk:
                break
            data += chunk
        ss.close()
        return data.split(b'\r\n\r\n', 1)[-1].strip().decode()
    except Exception as e:
        return f'ERROR: {type(e).__name__}: {e}'
    finally:
        s.close()


if __name__ == '__main__':
    phone_ip, ifindex = sys.argv[1], int(sys.argv[2])
    print('direct          :', fetch())
    print('bind only       :', fetch(bind_ip=phone_ip))
    print('unicast_if only :', fetch(ifindex=ifindex))
    print('bind+unicast_if :', fetch(bind_ip=phone_ip, ifindex=ifindex))