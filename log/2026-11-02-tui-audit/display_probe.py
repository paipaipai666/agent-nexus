"""Capture actual terminal presentation of commands, reasoning and tool data."""

import argparse
import asyncio
import json
import os
import sys
import tempfile
from pathlib import Path
from types import SimpleNamespace

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT))


async def main(output, readable=False):
    """Use real ChatService delivery and the unchanged TUI widgets."""
    from agentnexus.agents.react_types import ReActEvent, ReActEventType
    from agentnexus.tui.app import AgentNexusTUI
    from agentnexus.tui.commands import COMMAND_HELP
    from agentnexus.tui.widgets.message import ChatMessage, ReasoningBlock, ToolCall
    from scripts.preview_tui import save_screenshot
    from tests.unit.test_tui_workspace import workspace_runtime

    runtime, _ = workspace_runtime.__wrapped__(output)
    structured = {"message": "已修改 app.py", "preview": {"text": "--- app.py\n+++ app.py\n@@ -1 +1 @@\n-old\n+new"}}

    def execute(*args, **kwargs):
        def emit(kind, **payload):
            runtime.agent.event_handler(ReActEvent(kind, payload), None, None)

        emit(ReActEventType.STREAM_REASONING, token="**检查源码**\n\n- 使用 `app.py` 验证显示。")
        emit(ReActEventType.TOOL_START, name="file_write", id="write", arguments={"path": "app.py"})
        emit(ReActEventType.TOOL_DONE, name="file_write", id="write", result=structured, duration_ms=10)
        emit(ReActEventType.TOOL_START, name="shell_exec", id="shell", arguments={"command": "python app.py"})
        emit(ReActEventType.TOOL_DONE, name="shell_exec", id="shell", result="[退出码] 1\n[stderr]\nValueError: invalid input", duration_ms=5)
        emit(ReActEventType.STREAM_TOKEN, token="**执行结束**，请检查工具结果。")
        return SimpleNamespace(answer="**执行结束**，请检查工具结果。")

    runtime.agent.run.side_effect = execute
    app = AgentNexusTUI(runtime=runtime)
    async with app.run_test(size=(100, 32)) as pilot:
        screen = app.screen
        await pilot.pause()
        for command, argument in (("/plan", "status"), ("/think", ""), ("/todo", "")):
            await screen._run_terminal_command(command, argument, runtime.session_id).wait()
            await pilot.pause()
        command_content = [widget.content for widget in screen.query(ChatMessage)]
        if readable:
            assert "计划模式：已关闭" in command_content
            assert "思考强度：跟随模型默认" in command_content
            assert "暂无待办任务" in command_content
        else:
            assert any('"plan_mode": false' in text for text in command_content)
            assert any('"thinking_effort": null' in text for text in command_content)
            assert "[]" in command_content
        save_screenshot(app, output / "commands.svg", "TUI command result audit")
        screen._submit_session_message({"text": "检查工具展示"})
        while screen._running_sessions:
            await asyncio.sleep(.02)
        await pilot.pause(.1)
        tools = list(screen.query(ToolCall))
        for tool in tools:
            tool.action_toggle_details()
        await pilot.pause()
        write = tools[0]
        assert write.raw_result == str(structured)
        if readable:
            assert write.result == "已修改 app.py\n\n" + structured["preview"]["text"]
            assert tools[1].detail == "python app.py"
            assert "失败" in tools[1]._header().plain
        else:
            assert write.result == str(structured)
            assert write.query_one("#tool-result").content.plain == str(structured)
            assert tools[1].detail == ""
        reasoning = screen.query_one(ReasoningBlock)
        reasoning_source = reasoning.query_one(".reasoning-content").source if readable else reasoning.query_one(".reasoning-content").content.plain
        assert reasoning_source == reasoning.content
        save_screenshot(app, output / "tools.svg", "TUI raw tool result audit")
        evidence = {
            "generic_command_count": len(COMMAND_HELP), "generic_commands": list(COMMAND_HELP),
            "rendered_command_content": command_content,
            "reasoning_source": reasoning_source,
            "tools": [{"name": tool.tool_name, "heading": tool._header().plain, "detail": tool.detail,
                       "displayed": tool.result, "raw": tool.raw_result} for tool in tools],
        }
        write.action_full_output()
        await pilot.pause()
        evidence["full_output_text"] = app.screen.query_one("#record-content").text
        save_screenshot(app, output / "full-output.svg", "TUI full output audit")
        assert evidence["full_output_text"] == str(structured)
        await pilot.press("escape")
        screen._chat_area.clear_all()
        await pilot.pause()
        runtime.memory_manager.short_term.append("tool", "Action: file_read[path='app.py']\nObservation: [文件] app.py (2 行)\n1 | old\n2 | new")
        screen._version = None
        screen._render_restored_history()
        await pilot.pause()
        restored = list(screen.query(ToolCall))
        evidence["restored_tool"] = {"name": restored[-1].tool_name, "displayed": restored[-1].result}
        assert ("1 | old" not in restored[-1].result) if readable else ("1 | old" in restored[-1].result)
        restored[-1].action_toggle_details()
        await pilot.pause()
        save_screenshot(app, output / "restored.svg", "TUI restored tool audit")
    (output / "display.json").write_text(json.dumps(evidence, ensure_ascii=False, indent=2), encoding="utf-8")
    runtime.version_manager._conn.close()
    print(json.dumps(evidence, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--output", type=Path, default=Path(__file__).parent)
    parser.add_argument("--expect-readable", action="store_true")
    args = parser.parse_args()
    output = args.output.resolve()
    output.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="nexus-display-audit-", ignore_cleanup_errors=True) as isolated_home:
        os.environ["AGENTNEXUS_HOME"] = isolated_home
        asyncio.run(main(output, args.expect_readable))
