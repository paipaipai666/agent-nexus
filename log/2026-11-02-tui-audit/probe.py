"""Measure the unchanged TUI with offline, isolated streaming workloads."""

import argparse
import asyncio
import cProfile
import importlib.metadata
import json
import os
import platform
import pstats
import sys
import tempfile
import time
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))


def distribution(values):
    """Return milliseconds at fixed ranks without interpolation."""
    ordered = sorted(values)
    if not ordered:
        return {}
    return {key: round(ordered[min(len(ordered) - 1, int((len(ordered) - 1) * rank))], 3)
            for key, rank in (("p50", .5), ("p95", .95), ("max", 1))}


async def measure(case, repeat, output):
    """Exercise ChatService, thread delivery, widgets and Textual composition."""
    from rich.markdown import Markdown
    from rich.text import Text
    from textual.widgets import Static

    from agentnexus.agents.react_types import ReActEvent, ReActEventType
    from agentnexus.core.config import get_settings
    from agentnexus.memory.short_term import ShortTermMemory
    from agentnexus.memory.versioned import ConversationVersionManager
    from agentnexus.services.chat import ChatService, SessionHandle
    from agentnexus.storage.timeline import get_timeline_store
    from agentnexus.tui.app import AgentNexusTUI
    from agentnexus.tui.widgets.message import ChatMessage

    sid = f"audit-{case}-{repeat}"
    agent = MagicMock()
    agent.agent_id, agent.model_id, agent.max_steps = "main", "offline-model", 5
    agent.llm_client.model, agent.llm_client.base_url = "offline-model", ""
    agent.llm_client.capabilities = SimpleNamespace(max_context_tokens=128000, supports_thinking=True, supports_tool_calling=True)
    agent.event_handler, agent.todo_list, agent.total_usage, agent.step_count = None, None, {}, 0
    memory = SimpleNamespace(short_term=ShortTermMemory(), estimate_stm_tokens=lambda: 0)
    version = ConversationVersionManager(sid, get_settings().memory_db_path, workspace_path=str(output))
    chat = ChatService(lambda _sid: agent, lambda _sid: lambda: memory, version_manager=version)
    chat.attach_session(SessionHandle(sid, workspace=str(output)), agent=agent, memory=memory, version=version)
    runtime = SimpleNamespace(agent=agent, memory_manager=memory, version_manager=version, chat=chat,
                              session_id=sid, mcp_manager=None, skill=None, capability_runtime=None, llm=agent.llm_client)
    produced, applied, updates, frames, crossings, activity = [], [], [], [], [], []
    count = 160
    delay = .01 if case != "burst" else 0
    reasoning = case == "reasoning"
    token = "字" if case != "long-prefix" else "字" * 100
    started = [0.0]
    last_frame = [0]
    workspace, child_events = [], []
    child_case = case in {"child", "child-history", "child-history-no-refresh"}
    if "history" in case:
        store = get_timeline_store()
        for index in range(2000):
            store.record_event(sid, "old-run", index + 1, "subagent_event", {
                "subagent_id": "old-child", "name": "历史子任务", "status": "completed", "kind": "tool_result", "content": "历史工具输出" * 30,
            })

    def execute(*args, **kwargs):
        started[0] = time.perf_counter()
        run_id = runtime.chat._session_last_run[sid]
        child = runtime.chat._subagents.register(sid, run_id, "离线子任务", "explorer", "测量子代理输出") if child_case else None
        for index in range(count):
            if child is not None:
                runtime.chat._subagent_emit(child, "token", token=token)
            produced.append(time.perf_counter())
            kind = ReActEventType.STREAM_REASONING if reasoning else ReActEventType.STREAM_TOKEN
            runtime.agent.event_handler(ReActEvent(kind, {"token": token}), None, None)
            if delay:
                time.sleep(delay)
        return SimpleNamespace(answer="已完成" if reasoning else token * count)

    runtime.agent.run.side_effect = execute
    app = AgentNexusTUI(runtime=runtime)
    async with app.run_test(size=(80, 24)) as pilot:
        await pilot.pause()
        screen = app.screen
        original_apply = screen._apply_service_event
        original_crossing = app.call_from_thread
        original_update = Static.update
        original_activity = screen._refresh_activity
        original_composite = screen._compositor_refresh
        original_workspace = screen._refresh_workspace

        def apply(event, **kwargs):
            before = time.perf_counter()
            result = original_apply(event, **kwargs)
            if event.type in {"stream_token", "stream_reasoning"}:
                applied.append((before, (time.perf_counter() - before) * 1000))
            elif event.type == "subagent_event" and event.payload.get("kind") == "token":
                child_events.append((time.perf_counter() - before) * 1000)
            return result

        def crossing(callback, *args, **kwargs):
            before = time.perf_counter()
            result = original_crossing(callback, *args, **kwargs)
            if args and getattr(args[0], "type", "") in {"stream_token", "stream_reasoning"}:
                crossings.append((time.perf_counter() - before) * 1000)
            return result

        def update(widget, content="", **kwargs):
            if started[0] and (widget.id == "msg-content" or widget.has_class("reasoning-content")):
                if isinstance(content, Text):
                    updates.append((time.perf_counter(), len(content.plain)))
            return original_update(widget, content, **kwargs)

        def refresh_activity():
            before = time.perf_counter()
            if case != "without-status":
                original_activity()
            activity.append((time.perf_counter() - before) * 1000)

        def refresh_workspace():
            before = time.perf_counter()
            if case != "child-history-no-refresh":
                original_workspace()
            workspace.append((time.perf_counter() - before) * 1000)

        def composite(*args, **kwargs):
            result = original_composite(*args, **kwargs)
            selector = ".reasoning-content" if reasoning else ".assistant #msg-content"
            widgets = list(screen.query(selector))
            if widgets:
                content = widgets[-1].content
                length = len(content.plain) if isinstance(content, Text) else len(content.markup) if isinstance(content, Markdown) else 0
                if length and length != last_frame[0]:
                    last_frame[0] = length
                    frames.append((time.perf_counter(), length))
            return result

        with patch.object(screen, "_apply_service_event", apply), patch.object(app, "call_from_thread", crossing), patch.object(Static, "update", update), patch.object(screen, "_refresh_activity", refresh_activity), patch.object(screen, "_compositor_refresh", composite), patch.object(screen, "_refresh_workspace", refresh_workspace):
            screen._chat_area.add_message("user", "离线流式性能测量")
            screen._submit_session_message({"text": "离线流式性能测量"})
            deadline = time.perf_counter() + 45
            while time.perf_counter() < deadline:
                await asyncio.sleep(.02)
                if started[0] and not screen._running_sessions:
                    break
            else:
                raise TimeoutError(case)
            await pilot.pause(.1)
        assistant = list(screen.query(ChatMessage).filter(".assistant"))
        expected = "已完成" if reasoning else token * count
        assert assistant[-1].content == expected
        assert len(produced) == len(applied) == count
        lags = [(received[0] - sent) * 1000 for sent, received in zip(produced, applied)]
        gaps = [(b[0] - a[0]) * 1000 for a, b in zip(frames, frames[1:])]
        row = {
            "case": case, "repeat": repeat, "tokens": count, "characters": count * len(token),
            "producer_ms": round((produced[-1] - produced[0]) * 1000, 3),
            "consume_ms": round((applied[-1][0] - produced[0]) * 1000, 3),
            "event_lag_ms": distribution(lags), "apply_ms": distribution([r[1] for r in applied]),
            "crossing_ms": distribution(crossings), "activity_ms": distribution(activity),
            "workspace_calls": len(workspace), "workspace_ms": distribution(workspace),
            "child_events": len(child_events), "child_event_ms": distribution(child_events),
            "text_updates": len(updates), "text_frames": len(frames), "frame_gap_ms": distribution(gaps),
            "textual_frames": [[round((at - started[0]) * 1000, 3), length] for at, length in frames],
            "raw_produced_ms": [round((at - started[0]) * 1000, 3) for at in produced],
            "raw_applied_ms": [round((at - started[0]) * 1000, 3) for at, _ in applied],
        }
        print(json.dumps({key: value for key, value in row.items() if not key.startswith("raw_") and key != "textual_frames"}), flush=True)
    runtime.version_manager._conn.close()
    return row


