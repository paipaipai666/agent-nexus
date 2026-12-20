import argparse
import json
import os
import socket
import sqlite3
import subprocess
import tempfile
import threading
import time
from contextlib import closing
from datetime import datetime
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.request import urlopen

import psutil
from playwright.sync_api import Error as PlaywrightError
from playwright.sync_api import sync_playwright
from prepare import LOG, WORK


class Model(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def do_GET(self):
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(
            b'{"object":"list","data":[{"id":"bench-model","object":"model"}]}'
        )

    def do_POST(self):
        payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if not payload.get("stream"):
            self.send_error(400, "Streaming required")
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        ticks = []
        self.server.calls.append(ticks)
        start = time.perf_counter()
        for n in range(101):
            time.sleep(max(0, start + n * 0.04 - time.perf_counter()))
            delta = (
                {
                    "content": f"benchpart{n:03d} 这是固定的输出片段。\n"
                    + ("ENDREPLY" if n == 99 else "")
                }
                if n < 100
                else {}
            )
            if n == 0:
                delta["role"] = "assistant"
            data = {
                "id": "fixed",
                "object": "chat.completion.chunk",
                "model": "bench-model",
                "created": 1,
                "choices": [
                    {
                        "index": 0,
                        "delta": delta,
                        "finish_reason": "stop" if n == 100 else None,
                    }
                ],
            }
            self.wfile.write(
                b"data: " + json.dumps(data, ensure_ascii=False).encode() + b"\n\n"
            )
            ticks.append(round(1000 * (time.perf_counter() - start), 2))
        self.wfile.write(b"data: [DONE]\n\n")


def reserve():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def alive(port):
    try:
        with urlopen(f"http://127.0.0.1:{port}/alive", timeout=0.4) as response:
            return response.status == 200
    except OSError:
        return False


def seed(home, project, count=200, *, empty=False):
    path = home / "memory.db"
    assert path.is_file()
    records = []
    for n in range(count):
        role = "assistant" if n % 2 else "user"
        text = f"HISTROW{n:03d} " + (
            "请解释如何检查应用资源占用，并提供一个示例。"
            if n % 2 == 0
            else '**检查结果**\n\n每次采样之前确认进程树和窗口状态，按阶段汇总资源开销。\n\n- 记录内存与处理器时间\n- 检查进程是否退出\n\n```go\nfmt.Println("sample")\n```'
        )
        records.append(("bench-history", role, text, 1700000000 + n))
    with closing(sqlite3.connect(path)) as db, db:
        stored = os.path.normcase(str(project.resolve()))
        if not empty:
            stored = db.execute(
                "SELECT workspace_path FROM conversation_sessions LIMIT 1"
            ).fetchone()[0]
            assert Path(stored).samefile(project)
        db.execute(
            "INSERT INTO conversation_sessions(session_id,workspace_path,preview) VALUES(?,?,?)",
            ("bench-history", stored, "history"),
        )
        db.executemany(
            "INSERT INTO conversation_messages(session_id,role,content,ts) VALUES(?,?,?,?)",
            records,
        )


class Tree:
    def __init__(self, pid):
        self.root = psutil.Process(pid)
        self.known = {pid: self.root}
        self.phase = "startup"
        self.rows = []
        self.stop = threading.Event()
        self.thread = threading.Thread(target=self.watch, daemon=True)
        self.thread.start()

    def watch(self):
        while not self.stop.is_set():
            try:
                for child in self.root.children(recursive=True):
                    self.known[child.pid] = child
            except psutil.NoSuchProcess:
                pass
            values = {}
            phase = self.phase
            now = time.perf_counter()
            for pid, p in self.known.copy().items():
                try:
                    if not p.is_running():
                        continue
                    cpu = p.cpu_times()
                    try:
                        mem = p.memory_full_info()
                    except psutil.AccessDenied:
                        mem = p.memory_info()
                    values[pid] = [
                        p.name(),
                        cpu.user + cpu.system,
                        mem.rss,
                        mem.private,
                        getattr(mem, "uss", None),
                    ]
                except psutil.NoSuchProcess:
                    pass
                except psutil.AccessDenied:
                    values[pid] = ["denied", 0, 0, 0, None]
            self.rows.append([phase, now, values])
            self.stop.wait(max(0.02, 0.25 - (time.perf_counter() - now)))

    def finish(self):
        self.stop.set()
        self.thread.join()
        return [p for p in self.known.values() if p.is_running()]


def attach(chromium, debug, app):
    url = f"http://127.0.0.1:{debug}"
    for _ in range(100):
        assert app.poll() is None, "app exited early"
        try:
            with urlopen(url + "/json/list", timeout=0.4) as response:
                if any(t["type"] == "page" for t in json.load(response)):
                    break
        except OSError:
            pass
        time.sleep(0.1)
    browser = chromium.connect_over_cdp(url, timeout=8000)
    context = browser.contexts[0]
    page = (
        context.pages[0]
        if context.pages
        else context.wait_for_event("page", timeout=6000)
    )
    page.set_default_timeout(12000)
    page.wait_for_function("window.desktopBench?.ready > 0")
    return browser, page


def run(chromium, server, home, shell, kind, row, electron_app=WORK, *, workload=None):
    project = home / "project"
    project.mkdir(exist_ok=True)
    (home / "workspace.json").write_text(
        json.dumps({"projects": [str(project)], "lastProject": str(project)})
    )
    debug = reserve()
    flag = f"--remote-debugging-port={debug}"
    env = dict(
        os.environ,
        AGENTNEXUS_MYGO_PROFILE=str(home),
        AGENTNEXUS_HOME=str(home),
        AGENTNEXUS_BACKEND_BINARY=str(WORK / "agentnexus.exe"),
        AGENTNEXUS_BACKEND_PORT="18765",
        AGENTNEXUS_LLM_API_KEY="local-test-only",
        AGENTNEXUS_LLM_MODEL_ID="bench-model",
        AGENTNEXUS_LLM_BASE_URL=f"http://127.0.0.1:{server.server_port}/v1",
    )
    for name in ["ELECTRON_RUN_AS_NODE", "VITE_DEV_SERVER_URL"]:
        env.pop(name, None)
    if shell == "mygo":
        cmd = [WORK / "mygo-desktop.exe"]
        env.update(
            WEBVIEW2_USER_DATA_FOLDER=str(home / "webview"),
            WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS=flag,
        )
    else:
        assert not alive(18765), "Electron default backend port in use"
        cmd = [
            WORK / "electron/electron.exe",
            flag,
            f"--user-data-dir={home}",
            electron_app,
        ]
    server.calls = []
    page = browser = port = None
    row.update(shell=shell, kind=kind, started=datetime.now().astimezone().isoformat())
    epoch = time.time_ns() / 1e6
    app = subprocess.Popen(
        cmd, cwd=WORK, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL
    )
    tree = Tree(app.pid)
    try:
        time.sleep(2.5)
        browser, page = attach(chromium, debug, app)
        info = page.evaluate("""() => ({nav:desktopBench.navigation, mounted:desktopBench.mounted, ready:desktopBench.ready,
          dimensions:[innerWidth,innerHeight,devicePixelRatio], ua:navigator.userAgent, visible:document.visibilityState,
          fcp:performance.getEntriesByName('first-contentful-paint')[0]?.startTime})""")
        row.update(
            info=info,
            navigation_ms=info["nav"] - epoch,
            ready_ms=info["nav"] + info["ready"] - epoch,
            mounted_ms=info["nav"] + info["mounted"] - epoch,
        )
        assert info["visible"] == "visible" and row["ready_ms"] > 0
        port = page.evaluate(
            "async () => (await window.electronAPI.getBackendStatus()).port"
        )
        assert alive(port)
        if kind == "warm":
            session = page.context.new_cdp_session(page)
            session.send(
                "Emulation.setDeviceMetricsOverride",
                {
                    "width": 1260,
                    "height": 780,
                    "deviceScaleFactor": 1.5,
                    "mobile": False,
                },
            )
            row["viewport"] = page.evaluate(
                "[innerWidth, innerHeight, devicePixelRatio]"
            )
            assert row["viewport"] == [1260, 780, 1.5]
            page.wait_for_timeout(600)
            if workload is not None:
                workload(page, session, tree, home, project, server, row)
            else:
                history_workload(page, tree, home, project, server, row)
        row["hidden"] = page.evaluate("desktopBench.hidden")
        tree.phase = "close"
        before = time.perf_counter()
        page.evaluate("() => {setTimeout(() => window.electronAPI.close(), 200)}")
        browser.close()
        browser = None
        row["exit"] = app.wait(timeout=12)
        root_exit = time.perf_counter()
        row["exit_ms"] = 1000 * (root_exit - before) - 200
        row["after"] = {}
        for threshold in [1, 2, 5, 10]:
            time.sleep(max(0, root_exit + threshold - time.perf_counter()))
            live = {}
            for p in tree.known.copy().values():
                try:
                    if p.is_running():
                        live[p.pid] = p.name()
                except psutil.NoSuchProcess:
                    pass
            row["after"][threshold] = live
            if not live:
                break
        row["alive_after"] = alive(port)
    except Exception:
        if page and not page.is_closed():
            try:
                row["diagnostic"] = page.evaluate("document.body.innerText.slice(-400)")
            except PlaywrightError as exc:
                row["diagnostic"] = type(exc).__name__
        raise
    finally:
        if app.poll() is None and page and not page.is_closed():
            try:
                page.evaluate("() => {setTimeout(() => window.electronAPI.close(), 0)}")
                app.wait(timeout=7)
            except (PlaywrightError, subprocess.TimeoutExpired) as exc:
                row["close_error"] = type(exc).__name__
        remaining = tree.finish()
        row["remaining"] = [p.pid for p in remaining]
        row["resources"] = tree.rows
        for p in remaining:
            try:
                if p.is_running():
                    p.kill()
            except psutil.NoSuchProcess:
                pass
        if browser:
            browser.close()
    assert not row["alive_after"] and row["exit"] == 0
    assert not any(r[1] == "hidden" for r in row["hidden"])


def history_workload(
    page,
    tree,
    home,
    project,
    server,
    row,
    *,
    snapshot=None,
    count=200,
    skip_stream=False,
):
    tree.phase = "idle"
    page.wait_for_timeout(5500)
    if snapshot:
        snapshot("idle")
    if not skip_stream:
        tree.phase = "input"
        page.get_by_role("textbox", name="消息输入").fill(
            "请按约定返回基准测试固定文本。"
        )
        page.wait_for_function(
            "!document.querySelector('button[aria-label=\"发送消息\"]')?.disabled"
        )
        tree.phase = "stream"
        row["stream"] = page.evaluate("desktopBench.stream()")
        row["chunks"] = server.calls
        assert len(server.calls) == 1 and len(server.calls[0]) == 101
        assert (
            row["stream"]["changes"][-1][1] == 100 and len(row["stream"]["changes"]) > 1
        )
        if snapshot:
            snapshot("stream")
    tree.phase = "seed"
    seed(home, project, count, empty=skip_stream)
    tree.phase = "history"
    row["history"] = page.evaluate("count => desktopBench.history(count)", count)
    tree.phase = "settle"
    page.wait_for_timeout(750)
    if snapshot:
        snapshot("loaded")
    tree.phase = "scroll"
    row["scroll"] = page.evaluate("desktopBench.scroll()")
    if snapshot:
        tree.phase = "inspect"
        snapshot("scroll")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("name")
    parser.add_argument("--pairs", type=int, default=1)
    parser.add_argument("--offset", type=int, default=0)
    args = parser.parse_args()
    with (
        (LOG / (args.name + ".jsonl")).open("x", encoding="utf8") as output,
        sync_playwright() as pw,
        ThreadingHTTPServer(("127.0.0.1", 0), Model) as server,
    ):
        threading.Thread(target=server.serve_forever, daemon=True).start()
        for n in range(args.offset, args.offset + args.pairs):
            order = ["electron", "mygo"][:: 1 if n % 2 == 0 else -1]
            with tempfile.TemporaryDirectory(
                prefix="agentnexus-bench-", ignore_cleanup_errors=True
            ) as temp:
                for kind in ["fresh", "warm"]:
                    for shell in order if kind == "fresh" else order[::-1]:
                        home = Path(temp) / shell
                        home.mkdir(exist_ok=True)
                        row = {"pair": n + 1}
                        print(n + 1, kind, shell, flush=True)
                        try:
                            run(pw.chromium, server, home, shell, kind, row)
                            row["ok"] = True
                        except Exception as error:
                            server.shutdown()
                            row.update(ok=False, error=str(error)[:500])
                            raise
                        finally:
                            output.write(json.dumps(row, ensure_ascii=False) + "\n")
                            output.flush()
                            print(
                                {
                                    k: row.get(k)
                                    for k in ["ready_ms", "exit_ms", "after", "ok"]
                                },
                                flush=True,
                            )
        server.shutdown()


if __name__ == "__main__":
    main()
