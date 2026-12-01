"""Extract the ReAct transition table from Python into TLA+ and Lean.

The generated files are committed. ``--check`` regenerates in memory and fails
when the committed copy no longer matches the source, so a table edit cannot
silently drift away from the verified model.
"""

from __future__ import annotations

import argparse
import difflib
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))

from agentnexus.agents.react_transitions import TRANSFER_TABLE
from agentnexus.agents.react_types import ReActEventType, ReActState

TLA_DIR = ROOT / "formal" / "tla"
LEAN_DIR = ROOT / "formal" / "lean" / "Formal"


def _tla_states() -> list[str]:
    return [state.name for state in ReActState]


def _tla_events() -> list[str]:
    return [event.name for event in ReActEventType]


def render_tla() -> str:
    states = _tla_states()
    events = _tla_events()
    lines = [
        "---- MODULE ReActTable ----",
        "EXTENDS Naturals",
        "States == {" + ", ".join(json.dumps(name) for name in states) + "}",
        "Events == {" + ", ".join(json.dumps(name) for name in [*events, "NONE"]) + "}",
        "Transition(s, e) ==",
    ]
    for index, row in enumerate(TRANSFER_TABLE):
        event = "NONE" if row.event is None else row.event.name
        prefix = "  CASE " if index == 0 else "  [] "
        lines.append(
            prefix
            + f"s = {json.dumps(row.state.name)} /\\ e = {json.dumps(event)}"
            + f" -> {json.dumps(row.next_state.name)}"
        )
    lines.append("  [] OTHER -> \"UNDEFINED\"")
    lines.append("Domain(s) == { e \\in Events : Transition(s, e) # \"UNDEFINED\" }")
    lines.append("HasUnconditional(s) == Transition(s, \"NONE\") # \"UNDEFINED\"")
    lines.append("====")
    return "\n".join(lines) + "\n"


def _lean_state(name: str) -> str:
    return "." + name


def render_lean() -> str:
    states = _tla_states()
    events = [*_tla_events(), "NONE"]
    lines = [
        "import Std",
        "",
        "namespace Formal.ReActTable",
        "",
        "inductive State where",
        *[f"  | {name}" for name in states],
        "  deriving DecidableEq, Repr",
        "",
        "inductive Event where",
        *[f"  | {name}" for name in events],
        "  deriving DecidableEq, Repr",
        "",
        "structure Transition where",
        "  state : State",
        "  event : Option Event",
        "  next : State",
        "  handler : String",
        "  deriving DecidableEq, Repr",
        "",
        "def table : List Transition := [",
    ]
    for row in TRANSFER_TABLE:
        event = "none" if row.event is None else f"some .{row.event.name}"
        lines.append(
            "  { state := ."
            + row.state.name
            + ", event := "
            + event
            + ", next := ."
            + row.next_state.name
            + ", handler := "
            + json.dumps(row.handler)
            + " },"
        )
    lines.append("]")
    lines.append("")
    lines.append("def next : State -> Option Event -> Option State")
    for row in TRANSFER_TABLE:
        event = "none" if row.event is None else f"some .{row.event.name}"
        lines.append(f"  | .{row.state.name}, {event} => some .{row.next_state.name}")
    lines.extend([
        "  | _, _ => none",
        "",
        "def states : List State := [" + ", ".join(_lean_state(name) for name in states) + "]",
        "def events : List Event := [" + ", ".join(_lean_state(name) for name in events) + "]",
        "",
        "end Formal.ReActTable",
        "",
    ])
    return "\n".join(lines)


def _write_or_check(path: Path, content: str, check: bool) -> bool:
    if check:
        existing = path.read_text(encoding="utf-8") if path.exists() else ""
        if existing == content:
            return True
        diff = difflib.unified_diff(
            existing.splitlines(),
            content.splitlines(),
            fromfile=str(path),
            tofile="generated",
            lineterm="",
        )
        print("\n".join(diff))
        return False
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(content, encoding="utf-8", newline="\n")
    return True


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    ok_tla = _write_or_check(TLA_DIR / "ReActTable.tla", render_tla(), args.check)
    ok_lean = _write_or_check(LEAN_DIR / "ReActTable.lean", render_lean(), args.check)
    return 0 if ok_tla and ok_lean else 1


if __name__ == "__main__":
    sys.exit(main())
