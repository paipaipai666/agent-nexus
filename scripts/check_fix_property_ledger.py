"""Keep every fixed bug mapped to its invariant area or an explicit waiver.

This ledger is a coverage map, not a per-commit proof. A property in the
mapped area must fail when the invariant it guards is reverted; it does not
reproduce every historical input.
"""

import argparse
import json
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
LEDGER = ROOT / "tests" / "property" / "fix_property_ledger.json"

PROPERTIES = {
    "fsm": "tests/property/test_fsm_properties.py",
    "subagent": "tests/property/test_subagent_properties.py",
    "circuit": "tests/property/test_circuit_breaker_properties.py",
    "memory": "tests/property/test_short_term_memory_properties.py",
    "tokens": "tests/property/test_token_count_properties.py",
    "rag": "tests/property/test_rag_properties.py",
    "transport": "tests/property/test_bounded_queue_properties.py",
    "prompt": "tests/property/test_prompt_properties.py",
    "skill": "tests/property/test_skill_router_properties.py",
    "governance": "tests/property/test_governance_properties.py",
    "capability": "tests/property/test_capability_properties.py",
    "ui": "desktop/src/__tests__/property-invariants.test.ts",
}

WAIVERS = {
    "build-config": "release, CI, dependency, or packaging configuration with no runtime branch",
    "docs": "documentation or changelog only",
    "test-only": "test harness change only",
    "artifacts": "archived benchmark output only",
}

KEYWORDS = [
    ("subagent", ("subagent", "mailbox")),
    ("circuit", ("circuit breaker", "half-open", "half open")),
    ("capability", ("capabilit", "probe", "vision gate")),
    ("tokens", ("token", "tiktoken")),
    ("prompt", ("prompt", "workflow instruction", "bookkeeping-only")),
    ("skill", ("skill", "route", "router")),
    ("governance", ("hitl", "hook", "permission", "confirm", "governance", "tool execution")),
    ("transport", ("stream", "reconnect", "websocket", " ws", "event", "queue", "run settlement", "cursor", "seq")),
    ("memory", ("memory", "compaction", "stm", "ltm", "session")),
    ("rag", ("rag", "knowledge", "kb", "reranker", "embedding", "wiki", "search")),
    ("fsm", ("fsm", "agent", "cancel", "todo", "truncat", "max_steps", "tool_call", "thinking", "orchestrator", "litellm", "双模式")),
]

PATH_RULES = [
    ("subagent", ("agentnexus/services/subagents.py", "agentnexus/tools/subagent.py")),
    ("circuit", ("agentnexus/memory/circuit_breaker.py",)),
    ("capability", ("agentnexus/core/capability_discovery.py", "agentnexus/core/capabilities.py")),
    ("tokens", ("agentnexus/core/text_tokens.py", "agentnexus/core/context_usage.py")),
    ("prompt", ("agentnexus/agents/prompt_builder.py", "agentnexus/agents/llm_strategy.py")),
    ("skill", ("agentnexus/skills/",)),
    ("governance", ("agentnexus/tools/", "agentnexus/core/hooks.py", "agentnexus/core/plan_mode.py")),
    ("rag", ("agentnexus/rag/", "agentnexus/wiki/", "agentnexus/evaluation/", "agentnexus/eval/")),
    ("transport", ("agentnexus/server/", "agentnexus/services/chat.py", "agentnexus/services/turn.py", "agentnexus/storage/")),
    ("memory", ("agentnexus/memory/",)),
    ("fsm", ("agentnexus/agents/", "agentnexus/agentnexus/agents/", "agentnexus/core/")),
    ("ui", ("agentnexus/tui/",)),
]


def git(*args):
    return subprocess.check_output(["git", *args], cwd=ROOT, text=True, encoding="utf-8", errors="replace").strip()


def normalize(subject):
    text = subject.strip().strip("`").strip()
    while text.startswith("@"):
        text = text[1:].strip()
    return text


