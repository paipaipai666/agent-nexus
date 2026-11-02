"""Conversation messages, model reasoning and inspectable tool results."""

import re

from rich.markdown import Markdown
from rich.text import Text
from textual.app import ComposeResult
from textual.containers import Horizontal
from textual.message import Message
from textual.widget import Widget
from textual.widgets import Label, Static

from agentnexus.tui.activity import tool_label
from agentnexus.tui.presentation import tool_presentation


def _safe(text: str) -> Text:
    """Wrap string in Rich Text to prevent markup parsing errors from [ ] chars."""
    return Text(text or "")


def render_diff_with_colors(diff_text: str) -> str:
    """Keep unified diff signs readable with the terminal's basic colors."""
    lines = diff_text.split('\n')
    colored_lines = []

    for line in lines:
        escaped_line = line.replace('[', '\\[').replace(']', '\\]')

        if line.startswith('---') or line.startswith('+++'):
            colored_lines.append(f"[bold]{escaped_line}[/bold]")
        elif line.startswith('-'):
            colored_lines.append(f"[red]{escaped_line}[/red]")
        elif line.startswith('+'):
            colored_lines.append(f"[green]{escaped_line}[/green]")
        elif line.startswith('@@'):
            colored_lines.append(f"[cyan]{escaped_line}[/cyan]")
        else:
            colored_lines.append(escaped_line)

    return '\n'.join(colored_lines)


class MarkdownBody(Static):
    """Coalesce model fragments into readable, theme-aware terminal frames."""

    class Updated(Message):
        """The displayed content changed and may need transcript scrolling."""

    def __init__(self, source="", **kwargs):
        super().__init__(_safe(source), **kwargs)
        self.source = source
        self._update_pending = False
        self._displayed = None

    def on_mount(self):
        self.watch(self.app, "theme", self._flush, init=False)
        self.call_after_refresh(self._flush)

    def set_source(self, source, *, immediate=False):
        self.source = source
        if not self.is_mounted or not self.is_attached:
            return
        if immediate:
            self._flush()
        elif not self._update_pending:
            self._update_pending = True
            self.call_after_refresh(self._flush)

    def _flush(self):
        self._update_pending = False
        if not self.is_mounted or not self.is_attached:
            return
        dark = self.app.current_theme.dark
        identity = (self.source, dark)
        if identity == self._displayed:
            return
        self._displayed = identity
        if re.search(r"[*_`]|^\s*(?:#{1,6} |[-+>] |\d+\. )|\[[^\]]+\]\(", self.source, re.MULTILINE):
            self.update(Markdown(self.source, code_theme="ansi_dark" if dark else "ansi_light"))
        else:
            self.update(_safe(self.source))
        self.post_message(self.Updated())


class ChatMessage(Widget):
    """Message content with role-specific styling."""

    def __init__(self, role: str, content: str, *, markup: bool = False, markdown: bool = False, raw_content: str | None = None, **kwargs):
        super().__init__(classes=role, **kwargs)
        self.content = content
        self._rich_markup = markup
        self._markdown = markdown
        self.raw_content = content if raw_content is None else raw_content
        self._body = None

    def compose(self) -> ComposeResult:
        if self._rich_markup:
            yield Static(self.content, id="msg-content")
        elif "assistant" in self.classes or self._markdown:
            self._body = MarkdownBody(self.content, id="msg-content")
            yield self._body
        elif "user" in self.classes:
            with Horizontal(classes="request-line"):
                yield Static("›", classes="request-marker")
                yield Static(_safe(self.content), id="msg-content")
        else:
            yield Static(_safe(self.content), id="msg-content")

    def on_mount(self):
        if self._body is not None:
            self.call_after_refresh(lambda: self._body.set_source(self.content, immediate=True))

    def append_token(self, token):
        self.content += token
        if self._body is not None:
            self._body.set_source(self.content)

    def finish(self, content=None):
        if content is not None:
            self.content = content
        self.raw_content = self.content
        if self._body is not None:
            self._body.set_source(self.content, immediate=True)

    def attach_reaction(self, emoji: str, comment: str = ""):
        """Mount a small emoji reaction row under this message (user bubbles).

        Used by the express_reaction entertainment tool — renders as a subtle
        footnote instead of a tool card.
        """
        if not emoji:
            return
        quip = f" {comment}" if comment else ""
        self.mount(Static(_safe(f"{emoji}{quip}"), classes="msg-reaction"))


