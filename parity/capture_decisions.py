"""Capture reference behavior from the Python implementation as JSON goldens."""

from __future__ import annotations

import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

from agentnexus.agents import decisions  # noqa: E402
from agentnexus.core import json_helpers  # noqa: E402
from agentnexus.core.capabilities import (  # noqa: E402
    ModelCapabilities,
    SessionCapabilityTracker,
)

FIXTURES = Path(__file__).resolve().parent / "fixtures"

TOOL_EXISTS = {"file_read", "shell_exec"}


def decision_to_dict(decision) -> dict:
    out = {"kind": decision.kind}
    if decision.tool_calls:
        out["tool_calls"] = decision.tool_calls
    for name in (
        "thought",
        "text",
        "detail",
        "fail_pending_calls",
        "no_tools_no_text",
        "recovered_protocol_json",
        "persist_reasoning",
        "display_thought",
    ):
        value = getattr(decision, name, None)
        if value not in (None, "", False, []):
            out[name] = value
    if decision.reason is not None:
        out["reason"] = decision.reason.name
    return out


def capture_split() -> list[dict]:
    cases = [
        "",
        "   ",
        "hello",
        "Thought: analyze. Final Answer: 42",
        "思考：先算一下。最终答案：42",
        "Thought: only thought",
        "  Thought  :  a。b",
        "final answer: 42",
        "Thought: a\nFinal Answer: b",
        "分析思考：甲。乙",
        "\u3000Thought\u3000:\u3000第一句。第二句",
        "*_Thought_*: 判断。结果",
        "Thinking: one! two",
        "thought没有冒号",
        "Thought: \n\n",
        "Thought: 甲。",
        "Thought: 甲。 乙",
        "Thought: A? B",
        "想法: 甲！乙",
        "THOUGHT: x。y",
        "_thinking_: ok. done",
        "分析: 第一。第二",
        "思考: 尾句。",
    ]
    rows = []
    for text in cases:
        thought, answer = decisions.split_native_thought_answer(text)
        rows.append({"input": text, "thought": thought, "answer": answer})
    return rows


def capture_visible() -> list[dict]:
    cases = [
        ("", ""),
        ("", "reasoning"),
        ("plain text", "reasoning"),
        ('{"thought": "inner", "tool": "file_read", "params": {}}', ""),
        ('{"thought": "", "tool": "file_read", "params": {}}', ""),
        ('{"answer": "42"}', ""),
        ('{"params": {}}', ""),
        ('{"temperature": "26"}', ""),
        ("Thought: hello", ""),
        ("Thought: hello. Final Answer: 42", ""),
        ("分析思考：甲。最终答案：乙", ""),
        ("  *Thought*:  x  ", "  "),
    ]
    return [{"response": response, "reasoning": reasoning,
             "expected": decisions.select_visible_thought(response, reasoning)}
            for response, reasoning in cases]


def capture_native() -> list[dict]:
    cases = [
        dict(response_text="", reasoning_text="", tool_calls=None, truncated=False, streamed=False),
        dict(response_text="answer", reasoning_text="", tool_calls=None, truncated=False, streamed=False),
        dict(response_text="answer", reasoning_text="why", tool_calls=None, truncated=False, streamed=False),
        dict(response_text="answer", reasoning_text="why", tool_calls=None, truncated=False, streamed=True),
        dict(response_text="", reasoning_text="why", tool_calls=None, truncated=False, streamed=False),
        dict(response_text="Thought: think. Final Answer: 42", reasoning_text="",
             tool_calls=None, truncated=False, streamed=False),
        dict(response_text="Thought: think", reasoning_text="", tool_calls=None,
             truncated=False, streamed=False),
        dict(response_text="", reasoning_text="", tool_calls=[{"name": "file_read", "arguments": {"path": "a"}}],
             truncated=False, streamed=False),
        dict(response_text="I will read it.", reasoning_text="",
             tool_calls=[{"name": "file_read", "arguments": {"path": "a"}}], truncated=False, streamed=False),
        dict(response_text="", reasoning_text="plan",
             tool_calls=[{"name": "file_read", "arguments": {}}], truncated=False, streamed=False),
        dict(response_text="x", reasoning_text="", tool_calls=[{"name": "file_read", "arguments": {}}],
             truncated=True, streamed=False),
        dict(response_text="x", reasoning_text="", tool_calls=None, truncated=True, streamed=False),
        dict(response_text='{"tool": "file_read", "params": {"path": "a"}}', reasoning_text="",
             tool_calls=None, truncated=False, streamed=False),
        dict(response_text='{"tool": "missing", "params": {}}', reasoning_text="",
             tool_calls=None, truncated=False, streamed=False),
        dict(response_text='{"answer": "42"}', reasoning_text="", tool_calls=None,
             truncated=False, streamed=False),
        dict(response_text='{"温度": "26°C"}', reasoning_text="", tool_calls=None,
             truncated=False, streamed=False),
        dict(response_text='preface {"tool": "file_read", "params": {"path": "b"}}', reasoning_text="",
             tool_calls=None, truncated=False, streamed=False),
    ]
    rows = []
    for case in cases:
        try:
            result = decisions.interpret_native(**case, tool_exists=TOOL_EXISTS.__contains__)
            rows.append({"input": case, "expected": decision_to_dict(result)})
        except Exception as exc:  # noqa: BLE001
            rows.append({"input": case, "exception": type(exc).__name__})
    return rows


