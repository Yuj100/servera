"""Folders as somebody sends them to POST /plans, for the tests.

    folder.py pack DIR OUT.tar.gz    packs all of a folder: files by their path in it, no folder around
                                     them, and nothing left out, so what is left out is the server's
                                     doing. The samples write a few names with "dot-" for the dot,
                                     which it puts back.
    folder.py hostile DIR            writes archives nobody should send, and says what each is refused with
"""

import gzip
import io
import os
import struct
import sys
import tarfile
import zipfile


def pack(src, out):
    with tarfile.open(out, "w:gz", format=tarfile.PAX_FORMAT) as tar:
        for at, _, files in os.walk(src):
            for name in files:
                path = os.path.join(at, name)
                info = tar.gettarinfo(path, os.path.relpath(path, src).replace("dot-", "."))
                info.uid = info.gid = 0
                info.uname = info.gname = ""
                with open(path, "rb") as f:
                    tar.addfile(info, f)


def tar(*entries):
    """Entries are (name, content), or (name, target, type) for a link."""
    out = io.BytesIO()
    with tarfile.open(fileobj=out, mode="w:gz") as t:
        for name, content, *kind in entries:
            info = tarfile.TarInfo(name)
            if kind:
                info.type, info.linkname = kind[0], content
                t.addfile(info)
            else:
                data = content.encode() if isinstance(content, str) else content
                info.size = len(data)
                t.addfile(info, io.BytesIO(data))
    return out.getvalue()


def zipped(*entries):
    out = io.BytesIO()
    with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED) as z:
        for name, content in entries:
            z.writestr(zipfile.ZipInfo(name), content, zipfile.ZIP_DEFLATED)
    return out.getvalue()


def overlapping():
    """A small zip whose list names the same bytes 200 times."""
    data = zipped(("a", "a" * 65536))
    at, end = data.index(b"PK\x01\x02"), data.index(b"PK\x05\x06")
    record = data[at:end]
    names = b"".join(record[:46] + bytes([65 + i % 26]) + record[47:] for i in range(200))
    tail = bytearray(data[end:])
    struct.pack_into("<HHI", tail, 8, 200, 200, len(names))
    return data[:at] + names + bytes(tail)


HOSTILE = {
    "leads-out": (tar(("../../etc/cron.d/x", "x")), "not inside the folder"),
    "leads-out-later": (tar(("a/b/../../../x", "x")), "not inside the folder"),
    "whole-path": (tar(("/etc/cron.d/x", "x")), "not inside the folder"),
    "zip-leads-out": (zipped(("../x", "x")), "not inside the folder"),
    "windows-path": (zipped(("C:\\Windows\\x", "x")), "not inside the folder"),
    "through-a-link": (tar(("l", "/etc", tarfile.SYMTYPE), ("l/passwd", "x")), "below a link"),
    "device": (tar(("null", "", tarfile.CHRTYPE)), "a device or a pipe"),
    "bomb": (tar(("a", bytes(80 << 20))), "more than it can be"),
    "zip-bomb": (zipped(("a", bytes(80 << 20))), "more than it can be"),
    "overlapping-zip": (overlapping(), ""),
    "too-deep": (tar(("d/" * 40 + "x", "x"), ("y", "y")), "folders deep"),
    "bottomless": (tar(("d/" * 100_000 + "x", "x")), "longer than 1024 characters"),
    "endless-name": (tar(*((f"{i}" + "n" * (1 << 20), "x") for i in range(20))), "longer than 1024 characters"),
    "endless-ignore": (tar((".gitignore", "*a*b*c*d\n" * 100_000), ("index.html", "x")), "more than 5000 lines"),
    "twice": (tar(("a", "1"), ("./a", "2")), "two files called a"),
    "not-an-archive": (b"hello there", "a .zip or a .tar.gz"),
    "cut-off": (tar(("a", os.urandom(9000)))[:4000], "damaged or incomplete"),
    "nested-gzip": (gzip.compress(gzip.compress(bytes(1 << 20))), ""),
}

if __name__ == "__main__":
    if sys.argv[1] == "pack":
        pack(sys.argv[2], sys.argv[3])
    else:
        for name, (data, says) in HOSTILE.items():
            with open(os.path.join(sys.argv[2], name), "wb") as f:
                f.write(data)
            print(f"{name}|{says}")