class ReasoningBlock(Widget, can_focus=True):
    """Model-provided reasoning, visible while streaming and readable afterward."""

    BINDINGS = [("enter", "toggle_details", "折叠思考"), ("space", "toggle_details", "折叠思考"), ("d", "full_output", "思考全文")]

    class Updated(Message):
        """Signal when a throttled reasoning update changes transcript geometry."""
    DEFAULT_CSS = """
    ReasoningBlock { height: auto; max-width: 100; margin: 0 0 1 0; padding: 0; border-left: blank $foreground; background: transparent; }
    ReasoningBlock:focus { border-left: solid $primary; }
    .reasoning-heading { height: 1; width: 100%; color: $text-muted; text-wrap: nowrap; text-overflow: ellipsis; }
    ReasoningBlock.reasoning-active .reasoning-heading { color: $primary; }
    .reasoning-content { height: auto; padding-left: 2; color: $foreground; }
    """

    def __init__(self, content="", *, active=False, **kwargs):
        super().__init__(**kwargs)
        self.content = content
        self.active = active
        self.expanded = True
        self.set_class(active, "reasoning-active")

    def _heading(self):
        marker = "▾" if self.expanded else "▸"
        status = "思考中" if self.active else "思考"
        return Text(f"{marker} {status}")

    def compose(self):
        yield Label(self._heading(), classes="reasoning-heading")
        yield MarkdownBody(self.content, classes="reasoning-content")

    def on_mount(self):
        self.call_after_refresh(self._sync_content)

    def _sync_content(self):
        if not self.is_attached:
            return
        self.query_one(".reasoning-heading", Label).update(self._heading())
        self.query_one(MarkdownBody).set_source(self.content, immediate=True)

    def append_token(self, token):
        self.content += token
        if self.is_mounted:
            self.query_one(MarkdownBody).set_source(self.content)

    def finish(self):
        self.active = False
        self.set_class(False, "reasoning-active")
        if self.is_mounted:
            self._sync_content()

    def action_toggle_details(self):
        self.expanded = not self.expanded
        self.query_one(".reasoning-content").display = self.expanded
        self.query_one(".reasoning-heading", Label).update(self._heading())

    def on_click(self, event):
        if event.widget.has_class("reasoning-heading"):
            self.focus()
            self.action_toggle_details()

    def action_full_output(self):
        from agentnexus.tui.screens.interactions import RecordScreen

        self.app.push_screen(RecordScreen("模型思考 · 全文", self.content))


class ToolCall(Widget, can_focus=True):
    """A compact execution row with keyboard-accessible result details."""

    BINDINGS = [("enter", "toggle_details", "展开结果"), ("space", "toggle_details", "展开结果"), ("d", "full_output", "完整输出")]

    def __init__(self, tool_name: str, result: str = "", duration_ms: float = 0, *, raw_result: str | None = None, detail: str = "", **kwargs):
        super().__init__(**kwargs)
        self.tool_name = tool_name
        self._presentation = tool_presentation(tool_name, result)
        self._tool_running = result == "executing..."
        self.result = "executing..." if result == "executing..." else self._presentation.text
        self.duration_ms = duration_ms
        self.raw_result = str(result) if raw_result is None else raw_result
        self.detail = detail
        self.expanded = False
        self._name_widget = None
        self._result_widget = None

    def _header(self):
        marker = "▾" if self.expanded else "▸"
        state = " · 执行中" if self._tool_running else " · 失败" if self._presentation.failed else " · 已完成"
        duration = f" · {self.duration_ms:.0f}ms" if self.duration_ms else ""
        detail = f" · {self.detail}" if self.detail else ""
        return Text(f"{marker} {tool_label(self.tool_name)}{detail}{state}{duration}")

    def compose(self) -> ComposeResult:
        self._name_widget = Label(self._header(), id="tool-name")
        self._result_widget = Static(self._presentation.visual, id="tool-result")
        self._result_widget.display = self.expanded
        yield self._name_widget
        yield self._result_widget

    def on_mount(self):
        self.call_after_refresh(self._sync_result)

    def _sync_result(self):
        if not self.is_attached or self._result_widget is None:
            return
        self._name_widget.update(self._header())
        self._result_widget.update(self._presentation.visual)
        self._result_widget.styles.height = "auto"

    def action_toggle_details(self):
        self.expanded = not self.expanded
        self.query_one("#tool-result").display = self.expanded
        self.query_one("#tool-name", Label).update(self._header())

    def on_click(self, event):
        if event.widget.id == "tool-name":
            self.focus()
            self.action_toggle_details()

    def action_full_output(self):
        from agentnexus.tui.screens.interactions import RecordScreen

        self.app.push_screen(RecordScreen(tool_label(self.tool_name) + " · 完整输出", self.raw_result))

    def update_result(self, result: str, duration_ms: float = 0, *, markup: bool = False, raw_result: str | None = None, error=False):
        self._presentation = tool_presentation(self.tool_name, result, failed=error)
        self._tool_running = False
        self.result = self._presentation.text
        self.raw_result = str(result) if raw_result is None else raw_result
        self.duration_ms = duration_ms
        if markup:
            from dataclasses import replace

            self._presentation = replace(self._presentation, visual=Text.from_markup(result or ""))
        self._sync_result()
