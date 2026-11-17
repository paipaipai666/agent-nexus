"""Drive one real turn against a running AgentNexus server and assert the answer.

Frozen bundles have shipped defects that only appear once a turn runs, so a
packaged build must prove it can finish a turn against a stub provider before it
is published. Point this at a server whose provider already answers, by starting
the build with AGENTNEXUS_LLM_BASE_URL aimed at scripts/stub_chat_completions.py.
"""

from __future__ import annotations

import argparse
import json
import sys
import time
import urllib.error
import urllib.request


def _call(base: str, path: str, payload: dict | None = None, timeout: float = 10.0) -> tuple[int, bytes]:
    data = None if payload is None else json.dumps(payload).encode("utf-8")
    request = urllib.request.Request(
        f"{base}{path}",
        data=data,
        headers={"Content-Type": "application/json"},
        method="GET" if payload is None else "POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            return response.status, response.read()
    except urllib.error.HTTPError as error:
        return error.code, error.read()
    except Exception:
        return None, b""


def wait_for_liveness(base: str, deadline: float) -> None:
    while time.time() < deadline:
        status, _ = _call(base, "/alive", timeout=2.0)
        if status is not None:
            return
        time.sleep(0.5)
    raise SystemExit(f"server at {base} never answered /alive")


def run_turn(base: str, message: str, expected: str, timeout: float) -> None:
    status, body = _call(base, "/api/session", {})
    if status != 200:
        raise SystemExit(f"POST /api/session returned {status}: {body[:400]!r}")
    session_id = json.loads(body)["session_id"]

    status, body = _call(base, "/api/chat", {"session_id": session_id, "content": message}, timeout=timeout)
    if status != 200:
        raise SystemExit(f"POST /api/chat returned {status}: {body[:400]!r}")
    result = json.loads(body)
    answer = result.get("answer") or ""
    if result.get("status") != "finished":
        raise SystemExit(f"turn did not finish: status={result.get('status')!r} answer={answer[:400]!r}")
    if answer.strip() != expected:
        raise SystemExit(f"turn answered {answer[:400]!r}, expected {expected!r}")
    print(f"packaged turn finished with the stubbed answer on run {result.get('run_id')}")


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=18798)
    parser.add_argument("--message", default="你好，做个自我介绍")
    parser.add_argument("--answer", default="冒烟测试回答")
    parser.add_argument("--startup-timeout", type=float, default=120.0)
    parser.add_argument("--turn-timeout", type=float, default=180.0)
    args = parser.parse_args()
    sys.stdout.reconfigure(encoding="utf-8", errors="replace")
    base = f"http://127.0.0.1:{args.port}"
    try:
        wait_for_liveness(base, time.time() + args.startup_timeout)
        run_turn(base, args.message, args.answer, args.turn_timeout)
    except SystemExit as failure:
        print(f"::error::{failure}")
        sys.exit(1)


if __name__ == "__main__":
    main()
