from __future__ import annotations

import json
import socket
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

import pytest

sys.path.insert(0, str(Path(__file__).resolve().parents[2] / "scripts"))

import smoke_turn  # noqa: E402


def _free_port() -> int:
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


class _StubServer:
    def __init__(self, *, answer: str, status: str = "finished") -> None:
        self.answer = answer
        self.status = status
        self.port = _free_port()
        outer = self

        class Handler(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, format, *args):
                return

            def _reply(self, payload: dict) -> None:
                body = json.dumps(payload).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def do_GET(self):
                self._reply({"status": "alive"})

            def do_POST(self):
                length = int(self.headers.get("Content-Length") or 0)
                self.rfile.read(length)
                if self.path == "/api/session":
                    self._reply({"session_id": "sess-1"})
                else:
                    self._reply({"run_id": "run-1", "session_id": "sess-1", "answer": outer.answer, "status": outer.status})

        self._server = ThreadingHTTPServer(("127.0.0.1", self.port), Handler)
        self._thread = threading.Thread(target=self._server.serve_forever, daemon=True)

    def __enter__(self) -> "_StubServer":
        self._thread.start()
        return self

    def __exit__(self, *exc_info) -> None:
        self._server.shutdown()
        self._server.server_close()


def test_call_reports_a_dead_port_as_no_response():
    status, body = smoke_turn._call(f"http://127.0.0.1:{_free_port()}", "/alive", timeout=1.0)
    assert status is None
    assert body == b""


def test_run_turn_accepts_the_stubbed_answer():
    with _StubServer(answer="冒烟测试回答") as server:
        smoke_turn.run_turn(f"http://127.0.0.1:{server.port}", "你好", "冒烟测试回答", timeout=5.0)


def test_run_turn_rejects_a_different_answer():
    with _StubServer(answer="别的回答") as server:
        with pytest.raises(SystemExit) as failure:
            smoke_turn.run_turn(f"http://127.0.0.1:{server.port}", "你好", "冒烟测试回答", timeout=5.0)
    assert "别的回答" in str(failure.value)


def test_run_turn_rejects_an_unfinished_turn():
    with _StubServer(answer="冒烟测试回答", status="failed") as server:
        with pytest.raises(SystemExit) as failure:
            smoke_turn.run_turn(f"http://127.0.0.1:{server.port}", "你好", "冒烟测试回答", timeout=5.0)
    assert "failed" in str(failure.value)
