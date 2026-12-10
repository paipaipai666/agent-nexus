"""Run every TLC model and compare the outcome with the expected one."""

from __future__ import annotations

import shutil
import subprocess
import sys
import tempfile
import time
from collections import Counter
from dataclasses import dataclass
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
TLA_DIR = ROOT / "tla"
JAR = ROOT / ".tools" / "tla2tools.jar"
JAVA = shutil.which("java") or "java"

PASS = "pass"
SUCCESS = "Model checking completed. No error has been found."
INVARIANT_VIOLATION = 12
PROPERTY_VIOLATION = 13


@dataclass(frozen=True)
class Case:
    module: str
    cfg: str
    expected: str = PASS
    liveness: bool = False


CASES = (
    Case("ReAct", "ReAct.cfg"),
    Case("ReAct", "ReActAnswer.cfg", "DoneHasAnswer"),
    Case("ReActPolicy", "ReActPolicy.cfg"),
    Case("ToolGovernance", "ToolGovernance.cfg"),
    Case("ToolGovernance", "ToolGovernanceReplay.cfg", "NoDoubleExecute"),
    Case("ConfirmChannel", "ConfirmChannel.cfg"),
    Case("Collaboration", "Collaboration.cfg"),
    Case("RunLifecycle", "RunLifecycle.cfg"),
    Case("RunLifecycle", "RunLifecycleFail.cfg"),
    Case("Submission", "Submission.cfg"),
    Case("StreamResume", "StreamResume.cfg"),
    Case("StreamResume", "StreamResumeStalled.cfg", "EventuallyDelivered", liveness=True),
    Case("StreamResume", "StreamResumeTokenStalled.cfg", "EventuallyTokens", liveness=True),
    Case("CircuitBreaker", "CircuitBreaker.cfg"),
    Case("CircuitBreaker", "CircuitBreakerStalled.cfg", "EventuallyLeavesOpen", liveness=True),
    Case("CircuitBreaker", "CircuitBreakerProbe.cfg"),
    Case("CircuitBreaker", "CircuitBreakerProbeRacy.cfg", "AtMostOneProbe"),
    Case("Compaction", "Compaction.cfg"),
    Case("McpLifecycle", "McpLifecycle.cfg"),
    Case("McpLifecycle", "McpLifecycleReconnect.cfg"),
    Case("CapabilityProtocol", "CapabilityProtocol.cfg"),
    Case("CapabilityProtocol", "CapabilityEvidence.cfg", "EvidenceMonotone"),
    Case("WorkflowRuntime", "WorkflowRuntime.cfg"),
    Case("DesktopSupervision", "DesktopSupervision.cfg"),
    Case("DesktopSupervision", "DesktopSupervisionStalled.cfg", "EventuallySettled", liveness=True),
    Case("Approvals", "Approvals.cfg"),
    Case("SubagentLifecycle", "SubagentLifecycle.cfg"),
)


def run_case(case: Case, timeout: int = 240) -> tuple[bool, str, float]:
    started = time.monotonic()
    try:
        if case.liveness:
            lines = (TLA_DIR / case.cfg).read_text(encoding="utf-8").splitlines()
            directives = [line.split("\\*", 1)[0].split() for line in lines]
            properties = [tokens[1:] for tokens in directives if tokens and tokens[0] in {"PROPERTY", "PROPERTIES"}]
            if properties != [[case.expected]]:
                return False, f"{case.cfg} must check only the property {case.expected}", time.monotonic() - started
        with tempfile.TemporaryDirectory(prefix="tlc-") as metadir:
            result = subprocess.run(
                [JAVA, "-cp", str(JAR), "tlc2.TLC", "-config", case.cfg,
                 "-workers", "4", "-metadir", metadir, case.module + ".tla"],
                cwd=TLA_DIR,
                capture_output=True,
                text=True,
                encoding="utf-8",
                errors="replace",
                timeout=timeout,
            )
    except subprocess.TimeoutExpired:
        return False, f"TLC timed out after {timeout}s", time.monotonic() - started
    except OSError as exc:
        return False, str(exc), time.monotonic() - started
    output = "\n".join((result.stdout or "", result.stderr or ""))
    lines = set(output.splitlines())
    elapsed = time.monotonic() - started
    if case.expected == PASS:
        return result.returncode == 0 and SUCCESS in lines, output, elapsed
    if case.liveness:
        matched = result.returncode == PROPERTY_VIOLATION and "Error: Temporal properties were violated." in lines
    else:
        matched = (
            (result.returncode == INVARIANT_VIOLATION and f"Error: Invariant {case.expected} is violated." in lines)
            or (result.returncode == PROPERTY_VIOLATION and f"Error: Action property {case.expected} is violated." in lines)
        )
    return matched, output, elapsed


def main() -> int:
    actual = {path.name for path in TLA_DIR.glob("*.cfg") if path.is_file()}
    registered = Counter(case.cfg for case in CASES)
    problems = {
        "Unregistered TLC configs": actual - registered.keys(),
        "Missing TLC configs": registered.keys() - actual,
        "Duplicate TLC configs": {name for name, count in registered.items() if count > 1},
    }
    if any(problems.values()):
        for message, names in problems.items():
            if names:
                print(f"{message}: {', '.join(sorted(names))}", file=sys.stderr)
        return 1
    if not JAR.is_file():
        print(f"missing {JAR}; run formal/scripts/fetch_toolchain.py")
        return 1
    failures = 0
    for case in CASES:
        ok, output, elapsed = run_case(case)
        label = "PASS" if ok and case.expected == PASS else "EXPECTED" if ok else "FAIL"
        print(f"[{label}] {case.module} / {case.cfg} ({elapsed:.1f}s)", flush=True)
        if not ok:
            failures += 1
            tail = "\n".join(output.strip().splitlines()[-25:])
            print(tail)
    print(f"{len(CASES) - failures}/{len(CASES)} cases matched")
    return 0 if failures == 0 else 1


if __name__ == "__main__":
    sys.exit(main())