async def main(args):
    """Save raw observations and an optional event-loop CPU profile."""
    rows = []
    for repeat in range(args.repeats):
        for case in args.cases:
            rows.append(await measure(case, repeat, args.output))
    environment = {"python": sys.version, "platform": platform.platform(),
                   "versions": {name: importlib.metadata.version(name) for name in ("textual", "rich", "pytest")},
                   "size": [80, 24], "mode": "Textual run_test, isolated ChatService, synthetic offline agent"}
    (args.output / "measurements.json").write_text(json.dumps({"environment": environment, "runs": rows}, indent=2), encoding="utf-8")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--output", type=Path, default=Path(__file__).parent)
    parser.add_argument("--repeats", type=int, default=3)
    parser.add_argument("--cases", nargs="+", default=["small", "reasoning", "burst", "without-status", "long-prefix"])
    parser.add_argument("--profile", action="store_true")
    args = parser.parse_args()
    args.output = args.output.resolve()
    args.output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="nexus-tui-audit-", ignore_cleanup_errors=True) as isolated_home:
        os.environ["AGENTNEXUS_HOME"] = isolated_home
        profiler = cProfile.Profile()
        if args.profile:
            profiler.enable()
        asyncio.run(main(args))
        if args.profile:
            profiler.disable()
            profiler.dump_stats(str(args.output / "event-loop.prof"))
            with (args.output / "profile.txt").open("w", encoding="utf-8") as stream:
                pstats.Stats(profiler, stream=stream).sort_stats("cumtime").print_stats(60)
