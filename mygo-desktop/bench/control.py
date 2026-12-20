import json
import os
import shutil
import subprocess
import sys
import tempfile
import threading
import time
from datetime import datetime
from http.server import ThreadingHTTPServer
from itertools import pairwise
from pathlib import Path

from prepare import HERE, LOG, WORK
from report import resource_metrics
from run import Model, Tree, alive, reserve


class Control(Model):
    def do_POST(self):
        if self.path != "/result":
            return super().do_POST()
        value = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        self.server.result[value["label"]] = value["data"]
        self.server.tree.phase = value["label"]
        self.send_response(204)
        self.end_headers()


def trial(
    server,
    folder,
    shell,
    mode,
    seconds,
    *,
    prepare_copy=None,
    settle_ms=5000,
    mygo_build=None,
    turns=2,
    rest_seconds=0,
    trace=None,
):
    check = folder / "app"
    check.mkdir()
    if mygo_build is not None:
        assert shell == "mygo"
    source = mygo_build or WORK
    for path in ["mygo-desktop.exe", "agentnexus.exe"]:
        shutil.copy2(source / path, check / path)
    folders = ["web"]
    if shell == "electron":
        shutil.copy2(WORK / "package.json", check / "package.json")
        shutil.copytree(WORK / "dist-electron", check / "dist-electron")
        folders = ["dist"]
    for path in folders:
        shutil.copytree(source / path, check / path)
    script = (
        (HERE / "control.js")
        .read_text(encoding="utf8")
        .replace("CONTROL_PORT", str(server.server_port))
        .replace("IDLE_DELAY", str(seconds * 1000))
        .replace("SETTLE_DELAY", str(settle_ms))
        .replace("TURN_COUNT", str(turns))
        .replace("REST_DELAY", str(rest_seconds * 1000))
    )
    for folder_name in folders:
        path = check / folder_name / "index.html"
        html = path.read_text(encoding="utf8")
        if mygo_build is not None:
            probe = (HERE / "probe.js").read_text(encoding="utf8")
            html = html.replace("<head>", "<head><script>" + probe + "</script>")
        html = html.replace("</head>", "<script>" + script + "</script></head>")
        html = html.replace(
            "const start = performance.now()",
            "const base = chat().textContent.split('benchpart').length - 1; const start = performance.now()",
            1,
        )
        html = html.replace(
            "if (text.includes('ENDREPLY')",
            "if (segments === base + 100 && text.includes('ENDREPLY')",
        )
        path.write_text(html, encoding="utf8")
    if prepare_copy is not None:
        prepare_copy(check)
    home = folder / "profile"
    project = home / "project"
    project.mkdir(parents=True)
    (home / "workspace.json").write_text(
        json.dumps({"projects": [str(project)], "lastProject": str(project)})
    )
    env = dict(
        os.environ,
        AGENTNEXUS_MYGO_PROFILE=str(home),
        AGENTNEXUS_HOME=str(home),
        AGENTNEXUS_BACKEND_BINARY=str(check / "agentnexus.exe"),
        AGENTNEXUS_BACKEND_PORT="18765",
        AGENTNEXUS_LLM_API_KEY="local-test-only",
        AGENTNEXUS_LLM_MODEL_ID="bench-model",
        AGENTNEXUS_LLM_BASE_URL=f"http://127.0.0.1:{server.server_port}/v1",
    )
    for key in [
        "ELECTRON_RUN_AS_NODE",
        "VITE_DEV_SERVER_URL",
        "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS",
    ]:
        env.pop(key, None)
    debug = reserve() if trace else None
    if shell == "mygo":
        cmd = [check / "mygo-desktop.exe"]
        env["WEBVIEW2_USER_DATA_FOLDER"] = str(home / "webview")
        flags = []
        if debug is not None:
            flags.append(f"--remote-debugging-port={debug}")
        if mode == "ganesh":
            flags.append("--disable-features=SkiaGraphite")
        if mode == "software":
            flags.append("--disable-gpu")
        if flags:
            env["WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"] = " ".join(flags)
    else:
        assert not alive(18765)
        cmd = [WORK / "electron/electron.exe", f"--user-data-dir={home}", check]
    server.calls = []
    server.result = {
        "shell": shell,
        "mode": mode,
        "started": datetime.now().astimezone().isoformat(),
    }
    app = subprocess.Popen(
        cmd, cwd=check, env=env, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL
    )
    server.tree = Tree(app.pid)
    try:
        if trace:
            trace(debug, server)
        server.result["exit"] = app.wait(
            timeout=seconds + rest_seconds + settle_ms / 1000 + 60
        )
        for _ in range(40):
            if not any(p.is_running() for p in server.tree.known.copy().values()):
                break
            time.sleep(0.25)
    finally:
        remaining = server.tree.finish()
        for p in remaining:
            try:
                p.kill()
            except ProcessLookupError:
                pass
        server.result.update(
            resources=server.tree.rows, chunks=server.calls, remaining=len(remaining)
        )


def main(name, mode):
    scenarios = {
        "normal": [
            ("mygo", "normal"),
            ("electron", "normal"),
            ("electron", "normal"),
            ("mygo", "normal"),
        ],
        "software": [("mygo", "software")] * 2,
        "graphics": [
            ("mygo", option)
            for option in ["default", "software", "software", "default"]
        ],
    }
    order = scenarios[mode]
    with (
        (LOG / (name + ".jsonl")).open("x", encoding="utf8") as output,
        ThreadingHTTPServer(("127.0.0.1", 0), Control) as server,
    ):
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            for shell, option in order:
                print(shell, option, flush=True)
                with tempfile.TemporaryDirectory(
                    prefix="agentnexus-idle-", ignore_cleanup_errors=True
                ) as folder:
                    trial(
                        server,
                        Path(folder),
                        shell,
                        option,
                        20 if mode == "normal" else 5,
                    )
                    r = server.result
                    output.write(json.dumps(r, ensure_ascii=False) + "\n")
                    output.flush()
                    assert (
                        "done" in r
                        and not r["done"]["hidden"]
                        and len(r["chunks"]) == 2
                    ), (r.keys(), r.get("failed"))
                    idle = resource_metrics(r["resources"], "idle")
                    print(
                        "idle CPU, USS",
                        round(idle["idle_cpu"], 2),
                        round(idle["idle_uss"], 2),
                        flush=True,
                    )
                    for key in ["turn1", "turn2"]:
                        frames = r[key]["frames"]
                        print(
                            key,
                            sum(
                                value > (100 if key == "turn2" else 0)
                                for _, value in r[key]["changes"]
                            ),
                            round(max(b - a for a, b in pairwise(frames)), 2),
                            flush=True,
                        )
        finally:
            server.shutdown()


if __name__ == "__main__":
    main(*sys.argv[1:])
