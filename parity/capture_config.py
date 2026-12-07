"""Capture Settings resolution from the Python implementation as JSON goldens."""

from __future__ import annotations

import json
import os
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

import yaml  # noqa: E402
from pydantic import SecretStr  # noqa: E402

from agentnexus.core import config as config_module  # noqa: E402
from agentnexus.core.config import Settings, get_settings  # noqa: E402

FIXTURES = Path(__file__).resolve().parent / "fixtures"


def canonical(value):
    if isinstance(value, SecretStr):
        return value.get_secret_value()
    if isinstance(value, list):
        return [canonical(item) for item in value]
    if isinstance(value, dict):
        return {key: canonical(item) for key, item in value.items()}
    if hasattr(value, "model_dump"):
        dumped = value.model_dump()
        return {("async" if key == "async_" else key): canonical(item) for key, item in dumped.items()}
    return value


def snapshot(settings: Settings, home: str) -> dict:
    data = {}
    for name in Settings.model_fields:
        data[name] = canonical(getattr(settings, name))
    data["capabilities"] = canonical(settings.capabilities.model_dump())
    data["persona"] = canonical(settings.persona.model_dump())
    resolved = settings.resolve_active_model()
    data["_resolved"] = None if resolved is None else {
        "model_id": resolved.model_id,
        "base_url": resolved.base_url,
        "api_key": resolved.api_key.get_secret_value(),
        "timeout": resolved.timeout,
        "provider": resolved.provider,
    }
    data["_active_profile"] = [canonical(item) if isinstance(item, SecretStr) else item
                               for item in settings.get_active_llm_profile()]
    data["_judge_profile"] = [canonical(item) if isinstance(item, SecretStr) else item
                              for item in settings.get_judge_profile()]
    return json.loads(json.dumps(replace_home(data, home), ensure_ascii=False))


def replace_home(value, home):
    if isinstance(value, str):
        return value.replace(home, "<HOME>")
    if isinstance(value, list):
        return [replace_home(item, home) for item in value]
    if isinstance(value, dict):
        return {key: replace_home(item, home) for key, item in value.items()}
    return value


def run_case(case: dict) -> dict:
    with tempfile.TemporaryDirectory() as tmp:
        home = str(Path(tmp).resolve())
        config_path = Path(home) / "config.yaml"
        if case.get("yaml") is not None:
            config_path.write_text(yaml.safe_dump(case["yaml"], allow_unicode=True, sort_keys=True),
                                   encoding="utf-8")
        previous = {}
        for key in list(os.environ):
            if key.startswith("AGENTNEXUS_"):
                previous[key] = os.environ.pop(key)
        os.environ["AGENTNEXUS_HOME"] = home
        for key, value in case.get("env", {}).items():
            os.environ[key] = value
        config_module._settings_cache = None
        try:
            settings = get_settings()
        except Exception as exc:  # noqa: BLE001
            return {"error": type(exc).__name__}
        finally:
            pass
        result = {"settings": snapshot(settings, home)}
        for key, value in previous.items():
            os.environ[key] = value
        return result


CASES = [
    {"name": "defaults"},
    {
        "name": "flat_overrides",
        "yaml": {
            "llm_api_key": "sk-secret-value",
            "llm_model_id": "legacy-model",
            "llm_base_url": "https://api.example.com/",
            "llm_timeout": 42,
            "max_agent_steps": 7,
            "model_thinking_effort": "HIGH",
            "shell_execution_backend": "Local-Unsafe",
            "append_system_prompt": "be brief",
            "allowed_paths": ["C:/work"],
            "persona": {
                "agent_name": "Nexus",
                "identity": "assistant",
                "projects": [{"name": "AgentNexus"}, {"name": "Other", "focus": "paused"}],
            },
            "capabilities": {"tools": {"file_read": True}},
        },
    },
    {
        "name": "providers",
        "yaml": {
            "llm_providers": [
                {
                    "name": "alpha",
                    "base_url": "https://alpha.example.com",
                    "api_key": "alpha-key",
                    "timeout": 30,
                    "model_id": "legacy-alpha",
                },
                {
                    "name": "beta",
                    "base_url": "https://beta.example.com/",
                    "models": [
                        {"model_id": "beta-1", "override": {"context_length": 128000,
                                                          "max_output_tokens": 8192,
                                                          "supports_tool_calling": True,
                                                          "input_price_cny_per_mtok": 2.5}},
                        {"model_id": "beta-2"},
                    ],
                },
            ],
            "active_model": "beta/beta-1",
            "judge_model": "alpha/legacy-alpha",
        },
    },
    {
        "name": "modules_partial",
        "yaml": {
            "modules": {"agent": {"enabled": False, "factory": "custom.Agent"}},
            "wiki_enabled": True,
        },
    },
    {
        "name": "wiki_top_level",
        "yaml": {"wiki_enabled": True},
    },
    {
        "name": "mcp_hooks",
        "yaml": {
            "mcp_servers": [
                {"name": "local", "command": "python", "args": ["server.py"]},
                {"name": "remote", "transport": "http", "url": "https://mcp.example.com/"},
            ],
            "hooks": [
                {"event": "before_tool_call", "command": "guard.sh"},
                {"event": "after_tool_call", "command": "log.sh", "async": True,
                 "timeout": 3.5, "on_failure": "warn"},
            ],
        },
    },
    {
        "name": "env_overrides",
        "env": {
            "AGENTNEXUS_MAX_AGENT_STEPS": "12",
            "AGENTNEXUS_MODEL_THINKING_EFFORT": "low",
            "AGENTNEXUS_MODULES__WIKI__ENABLED": "true",
            "AGENTNEXUS_LLM_TIMEOUT": "17",
        },
    },
    {
        "name": "env_precedence",
        "yaml": {"max_agent_steps": 9},
        "env": {"AGENTNEXUS_MAX_AGENT_STEPS": "12"},
    },
    {"name": "invalid_effort", "yaml": {"model_thinking_effort": "extreme"}},
    {"name": "invalid_backend", "yaml": {"shell_execution_backend": "magic"}},
    {"name": "invalid_url", "yaml": {"llm_base_url": "api.example.com"}},
    {"name": "invalid_bounds", "yaml": {"max_agent_steps": 201}},
    {"name": "invalid_mcp_transport", "yaml": {"mcp_servers": [
        {"name": "x", "transport": "carrier-pigeon", "command": "x"}]}},
    {"name": "invalid_hook_event", "yaml": {"hooks": [
        {"event": "whenever", "command": "x"}]}},
]


def main() -> None:
    rows = []
    for case in CASES:
        result = run_case(case)
        result["name"] = case["name"]
        result["yaml"] = case.get("yaml")
        result["env"] = case.get("env", {})
        rows.append(result)
    FIXTURES.mkdir(parents=True, exist_ok=True)
    (FIXTURES / "config.json").write_text(
        json.dumps(rows, ensure_ascii=False, indent=2), encoding="utf-8")
    print("wrote", len(rows), "config cases")


if __name__ == "__main__":
    main()

