"""Download and unpack the pinned formal-verification toolchains.

The tools live under ``formal/.tools`` so the install stays portable and
git-ignored. Downloads use HTTP range requests and resume from the existing
partial file, because the GitHub release CDN resets long single-shot
connections.
"""

from __future__ import annotations

import hashlib
import os
import sys
import tarfile
import time
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
TOOLS = ROOT / ".tools"
TLA_JAR = TOOLS / "tla2tools.jar"
LEAN_ARCHIVE = TOOLS / "lean-4.36.0-windows.tar.zst"
LEAN_DIR = TOOLS / "lean-4.36.0-windows"

TLA = {
    "url": "https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar",
    "size": 2_274_532,
    "sha256": "936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88",
}

LEAN = {
    "url": "https://github.com/leanprover/lean4/releases/download/v4.36.0/lean-4.36.0-windows.tar.zst",
    "size": 615_922_273,
    "sha256": "8b910f5395fe13b70f2f662831e3fdbd523686e4ec999919927b1c18b505b696",
}

CHUNK = 8 * 1024 * 1024
RETRIES = 20


def _sha256(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
    return digest.hexdigest()


def _download(url: str, dest: Path, size: int, sha256: str) -> None:
    dest.parent.mkdir(parents=True, exist_ok=True)
    if dest.exists() and dest.stat().st_size == size and _sha256(dest) == sha256:
        print(f"verified {dest}")
        return
    if dest.exists() and dest.stat().st_size > size:
        dest.unlink()
    attempt = 0
    while True:
        have = dest.stat().st_size if dest.exists() else 0
        if have == size:
            break
        start = have
        end = min(size - 1, start + CHUNK - 1)
        request = urllib.request.Request(url, headers={"Range": f"bytes={start}-{end}"})
        try:
            with urllib.request.urlopen(request, timeout=60) as response:
                status = response.status
                body = response.read()
                content_range = response.headers.get("Content-Range", "")
                if status == 200 and start > 0:
                    dest.unlink(missing_ok=True)
                    continue
                if status not in (200, 206):
                    raise OSError(f"unexpected HTTP {status}")
                if status == 206 and not content_range.startswith(f"bytes {start}-"):
                    raise OSError(f"unexpected range {content_range!r}")
                with dest.open("ab") as handle:
                    handle.write(body)
            attempt = 0
        except Exception as exc:
            attempt += 1
            if attempt > RETRIES:
                raise
            delay = min(2 ** min(attempt, 5), 30)
            print(f"retry {attempt}/{RETRIES} at {dest.stat().st_size if dest.exists() else 0} bytes: {exc}")
            time.sleep(delay)
    if dest.stat().st_size != size or _sha256(dest) != sha256:
        dest.unlink(missing_ok=True)
        raise OSError(f"checksum mismatch for {dest}")
    print(f"verified {dest}")


def ensure_tla() -> None:
    _download(TLA["url"], TLA_JAR, TLA["size"], TLA["sha256"])


def ensure_lean() -> None:
    if (LEAN_DIR / "bin" / "lean.exe").exists():
        LEAN_ARCHIVE.unlink(missing_ok=True)
        print(f"verified {LEAN_DIR}")
        return
    _download(LEAN["url"], LEAN_ARCHIVE, LEAN["size"], LEAN["sha256"])
    import zstandard

    print(f"extracting {LEAN_ARCHIVE}")
    with LEAN_ARCHIVE.open("rb") as compressed:
        reader = zstandard.ZstdDecompressor().stream_reader(compressed, read_across_frames=True)
        with tarfile.open(fileobj=reader, mode="r|") as archive:
            archive.extractall(path=TOOLS, filter="data")
    LEAN_ARCHIVE.unlink(missing_ok=True)
    if not (LEAN_DIR / "bin" / "lean.exe").exists():
        raise OSError("lean.exe missing after extraction")
    print(f"verified {LEAN_DIR}")


def main() -> int:
    os.chdir(ROOT)
    ensure_tla()
    ensure_lean()
    return 0


if __name__ == "__main__":
    sys.exit(main())
