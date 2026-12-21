"""生成 assets/tray.ico: 16/32px 32bpp, 橙底白色斜杠(示意分流)。"""
import struct
import os

def bmp(size):
    px = bytearray()
    for y in range(size):
        for x in range(size):
            diag = abs(x - y) <= max(1, size // 8)
            r, g, b = (255, 255, 255) if diag else (255, 199, 44)
            px += bytes((b, g, r, 255))
    mask = bytes(((size + 31) // 32) * 4 * size)
    hdr = struct.pack('<IiiHHIIiiII', 40, size, size * 2, 1, 32, 0,
                      len(px) + len(mask), 0, 0, 0, 0)
    return hdr + bytes(px) + mask

sizes = [16, 32]
imgs = [bmp(s) for s in sizes]
out = struct.pack('<HHH', 0, 1, len(sizes))
off = 6 + 16 * len(sizes)
for s, im in zip(sizes, imgs):
    out += struct.pack('<BBBBHHII', s % 256, s % 256, 0, 0, 1, 32, len(im), off)
    off += len(im)
out += b''.join(imgs)
os.makedirs('assets', exist_ok=True)
open('assets/tray.ico', 'wb').write(out)
print('wrote assets/tray.ico', len(out), 'bytes')
