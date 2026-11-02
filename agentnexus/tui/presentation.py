"""User-facing terminal text, separate from service payloads and raw evidence."""

import ast
import json
import re
from dataclasses import dataclass

from rich.text import Text

from agentnexus.core.failure import failure_advice
from agentnexus.tools.result_format import condense_fetch_result, condense_file_result, condense_search_result

STATUS_LABELS = {
    "pending": "待处理", "in_progress": "进行中", "running": "运行中", "thinking": "思考中",
    "tool_calling": "调用工具", "waiting": "等待回复", "cancelling": "停止中", "interrupted": "已中断",
    "completed": "已完成", "finished": "已完成", "success": "已完成", "done": "已完成", "ok": "成功",
    "failed": "失败", "error": "失败", "cancelled": "已取消", "empty_answer": "未返回回答",
    "queued": "待送达", "delivered": "已送达", "rejected": "已拒绝", "open": "待回复",
    "answered": "已回复", "closed": "已关闭", "stale": "已失效", "skipped": "已跳过",
    "unchanged": "无需更改", "restored": "已恢复", "reset": "已重置", "cleared": "已清空",
    "compacted": "已压缩", "ready": "就绪", "empty": "暂无内容", "unknown": "未知",
}
MESSAGE_LABELS = {"question": "问题", "reply": "回复", "instruction": "补充指令", "progress": "进度", "result": "结果",
                  "started": "开始执行", "finished": "执行结束", "tool_call": "调用工具", "tool_result": "工具结果",
                  "communication": "协作消息", "retry": "正在重试"}
LABELS = {
    "status": "状态", "name": "名称", "title": "标题", "description": "说明", "content": "内容",
    "text": "正文", "answer": "回答", "summary": "摘要", "message": "说明", "error": "错误",
    "path": "路径", "file_path": "文件", "url": "链接", "source_uri": "来源", "source": "来源",
    "id": "编号", "session_id": "会话", "run_id": "任务", "subagent_id": "子任务", "trace_id": "追踪编号",
    "workspace": "工作区", "workspace_path": "工作区", "preview": "预览", "question": "请求",
    "task": "任务", "role": "角色", "model": "模型", "model_id": "模型", "provider": "提供商",
    "providers": "提供商", "models": "模型", "base_url": "服务地址", "active": "已启用", "enabled": "已启用",
    "size": "大小（字节）", "mime": "文件类型", "attachments": "附件", "draft": "草稿",
    "recovery": "任务恢复", "checkpoint": "检查点", "child": "子任务", "subagent": "子任务",
    "messages": "消息", "events": "执行事件", "journal": "执行记录", "kind": "类型", "delivery": "送达状态",
    "question_state": "问题状态", "persisted": "已保存", "execution_active": "正在执行", "save_error": "保存错误",
    "reason": "原因", "detail": "详情", "next_action": "建议操作", "failure_code": "错误类型",
    "plan_mode": "计划模式", "thinking_effort": "思考强度", "steps_used": "执行步数", "allowed_tools": "可用工具",
    "documents": "文档", "document_id": "文档编号", "page_id": "页面编号", "namespace": "资料库",
    "source_namespace": "来源资料库", "total_chunks": "分块总数", "chunk_count": "分块数", "score": "相关度",
    "created_at": "创建时间", "updated_at": "更新时间", "last_message_at": "最近消息", "ts": "时间",
    "duration_ms": "耗时（毫秒）", "latency_ms": "延迟（毫秒）", "input_tokens": "输入 token",
    "output_tokens": "输出 token", "total_tokens": "总 token", "tokens_saved": "节省 token",
    "total": "总计", "count": "数量", "success": "成功", "accepted": "已受理", "deleted": "已删除",
    "tools": "工具", "tool_name": "工具", "event_type": "事件", "payload": "详情", "step_id": "步骤",
    "can_undo": "可撤销", "can_redo": "可重做", "head": "当前检查点", "original_submission": "原始请求",
}
COMMAND_TITLES = {
    "/session": "会话", "/plan": "计划模式", "/think": "思考强度", "/attach": "消息附件",
    "/draft": "消息草稿", "/stop": "停止任务", "/todo": "待办任务", "/subagents": "子任务",
    "/timeline": "执行时间线", "/context": "模型上下文", "/recover": "任务恢复", "/undo": "撤销",
    "/redo": "重做", "/reset": "重置会话", "/compact": "上下文压缩", "/settings": "应用设置",
    "/providers": "模型服务", "/model": "模型", "/persona": "助手设定", "/plugin": "插件",
    "/memory": "记忆", "/kb": "知识库", "/wiki": "项目 Wiki", "/stats": "运行统计",
    "/logs": "运行日志", "/trace": "请求追踪", "/health": "组件健康状态", "/alerts": "运行告警",
    "/audit": "工具审计", "/eval": "评估结果",
}


