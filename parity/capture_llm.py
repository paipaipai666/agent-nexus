"""Capture OpenAI/Anthropic wire behavior against a local SSE mock server."""

from __future__ import annotations

import json
import sys
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))

from agentnexus.core.providers.anthropic_provider import AnthropicMessagesProvider  # noqa: E402
from agentnexus.core.providers.openai_provider import OpenAIProvider  # noqa: E402

FIXTURES = Path(__file__).resolve().parent / "fixtures"

OPENAI_SSE = "".join([
    'data: {"id":"c1","object":"chat.completion.chunk","created":0,"model":"m",'
    '"choices":[{"index":0,"delta":{"role":"assistant","content":"Hel"}}]}\n\n',
    'data: {"choices":[{"index":0,"delta":{"content":"lo 1024"}}]}\n\n',
    'data: {"choices":[{"index":0,"delta":{"reasoning_content":"think"}}]}\n\n',
    'data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"call_1",'
    '"type":"function","function":{"name":"file_","arguments":"{\\"pa"}}]}}]}\n\n',
    'data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,'
    '"function":{"name":"read","arguments":"th\\":\\"a\\"}"}}]}}]}\n\n',
    'data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}],'
    '"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,'
    '"prompt_cache_hit_tokens":3,"prompt_cache_miss_tokens":7}}\n\n',
    "data: [DONE]\n\n",
])

ANTHROPIC_SSE = "".join([
    'data: {"type":"message_start","message":{"id":"msg_1","usage":{"input_tokens":11,'
    '"cache_read_input_tokens":2,"cache_creation_input_tokens":4}}}\n\n',
    'data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"plan"}}\n\n',
    'data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":"Hi"}}\n\n',
    'data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":" there"}}\n\n',
    'data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use",'
    '"id":"toolu_1","name":"file_read"}}\n\n',
    'data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta",'
    '"partial_json":"{\\"path\\":"}}\n\n',
    'data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta",'
    '"partial_json":"\\"a\\"}"}}\n\n',
    'data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}\n\n',
])

MESSAGES = [
    {"role": "system", "content": "system rules"},
    {"role": "user", "content": "read a"},
    {"role": "assistant", "content": "calling", "tool_calls": [
        {"id": "call_0", "type": "function",
         "function": {"name": "file_read", "arguments": "{\"path\": \"a\"}"}},
    ]},
    {"role": "tool", "tool_call_id": "call_0", "name": "file_read", "content": "content of a"},
]
TOOLS = [
    {"type": "function", "function": {
        "name": "file_read", "description": "Read a file",
        "parameters": {"type": "object", "properties": {"path": {"type": "string"}},
                       "required": ["path"]},
    }},
]


class Handler(BaseHTTPRequestHandler):
    sse = ""
    recorded: dict = {}

    def do_POST(self):  # noqa: N802
        length = int(self.headers.get("content-length", "0"))
        body = self.rfile.read(length)
        Handler.recorded = {
            "path": self.path,
            "body": json.loads(body),
            "authorization": self.headers.get("authorization"),
            "x_api_key": self.headers.get("x-api-key"),
            "anthropic_version": self.headers.get("anthropic-version"),
        }
        payload = Handler.sse.encode()
        self.send_response(200)
        self.send_header("content-type", "text/event-stream")
        self.send_header("content-length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)
        self.wfile.flush()

    def log_message(self, *_args):
        pass


def serve(sse: str):
    Handler.sse = sse
    server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    thread = threading.Thread(target=server.serve_forever, daemon=True)
    thread.start()
    return server, f"http://127.0.0.1:{server.server_address[1]}"


def capture_openai() -> dict:
    server, base = serve(OPENAI_SSE)
    try:
        result = OpenAIProvider().stream_chat(
            MESSAGES, "model-x", "secret", base + "/v1", temperature=0.2,
            tools=TOOLS, max_tokens=1234, parallel_tool_calls=True,
            stream_options={"include_usage": True}, reasoning_effort="medium",
        )
    finally:
        server.shutdown()
    return {
        "sse": OPENAI_SSE,
        "request": Handler.recorded,
        "response": {
            "text": result.text,
            "tool_calls": result.tool_calls,
            "reasoning_content": result.reasoning_content,
            "usage": result.usage,
            "finish_reason": result.finish_reason,
        },
    }


def capture_anthropic() -> dict:
    server, base = serve(ANTHROPIC_SSE)
    try:
        result = AnthropicMessagesProvider().stream_chat(
            MESSAGES, "claude-x", "secret", base, temperature=0.2,
            tools=TOOLS, max_tokens=1234, reasoning_effort="medium",
        )
    finally:
        server.shutdown()
    return {
        "sse": ANTHROPIC_SSE,
        "request": Handler.recorded,
        "response": {
            "text": result.text,
            "tool_calls": result.tool_calls,
            "reasoning_content": result.reasoning_content,
            "usage": result.usage,
            "finish_reason": result.finish_reason,
        },
    }


def main() -> None:
    FIXTURES.mkdir(parents=True, exist_ok=True)
    data = {
        "messages": MESSAGES,
        "tools": TOOLS,
        "openai": capture_openai(),
        "anthropic": capture_anthropic(),
    }
    (FIXTURES / "llm.json").write_text(
        json.dumps(data, ensure_ascii=False, indent=2), encoding="utf-8")
    print("wrote llm fixture")


if __name__ == "__main__":
    main()