def classify(subject, files):
    lowered = subject.lower()
    if lowered.startswith("fix(release") or " cve" in lowered or lowered.startswith("fix: cve"):
        return "waiver", "build-config"
    for area, needles in KEYWORDS:
        if any(needle in lowered for needle in needles):
            return "property", area
    for area, prefixes in PATH_RULES:
        if any(path.startswith(prefix) for path in files for prefix in prefixes):
            return "property", area
    if any(path.startswith("desktop/") for path in files):
        return "property", "ui"
    if files and all(path.startswith("tests/") for path in files):
        return "waiver", "test-only"
    if files and all(path.startswith(("docs/", "CHANGELOG.md", "README")) for path in files):
        return "waiver", "docs"
    if files and all(path.startswith(("log/", "traces/", ".benchmarks/")) for path in files):
        return "waiver", "artifacts"
    if files and all(path.startswith((".github/", "pyproject.toml", "requirements.txt", "agentnexus.spec", ".gitignore", ".gitattributes")) for path in files):
        return "waiver", "build-config"
    return "property", "unmapped"


def load_commits():
    output = git("log", "HEAD", "--grep=^fix", "--format=%H%x09%s")
    commits = []
    for line in output.splitlines():
        if "\t" not in line:
            continue
        commit, subject = line.split("\t", 1)
        subject = normalize(subject)
        if not subject.lower().startswith("fix"):
            continue
        files = [path for path in git("show", "--pretty=format:", "--name-only", commit).splitlines() if path]
        status, target = classify(subject, files)
        entry = {
            "commit": commit,
            "subject": subject,
            "status": status,
            "scope": "area",
            "area": target,
        }
        if status == "property":
            entry["evidence"] = PROPERTIES.get(target, "")
        else:
            entry["why"] = WAIVERS[target]
        commits.append(entry)
    return commits


def build():
    commits = load_commits()
    return {
        "source": "git log HEAD --grep=^fix",
        "claim": "area coverage, not per-commit proof",
        "properties": PROPERTIES,
        "waivers": WAIVERS,
        "commits": commits,
    }


def validate(ledger):
    errors = []
    if not isinstance(ledger.get("commits"), list):
        return ["commits must be a list"]
    commits = ledger["commits"]
    seen = set()
    for entry in commits:
        commit = entry.get("commit")
        if commit in seen:
            errors.append(f"duplicate commit {commit}")
        seen.add(commit)
        if entry.get("status") == "property":
            area = entry.get("area")
            if area not in PROPERTIES:
                errors.append(f"{commit}: unknown property area {area}")
            elif not (ROOT / PROPERTIES[area]).exists():
                errors.append(f"{commit}: missing property file {PROPERTIES[area]}")
            if area == "unmapped":
                errors.append(f"{commit}: runtime fix has no property")
        elif entry.get("status") == "waiver":
            if entry.get("area") not in WAIVERS:
                errors.append(f"{commit}: unknown waiver {entry.get('area')}")
        else:
            errors.append(f"{commit}: invalid status")
    current = {
        line.split("\t", 1)[0]
        for line in git("log", "HEAD", "--grep=^fix", "--format=%H%x09%s").splitlines()
        if "\t" in line and normalize(line.split("\t", 1)[1]).lower().startswith("fix")
    }
    missing = sorted(current - seen)
    extra = sorted(seen - current)
    errors.extend(f"missing ledger entry {commit}" for commit in missing)
    errors.extend(f"ledger entry is not a fix commit {commit}" for commit in extra)
    return errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true")
    args = parser.parse_args()
    if args.write:
        LEDGER.parent.mkdir(parents=True, exist_ok=True)
        LEDGER.write_text(json.dumps(build(), indent=2) + "\n", encoding="utf-8")
    ledger = json.loads(LEDGER.read_text(encoding="utf-8"))
    errors = validate(ledger)
    counts = {}
    for entry in ledger["commits"]:
        key = f"{entry['status']}:{entry['area']}"
        counts[key] = counts.get(key, 0) + 1
    print(json.dumps({"commits": len(ledger["commits"]), "counts": counts}, indent=2))
    if errors:
        print("\n".join(errors), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
