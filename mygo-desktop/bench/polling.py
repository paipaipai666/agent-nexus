import json
import re
import shutil
import sys
import tempfile
import threading
from http.server import ThreadingHTTPServer
from pathlib import Path
from statistics import median

from playwright.sync_api import sync_playwright
from prepare import LOG, WORK
from run import Model, run


def polling_builds(original):
    startup = re.compile(rb"(?P<var>[\w$]+)=75,(?=[\w$]+=(?:12e4|120000);)")
    matches = list(startup.finditer(original))
    if len(matches) == 1:
        variable = re.escape(matches[0]["var"])
        if re.search(rb"setTimeout\([\w$]+," + variable + rb"\)", original):
            return {75: original, 500: startup.sub(rb"\g<var>=500,", original)}
    legacy, count = re.subn(rb"(/alive`,[\w$]+=)500,", rb"\g<1>75,", original)
    if not matches and count == 1:
        return {500: original, 75: legacy}
    raise ValueError("Cannot identify a unique startup polling interval")


def main(name):
    with (
        (LOG / (name + ".jsonl")).open("x", encoding="utf8") as output,
        tempfile.TemporaryDirectory(prefix="agentnexus-poll-") as temp,
        sync_playwright() as pw,
        ThreadingHTTPServer(("127.0.0.1", 0), Model) as server,
    ):
        app = Path(temp) / "electron-copy"
        for item in ["dist", "dist-electron"]:
            shutil.copytree(WORK / item, app / item)
        shutil.copy2(WORK / "package.json", app / "package.json")
        main_js = app / "dist-electron/main.js"
        builds = polling_builds(main_js.read_bytes())
        threading.Thread(target=server.serve_forever, daemon=True).start()
        results = {500: [], 75: []}
        try:
            for pair in range(4):
                for ms in [500, 75] if pair % 2 == 0 else [75, 500]:
                    main_js.write_bytes(builds[ms])
                    home = Path(temp) / f"profile-{pair}-{ms}"
                    home.mkdir()
                    row = {"pair": pair + 1, "interval_ms": ms}
                    run(pw.chromium, server, home, "electron", "fresh", row, app)
                    assert not row["remaining"]
                    output.write(json.dumps(row) + "\n")
                    output.flush()
                    results[ms].append(row["ready_ms"])
                    print(pair + 1, ms, round(row["ready_ms"], 1), flush=True)
        finally:
            server.shutdown()
        print("Median ms", {k: median(v) for k, v in results.items()})


if __name__ == "__main__":
    main(sys.argv[1])
