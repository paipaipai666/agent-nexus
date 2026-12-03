import json
import shutil
import subprocess
import sys
from pathlib import Path

import pytest

ROOT = Path(__file__).resolve().parents[2]
LEDGER = ROOT / "tests" / "property" / "fix_property_ledger.json"


def test_every_fix_commit_is_mapped_or_explicitly_waived():
    if shutil.which("git") is None or not (ROOT / ".git").exists():
        pytest.skip("git history is not available")
    shallow = subprocess.run(
        ["git", "rev-parse", "--is-shallow-repository"], cwd=ROOT,
        text=True, capture_output=True,
    )
    if shallow.stdout.strip() == "true":
        pytest.skip("git history is shallow")
    result = subprocess.run(
        [sys.executable, str(ROOT / "scripts" / "check_fix_property_ledger.py")],
        cwd=ROOT,
        text=True,
        encoding="utf-8",
        errors="replace",
        capture_output=True,
    )
    assert result.returncode == 0, result.stdout + result.stderr


def test_ledger_entries_point_at_existing_artifacts():
    ledger = json.loads(LEDGER.read_text(encoding="utf-8"))
    assert len(ledger["commits"]) >= 100
    assert ledger["claim"] == "area coverage, not per-commit proof"
    for entry in ledger["commits"]:
        assert entry["scope"] == "area"
        if entry["status"] == "property":
            assert (ROOT / entry["evidence"]).exists(), entry
        else:
            assert entry["why"]
            assert entry["area"] in ledger["waivers"]