def status_label(value):
    """Translate known state values without hiding unfamiliar external values."""
    return STATUS_LABELS.get(str(value), str(value))


def message_label(value):
    """Describe collaboration events with the same vocabulary in every view."""
    return MESSAGE_LABELS.get(str(value), status_label(value))


def readable_value(value, *, level=0):
    """Render domain values as labeled text while preserving multiline bodies."""
    if value is None:
        return "未设置"
    if isinstance(value, bool):
        return "是" if value else "否"
    if isinstance(value, dict):
        if not value:
            return "暂无内容"
        lines = []
        for key, item in value.items():
            label = LABELS.get(key, str(key).replace("_", " "))
            text = status_label(item) if key in {"status", "delivery", "question_state"} else readable_value(item, level=level + 1)
            separator = "\n" if isinstance(item, (list, dict)) or "\n" in text else ""
            lines.append(f"{label}：{separator}{text}")
        return "\n\n".join(lines)
    if isinstance(value, (tuple, list)):
        if not value:
            return "暂无记录"
        return "\n\n".join(f"{index}. {readable_value(item, level=level + 1)}" for index, item in enumerate(value, 1))
    return str(value)


def structured_value(value):
    """Decode current JSON and legacy Python representations at the display boundary."""
    if not isinstance(value, str) or not value.lstrip().startswith(("{", "[")):
        return value
    try:
        return json.loads(value)
    except (json.JSONDecodeError, ValueError):
        try:
            result = ast.literal_eval(value)
            return result if isinstance(result, (dict, list)) else value
        except (ValueError, SyntaxError, TypeError, RecursionError):
            return value


def preview_text(text, *, lines=40, characters=4000):
    """Bound transcript previews while keeping the complete output separately."""
    parts = text.splitlines()
    shown = "\n".join(parts[:lines])[:characters]
    return shown + "\n\n… 按 D 查看完整输出" if len(parts) > lines or len(text) > characters else text


@dataclass(frozen=True)
class ToolPresentation:
    """A bounded result with independent text, color and outcome."""

    text: str
    visual: Text
    failed: bool = False


def tool_presentation(name, result, *, failed=False):
    """Present structured changes, text tools and legacy history consistently."""
    value = structured_value(result)
    failed |= isinstance(value, dict) and (value.get("status") in {"error", "failed"} or bool(value.get("error")) or value.get("success") is False)
    if isinstance(value, dict) and isinstance(value.get("preview"), dict) and value["preview"].get("text"):
        title = str(value.get("message", "文件变更"))
        diff = preview_text(str(value["preview"]["text"]))
        text = title + "\n\n" + diff
        visual = Text(title + "\n\n")
        for line in diff.splitlines(keepends=True):
            style = "bold" if line.startswith(("---", "+++")) else "green" if line.startswith("+") else "red" if line.startswith("-") else "cyan" if line.startswith("@@") else ""
            visual.append(line, style)
        return ToolPresentation(text, visual, failed)
    if isinstance(value, dict) and name == "subagent_run":
        fields = {key: value[key] for key in ("name", "role", "status", "steps_used", "answer", "summary") if value.get(key) not in (None, "", [])}
        text = readable_value(fields or value)
    elif isinstance(value, dict) and value.get("message"):
        text = str(value["message"])
    elif isinstance(value, (dict, list)):
        text = readable_value(value)
    elif name == "shell_exec":
        text = Text.from_ansi(str(value or "")).plain
        exit_status = re.search(r"(?m)^(?:exit_code:|\[退出码\])\s*(-?\d+)\s*$", text)
        if exit_status:
            failed |= int(exit_status[1]) != 0
            text = text[:exit_status.start()] + text[exit_status.end():]
        text = text.replace("[stdout]", "\n标准输出").replace("[stderr]", "\n错误输出").replace("[执行完成，无输出]", "执行完成，无输出").strip()
        if exit_status:
            text += "\n\n退出码：" + exit_status[1]
        failed |= text.startswith(("错误:", "错误：", "[blocked]"))
    else:
        text = str(value or "")
        formatter = {"file_read": condense_file_result, "web_fetch": condense_fetch_result, "web_search": condense_search_result}.get(name)
        if formatter:
            text = formatter(text)
        failed |= bool(re.search(r"(?:^错误[:：]|^\[退出码\]\s*[1-9]|^\[blocked\])", text, re.MULTILINE))
    text = preview_text(text)
    return ToolPresentation(text, Text(text), failed)


