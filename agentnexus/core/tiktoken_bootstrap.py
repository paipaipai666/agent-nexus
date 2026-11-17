"""Seed tiktoken's encoding registry when bundled plugin packages are not discoverable."""

from __future__ import annotations

import importlib
import os
import sys
from pathlib import Path

_PLUGIN_MODULES = ("tiktoken_ext.openai_public",)
_CACHE_DIR_NAME = "tiktoken_cache"
_ready = False


def ensure_token_encoding_ready() -> bool:
    """Make tiktoken able to construct its encodings, including inside a frozen build.

    A PyInstaller bundle keeps ``tiktoken_ext`` inside the PYZ archive, so the
    ``pkgutil.iter_modules`` discovery in ``tiktoken.registry`` reports no plugins
    and every encoding lookup fails. Importing the plugin module directly and
    copying its constructors into the registry repairs that. The function is
    idempotent, cheap after the first call, and returns ``False`` instead of
    raising when tiktoken cannot be imported at all.
    """
    global _ready
    if _ready:
        return True
    try:
        registry = importlib.import_module("tiktoken.registry")
    except ImportError:
        return False
    _point_cache_at_bundled_blob()
    if not getattr(registry, "ENCODING_CONSTRUCTORS", None):
        _seed_constructors(registry)
    _ready = bool(getattr(registry, "ENCODING_CONSTRUCTORS", None))
    return _ready


def _point_cache_at_bundled_blob() -> None:
    """Let a frozen build read the BPE blob it ships instead of downloading it."""
    if os.environ.get("TIKTOKEN_CACHE_DIR") or os.environ.get("DATA_GYM_CACHE_DIR"):
        return
    meipass = getattr(sys, "_MEIPASS", None)
    if not getattr(sys, "frozen", False) or not meipass:
        return
    cache_dir = Path(meipass) / _CACHE_DIR_NAME
    if cache_dir.is_dir():
        os.environ["TIKTOKEN_CACHE_DIR"] = str(cache_dir)


def _seed_constructors(registry) -> None:
    """Copy plugin constructors into the registry without asking pkgutil to find them."""
    constructors: dict[str, object] = {}
    for module_name in _PLUGIN_MODULES:
        try:
            module = importlib.import_module(module_name)
        except ImportError:
            continue
        for encoding_name, constructor in getattr(module, "ENCODING_CONSTRUCTORS", {}).items():
            constructors.setdefault(encoding_name, constructor)
    if constructors:
        registry.ENCODING_CONSTRUCTORS = constructors
