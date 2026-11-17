"""Tests for the provider gate on a user-requested turn."""

from types import SimpleNamespace
from unittest.mock import MagicMock

import pytest

from agentnexus.core.failure import ProviderNotConfigured
from agentnexus.services.chat import ChatService, RunHandle


def _service(llm_client):
    agent = MagicMock()
    agent.run.return_value = "answer"
    agent.llm_client = llm_client
    return ChatService(agent_factory=lambda _sid=None: agent, memory_factory_builder=lambda _sid: lambda: MagicMock())


class TestPrepareRunRequiresProvider:
    def test_empty_api_key_raises_before_the_turn_begins(self, mocker):
        service = _service(SimpleNamespace(api_key="", base_url="http://127.0.0.1:11434/v1", model="qwen"))
        session = service.start_session()
        begin_turn = mocker.spy(service, "begin_turn")
        with pytest.raises(ProviderNotConfigured):
            service.send_message(session.id, "hello")
        begin_turn.assert_not_called()

    def test_empty_base_url_raises_before_the_turn_begins(self, mocker):
        service = _service(SimpleNamespace(api_key="sk-test", base_url="", model="qwen"))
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
        service = _service(SimpleNamespace(api_key="sk-test", base_url="http://127.0.0.1:11434/v1", model="qwen"))
        session = service.start_session()
        run = service.send_message(session.id, "hello")
        assert isinstance(run, RunHandle)
        assert service.get_run_snapshot(run.id).status == "finished"
