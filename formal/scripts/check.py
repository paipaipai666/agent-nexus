"""Check the Go transition table, TLC tooling, and TLA+ models."""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path

FORMAL = Path(__file__).resolve().parents[1]
ROOT = FORMAL.parent
SCRIPTS = FORMAL / "scripts"


def main() -> int:
    steps = (
        ("ReAct table", ["go", "-C", "go", "test", "./internal/react",
                         "-run", "^TestReActTableMatchesTLA$", "-count=1"]),
        ("runner tests", [sys.executable, "-m", "unittest", "discover", "-s", "formal/tests", "-q"]),
        ("tla", [sys.executable, str(SCRIPTS / "run_tla.py")]),
    )
    failed = 0
    for name, command in steps:
        print(f"== {name}", flush=True)
        try:
            result = subprocess.run(command, cwd=ROOT)
        except OSError as exc:
            print(exc, file=sys.stderr)
            failed += 1
        else:
            failed += result.returncode != 0
    print(f"{len(steps) - failed}/{len(steps)} stages passed")
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
