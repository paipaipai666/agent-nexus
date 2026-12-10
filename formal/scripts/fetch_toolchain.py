"""Install the checksum-pinned TLC jar."""

from __future__ import annotations

import hashlib
import http.client
import sys
import tempfile
import urllib.request
from pathlib import Path

TLA_JAR = Path(__file__).resolve().parents[1] / ".tools" / "tla2tools.jar"
TLA = {
    "url": "https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar",
    "size": 2_274_532,
    "sha256": "936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88",
}


def ensure_tla() -> None:
    """Reuse a verified jar or replace it with a verified download."""
    size = TLA["size"]
    digest = TLA["sha256"]
    if TLA_JAR.is_file() and TLA_JAR.stat().st_size == size:
        if hashlib.sha256(TLA_JAR.read_bytes()).hexdigest() == digest:
            print(f"verified {TLA_JAR}")
            return

    with urllib.request.urlopen(TLA["url"], timeout=60) as response:
        content = response.read(size + 1)
    if len(content) != size or hashlib.sha256(content).hexdigest() != digest:
        raise OSError(f"checksum or size mismatch for {TLA_JAR.name}")

    TLA_JAR.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=TLA_JAR.parent) as scratch:
        download = Path(scratch) / TLA_JAR.name
        download.write_bytes(content)
        download.replace(TLA_JAR)
    print(f"verified {TLA_JAR}")


def main() -> int:
    try:
        ensure_tla()
    except (OSError, http.client.HTTPException) as exc:
        print(f"TLC installation failed: {exc}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
