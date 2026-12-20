import argparse
import json
import re
import tempfile
import threading
from http.server import ThreadingHTTPServer
from pathlib import Path

from control import Control, trial
from prepare import BUILD, HERE, ROOT, digest
from report import control_metrics, resource_metrics

LOG = ROOT / "log/2026-12-20-desktop-idle"


def configure(check, variant, row):
    web = check / "web"
    index = web / "index.html"
    row["files"] = {
        f.name: digest(f)
        for f in [
            check / "mygo-desktop.exe",
            check / "agentnexus.exe",
            *sorted((web / "assets").glob("*")),
        ]
    }
    html = index.read_text(encoding="utf8")
    if variant not in ["baseline", "candidate"]:
        for effect in variant.split("+"):
            if effect == "sidebar":
                (js,) = (web / "assets").glob("*.js")
                code, count = re.subn(
                    r"active:!\w+,strength:\.75,borderRadius:8",
                    "active:false,strength:.75,borderRadius:8",
                    js.read_text(encoding="utf8"),
                )
                assert count == 1
                js.write_text(code, encoding="utf8", newline="\n")
                row["files"][js.name] = digest(js)
            else:
                selector = {
                    "heading": ".metal-heading",
                    "status": 'span[class*="w-[6px]"].animate-pulse',
                }[effect]
                html = html.replace(
                    "</head>",
                    "<style>" + selector + "{animation:none!important}</style></head>",
                )
    index.write_text(html, encoding="utf8")


def measure(row):
    assert row["exit"] == row["remaining"] == 0 and not row["done"]["hidden"]
    metrics = resource_metrics(row["resources"], "idle")
    if row["turns"]:
        metrics.update(control_metrics(row))
        for phase in ["start1", "start2", "rest"]:
            metrics.update(resource_metrics(row["resources"], phase))
    else:
        assert not row["chunks"]
    return {
        key: round(value, 3)
        for key, value in metrics.items()
        if key
        in [
            "idle_cpu",
            "idle_uss",
            "rest_cpu",
            "rest_uss",
            "turn1_first_ms",
            "turn1_gap_ms",
            "turn2_gap_ms",
            "start1_cpu",
            "start2_cpu",
            "start1_uss",
        ]
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("batch")
    parser.add_argument("variants", nargs="+")
    parser.add_argument("--seconds", type=int, default=5)
    parser.add_argument("--turns", action="store_true")
    parser.add_argument("--gate", action="store_true")
    args = parser.parse_args()
    assert 3 <= args.seconds <= 20
    LOG.mkdir(parents=True, exist_ok=True)
    reference = BUILD / "idle-reference"
    if "candidate" in args.variants and len(set(args.variants)) > 1:
        for name in ["agentnexus.exe", "mygo-desktop.exe"]:
            assert digest(BUILD / name) == digest(reference / name)
        (before,) = (reference / "web/assets").glob("*.js")
        (after,) = (BUILD / "web/assets").glob("*.js")
        assert digest(before) != digest(after), "Identical builds"
    failed = []
    script = digest(HERE / "idle.py")
    with (
        (LOG / (args.batch + ".jsonl")).open("x", encoding="utf8") as output,
        ThreadingHTTPServer(("127.0.0.1", 0), Control) as server,
    ):
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            for n, v in enumerate(args.variants, 1):
                row = {
                    "variant": v,
                    "number": n,
                    "seconds": args.seconds,
                    "turns": args.turns,
                    "script": script,
                }
                print(n, v, flush=True)
                with tempfile.TemporaryDirectory(prefix="agentnexus-idle-") as temp:
                    trial(
                        server,
                        Path(temp),
                        "mygo",
                        "default",
                        args.seconds,
                        prepare_copy=lambda check, variant=v, data=row: configure(
                            check, variant, data
                        ),
                        settle_ms=3000,
                        mygo_build=BUILD if v == "candidate" else reference,
                        turns=2 if args.turns else 0,
                        rest_seconds=args.seconds if args.turns else 0,
                    )
                    row.update(server.result)
                output.write(json.dumps(row, ensure_ascii=False) + "\n")
                output.flush()
                metrics = measure(row)
                print(metrics, row["done"]["animations"], flush=True)
                if ("candidate" not in args.variants or v == "candidate") and max(
                    metrics["idle_cpu"], metrics.get("rest_cpu", 0)
                ) > 10:
                    failed.append(n)
        finally:
            server.shutdown()
    if args.gate and failed:
        raise SystemExit(f"Idle CPU above 10% of one core in runs {failed}")


if __name__ == "__main__":
    main()
