"""Readable terminal results exercised through real service events and widgets."""

import threading
from types import SimpleNamespace

import pytest

from agentnexus.tui.app import AgentNexusTUI
from agentnexus.tui.widgets.input_bar import Composer
from agentnexus.tui.widgets.message import ToolCall
from tests.unit.test_tui_workspace import settle
from tests.unit.test_tui_workspace import workspace_runtime as workspace_runtime


@pytest.mark.asyncio
async def test_structured_tool_diff_is_readable_and_raw_output_remains_available(workspace_runtime):
    from agentnexus.agents.react_types import ReActEvent, ReActEventType

    runtime, _ = workspace_runtime
    result = {"status": "success", "message": "已修改 app.py", "preview": {"text": "--- app.py\n+++ app.py\n@@ -1 +1 @@\n-old\n+new"}}

    def execute(*args, **kwargs):
        emit = runtime.agent.event_handler
        emit(ReActEvent(ReActEventType.TOOL_START, {"name": "file_write", "id": "write", "arguments": {"path": "app.py"}}))
        emit(ReActEvent(ReActEventType.TOOL_DONE, {"name": "file_write", "id": "write", "result": result, "duration_ms": 10}))
        emit(ReActEvent(ReActEventType.TOOL_START, {"name": "web_fetch", "id": "fetch"}))
        emit(ReActEvent(ReActEventType.TOOL_DONE, {"name": "web_fetch", "id": "fetch", "result": "provider rejected", "error": True}))
        return SimpleNamespace(answer="完成")

    runtime.agent.run.side_effect = execute
    app = AgentNexusTUI(runtime=runtime)
    async with app.run_test(size=(100, 32)) as pilot:
        app.screen.query_one(Composer).value = "修改文件"
        await pilot.press("enter")
        await settle(pilot, lambda: len(app.screen.query(ToolCall)) == 2 and all(tool.result != "executing..." for tool in app.screen.query(ToolCall)))
        tool = app.screen.query_one(ToolCall)
        tool.action_toggle_details()
        await pilot.pause()
        assert tool.result == "已修改 app.py\n\n--- app.py\n+++ app.py\n@@ -1 +1 @@\n-old\n+new"
        assert "已完成" in str(tool.query_one("#tool-name").render())
        failed = list(app.screen.query(ToolCall))[1]
        assert "失败" in str(failed.query_one("#tool-name").render())
        tool.action_full_output()
        await pilot.pause()
        assert app.screen.query_one("#record-content").text == str(result)


@pytest.mark.asyncio
async def test_streaming_markdown_is_readable_before_the_run_finishes(workspace_runtime):
    from agentnexus.agents.react_types import ReActEvent, ReActEventType

    runtime, _ = workspace_runtime
    release = threading.Event()

    def execute(*args, **kwargs):
        runtime.agent.event_handler(ReActEvent(ReActEventType.STREAM_REASONING, {"token": "**检查源码**：使用 `app.py`。"}))
        runtime.agent.event_handler(ReActEvent(ReActEventType.STREAM_TOKEN, {"token": "**执行结果**：已经读取 `app.py`。"}))
        assert release.wait(10)
        return SimpleNamespace(answer="**执行结果**：已经读取 `app.py`。")

    runtime.agent.run.side_effect = execute
    app = AgentNexusTUI(runtime=runtime)
    async with app.run_test(size=(100, 32)) as pilot:
        app.screen.query_one(Composer).value = "检查显示"
        await pilot.press("enter")
        try:
            await settle(pilot, lambda: bool(app.screen.query(".assistant")))
            await pilot.pause(.1)
            visible = "".join(segment.text for strip in app.screen._compositor.render_strips() for segment in strip)
            assert "执行结果：已经读取 app.py。" in visible
            assert "检查源码：使用 app.py。" in visible
            assert "**" not in visible
            assert "`app.py`" not in visible
        finally:
            release.set()
        await settle(pilot, lambda: not runtime.chat.is_processing)


@pytest.mark.asyncio
@pytest.mark.parametrize(("command", "expected"), [
    ("/plan status", "计划模式：已关闭"),
    ("/think", "思考强度：跟随模型默认"),
    ("/todo", "暂无待办任务"),
    ("/attach list", "暂无附件"),
    ("/draft show", "草稿为空"),
])
async def test_commands_show_human_results_in_the_chat(workspace_runtime, command, expected):
    from agentnexus.tui.widgets.message import ChatMessage

    runtime, _ = workspace_runtime
    app = AgentNexusTUI(runtime=runtime)
    async with app.run_test(size=(100, 32)) as pilot:
        app.screen.query_one(Composer).value = command
        await pilot.press("enter")
        await settle(pilot, lambda: any(expected in widget.content for widget in app.screen.query(ChatMessage)))
        await pilot.pause()
        visible = "".join(segment.text for strip in app.screen._compositor.render_strips() for segment in strip)
        assert expected in visible
        assert '"plan_mode"' not in visible
        assert '"thinking_effort"' not in visible


