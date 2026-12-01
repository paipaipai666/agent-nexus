"""Build the Lean library and reject any unfinished proof."""

from __future__ import annotations

import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
LEAN_DIR = ROOT / "lean"
LAKE = ROOT / ".tools" / "lean-4.36.0-windows" / "bin" / "lake.exe"


def main() -> int:
    lake = str(LAKE) if LAKE.exists() else "lake"
    result = subprocess.run(
        [lake, "build"],
        cwd=LEAN_DIR,
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
    )
    print(result.stdout)
    print(result.stderr)
    if result.returncode != 0:
        return result.returncode
    sources = sorted((LEAN_DIR / "Formal").glob("*.lean"))
    unfinished = [
        str(path.relative_to(ROOT))
        for path in sources
        if re.search(r"\bsorry\b", path.read_text(encoding="utf-8"))
    ]
    if unfinished:
        print("unfinished proofs: " + ", ".join(unfinished))
        return 1
    print(f"lean build clean ({len(sources)} modules, no sorry)")
    return 0


if __name__ == "__main__":
    sys.exit(main())