@dataclass(frozen=True)
class CommandPresentation:
    """The reading view and exact evidence of a terminal command result."""

    title: str
    text: str
    raw: str


def command_presentation(command, args, value):
    """Present all terminal commands without exposing JSON as the default view."""
    title = COMMAND_TITLES[command]
    raw = json.dumps(value, ensure_ascii=False, indent=2, default=str)
    if command == "/plan":
        text = "计划模式：" + ("已开启" if value["plan_mode"] else "已关闭")
    elif command == "/think":
        labels = {None: "跟随模型默认", "default": "跟随模型默认", "none": "关闭额外思考", "low": "轻量", "medium": "标准", "high": "深入"}
        effort = value.get("thinking_effort")
        text = "思考强度：" + labels.get(effort, str(effort))
    elif command == "/draft" and "draft" in value:
        text = value["draft"] or "草稿为空"
    elif value == []:
        text = {"/todo": "暂无待办任务", "/attach": "暂无附件", "/session": "暂无历史会话", "/subagents": "暂无子任务",
                "/memory": "暂无记忆", "/wiki": "暂无 Wiki 记录", "/logs": "暂无日志", "/alerts": "暂无告警"}.get(command, "暂无记录")
    elif command == "/wiki" and isinstance(value, dict) and "content" in value:
        text = str(value.get("title", "Wiki 页面")) + "\n\n" + str(value["content"])
    elif command == "/kb" and isinstance(value, dict) and value.get("documents") == []:
        text = "知识库暂无文档，可通过导入文件添加资料。"
    else:
        text = readable_value(value)
    return CommandPresentation(title, text, raw)


def failure_text(error):
    """Explain operational failures while leaving exact evidence in the raw view."""
    if isinstance(error, (ValueError, KeyError)):
        return str(error)
    advice = failure_advice(error)
    return advice.message + "\n\n" + advice.action + "\n\n可用 /recover 查看任务恢复信息。"


def progress_notice(payload):
    """Describe protocol recovery without displaying internal enum values."""
    event = payload.get("event")
    if event == "DEGRADED":
        strategy = str(payload.get("strategy", "")).rsplit(".", 1)[-1]
        strategy = {"NATIVE_TOOLS": "原生工具调用", "JSON_MODE": "JSON 模式", "PROMPT_JSON": "兼容调用模式", "PLAIN_TEXT": "文本模式"}.get(strategy, "兼容调用模式")
        return "正在切换为" + strategy + "，继续处理当前请求。"
    reason = payload.get("reason", "")
    name = str(getattr(reason, "name", reason)).rsplit(".", 1)[-1]
    text = {"EMPTY_RESPONSE": "模型未返回内容", "PARSE_ERROR": "模型响应格式不完整", "CLASSIFY_ERROR": "模型响应未能识别",
            "THOUGHT_MISSING": "模型未返回所需分析", "TRUNCATED": "模型输出被截断"}.get(name, "本次模型响应未能完成")
    return text + ("，正在尝试恢复。" if event in {"FAULT", "RETRIES_LEFT"} else "。")
