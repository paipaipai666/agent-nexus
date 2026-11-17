"""Tests for refusing an unconfigured-provider turn over HTTP."""

import pytest

pytest.importorskip("fastapi", reason="fastapi not installed")
from fastapi.testclient import TestClient

from agentnexus.core.failure import ProviderNotConfigured


class _RefusingChat:
    def send_message(self, session_id, content, attachments=None):
        raise ProviderNotConfigured("尚未配置模型提供商")


class _Runtime:
    chat = _RefusingChat()
    llm = None
    mcp_manager = None
    memory_manager = None
    modules = None

    def close(self):
        pass


@pytest.fixture
def client(temp_agentnexus_home):
    from agentnexus.server.app import create_app, set_runtime

    runtime = _Runtime()
    set_runtime(runtime)
    return TestClient(create_app(runtime=runtime))


class TestChatRequiresProviderHttp:
    def test_post_chat_reports_a_conflict_with_advice(self, client):
        response = client.post("/api/chat", json={"session_id": "s1", "content": "hello"})
        assert response.status_code == 409
        detail = response.json()["detail"]
        assert detail["code"] == "provider_not_configured"
        assert detail["message"] == "尚未配置模型提供商"
        assert detail["action"] == "打开设置添加提供商与密钥，然后重新发送这条消息。"