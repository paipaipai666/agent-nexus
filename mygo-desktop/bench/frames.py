import argparse
import base64
import gzip
import json
import tempfile
import threading
import time
from http.server import ThreadingHTTPServer
from itertools import pairwise
from pathlib import Path
from urllib.request import urlopen

from control import Control, trial
from prepare import BUILD, HERE, ROOT, digest
from report import resource_metrics
from stream import configure as configure_stream

LOG = ROOT / "log/2026-12-20-desktop-frames"
REFERENCE = BUILD / "frame-reference"
CATEGORIES = "blink.user_timing,devtools.timeline,cc,gpu,viz,renderer.scheduler,toplevel,disabled-by-default-gpu.service,disabled-by-default-gpu.device,disabled-by-default-devtools.timeline.frame"


def capture(debug, server, path):
    import websocket

    deadline = time.monotonic() + 25
    while "idle" not in server.result:
        if time.monotonic() > deadline:
            raise TimeoutError("Waiting for visible input")
        time.sleep(0.025)
    with urlopen(f"http://127.0.0.1:{debug}/json/version", timeout=2) as res:
        url = json.load(res)["webSocketDebuggerUrl"]
    ws = websocket.create_connection(
        url, suppress_origin=True, timeout=8, skip_utf8_validation=True
    )
    events = []
    time.sleep(2.5)
    try:
        ws.send(json.dumps({"id": 4, "method": "SystemInfo.getInfo"}))
        info = json.loads(ws.recv())
        assert info.get("id") == 4 and "result" in info
        gpu = info["result"]["gpu"]
        server.result["gpu"] = {
            "features": gpu.get("featureStatus", {}),
            "renderer": gpu.get("auxAttributes", {}).get("glRenderer"),
        }
        ws.send(
            json.dumps(
                {
                    "id": 1,
                    "method": "Tracing.start",
                    "params": {
                        "categories": CATEGORIES,
                        "transferMode": "ReturnAsStream",
                        "streamCompression": "gzip",
                    },
                }
            )
        )
        started = json.loads(ws.recv())
        assert started.get("id") == 1 and "result" in started
        while "start1" not in server.result:
            if time.monotonic() > deadline:
                raise TimeoutError("Waiting for send")
            time.sleep(0.01)
        time.sleep(0.8)
        ws.send(json.dumps({"id": 2, "method": "Tracing.end"}))
        while True:
            msg = json.loads(ws.recv())
            if "error" in msg:
                raise RuntimeError(msg["error"]["message"])
            if msg.get("method") == "Tracing.tracingComplete":
                assert not msg["params"].get("dataLossOccurred")
                handle = msg["params"]["stream"]
                break
        payload = bytearray()
        while True:
            ws.send(
                json.dumps(
                    {
                        "id": 3,
                        "method": "IO.read",
                        "params": {"handle": handle, "size": 524288},
                    }
                )
            )
            reply = json.loads(ws.recv())
            assert reply.get("id") == 3 and "result" in reply
            part = reply["result"]
            payload.extend(base64.b64decode(part["data"]))
            if part["eof"]:
                break
    finally:
        ws.close()
    while "turn1" not in server.result:
        if time.monotonic() > deadline:
            raise TimeoutError("Waiting for first reply before decoding trace")
        time.sleep(0.025)
    for e in json.loads(gzip.decompress(payload))["traceEvents"]:
        args = e.pop("args", {})
        if e["name"] in ("thread_name", "process_name"):
            e["args"] = {"name": args["name"]}
        events.append(e)
    mark = next(v["ts"] for v in events if v["name"] == "nexus-send")
    events = [
        v for v in events if v["ph"] == "M" or -250000 <= v["ts"] - mark <= 1000000
    ]
    with gzip.open(path, "xt", encoding="utf8", compresslevel=2) as f:
        json.dump({"traceEvents": events}, f, separators=(",", ":"))
    server.result["trace"] = {
        "file": path.name,
        "mark_us": mark,
        "events": len(events),
        "sha256": digest(path),
    }