@pytest.mark.asyncio
async def test_record_reading_view_formats_content_and_keeps_exact_copy_text():
    from textual.app import App

    from agentnexus.tui.screens.interactions import RecordScreen

    raw = '{"answer":"**完整结果**\\n第二行","persisted":true}'
    app = App()
    async with app.run_test(size=(80, 24)) as pilot:
        app.push_screen(RecordScreen("执行记录", raw))
        await pilot.pause()
        await pilot.pause()
        visible = "".join(segment.text for strip in app.screen._compositor.render_strips() for segment in strip)
        assert "完整结果" in visible
        assert "第二行" in visible
        assert "**" not in visible
        assert '"persisted"' not in visible
        await pilot.press("r")
        assert app.screen.query_one("#record-content").display
        assert app.screen.query_one("#record-content").text == raw
        await pilot.press("r")
        assert app.screen.query_one("#record-reading").display


@pytest.mark.asyncio
async def test_child_task_details_translate_states_and_render_markdown(workspace_runtime):
    runtime, _ = workspace_runtime
    child = runtime.chat._subagents.register("workspace", "parent", "源码检查", "explorer", "**验证结果**：已读取 `app.py`。")
    runtime.chat._subagents.update(child, status="completed")
    app = AgentNexusTUI(runtime=runtime)
    async with app.run_test(size=(100, 32)) as pilot:
        await pilot.press("f3")
        await pilot.pause(.1)
        visible = "".join(segment.text for strip in app.screen._compositor.render_strips() for segment in strip)
        assert "源码检查" in visible
        assert "已完成" in visible
        assert "验证结果：已读取 app.py。" in visible
        assert "**" not in visible
        await pilot.press("v")
        assert app.screen.query_one("#child-detail").display
        assert "**验证结果**" in app.screen.query_one("#child-detail").text


@pytest.mark.asyncio
async def test_child_token_stream_does_not_requery_structural_history(workspace_runtime):
    from agentnexus.agents.react_types import ReActEvent, ReActEventType
    from agentnexus.storage.timeline import get_timeline_store

    runtime, _ = workspace_runtime
    queries = []

    def execute(*args, **kwargs):
        run_id = runtime.chat._session_last_run["workspace"]
        child = runtime.chat._subagents.register("workspace", run_id, "子任务", "explorer", "检查")
        for _ in range(160):
            runtime.chat._subagent_emit(child, "token", token="字")
        runtime.agent.event_handler(ReActEvent(ReActEventType.STREAM_TOKEN, {"token": "已完成检查"}))
        return SimpleNamespace(answer="已完成检查")

    runtime.agent.run.side_effect = execute
    app = AgentNexusTUI(runtime=runtime)
    async with app.run_test(size=(80, 24)) as pilot:
        connection = get_timeline_store()._conn
        connection.set_trace_callback(lambda sql: queries.append(sql) if "WITH children AS" in sql else None)
        try:
            app.screen.query_one(Composer).value = "检查子任务"
            await pilot.press("enter")
            await settle(pilot, lambda: not runtime.chat.is_processing and not app.screen._running_sessions)
            assert any(widget.content == "已完成检查" for widget in app.screen.query(".assistant"))
            assert len(queries) < 20
        finally:
            connection.set_trace_callback(None)


@pytest.mark.asyncio
async def test_run_failure_explains_recovery_and_keeps_original_error(workspace_runtime):
    from agentnexus.tui.widgets.message import ChatMessage

    runtime, _ = workspace_runtime
    runtime.agent.run.side_effect = TimeoutError("request deadline exceeded")
    app = AgentNexusTUI(runtime=runtime)
    async with app.run_test(size=(100, 32)) as pilot:
        app.screen.query_one(Composer).value = "检查请求"
        await pilot.press("enter")
        await settle(pilot, lambda: bool(runtime.chat.get_session_recovery("workspace")) and not app.screen._running_sessions)
        messages = list(app.screen.query(ChatMessage))
        assert any("模型或工具请求超时" in widget.content for widget in messages)
        assert any("检查连接" in widget.content for widget in messages)
        assert any("request deadline exceeded" in widget.raw_content for widget in messages)


@pytest.mark.asyncio
@pytest.mark.parametrize(("raw", "expected", "state"), [
    ("[stdout]\nhello\nexit_code: 0", "标准输出\nhello\n\n退出码：0", "已完成"),
    ("[stderr]\ninvalid input\nexit_code: 2", "错误输出\ninvalid input\n\n退出码：2", "失败"),
])
async def test_shell_output_exposes_exit_status_and_readable_channels(raw, expected, state):
    from textual.app import App

    class ToolApp(App):
        def compose(self):
            yield ToolCall("shell_exec", raw, detail="python app.py")

    app = ToolApp()
    async with app.run_test(size=(80, 24)) as pilot:
        tool = app.query_one(ToolCall)
        assert state in str(tool.query_one("#tool-name").render())
        assert tool.result == expected
        tool.action_full_output()
        await pilot.pause()
        assert app.screen.query_one("#record-content").text == raw


@pytest.mark.asyncio
async def test_result_arriving_during_mount_replaces_the_running_placeholder():
    from textual.app import App

    class EarlyResult(ToolCall):
        def on_mount(self):
            super().on_mount()
            self.update_result({"message": "文件已保存"})

    class ToolApp(App):
        def compose(self):
            yield EarlyResult("file_write", "executing...")

    app = ToolApp()
    async with app.run_test(size=(80, 24)) as pilot:
        app.query_one(ToolCall).action_toggle_details()
        await pilot.pause()
        visible = "".join(segment.text for strip in app.screen._compositor.render_strips() for segment in strip)
        assert "文件已保存" in visible
        assert "executing..." not in visible
