"""Regenerate every Python reference fixture consumed by the Go parity tests."""

from __future__ import annotations

import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
SCRIPTS = [
    "capture_decisions.py",
    "capture_config.py",
    "capture_llm.py",
    "capture_storage.py",
    "capture_tools.py",
    "capture_prompts.py",
]


def main() -> int:
    for script in SCRIPTS:
        print(f"== {script}")
        result = subprocess.run([sys.executable, str(HERE / script)], cwd=HERE.parent)
        if result.returncode != 0:
            return result.returncode
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
