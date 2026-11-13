"""Runtime assembly contracts: cleanup, live MCP context, and stdout hygiene."""

from contextlib import contextmanager
from types import SimpleNamespace
from unittest.mock import MagicMock, patch

import pytest

from agentnexus.app.runtime import AppRuntime


@contextmanager
def build_environment(tmp_path, *, discover_error=None, mcp_context="mcp-v1"):
    settings = MagicMock()
    settings.memory_db_path = str(tmp_path / "memory.db")
    settings.traces_dir = str(tmp_path / "traces")

    memory = MagicMock()
    version = MagicMock()
    mcp = MagicMock()
    mcp.auto_context.return_value = mcp_context

    registry = MagicMock()
    if discover_error is not None:
        registry.discover.side_effect = discover_error

    agents = []

    def make_agent(*_args, **_kwargs):
        agent = MagicMock()
        agents.append(agent)
        return agent

    version_class = MagicMock(return_value=version)
    version_class.find_recent_sessions.return_value = []
    version_class.normalize_workspace_path.side_effect = lambda path: path

    with patch("agentnexus.core.llm.AgentLLM", return_value=MagicMock()), \
         patch("agentnexus.tools.registry.ToolRegistry", return_value=MagicMock()), \
         patch("agentnexus.tools.confirm_bridge.ConfirmBridge", return_value=MagicMock()), \
         patch("agentnexus.tools.mcp.adapter.create_mcp_manager_from_settings", return_value=mcp), \
         patch("agentnexus.tools.register_all_tools"), \
         patch("agentnexus.memory.manager.MemoryManager", return_value=memory), \
         patch("agentnexus.memory.versioned.ConversationVersionManager", new=version_class), \
         patch("agentnexus.agents.re_act_agent.ReActAgent", side_effect=make_agent), \
         patch("agentnexus.skills.SkillRegistry.from_settings", return_value=registry), \
         patch("agentnexus.memory.todo.SessionTodoList", return_value=MagicMock()):
        yield SimpleNamespace(
            settings=settings,
            memory=memory,
            version=version,
            mcp=mcp,
            registry=registry,
            agents=agents,
        )


def test_build_failure_closes_started_mcp_manager(tmp_path):
    with build_environment(tmp_path, discover_error=RuntimeError("skill scan failed")) as env:
        with pytest.raises(RuntimeError, match="skill scan failed"):
            AppRuntime.build(profile="tui", settings=env.settings, workspace_path=str(tmp_path))

    env.mcp.close.assert_called_once()


def test_build_failure_closes_created_memory_manager(tmp_path):
    with build_environment(tmp_path, discover_error=RuntimeError("skill scan failed")) as env:
        with pytest.raises(RuntimeError, match="skill scan failed"):
            AppRuntime.build(profile="tui", settings=env.settings, workspace_path=str(tmp_path))

    env.memory.close.assert_called_once()


def test_build_success_keeps_started_resources_open(tmp_path):
    with build_environment(tmp_path) as env:
        runtime = AppRuntime.build(profile="tui", settings=env.settings, workspace_path=str(tmp_path))
        assert not env.mcp.close.called
        assert not env.memory.close.called

    runtime.close()


def test_build_writes_no_stdout(tmp_path, capsys):
    with build_environment(tmp_path) as env:
        runtime = AppRuntime.build(profile="tui", settings=env.settings, workspace_path=str(tmp_path))

    runtime.close()
    captured = capsys.readouterr()
    assert captured.out == ""
    assert captured.err == ""


def test_new_session_agent_uses_current_mcp_context(tmp_path):
    with build_environment(tmp_path, mcp_context="mcp-v1") as env:
        runtime = AppRuntime.build(profile="tui", settings=env.settings, workspace_path=str(tmp_path))
        env.mcp.auto_context.return_value = "mcp-v2"
        handle = runtime.chat.start_session(profile="tui")
        agent = runtime.chat.session_agent(handle.id)
        build_provider = runtime.agent.set_mcp_context_provider.call_args.args[0]
        session_provider = agent.set_mcp_context_provider.call_args.args[0]

    runtime.close()
    assert session_provider() == "mcp-v2"
    assert build_provider() == "mcp-v2"


def test_react_agent_resolves_mcp_context_provider_per_prompt():
    from agentnexus.agents.re_act_agent import ReActAgent

    agent = ReActAgent(MagicMock(), MagicMock())
    contexts = iter(["mcp-v1", "mcp-v2"])
    agent.set_mcp_context_provider(lambda: next(contexts))

    assert agent._resolved_mcp_context() == "mcp-v1"
    assert agent._resolved_mcp_context() == "mcp-v2"


def test_memory_factory_propagates_session_registry_failure(tmp_path):
    class ExplodingSessions(dict):
        def get(self, key, default=None):
            raise RuntimeError("session registry unavailable")

    with build_environment(tmp_path) as env:
        runtime = AppRuntime.build(profile="tui", settings=env.settings, workspace_path=str(tmp_path))
        runtime.chat._sessions = ExplodingSessions()
        with pytest.raises(RuntimeError, match="session registry unavailable"):
            runtime.chat._get_or_create_memory("ghost")

    runtime.close()
