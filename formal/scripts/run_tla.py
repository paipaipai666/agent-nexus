"""Run every TLC model and compare the outcome with the expected one."""

from __future__ import annotations

import shutil
import subprocess
import sys
import tempfile
import time
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
TLA_DIR = ROOT / "tla"
JAR = ROOT / ".tools" / "tla2tools.jar"
JAVA = shutil.which("java") or "java"

PASS = "pass"


@dataclass(frozen=True)
class Case:
    module: str
    cfg: str
    expected: str


CASES = (
    Case("ReAct", "ReAct.cfg", PASS),
    Case("ReAct", "ReActAnswer.cfg", "DoneHasAnswer"),
    Case("ReActPolicy", "ReActPolicy.cfg", PASS),
    Case("ToolGovernance", "ToolGovernance.cfg", PASS),
    Case("ConfirmChannel", "ConfirmChannel.cfg", PASS),
    Case("Collaboration", "Collaboration.cfg", PASS),
    Case("RunLifecycle", "RunLifecycle.cfg", PASS),
    Case("RunLifecycle", "RunLifecycleFail.cfg", PASS),
    Case("Submission", "Submission.cfg", PASS),
    Case("StreamResume", "StreamResume.cfg", PASS),
    Case("CircuitBreaker", "CircuitBreaker.cfg", PASS),
    Case("CircuitBreaker", "CircuitBreakerProbe.cfg", PASS),
    Case("CircuitBreaker", "CircuitBreakerProbeRacy.cfg", "AtMostOneProbe"),
    Case("Compaction", "Compaction.cfg", PASS),
    Case("McpLifecycle", "McpLifecycle.cfg", PASS),
    Case("McpLifecycle", "McpLifecycleReconnect.cfg", PASS),
    Case("CapabilityProtocol", "CapabilityProtocol.cfg", PASS),
    Case("CapabilityProtocol", "CapabilityEvidence.cfg", "EvidenceMonotone"),
    Case("WorkflowRuntime", "WorkflowRuntime.cfg", PASS),
    Case("ModelAssets", "ModelAssets.cfg", PASS),
    Case("WikiConfidence", "WikiConfidence.cfg", PASS),
    Case("DesktopSupervision", "DesktopSupervision.cfg", PASS),
    Case("Approvals", "Approvals.cfg", PASS),
    Case("SubagentLifecycle", "SubagentLifecycle.cfg", PASS),
)


def run_case(case: Case, timeout: int = 240) -> tuple[bool, str, float]:
    metadir = Path(tempfile.mkdtemp(prefix="tlc-"))
    command = [
        JAVA, "-cp", str(JAR), "tlc2.TLC",
        "-config", case.cfg,
        "-workers", "4",
        "-metadir", str(metadir),
        case.module + ".tla",
    ]
    started = time.time()
    try:
        result = subprocess.run(
            command,
            cwd=TLA_DIR,
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=timeout,
        )
    except subprocess.TimeoutExpired:
        return False, "timeout", time.time() - started
    finally:
        shutil.rmtree(metadir, ignore_errors=True)
    output = (result.stdout or "") + (result.stderr or "")
    elapsed = time.time() - started
    if case.expected == PASS:
        return "No error has been found" in output, output, elapsed
    return case.expected in output and "violated" in output.lower(), output, elapsed


def main() -> int:
    if not JAR.exists():
        print(f"missing {JAR}; run formal/scripts/fetch_toolchain.py")
        return 1
    failures = 0
    for case in CASES:
        ok, output, elapsed = run_case(case)
        label = "PASS" if ok and case.expected == PASS else "EXPECTED" if ok else "FAIL"
        print(f"[{label}] {case.module} / {case.cfg} ({elapsed:.1f}s)")
        if not ok:
            failures += 1
            tail = "\n".join(output.strip().splitlines()[-25:])
            print(tail)
    print(f"{len(CASES) - failures}/{len(CASES)} cases matched")
    return 0 if failures == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
