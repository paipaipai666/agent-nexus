"""Build-time cache preparation for the BPE blobs a frozen bundle ships."""

from __future__ import annotations

import hashlib
import importlib.util
from pathlib import Path

import pytest

SCRIPT = Path(__file__).resolve().parents[2] / "scripts" / "prepare_tiktoken_cache.py"


def _load_module():
    spec = importlib.util.spec_from_file_location("prepare_tiktoken_cache_under_test", SCRIPT)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


@pytest.fixture
def cache_script(monkeypatch):
    module = _load_module()
    payload = b"fake-bpe-blob"
    url = "https://example.invalid/cl100k_base.tiktoken"
    monkeypatch.setattr(module, "ENCODINGS", {"cl100k_base": (url, hashlib.sha256(payload).hexdigest())})
    return module, url, payload


def test_reuses_a_verified_blob_from_an_existing_cache(cache_script, monkeypatch, tmp_path):
    module, url, payload = cache_script
    populated = tmp_path / "existing-cache"
    populated.mkdir()
    (populated / module._cache_filename(url)).write_bytes(payload)
    monkeypatch.setenv("TIKTOKEN_CACHE_DIR", str(populated))
    monkeypatch.setenv("DATA_GYM_CACHE_DIR", str(tmp_path / "unused"))
    monkeypatch.setattr(module.urllib.request, "urlopen", lambda *args, **kwargs: pytest.fail("downloaded"))

    dest = tmp_path / "dest"
    written = module.prepare_cache(dest)

    assert written == [dest / module._cache_filename(url)]
    assert written[0].read_bytes() == payload


def test_downloads_when_no_verified_copy_exists(cache_script, monkeypatch, tmp_path):
    module, url, payload = cache_script
    monkeypatch.setenv("TIKTOKEN_CACHE_DIR", str(tmp_path / "missing"))
    monkeypatch.setenv("DATA_GYM_CACHE_DIR", str(tmp_path / "also-missing"))

    class _Response:
        def __enter__(self):
            return self

        def __exit__(self, *exc_info):
            return False

        def read(self):
            return payload

    requested: list[str] = []

    def _urlopen(target, timeout=None):
        requested.append(target)
        return _Response()

    monkeypatch.setattr(module.urllib.request, "urlopen", _urlopen)

    dest = tmp_path / "dest"
    written = module.prepare_cache(dest)

    assert requested == [url]
    assert written == [dest / module._cache_filename(url)]
    assert written[0].read_bytes() == payload


def test_rejects_a_blob_that_does_not_match_the_recorded_hash(cache_script, monkeypatch, tmp_path):
    module, url, _payload = cache_script
    stale = tmp_path / "stale-cache"
    stale.mkdir()
    (stale / module._cache_filename(url)).write_bytes(b"truncated")
    monkeypatch.setenv("TIKTOKEN_CACHE_DIR", str(stale))
    monkeypatch.setenv("DATA_GYM_CACHE_DIR", str(tmp_path / "unused"))

    class _Response:
        def __enter__(self):
            return self

        def __exit__(self, *exc_info):
            return False

        def read(self):
            return b"corrupted"

    monkeypatch.setattr(module.urllib.request, "urlopen", lambda *args, **kwargs: _Response())

    with pytest.raises(SystemExit):
        module.prepare_cache(tmp_path / "dest")


def test_recorded_blob_matches_the_installed_tiktoken_plugin():
    import tiktoken_ext.openai_public as plugin

    module = _load_module()
    url, expected_hash = module.ENCODINGS["cl100k_base"]
    constants = plugin.cl100k_base.__code__.co_consts

    assert url in constants
    assert expected_hash in constants