def configure(check, variant, row):
    web = check / "web"
    index = web / "index.html"
    if variant in (
        "beam",
        "corners",
        "entrance",
        "flat",
        "filters",
        "no-svg",
        "no-bubble",
    ):
        configure_stream(check, variant, row)
    html = index.read_text(encoding="utf8")
    if row["tracing"]:
        html = html.replace(
            "window.electronAPI.close()", "await wait(3000); window.electronAPI.close()"
        )
        assert html.count("send.click()") == 1
        html = html.replace(
            "<head>",
            """<head><script>
        let tracking = false
        const sockets = window.WebSocket
        window.WebSocket = class extends sockets {
          constructor(...args) {
            super(...args)
            this.addEventListener('message', () => { if (tracking) performance.mark('nexus-ws') })
          }
        }
        </script>""",
        )
        html = html.replace(
            "send.click()",
            """tracking = true
        let seen = 0
        const mutations = new MutationObserver(() => {
          const count = chat()?.textContent.split('benchpart').length - 1
          if (count > seen) performance.mark(`nexus-dom-${seen = count}`)
        })
        mutations.observe(document.body, {subtree:true, childList:true, characterData:true})
        setTimeout(() => {tracking = false; mutations.disconnect()}, 750)
        performance.mark('nexus-send'); send.click()""",
        ).replace(
            "if (segments !== last) changes.push([now, segments])",
            """if (segments !== last) { performance.mark(`nexus-frame-${segments}`); changes.push([now, segments]) }""",
        )
    if variant == "spinners":
        css = ".animate-spin{visibility:hidden!important}"
        html = html.replace("</head>", f"<style>{css}</style></head>")
    elif variant not in [
        "baseline",
        "candidate",
        "ganesh",
        "previous",
        "beam",
        "corners",
        "entrance",
        "flat",
        "filters",
        "no-svg",
        "no-bubble",
    ]:
        raise ValueError(variant)
    index.write_text(html, encoding="utf8")
    row["files"] = {
        p.name: digest(p)
        for p in [
            check / "mygo-desktop.exe",
            check / "agentnexus.exe",
            *sorted((web / "assets").glob("*")),
        ]
    }


def measure(row):
    assert row["exit"] == row["remaining"] == 0 and not row["done"]["hidden"]
    assert len(row["chunks"]) == row["turns"]
    metrics = resource_metrics(row["resources"], "idle")
    for n, call in enumerate(row["chunks"], 1):
        assert len(call) == 101
        key = f"turn{n}"
        data = row[key]
        changes = [(t, c) for t, c in data["changes"] if c > (n - 1) * 100]
        assert changes[-1][1] == n * 100
        metrics.update(resource_metrics(row["resources"], f"start{n}"))
        metrics[key + "_elapsed_ms"] = data["elapsed"]
        metrics[key + "_model_ms"] = max(b - a for a, b in pairwise(call))
        metrics[key + "_first_ms"] = changes[0][0]
        metrics[key + "_gap_ms"] = max(b[0] - a[0] for a, b in pairwise(changes))
        metrics[key + "_frame_ms"] = max(
            b - a for a, b in pairwise([0, *data["frames"]])
        )
    if row["turns"] == 2:
        metrics.update(resource_metrics(row["resources"], "rest"))
    return {
        k: round(v, 3)
        for k, v in metrics.items()
        if k.endswith(("_cpu", "_ms", "_uss"))
        and k.count("_") <= 2
        and not any(
            s in k for s in ["peak", "agentnexus", "mygo", "electron", "msedge"]
        )
    }


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("batch")
    parser.add_argument("variants", nargs="+")
    parser.add_argument("--trace", action="store_true")
    parser.add_argument("--full", action="store_true")
    parser.add_argument("--gate", action="store_true")
    args = parser.parse_args()
    if args.trace and args.full:
        parser.error("Use separate runs for trace diagnostics and full measurements")
    (LOG / "traces").mkdir(parents=True, exist_ok=True)
    script = digest(HERE / "frames.py")
    failed = []
    seconds = 8 if args.full else 3
    with (
        (LOG / (args.batch + ".jsonl")).open("x", encoding="utf8") as out,
        ThreadingHTTPServer(("127.0.0.1", 0), Control) as server,
    ):
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            for number, variant in enumerate(args.variants, 1):
                print(number, variant, flush=True)
                path = LOG / "traces" / f"{args.batch}-{number}.json.gz"
                row = {
                    "number": number,
                    "variant": variant,
                    "seconds": seconds,
                    "tracing": args.trace,
                    "turns": 2 if args.full else 1,
                    "script": script,
                }
                with tempfile.TemporaryDirectory(
                    prefix="agentnexus-frame-", ignore_cleanup_errors=True
                ) as temp:
                    trial(
                        server,
                        Path(temp),
                        "mygo",
                        "ganesh" if variant == "ganesh" else "default",
                        seconds,
                        settle_ms=3000,
                        mygo_build={
                            "candidate": BUILD,
                            "previous": BUILD / "idle-reference",
                        }.get(variant, REFERENCE),
                        turns=row["turns"],
                        rest_seconds=seconds if args.full else 0,
                        prepare_copy=lambda check, v=variant, r=row: configure(
                            check, v, r
                        ),
                        trace=(lambda port, s, p=path: capture(port, s, p))
                        if args.trace
                        else None,
                    )
                    row.update(server.result)
                out.write(json.dumps(row, ensure_ascii=False) + "\n")
                out.flush()
                m = measure(row)
                print(m, flush=True)
                streaming = [
                    v
                    for k, v in m.items()
                    if k.endswith(("_first_ms", "_gap_ms", "_frame_ms"))
                ]
                if ("candidate" not in args.variants or variant == "candidate") and (
                    max(streaming) > 150
                    or (
                        not args.trace and max(m["idle_cpu"], m.get("rest_cpu", 0)) > 10
                    )
                ):
                    failed.append(number)
        finally:
            server.shutdown()
    if args.gate and failed:
        raise SystemExit(
            f"Frame, first text, update gap or idle CPU over budget in runs {failed}"
        )


if __name__ == "__main__":
    main()
