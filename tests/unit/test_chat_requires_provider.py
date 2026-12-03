"""Tests for the provider gate on a user-requested turn."""

from types import SimpleNamespace
from unittest.mock import MagicMock

import pytest

from agentnexus.core.failure import ProviderNotConfigured
from agentnexus.core.llm import AgentLLM, provider_configured
from agentnexus.services.chat import ChatService, RunHandle


def _client(*, api_key: str, base_url: str) -> AgentLLM:
    llm = AgentLLM()
    llm.api_key = api_key
    llm.base_url = base_url
    llm.model = "qwen"
    return llm


def _service(llm_client):
    agent = MagicMock()
    agent.run.return_value = "answer"
    agent.llm_client = llm_client
    return ChatService(agent_factory=lambda _sid=None: agent, memory_factory_builder=lambda _sid: lambda: MagicMock())


class TestPrepareRunRequiresProvider:
    def test_empty_api_key_raises_before_the_turn_begins(self, mocker):
        service = _service(_client(api_key="", base_url="http://127.0.0.1:11434/v1"))
        session = service.start_session()
        begin_turn = mocker.spy(service, "begin_turn")
        with pytest.raises(ProviderNotConfigured):
            service.send_message(session.id, "hello")
        begin_turn.assert_not_called()

    def test_empty_base_url_raises_before_the_turn_begins(self, mocker):
        service = _service(_client(api_key="sk-test", base_url=""))
        session = service.start_session()
        begin_turn = mocker.spy(service, "begin_turn")
        with pytest.raises(ProviderNotConfigured):
            service.send_message(session.id, "hello")
        begin_turn.assert_not_called()

    def test_none_llm_client_is_left_to_the_agent_module(self):
        service = _service(None)
        session = service.start_session()
        run = service.send_message(session.id, "hello")
        assert isinstance(run, RunHandle)
        assert run.session_id == session.id

    def test_configured_provider_reaches_the_agent(self):
        service = _service(_client(api_key="sk-test", base_url="http://127.0.0.1:11434/v1"))
        session = service.start_session()
        run = service.send_message(session.id, "hello")
        assert isinstance(run, RunHandle)
        assert service.get_run_snapshot(run.id).status == "finished"

    def test_rejection_message_names_the_missing_setup(self):
        service = _service(_client(api_key="", base_url=""))
        session = service.start_session()
        with pytest.raises(ProviderNotConfigured) as caught:
            service.send_message(session.id, "hello")
        assert "提供商" in caught.value.args[0]


class TestProviderPredicate:
    def test_agent_llm_requires_both_halves(self):
        assert _client(api_key="sk-test", base_url="http://127.0.0.1:11434/v1").is_configured() is True
        assert _client(api_key="", base_url="http://127.0.0.1:11434/v1").is_configured() is False
        assert _client(api_key="sk-test", base_url="").is_configured() is False

    def test_client_without_the_predicate_is_trusted_to_run(self):
        assert provider_configured(SimpleNamespace(base_url="", model="stub")) is True

    def test_agent_llm_think_stays_silent_only_when_unconfigured(self):
        assert _client(api_key="", base_url="http://127.0.0.1:11434/v1").think([{"role": "user", "content": "hi"}]) == ""
