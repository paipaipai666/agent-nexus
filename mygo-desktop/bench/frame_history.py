import argparse
import json
import shutil
import tempfile
import threading
from http.server import ThreadingHTTPServer
from pathlib import Path

import run
from frames import LOG, REFERENCE
from playwright.sync_api import sync_playwright
from prepare import BUILD, HERE, digest
from report import summarize


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("batch")
    parser.add_argument("variants", nargs="+", choices=["baseline", "candidate"])
    args = parser.parse_args()
    with (
        (LOG / (args.batch + ".jsonl")).open("x", encoding="utf8") as out,
        sync_playwright() as pw,
        ThreadingHTTPServer(("127.0.0.1", 0), run.Model) as server,
    ):
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            for number, variant in enumerate(args.variants, 1):
                with tempfile.TemporaryDirectory(
                    prefix="agentnexus-history-", ignore_cleanup_errors=True
                ) as folder:
                    home = Path(folder) / "profile"
                    home.mkdir()
                    source = BUILD if variant == "candidate" else REFERENCE
                    run.WORK = Path(folder) / "app"
                    shutil.copytree(source / "web", run.WORK / "web")
                    for file in ("mygo-desktop.exe", "agentnexus.exe"):
                        shutil.copy2(source / file, run.WORK / file)
                    index = run.WORK / "web/index.html"
                    probe = (HERE / "probe.js").read_text(encoding="utf8")
                    html = index.read_text(encoding="utf8")
                    assert html.count("<head>") == 1
                    index.write_text(
                        html.replace("<head>", f"<head><script>{probe}</script>"),
                        encoding="utf8",
                    )
                    files = {
                        f.name: digest(f) for f in run.WORK.rglob("*") if f.is_file()
                    }
                    for kind in ["fresh", "warm"]:
                        print(number, variant, kind, flush=True)
                        row = {
                            "pair": (number + 1) // 2,
                            "number": number,
                            "files": files,
                            "variant": variant,
                            "script": digest(Path(__file__)),
                        }
                        try:
                            run.run(pw.chromium, server, home, "mygo", kind, row)
                            row["ok"] = True
                        except Exception as exc:
                            row.update(ok=False, error=str(exc)[:500])
                            raise
                        finally:
                            out.write(json.dumps(row, ensure_ascii=False) + "\n")
                            out.flush()
                        m = summarize(json.loads(json.dumps(row)))
                        print(
                            {
                                k: round(m[k], 2)
                                for k in [
                                    "ready_ms",
                                    "stream_first_ms",
                                    "stream_gap_ms",
                                    "stream_max_ms",
                                    "history_ms",
                                    "scroll_uss",
                                    "scroll_cpu",
                                    "scroll_fps",
                                ]
                                if k in m
                            },
                            flush=True,
                        )
        finally:
            server.shutdown()


if __name__ == "__main__":
    main()
