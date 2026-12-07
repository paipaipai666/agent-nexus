"""Capture file and shell tool behavior from the Python implementation."""

from __future__ import annotations

import json
import os
import re
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

from agentnexus.core import config as config_module  # noqa: E402
from agentnexus.tools import file_ops  # noqa: E402
from agentnexus.tools import shell  # noqa: E402
from agentnexus.tools import workspace as workspace_module  # noqa: E402

FIXTURES = Path(__file__).resolve().parent / "fixtures"


def setup_workspace(root: Path) -> None:
    def write(name: str, content: str) -> None:
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        with open(path, "w", encoding="utf-8", newline="") as handle:
            handle.write(content)

    write("small.txt", "alpha\nbeta\ngamma\ndelta\nepsilon\n")
    write("unicode.txt", "第一行\n\n第三行 空格   \n没有换行结尾")
    write("medium.txt", "".join(f"line {i}\n" for i in range(1, 251)))
    write("large.txt", "".join(f"row {i}\n" for i in range(1, 1201)))
    write("existing.txt", "old\ncontent\n")
    sub = root / "sub"
    sub.mkdir()
    write("sub/a.py", "print('a')\nneedle here\n")
    write("sub/b.txt", "b\nneedle in text\n")
    write("sub/note.md", "# note\n")
    write("src/app.py", "def needle():\n    return 'needle'\n")
    write("docs/readme.md", "nothing to see\n")
    (root / "empty").mkdir()
    (root / "binary.bin").write_bytes(b"\xff\xfe\x00\x01")


MTIME_RE = re.compile(r"\d{4}-\d{2}-\d{2} \d{2}:\d{2}")


def normalize(value, root: Path):
    if isinstance(value, str):
        return MTIME_RE.sub("<MTIME>", value.replace(str(root), "<WS>"))
    if isinstance(value, list):
        return [normalize(item, root) for item in value]
    if isinstance(value, dict):
        return {key: normalize(item, root) for key, item in value.items()}
    return value


def run_case(name: str, call) -> dict:
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp).resolve()
        workspace = root / "workspace"
        home = root / "home"
        workspace.mkdir()
        home.mkdir()
        setup_workspace(workspace)
        previous = {key: os.environ.get(key) for key in os.environ if key.startswith("AGENTNEXUS_")}
        for key in list(os.environ):
            if key.startswith("AGENTNEXUS_"):
                os.environ.pop(key)
        os.environ["AGENTNEXUS_HOME"] = str(home)
        config_module._settings_cache = None
        settings = config_module.get_settings()
        settings.shell_execution_backend = "local_unsafe"
        old_cwd = os.getcwd()
        os.chdir(workspace)
        token = workspace_module.current_workspace.set(str(workspace))
        try:
            result = call(workspace)
            return {"name": name, "result": normalize(result, root)}
        finally:
            workspace_module.current_workspace.reset(token)
            os.chdir(old_cwd)
            for key in list(os.environ):
                if key.startswith("AGENTNEXUS_"):
                    os.environ.pop(key)
            for key, value in previous.items():
                if value is not None:
                    os.environ[key] = value
            config_module._settings_cache = None


def main() -> None:
    cases = [
        ("read_small", lambda ws: file_ops.file_read("small.txt")),
        ("read_offset", lambda ws: file_ops.file_read("small.txt", offset=2, limit=2)),
        ("read_zero_limit", lambda ws: file_ops.file_read("small.txt", offset=0, limit=0)),
        ("read_medium", lambda ws: file_ops.file_read("medium.txt")),
        ("read_large", lambda ws: file_ops.file_read("large.txt")),
        ("read_unicode", lambda ws: file_ops.file_read("unicode.txt")),
        ("read_missing", lambda ws: file_ops.file_read("nope.txt")),
        ("read_directory", lambda ws: file_ops.file_read("sub")),
        ("list_default", lambda ws: file_ops.file_list()),
        ("list_sub", lambda ws: file_ops.file_list("sub")),
        ("list_pattern", lambda ws: file_ops.file_list("sub", pattern="*.py")),
        ("list_empty", lambda ws: file_ops.file_list("empty")),
        ("list_missing", lambda ws: file_ops.file_list("nope")),
        ("list_file", lambda ws: file_ops.file_list("small.txt")),
        ("write_create", lambda ws: file_ops.file_write("new/dir/created.txt", "hello\nworld\n")),
        ("write_overwrite", lambda ws: file_ops.file_write("existing.txt", "new\ncontent\n", mode="overwrite")),
        ("write_append", lambda ws: file_ops.file_write("existing.txt", "tail\n", mode="append")),
        ("write_exists", lambda ws: file_ops.file_write("existing.txt", "x")),
        ("write_missing_append", lambda ws: file_ops.file_write("absent.txt", "x", mode="append")),
        ("write_bad_mode", lambda ws: file_ops.file_write("x.txt", "x", mode="replace")),
        ("write_version_ok", lambda ws: (
            file_ops.file_write("existing.txt", "next\n", mode="overwrite",
                                expected_version=file_ops._fingerprint_file(ws / "existing.txt")))),
        ("write_version_conflict", lambda ws: file_ops.file_write(
            "existing.txt", "next\n", mode="overwrite", expected_version="deadbeef")),
        ("grep_basic", lambda ws: __import__("agentnexus.tools.grep_search", fromlist=["grep_search"]).grep_search("needle")),
        ("grep_glob", lambda ws: __import__("agentnexus.tools.grep_search", fromlist=["grep_search"]).grep_search("needle", glob="*.py")),
        ("grep_regex", lambda ws: __import__("agentnexus.tools.grep_search", fromlist=["grep_search"]).grep_search("needle\\s+here", literal=False)),
        ("grep_short", lambda ws: __import__("agentnexus.tools.grep_search", fromlist=["grep_search"]).grep_search("a")),
        ("grep_missing", lambda ws: __import__("agentnexus.tools.grep_search", fromlist=["grep_search"]).grep_search("zzzz")),
        ("grep_bad_path", lambda ws: __import__("agentnexus.tools.grep_search", fromlist=["grep_search"]).grep_search("needle", path="nope")),
        ("shell_echo", lambda ws: shell.shell_exec("echo hello")),
        ("shell_exit", lambda ws: shell.shell_exec("exit /b 3" if sys.platform == "win32" else "exit 3")),
        ("shell_stderr", lambda ws: shell.shell_exec("echo oops 1>&2")),
        ("shell_blocked", lambda ws: shell.shell_exec("shutdown -h now")),
    ]
    rows = [run_case(name, call) for name, call in cases]
    text = json.dumps(rows, ensure_ascii=False, indent=2)
    FIXTURES.mkdir(parents=True, exist_ok=True)
    (FIXTURES / "tools.json").write_text(text, encoding="utf-8")
    print("wrote", len(rows), "tool cases")


if __name__ == "__main__":
    main()




