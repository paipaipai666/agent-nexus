import argparse
import json
import re
import shutil
import tempfile
import threading
from datetime import datetime
from http.server import ThreadingHTTPServer
from pathlib import Path

from control import Control, trial
from prepare import BUILD, HERE, ROOT, WORK, digest
from report import stream_metrics

EVIDENCE = ROOT / "log/2026-12-18-desktop-benchmark/stream"
CSS = {
    "corners": '[data-testid="chat-scroll"] [class*="rounded-br-"]{border-bottom-right-radius:18px!important}',
    "no-bubble": '[data-testid="chat-scroll"] [class*="rounded-br-"]{background:transparent!important}',
    "no-svg": "svg{visibility:hidden!important}",
    "no-bloom": "[data-beam]:has([data-attachment-drop]) [data-beam-bloom]{display:none!important}",
    "no-inner": "[data-beam]:has([data-attachment-drop])::before{display:none!important}",
    "no-stroke": "[data-beam]:has([data-attachment-drop])::after{display:none!important}",
    "no-masks": "[data-beam]:has([data-attachment-drop])::before,[data-beam]:has([data-attachment-drop])::after,[data-beam]:has([data-attachment-drop]) [data-beam-bloom]{mask:none!important}",
    "filters": "* ,*::before,*::after{filter:none!important;backdrop-filter:none!important}",
    "flat": "*,*::before,*::after{filter:none!important;backdrop-filter:none!important;animation:none!important;transition:none!important;box-shadow:none!important;mask:none!important}",
    "beam-css": "[data-beam]:has([data-attachment-drop])::before,[data-beam]:has([data-attachment-drop])::after,[data-beam]:has([data-attachment-drop]) [data-beam-bloom]{display:none!important}",
}
PATCH = {
    "pulse": (
        r'size:"md"(?=,theme:\w+,active:\w+&&!\w+,strength:\.85,borderRadius:12)',
        'size:"pulse-inner"',
    ),
    "line": (
        r'size:"md"(?=,theme:\w+,active:\w+&&!\w+,strength:\.85,borderRadius:12)',
        'size:"line"',
    ),
    "beam": (
        r"active:\w+&&!\w+,strength:\.85,borderRadius:12",
        "active:false,strength:.85,borderRadius:12",
    ),
    "translate": (
        r"opacity:0,x:(\w+),scale:\.97\},\{opacity:1,x:0,scale:1,duration:\.3,",
        r"opacity:0,x:\1},{opacity:1,x:0,duration:.3,",
    ),
    "fade": (
        r"opacity:0,x:\w+,scale:\.97\},\{opacity:1,x:0,scale:1,duration:\.3,",
        "opacity:0},{opacity:1,duration:.3,",
    ),
    "entrance": (
        r'(function \w+\(\w+,\w+\)\{)(?=const \w+=\w+==="user"\?20:-20;)',
        r"\1return;",
    ),
}


def configure(check, variant, row):
    web = check / "web"
    (js,) = (web / "assets").glob("*.js")
    index = web / "index.html"
    html = index.read_text(encoding="utf8")
    if variant.startswith("pulse+"):
        code, n = re.subn(*PATCH["pulse"], js.read_text(encoding="utf8"))
        assert n == 1
        js.write_text(code, encoding="utf8", newline="\n")
        variant = variant.removeprefix("pulse+")
    if variant in PATCH:
        code, n = re.subn(*PATCH[variant], js.read_text(encoding="utf8"))
        assert n == 1, (variant, n)
        js.write_text(code, encoding="utf8", newline="\n")
    elif variant in CSS:
        html = html.replace("</head>", "<style>" + CSS[variant] + "</style></head>")
    elif variant == "candidate":
        original = BUILD / "web"
        shutil.rmtree(web / "assets")
        shutil.copytree(original / "assets", web / "assets")
        updated = (original / "index.html").read_text(encoding="utf8")
        for extension in ["js", "css"]:
            pattern = r"/assets/index-[\w-]+\." + extension
            (path,) = re.findall(pattern, updated)
            html, count = re.subn(pattern, path, html)
            assert count == 1
    elif variant != "baseline":
        raise ValueError(variant)
    index.write_text(html, encoding="utf8")
    row["files"] = {
        f.name: digest(f)
        for f in [
            check / "mygo-desktop.exe",
            check / "agentnexus.exe",
            *sorted((web / "assets").glob("*")),
        ]
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("name")
    parser.add_argument("variants", nargs="+")
    parser.add_argument("--full", action="store_true")
    parser.add_argument("--gate", action="store_true")
    args = parser.parse_args()
    EVIDENCE.mkdir(exist_ok=True, parents=True)
    manifest = json.loads((EVIDENCE.parent / "manifest.json").read_text())["sha256"]
    for f in [
        WORK / "agentnexus.exe",
        WORK / "mygo-desktop.exe",
        WORK / "web/index.html",
        *(WORK / "web/assets").glob("*"),
    ]:
        assert digest(f) == manifest[str(f.relative_to(ROOT))], (
            "Baseline changed: " + str(f)
        )
    if "candidate" in args.variants:
        (before,) = (WORK / "web/assets").glob("*.js")
        (after,) = (BUILD / "web/assets").glob("*.js")
        if digest(before) == digest(after):
            raise SystemExit(
                "Identical builds. Run prepare.py --stream-baseline first."
            )
    failed = []
    script_digest = digest(HERE / "stream.py")
    with (
        (EVIDENCE / (args.name + ".jsonl")).open("x", encoding="utf8") as output,
        ThreadingHTTPServer(("127.0.0.1", 0), Control) as server,
    ):
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            for number, variant in enumerate(args.variants, 1):
                print(
                    datetime.now().astimezone().isoformat(timespec="seconds"),
                    number,
                    variant,
                    flush=True,
                )
                row = {
                    "variant": variant,
                    "number": number,
                    "full": args.full,
                    "script": script_digest,
                }
                with tempfile.TemporaryDirectory(
                    prefix="agentnexus-stream-", ignore_cleanup_errors=True
                ) as temp:
                    trial(
                        server,
                        Path(temp),
                        "mygo",
                        "default",
                        5 if args.full else 3,
                        prepare_copy=lambda check, v=variant, r=row: configure(
                            check, v, r
                        ),
                        settle_ms=5000 if args.full else 1000,
                    )
                    row.update(server.result)
                output.write(json.dumps(row, ensure_ascii=False) + "\n")
                output.flush()
                metrics = stream_metrics(row)
                print(
                    {
                        k: round(metrics[k], 1)
                        for k in [
                            "turn1_first_ms",
                            "turn1_gap_ms",
                            "turn1_max_ms",
                            "turn1_updates",
                            "turn2_gap_ms",
                            "idle_cpu",
                            "start1_cpu",
                            "start1_uss",
                        ]
                    },
                    flush=True,
                )
                if ("candidate" not in args.variants or variant == "candidate") and (
                    max(
                        metrics["turn1_first_ms"],
                        metrics["turn1_gap_ms"],
                        metrics["turn1_max_ms"],
                    )
                    > 150
                ):
                    failed.append(
                        (
                            variant,
                            number,
                            round(metrics["turn1_first_ms"], 1),
                            round(metrics["turn1_gap_ms"], 1),
                            round(metrics["turn1_max_ms"], 1),
                        )
                    )
        finally:
            server.shutdown()
    if args.gate and failed:
        raise SystemExit(f"First reply gaps over 150 ms: {failed}")


if __name__ == "__main__":
    main()
