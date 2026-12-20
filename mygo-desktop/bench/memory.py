import argparse
import json
import re
import shutil
import tempfile
import threading
from http.server import ThreadingHTTPServer
from pathlib import Path

import psutil
import run
from playwright.sync_api import sync_playwright
from prepare import BUILD, HERE, ROOT, digest
from report import resource_metrics
from stream import configure as configure_stream

LOG = ROOT / "log/2026-12-20-desktop-memory"
REFERENCE = BUILD / "memory-reference"


def snapshot(page, session, tree):
    roles = {}
    memory = {}
    for pid, process in tree.known.copy().items():
        try:
            name = process.name()
            if name == "msedgewebview2.exe":
                name = next(
                    (
                        arg.split("=", 1)[1]
                        for arg in process.cmdline()
                        if arg.startswith("--type=")
                    ),
                    "browser",
                )
            roles[pid] = name
            memory[name] = memory.get(name, 0) + process.memory_full_info().uss
        except psutil.NoSuchProcess:
            continue
    return {
        "roles": roles,
        "uss": memory,
        "heap": session.send("Runtime.getHeapUsage"),
        "dom": session.send("Memory.getDOMCounters"),
        "live": page.evaluate("""() => {
        const chat = document.querySelector('[data-testid="chat-scroll"]')
        return {elements:document.querySelectorAll('*').length,chat:chat?.querySelectorAll('*').length,
          height:chat?.scrollHeight,pre:chat?.querySelectorAll('pre').length,svg:chat?.querySelectorAll('svg').length}
    }"""),
    }


def profile(page, session, tree, home, project, server, row):
    row["snapshots"] = {}

    def take(name):
        s = snapshot(page, session, tree)
        row["snapshots"][name] = s
        print(
            name,
            "total/renderer/GPU/heap MiB",
            *[
                round(v / 2**20, 1)
                for v in (
                    sum(s["uss"].values()),
                    s["uss"].get("renderer", 0),
                    s["uss"].get("gpu-process", 0),
                    s["heap"]["usedSize"],
                )
            ],
            s["live"],
            s["dom"]["nodes"],
            flush=True,
        )

    if row["variant"] == "direct":
        page.evaluate(
            """async workspace => {
          const response = await fetch('/api/session', {method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({workspace})})
          if (!response.ok) throw Error(`Session init failed ${response.status}`)
          const {session_id} = await response.json()
          location.hash = '#/chat/' + encodeURIComponent(session_id)
        }""",
            str(project),
        )
        page.wait_for_timeout(500)
    run.history_workload(
        page,
        tree,
        home,
        project,
        server,
        row,
        snapshot=take,
        count=row["count"],
        skip_stream=row["variant"] == "direct",
    )
    session.send("HeapProfiler.collectGarbage")
    page.wait_for_timeout(500)
    take("gc")


def prepare(variant, folder):
    source = BUILD if variant == "candidate" else REFERENCE
    shutil.copytree(source / "web", folder / "web")
    for name in ["agentnexus.exe", "mygo-desktop.exe"]:
        shutil.copy2(source / name, folder / name)
    if variant in ("beam", "entrance", "flat"):
        configure_stream(folder, variant, {})
    if variant in ("css", "css-text"):
        configure_stream(folder, "beam", {})
    if variant in ("plain", "stream-text", "history-text", "css-text"):
        (js,) = (folder / "web/assets").glob("*.js")
        pattern = r'(className:"markdown-body",children:)(\w+\.jsx\(\w+,\{remarkPlugins:\[\w+\],children:(\w+\(\w+\.content\))\}\))'
        condition = {
            "css-text": r'\3.includes("benchpart")',
            "plain": "true",
            "stream-text": r'\3.includes("benchpart")',
            "history-text": r'\3.includes("HISTROW")',
        }[variant]
        code, n = re.subn(
            pattern, r"\1" + condition + r"?\3:\2", js.read_text(encoding="utf8")
        )
        assert n == 1, n
        js.write_text(code, encoding="utf8", newline="\n")
    index = folder / "web/index.html"
    html = index.read_text(encoding="utf8")
    assert html.count("<head>") == 1
    if variant in ("css", "css-text"):
        html = html.replace(
            "</head>",
            """<style>
        [data-beam]:has([data-attachment-drop] button[aria-label="停止任务"])::after {
          content:'';position:absolute;inset:0;border:1px solid var(--accent);border-radius:var(--radius-xl);
          pointer-events:none;animation:tool-dot-pulse 2s ease-in-out infinite;
        }</style></head>""",
        )
    probe = (HERE / "probe.js").read_text(encoding="utf8")
    index.write_text(
        html.replace("<head>", f"<head><script>{probe}</script>"), encoding="utf8"
    )
    return {f.name: digest(f) for f in folder.rglob("*") if f.is_file()}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("batch")
    parser.add_argument(
        "variants",
        nargs="+",
        choices=(
            "baseline",
            "candidate",
            "direct",
            "short",
            "plain",
            "beam",
            "stream-text",
            "css",
            "css-text",
            "history-text",
            "entrance",
            "flat",
        ),
    )
    parser.add_argument("--profile", action="store_true")
    parser.add_argument("--gate", action="store_true")
    args = parser.parse_args()
    if not args.profile and set(args.variants) - {"baseline", "candidate"}:
        parser.error("diagnostic variants require --profile")
    LOG.mkdir(parents=True, exist_ok=True)
    failed = []
    script = digest(Path(__file__))
    with (
        (LOG / (args.batch + ".jsonl")).open("x", encoding="utf8") as out,
        sync_playwright() as pw,
        ThreadingHTTPServer(("127.0.0.1", 0), run.Model) as server,
    ):
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            for number, variant in enumerate(args.variants, 1):
                with tempfile.TemporaryDirectory(
                    prefix="agentnexus-memory-", ignore_cleanup_errors=True
                ) as folder:
                    home = Path(folder) / "profile"
                    home.mkdir()
                    run.WORK = Path(folder) / "app"
                    files = prepare(variant, run.WORK)
                    for kind in ["warm"] if args.profile else ["fresh", "warm"]:
                        print(number, variant, kind, flush=True)
                        row = {
                            "number": number,
                            "variant": variant,
                            "files": files,
                            "script": script,
                            "profile": args.profile,
                            "count": 50 if variant == "short" else 200,
                        }
                        try:
                            run.run(
                                pw.chromium,
                                server,
                                home,
                                "mygo",
                                kind,
                                row,
                                workload=profile if args.profile else None,
                            )
                            assert not row["remaining"]
                            row["ok"] = True
                        except Exception as exc:
                            row.pop("diagnostic", None)
                            row.update(ok=False, error=type(exc).__name__)
                            raise
                        finally:
                            out.write(json.dumps(row, ensure_ascii=False) + "\n")
                            out.flush()
                        if kind == "warm":
                            m = resource_metrics(row["resources"], "scroll")
                            print(
                                "history ms, scroll USS MiB, CPU %",
                                row["history"]["elapsed"],
                                round(m["scroll_uss"], 2),
                                round(m["scroll_cpu"], 2),
                                flush=True,
                            )
                            if m["scroll_uss"] > 230 and (
                                "candidate" not in args.variants
                                or variant == "candidate"
                            ):
                                failed.append(number)
        finally:
            server.shutdown()
    if args.gate and failed:
        raise SystemExit(f"Scroll USS above 230 MiB in runs {failed}")


if __name__ == "__main__":
    main()
