"""Capture prompt assembly from the Python implementation."""

from __future__ import annotations

import json
import os
import sys
import tempfile
from datetime import datetime, timedelta, timezone
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

from agentnexus.agents.prompt_builder import (  # noqa: E402
    assemble_react_messages,
    build_react_sections,
)
from agentnexus.agents.runtime_context import (  # noqa: E402
    build_environment_block,
    load_project_instructions,
)
from agentnexus.core.config import PersonaConfig, PersonaProject  # noqa: E402
from agentnexus.skills.profile import compile_persona_fragment, load_core_fragments  # noqa: E402

FIXTURES = Path(__file__).resolve().parent / "fixtures"


def main() -> None:
    os.environ["TERM"] = "xterm-256color"
    os.environ.pop("TERM_PROGRAM", None)

    persona = PersonaConfig(
        agent_name="Nexus",
        identity="工程师",
        tone="直接",
        projects=[PersonaProject(name="AgentNexus", focus="Go 重写"), PersonaProject(name="Other")],
    )

    sections_full = build_react_sections(
        memory_context="== 记忆 ==\nremember this",
        conversation_context="== 近期对话 ==\nuser: hi",
        available_skill_context="== 技能 ==\nskill-a",
        mcp_context="== MCP ==\nmcp-a",
        todo_context="== 待办 ==\n- [ ] task",
        environment_context="== 运行环境 ==\nfake",
        project_instructions="== 项目指令 ==\nfake",
        append_system_prompt="be terse",
    )
    messages_full = assemble_react_messages(
        system_rules="SYSTEM RULES",
        tools_desc="- file_read: read [low]\n- shell_exec: run [high]",
        sections=sections_full,
        question="what is this?",
        workflow_context="== workflow ==\nstep 1",
    )
    messages_native = assemble_react_messages(
        system_rules="SYSTEM RULES",
        tools_desc="- file_read: read [low]",
        sections=sections_full,
        question="q",
        include_tools_desc=False,
    )
    messages_empty = assemble_react_messages(
        system_rules="SYSTEM RULES",
        tools_desc="",
        sections={},
        question="hello",
    )

    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        global_file = root / "global-AGENTS.md"
        global_file.write_text("global rules", encoding="utf-8")
        project_root = root / "project"
        nested = project_root / "a" / "b"
        nested.mkdir(parents=True)
        (project_root / "AGENTS.md").write_text("root rules", encoding="utf-8")
        (project_root / "a" / "AGENTS.md").write_text("a rules", encoding="utf-8")
        (nested / "AGENTS.md").write_text("b rules", encoding="utf-8")
        long_dir = root / "long"
        long_dir.mkdir()
        (long_dir / "AGENTS.md").write_text("x" * 9000, encoding="utf-8")
        now = datetime(2026, 12, 7, 10, 30, tzinfo=timezone(timedelta(hours=8)))

        def normalize_text(text: str) -> str:
            return text.replace(str(root), "<ROOT>").replace(root.as_posix(), "<ROOT>")

        environment = normalize_text(build_environment_block(cwd=nested, now=now))
        project_instructions = normalize_text(load_project_instructions(cwd=nested, global_path=global_file))
        long_instructions = normalize_text(load_project_instructions(cwd=long_dir, global_path=root / "missing.md"))

        data = {
            "persona": {"config": persona.model_dump(), "compiled": compile_persona_fragment(persona)},
            "core_fragments": load_core_fragments(),
            "environment": environment,
            "project_instructions": project_instructions,
            "long_instructions": long_instructions,
            "sections_full": sections_full,
            "messages_full": messages_full,
            "messages_native": messages_native,
            "messages_empty": messages_empty,
        }
    FIXTURES.mkdir(parents=True, exist_ok=True)
    (FIXTURES / "prompts.json").write_text(
        json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    print("wrote prompt fixture")


if __name__ == "__main__":
    main()


