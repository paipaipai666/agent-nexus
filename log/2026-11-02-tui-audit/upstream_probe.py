"""Reproduce whole-response buffering through the real ReAct agent."""

import argparse
import asyncio
import json
import os
import sys
import tempfile
import threading
import time
from pathlib import Path
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))


def measure(name, protocol, response, repeat):
    """Record whether model callbacks produce public events before return."""
    from tests.unit.test_protocol_output import ScriptedModel, capabilities_for, make_agent

    emitted, provider = [], []
    returned = [False]

    class TimedModel(ScriptedModel):
        def think(self, **kwargs):
            self.requests.append(kwargs)
            text = self.responses.pop(0)
            for token in text:
                provider.append(time.perf_counter())
                kwargs["on_token"](token)
                time.sleep(.005)
            returned[0] = True
            return text

    model = TimedModel([response], capabilities_for(protocol))
    agent, _, _ = make_agent(model)

    def receive(event, *_states):
        if event is not None and event.type.name == "STREAM_TOKEN":
            emitted.append({"time": time.perf_counter(), "after_return": returned[0], "text": event.payload["token"]})

    agent.event_handler = receive
    result = agent.run("Return the requested content")
    assert "".join(item["text"] for item in emitted) == result.answer
    before = "".join(item["text"] for item in emitted if not item["after_return"])
    row = {
        "case": name, "repeat": repeat, "protocol": protocol, "provider_chunks": len(provider),
        "provider_ms": round((provider[-1] - provider[0]) * 1000, 3),
        "public_chunks": len(emitted), "answer_chars": len(result.answer),
        "visible_before_model_return": before, "chars_before_model_return": len(before),
        "first_visible_ms": round((emitted[0]["time"] - provider[0]) * 1000, 3),
        "chunks": [{"at_ms": round((item["time"] - provider[0]) * 1000, 3),
                    "after_return": item["after_return"], "text": item["text"]} for item in emitted],
    }
    print(json.dumps({key: value for key, value in row.items() if key != "chunks"}, ensure_ascii=False), flush=True)
    return row


def main(args):
    """Compare plain text, legitimate markup and protocol envelopes."""
    samples = [
        ("native_plain", "native", "这是一段普通回答，应该持续显示到最后。"),
        ("native_inline_code", "native", "请查看 `app.py`，然后继续检查后面的所有内容。"),
        ("native_fenced_code", "native", "```python\nprint('hello')\n```\n代码之后还有解释。"),
        ("native_business_json", "native", '{"count":3,"description":"普通业务数据"}'),
        ("json_answer", "json", json.dumps({"answer": "这是一段应该逐步显示的最终回答。"}, ensure_ascii=False)),
        ("prompt_answer", "prompt", json.dumps({"answer": "这是一段应该逐步显示的最终回答。"}, ensure_ascii=False)),
    ]
    rows = [measure(name, protocol, response, repeat) for repeat in range(args.repeats) for name, protocol, response in samples]
    args.output.parent.mkdir(parents=True, exist_ok=True)
    args.output.write_text(json.dumps(rows, ensure_ascii=False, indent=2), encoding="utf-8")


async def verify_tui(output, expect_streaming=False):
    """Hold the model mid-response and inspect the real TUI before release."""
    from agentnexus.core.config import get_settings
    from agentnexus.memory.manager import MemoryManager
    from agentnexus.memory.short_term import ShortTermMemory
    from agentnexus.memory.versioned import ConversationVersionManager
    from agentnexus.services.chat import ChatService, SessionHandle
    from agentnexus.tui.app import AgentNexusTUI
    from agentnexus.tui.widgets.message import ChatMessage
    from tests.unit.test_protocol_output import ScriptedModel, capabilities_for, make_agent

    get_settings().skill_auto_route = False
    rows = []
    for name, protocol, response in [
        ("plain", "native", "这是一段普通回答，应该持续显示到最后。"),
        ("code", "native", "```python\nprint('hello')\n```\n代码之后还有解释。"),
        ("json", "json", '{"answer":"这是一段应该逐步显示的最终回答。"}'),
    ]:
        halfway, release = threading.Event(), threading.Event()

        class PausedModel(ScriptedModel):
            def think(self, **kwargs):
                text = self.responses.pop(0)
                for index, token in enumerate(text):
                    kwargs["on_token"](token)
                    if index == len(text) // 2:
                        halfway.set()
                        if not release.wait(5):
                            raise TimeoutError("mid-response inspection")
                return text

        model = PausedModel([response], capabilities_for(protocol))
        agent, _, _ = make_agent(model)
        agent.conversation_mode = True
        sid = "upstream-tui-" + name
        memory = MemoryManager(sid, llm=model, short_term=ShortTermMemory(), long_term=None)
        version = ConversationVersionManager(sid, get_settings().memory_db_path, workspace_path=str(output.parent))
        chat = ChatService(lambda _sid: agent, lambda _sid: lambda: memory, version_manager=version)
        chat.attach_session(SessionHandle(sid, workspace=str(output.parent)), agent=agent, memory=memory, version=version)
        runtime = SimpleNamespace(agent=agent, memory_manager=memory, version_manager=version, chat=chat,
                                  session_id=sid, mcp_manager=None, skill=None, capability_runtime=None, llm=model)
        app = AgentNexusTUI(runtime=runtime)
        async with app.run_test(size=(80, 24)) as pilot:
            screen = app.screen
            screen._chat_area.add_message("user", "检查逐段显示")
            screen._submit_session_message({"text": "检查逐段显示"})
            try:
                assert await asyncio.to_thread(halfway.wait, 5)
                await pilot.pause(.15)
                interim = [widget.query_one("#msg-content").source if hasattr(widget.query_one("#msg-content"), "source") else str(widget.query_one("#msg-content").content) for widget in screen.query(".assistant")]
                assert bool(interim) == (expect_streaming or name == "plain")
                if expect_streaming:
                    visible = "".join(segment.text for strip in screen._compositor.render_strips() for segment in strip)
                    assert {"plain": "这是一段", "code": "print(", "json": "这是一段"}[name] in visible
            finally:
                release.set()
            deadline = time.perf_counter() + 5
            while screen._running_sessions and time.perf_counter() < deadline:
                await asyncio.sleep(.02)
            await pilot.pause()
            final = [widget.content for widget in screen.query(ChatMessage) if "assistant" in widget.classes]
            expected = json.loads(response)["answer"] if protocol == "json" else response
            assert final == [expected]
            rows.append({"case": name, "model_paused_after_chars": len(response) // 2 + 1,
                         "interim_ui": interim, "final_ui": final})
        version._conn.close()
    output.with_name("upstream-tui.json").write_text(json.dumps(rows, ensure_ascii=False, indent=2), encoding="utf-8")
    print(json.dumps(rows, ensure_ascii=False))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--repeats", type=int, default=3)
    parser.add_argument("--output", type=Path, default=Path(__file__).with_name("upstream.json"))
    parser.add_argument("--expect-streaming", action="store_true")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="nexus-upstream-audit-", ignore_cleanup_errors=True) as isolated_home:
        os.environ["AGENTNEXUS_HOME"] = isolated_home
        main(args)
        asyncio.run(verify_tui(args.output, args.expect_streaming))
