"""Minimal OpenAI-compatible completions stub for packaged-build smoke tests.

The frozen bundle must be able to run a whole turn without a real provider, so
this server answers any chat completion with a fixed sentence and reports the
model list. It exists so a CI job can prove the packaged binary can finish a
turn, which is where a frozen-build-only defect would otherwise hide.
"""

from __future__ import annotations

import argparse
import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ANSWER = "冒烟测试回答"


class _Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, format: str, *args) -> None:
        return

    def _send_json(self, payload: dict, status: int = 200) -> None:
        body = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self) -> None:
        if self.path.rstrip("/").endswith("/models"):
            self._send_json({"object": "list", "data": [{"id": "stub-model", "object": "model", "owned_by": "stub"}]})
            return
        self._send_json({"error": {"message": f"unsupported path {self.path}"}}, status=404)

    def do_POST(self) -> None:
        length = int(self.headers.get("Content-Length") or 0)
        raw = self.rfile.read(length) if length else b"{}"
        try:
            request = json.loads(raw)
        except json.JSONDecodeError:
            request = {}
        if request.get("stream"):
            self._send_stream()
            return
        self._send_json({
            "id": "stub-completion",
            "object": "chat.completion",
            "created": int(time.time()),
            "model": request.get("model", "stub-model"),
            "choices": [{
                "index": 0,
                "message": {"role": "assistant", "content": ANSWER},
                "finish_reason": "stop",
            }],
            "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
        })

    def _send_stream(self) -> None:
        chunks = [
            {"id": "stub-completion", "object": "chat.completion.chunk", "created": int(time.time()), "model": "stub-model",
             "choices": [{"index": 0, "delta": {"role": "assistant", "content": ANSWER}, "finish_reason": None}]},
            {"id": "stub-completion", "object": "chat.completion.chunk", "created": int(time.time()), "model": "stub-model",
             "choices": [{"index": 0, "delta": {}, "finish_reason": "stop"}],
             "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}},
        ]
        body = "".join(f"data: {json.dumps(chunk)}\n\n" for chunk in chunks) + "data: [DONE]\n\n"
        encoded = body.encode("utf-8")
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Cache-Control", "no-cache")
        self.send_header("Content-Length", str(len(encoded)))
        self.end_headers()
        self.wfile.write(encoded)


def serve(port: int) -> None:
    server = ThreadingHTTPServer(("127.0.0.1", port), _Handler)
    print(f"stub completions on http://127.0.0.1:{port}/v1", flush=True)
    server.serve_forever()


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=18801)
    serve(parser.parse_args().port)


if __name__ == "__main__":
    main()
