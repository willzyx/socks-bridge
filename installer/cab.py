#!/usr/bin/env python3
"""cab.py archive.cab name=file ...: archive for an MSI.

wixl writes poorly compressible data in blocks of up to 32782 bytes, while Windows accepts at most 32780
and calls such an archive corrupted. Here such a block is stored uncompressed and always fits.
"""
import struct
import sys
import zlib

BLOCK, LIMIT = 32768, 32768 + 12


def pack(data, previous):
    for level in (9, 0):
        z = zlib.compressobj(level, zlib.DEFLATED, -15, 9, zdict=previous)
        out = b"CK" + z.compress(data) + z.flush()
        if len(out) <= LIMIT:
            return out
    raise ValueError("block does not fit")


def checksum(data, seed=0):
    whole = len(data) // 4 * 4
    for word in struct.unpack(f"<{whole // 4}I", data[:whole]):
        seed ^= word
    return seed ^ int.from_bytes(data[whole:], "big")


def main(target, *items):
    names, body = b"", b""
    for item in items:
        name, path = item.split("=", 1)
        with open(path, "rb") as f:
            data = f.read()
        # Date 1 January 2026: identical files give an identical archive.
        names += struct.pack("<IIHHHH", len(data), len(body), 0, (2026 - 1980) << 9 | 1 << 5 | 1, 0, 0x20)
        names += name.encode("ascii") + b"\0"
        body += data

    blocks, count, previous = [], 0, b""
    for start in range(0, len(body), BLOCK):
        data = body[start:start + BLOCK]
        packed = pack(data, previous)
        sizes = struct.pack("<HH", len(packed), len(data))
        blocks.append(struct.pack("<I", checksum(sizes, checksum(packed))) + sizes + packed)
        count, previous = count + 1, data
    packed = b"".join(blocks)

    files = 36 + 8
    first = files + len(names)
    header = struct.pack("<4sIIIIIBBHHHHH", b"MSCF", 0, first + len(packed), 0, files, 0, 3, 1, 1, len(items), 0, 0, 0)
    with open(target, "wb") as f:
        f.write(header + struct.pack("<IHH", first, count, 1) + names + packed)


main(*sys.argv[1:])
