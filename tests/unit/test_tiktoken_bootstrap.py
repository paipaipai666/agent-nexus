"""Frozen-build regression for tiktoken encoding discovery."""

from __future__ import annotations

import importlib
import os
import pkgutil
import sys

import pytest
import tiktoken
import tiktoken.registry
from tiktoken.core import Encoding

from agentnexus.core import tiktoken_bootstrap


@pytest.fixture
def frozen_process(monkeypatch):
    """Simulate a PyInstaller process whose plugin package lives inside the PYZ archive."""
    monkeypatch.setattr(tiktoken.registry, "ENCODING_CONSTRUCTORS", None)
    monkeypatch.setattr(tiktoken.registry, "ENCODINGS", {})
    monkeypatch.setattr(pkgutil, "iter_modules", lambda *args, **kwargs: iter(()))
    monkeypatch.setattr(tiktoken_bootstrap, "_ready", False)
    tiktoken.registry._available_plugin_modules.cache_clear()
    yield
    tiktoken.registry._available_plugin_modules.cache_clear()


@pytest.fixture
def plugin_constructors(monkeypatch):
    """Swap the real BPE download for a byte-level encoding so the test stays offline."""
    import tiktoken_ext.openai_public as plugin

    patched = dict(plugin.ENCODING_CONSTRUCTORS)
    patched["cl100k_base"] = lambda: {
        "name": "cl100k_base",
        "pat_str": r"\s+|\S",
        "mergeable_ranks": {bytes([index]): index for index in range(256)},
        "special_tokens": {},
    }
    monkeypatch.setattr(plugin, "ENCODING_CONSTRUCTORS", patched)
    return patched


def test_frozen_registry_resolves_encoding_through_bootstrap(frozen_process, plugin_constructors):
    assert tiktoken.registry.ENCODING_CONSTRUCTORS is None

    assert tiktoken_bootstrap.ensure_token_encoding_ready() is True

    assert "cl100k_base" in tiktoken.registry.ENCODING_CONSTRUCTORS
    encoding = tiktoken.get_encoding("cl100k_base")
    assert isinstance(encoding, Encoding)
    assert encoding.name == "cl100k_base"
    assert encoding.encode("hi") == [104, 105]


def test_second_call_does_not_reimport_plugins(frozen_process, plugin_constructors, monkeypatch):
    assert tiktoken_bootstrap.ensure_token_encoding_ready() is True
    seeded = tiktoken.registry.ENCODING_CONSTRUCTORS
    imported: list[str] = []
    real_import = importlib.import_module

    def _record(name, package=None):
        imported.append(name)
        return real_import(name, package)

    monkeypatch.setattr(importlib, "import_module", _record)

    assert tiktoken_bootstrap.ensure_token_encoding_ready() is True
    assert tiktoken.registry.ENCODING_CONSTRUCTORS is seeded
    assert imported == []


def test_populated_registry_is_left_alone(monkeypatch):
    marker = {"cl100k_base": lambda: pytest.fail("registry was reseeded")}
    monkeypatch.setattr(tiktoken_bootstrap, "_ready", False)
    monkeypatch.setattr(tiktoken.registry, "ENCODING_CONSTRUCTORS", marker)
    monkeypatch.setattr(tiktoken.registry, "ENCODINGS", {})

    assert tiktoken_bootstrap.ensure_token_encoding_ready() is True
    assert tiktoken.registry.ENCODING_CONSTRUCTORS is marker


def test_frozen_cache_dir_points_tiktoken_at_the_bundled_blob(monkeypatch, tmp_path):
    meipass = tmp_path / "_internal"
    cache_dir = meipass / "tiktoken_cache"
    cache_dir.mkdir(parents=True)
    monkeypatch.setattr(sys, "frozen", True, raising=False)
    monkeypatch.setattr(sys, "_MEIPASS", str(meipass), raising=False)
    monkeypatch.setattr(tiktoken_bootstrap, "_ready", False)
    monkeypatch.setattr(tiktoken.registry, "ENCODING_CONSTRUCTORS", {"cl100k_base": lambda: {}})
    monkeypatch.delenv("TIKTOKEN_CACHE_DIR", raising=False)
    monkeypatch.delenv("DATA_GYM_CACHE_DIR", raising=False)

    assert tiktoken_bootstrap.ensure_token_encoding_ready() is True
    assert os.environ["TIKTOKEN_CACHE_DIR"] == str(cache_dir)


def test_source_checkout_leaves_the_cache_dir_alone(monkeypatch, tmp_path):
    monkeypatch.setattr(tiktoken_bootstrap, "_ready", False)
    monkeypatch.setattr(tiktoken.registry, "ENCODING_CONSTRUCTORS", {"cl100k_base": lambda: {}})
    monkeypatch.setattr(sys, "frozen", False, raising=False)
    monkeypatch.delenv("TIKTOKEN_CACHE_DIR", raising=False)

    assert tiktoken_bootstrap.ensure_token_encoding_ready() is True
    assert "TIKTOKEN_CACHE_DIR" not in os.environ
    assert tmp_path.exists()


def test_missing_tiktoken_degrades_instead_of_raising(monkeypatch):
    monkeypatch.setattr(tiktoken_bootstrap, "_ready", False)
    real_import = importlib.import_module

    def _fail(name, package=None):
        if name == "tiktoken.registry":
            raise ModuleNotFoundError("No module named 'tiktoken'")
        return real_import(name, package)

    monkeypatch.setattr(importlib, "import_module", _fail)

    assert tiktoken_bootstrap.ensure_token_encoding_ready() is False


def test_unseedable_registry_reports_failure(monkeypatch):
    monkeypatch.setattr(tiktoken.registry, "ENCODING_CONSTRUCTORS", None)
    monkeypatch.setattr(tiktoken_bootstrap, "_ready", False)
    real_import = importlib.import_module

    def _fail_plugin(name, package=None):
        if name.startswith("tiktoken_ext"):
            raise ModuleNotFoundError(f"No module named '{name}'")
        return real_import(name, package)

    monkeypatch.setattr(importlib, "import_module", _fail_plugin)

    assert tiktoken_bootstrap.ensure_token_encoding_ready() is False
    assert tiktoken_bootstrap._ready is False