def capture_json_protocol() -> list[dict]:
    responses = [
        "",
        '{"type": "answer", "text": "42"}',
        '{"answer": "42"}',
        '{"tool": "file_read", "params": {"path": "a"}}',
        '{"type": "tool_call", "tool": "file_read", "params": {"path": "a"}}',
        '{"type": "error", "reason": "bad"}',
        '{"type": "unknown"}',
        '{"temperature": "26"}',
        "not json",
        '```json\n{"answer": "42"}\n```',
        '{"answer": "42",}',
        '｛"answer"："42"｝',
        '{"answer": "line\nnext"}',
        '{"answer": "unterminated}',
        "{\"answer\": \"quote \\\" inner\"}",
        '{"type": "answer", "text": "x", "extra": 1}',
        '{"a": 1}',
        '{"answer": 42}',
        '{"answer": true}',
        '{"answer": null}',
        '{"answer": {"nested": 1}}',
        '{"answer": ["a", "b"]}',
        '{"type": "tool_call", "tool": "missing", "params": {}}',
        '{"type": "tool_call", "tool": "file_read", "params": "not-a-dict"}',
        '{"tool": "file_read", "params": {}} trailing',
    ]
    rows = []
    for response in responses:
        for truncated in (False, True):
            rows.append({
                "input": response,
                "truncated": truncated,
                "expected": decision_to_dict(decisions.interpret_json(
                    response_text=response, truncated=truncated)),
            })
    return rows


def capture_strategy() -> list[dict]:
    rows = []
    for supports_tool in (False, True):
        for supports_json in (False, True):
            for unknown in ((), ("tool_calling", "json_mode")):
                for failed in ((), ("tool_calling",), ("json_mode",)):
                    caps = ModelCapabilities(
                        supports_tool_calling=supports_tool,
                        supports_json_mode=supports_json,
                        unknown_features=frozenset(unknown),
                    )
                    tracker = SessionCapabilityTracker()
                    for feature in failed:
                        tracker.mark_failed(feature)
                    expected = decisions.select_strategy(tracker, caps)
                    rows.append({
                        "tool": supports_tool,
                        "json_mode": supports_json,
                        "unknown": list(unknown),
                        "failed": list(failed),
                        "expected": expected.name,
                    })
    return rows


def capture_helpers() -> list[dict]:
    texts = [
        "",
        "42",
        "{}",
        '{"a": 1}',
        '{"a": 1,}',
        '```json\n{"a": 1}\n```',
        '{"answer": "x"}',
        '{"tool": "file_read", "params": {"path": "a"}}',
        '{"answer": "line\nnext"}',
        '{"answer": "unterminated}',
        '{"answer": "quote \\" inner"}',
        "｛“answer”：“42”｝",
        "prefix {\"a\": 1} suffix",
        '{"nested": {"a": {"b": 2}}}',
        '{"a": "x}y"}',
        "not json at all",
        '{"a": 1} {"b": 2}',
        '{"answer": "tab\\there"}',
    ]
    rows = []
    for text in texts:
        rows.append({
            "input": text,
            "parse": json_helpers.robust_json_parse(text),
            "fix": json_helpers.try_fix_json(text),
            "normalized": json_helpers.normalize_jsonish_text(text),
            "answer": json_helpers.extract_answer_from_text(text),
            "parsed": json_helpers.parse_json_response(text),
        })
    return rows


def main() -> None:
    FIXTURES.mkdir(parents=True, exist_ok=True)
    data = {
        "split": capture_split(),
        "visible": capture_visible(),
        "native": capture_native(),
        "json": capture_json_protocol(),
        "strategy": capture_strategy(),
    }
    (FIXTURES / "decisions.json").write_text(
        json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    (FIXTURES / "json_helpers.json").write_text(
        json.dumps(capture_helpers(), ensure_ascii=False, indent=2), encoding="utf-8")
    print("wrote fixtures")


if __name__ == "__main__":
    main()
