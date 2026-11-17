"""Populate the tiktoken BPE cache that a frozen build ships so no download happens at runtime."""

from __future__ import annotations

import argparse
import hashlib
import os
import shutil
import tempfile
import urllib.request
from pathlib import Path

ENCODINGS: dict[str, tuple[str, str]] = {
    "cl100k_base": (
        "https://openaipublic.blob.core.windows.net/encodings/cl100k_base.tiktoken",
        "223921b76ee99bde995b7ff738513eef100fb51d18c93597a113bcffe865b2a7",
    ),
}
DEFAULT_DEST = Path("build") / "tiktoken_cache"


def prepare_cache(dest: Path) -> list[Path]:
    """Ensure ``dest`` holds a verified BPE blob for every encoding this project ships."""
    dest.mkdir(parents=True, exist_ok=True)
    blob_paths: list[Path] = []
    for encoding_name, (url, expected_hash) in ENCODINGS.items():
        target = dest / _cache_filename(url)
        if target.is_file() and _sha256(target) == expected_hash:
            print(f"{encoding_name}: already cached at {target}")
            blob_paths.append(target)
            continue
        source = _existing_copy(target.name, expected_hash)
        if source is not None:
            shutil.copyfile(source, target)
            print(f"{encoding_name}: reused {source}")
        else:
            _download(url, expected_hash, target)
            print(f"{encoding_name}: downloaded {url}")
        blob_paths.append(target)
    return blob_paths


def _cache_filename(url: str) -> str:
    """Return the cache name tiktoken derives from a blob URL."""
    return hashlib.sha1(url.encode()).hexdigest()


def _sha256(path: Path) -> str:
    return hashlib.sha256(path.read_bytes()).hexdigest()


def _candidate_dirs() -> list[Path]:
    """Directories tiktoken may already have populated on this machine."""
    directories: list[Path] = []
    for variable in ("TIKTOKEN_CACHE_DIR", "DATA_GYM_CACHE_DIR"):
        value = os.environ.get(variable)
        if value:
            directories.append(Path(value))
    directories.append(Path(tempfile.gettempdir()) / "data-gym-cache")
    return directories


def _existing_copy(filename: str, expected_hash: str) -> Path | None:
    for directory in _candidate_dirs():
        candidate = directory / filename
        if candidate.is_file() and _sha256(candidate) == expected_hash:
            return candidate
    return None


def _download(url: str, expected_hash: str, target: Path) -> None:
    with urllib.request.urlopen(url, timeout=120) as response:
        payload = response.read()
    actual_hash = hashlib.sha256(payload).hexdigest()
    if actual_hash != expected_hash:
        raise SystemExit(f"{url} hashed to {actual_hash}, expected {expected_hash}")
    target.parent.mkdir(parents=True, exist_ok=True)
    target.write_bytes(payload)


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Populate the tiktoken BPE cache shipped by frozen builds.")
    parser.add_argument("--dest", type=Path, default=DEFAULT_DEST, help="cache directory to populate")
    arguments = parser.parse_args(argv)
    for path in prepare_cache(arguments.dest.resolve()):
        print(f"tiktoken cache ready: {path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
