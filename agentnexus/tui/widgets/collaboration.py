"""Compact collaboration summaries from the shared child-task registry."""

from agentnexus.tui.activity import tool_label
from agentnexus.tui.presentation import STATUS_LABELS


def child_label(child, *, include_progress=True):
    """Show the actual child state and its latest progress on one row."""
    state = STATUS_LABELS.get(child.get("status"), str(child.get("status", "")))
    waiting = child.get("waiting_questions", 0)
    if waiting:
        state = f"待答复 {waiting}"
    detail = str(tool_label(child["current_tool"]) if child.get("current_tool") else child.get("latest_progress") or "").replace("\n", " ") if include_progress else ""
    return f"{child.get('name', child['subagent_id'])} · {state}" + (f" · {detail}" if detail else "")
