"""Tests for the liveness endpoint that stands apart from readiness."""

import pytest

pytest.importorskip("fastapi", reason="fastapi not installed")
from fastapi.testclient import TestClient


class _UnconfiguredLLM:
    model = "test-model"
    api_key = ""
    base_url = ""


class _UnconfiguredRuntime:
    chat = None
    llm = _UnconfiguredLLM()
    mcp_manager = None
    memory_manager = None
    modules = None

    def close(self):
        pass


@pytest.fixture
def client(temp_agentnexus_home):
    from agentnexus.server.app import create_app, set_runtime

    runtime = _UnconfiguredRuntime()
    set_runtime(runtime)
    return TestClient(create_app(runtime=runtime))


class TestAliveEndpoint:
    def test_alive_answers_200_without_a_provider(self, client):
        response = client.get("/alive")
        assert response.status_code == 200
        assert response.json() == {"status": "alive"}

    def test_health_stays_503_without_a_provider(self, client):
        response = client.get("/health")
        assert response.status_code == 503
        body = response.json()
        assert body["status"] == "degraded"
        assert body["checks"]["llm"]["status"] == "degraded"

    def test_broken_checks_report_degraded_but_stay_alive(self, client, mocker):
        mocker.patch("agentnexus.server.health_checks.run_health_checks", side_effect=RuntimeError("checks exploded"))
        health = client.get("/health")
        assert health.status_code == 503
        assert health.json() == {
            "status": "degraded",
            "checks": {"runtime": {"status": "error", "detail": "checks exploded"}},
        }
        alive = client.get("/alive")
        assert alive.status_code == 200
        assert alive.json() == {"status": "alive"}
