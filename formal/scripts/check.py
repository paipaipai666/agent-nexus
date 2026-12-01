"""Run the complete formal verification pipeline."""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path

FORMAL = Path(__file__).resolve().parents[1]
ROOT = FORMAL.parent
SCRIPTS = FORMAL / "scripts"


def main() -> int:
    steps = (
        ("extract", [sys.executable, str(SCRIPTS / "extract_spec.py"), "--check"]),
        ("tla", [sys.executable, str(SCRIPTS / "run_tla.py")]),
        ("lean", [sys.executable, str(SCRIPTS / "run_lean.py")]),
        ("tests", [sys.executable, "-m", "pytest", "formal/tests", "-q"]),
    )
    failed = 0
    for name, command in steps:
        print(f"== {name}")
        if subprocess.run(command, cwd=ROOT).returncode != 0:
            failed += 1
    print(f"{len(steps) - failed}/{len(steps)} stages passed")
    return 0 if failed == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
