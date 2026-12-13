"""Reproduce the architecture benchmarks on the reference checkout or local sources."""

import argparse
import json
import os
from pathlib import Path
import re
import subprocess
import tempfile
import zipfile


ROOT = Path(__file__).resolve().parents[1]
REPORT = Path(__file__).with_name("2026-12-13-architecture-performance.md")
BASE = "e73b89c495f48f236d37b0d4d6daa3ab934babe8"


def instrument(doc, tree, work, after):
    """Keep the reference fixtures and adapt the observed connection and query plan."""
    fence = chr(96) * 3
    go = doc.split(fence + "go\n", 1)[1].split(fence, 1)[0]
    ui = doc.split(fence + "javascript\n", 1)[1].split(fence, 1)[0]
    mapping = {str(tree / "go/integration/auditprobe_test.go"): str(work / "suite.go")}
    ui = ui.replace('platform:"browser"', 'nodePaths:[process.env.NODE_PATH],platform:"browser"')
    go = go.replace('"miss", "blocked"', '"miss", "miss_zh", "blocked"')
    go = go.replace('query = "unfindable"', 'query = "unfindable"\n} else if mode == "miss_zh" {\nquery = "无匹配内容"')
    go = go.replace('mode == "miss" && len(results)', 'mode != "empty" && len(results)')
    if after:
        observer = work / "observe.go"
        observer.write_text(
            'package store\nimport "database/sql"\n'
            'func(s *MemoryStore) ProbeSearchStats() sql.DBStats { return s.search.Stats() }\n',
            encoding="utf-8",
        )
        mapping[str(tree / "go/internal/store/probe_search.go")] = str(observer)
        go = go.replace("db.Stats().InUse", "st.ProbeSearchStats().InUse")
        src = (tree / "go/internal/store/timeline.go").read_text(encoding="utf-8")
        query = src.split("func (s *MemoryStore) GetRunRecovery(", 1)[1].split(chr(96))[1]
        if "WITH RECURSIVE" not in query:
            raise ValueError("Review the recovery query before measuring a different implementation")
        go = re.sub(r'direct := "SELECT payload FROM session_events[^\n]+',
                    lambda _: "direct := " + chr(96) + query + chr(96), go)
        go = go.replace("reps := 1\n\t\t\t\tif fast", "reps := 50\n\t\t\t\tif fast")
        ui = ui.replace("(_,i)=>({role:", "(_,i)=>({id:String(i+1),role:")
    (work / "suite.go").write_text(go, encoding="utf-8")
    (work / "overlay.json").write_text(json.dumps({"Replace": mapping}), encoding="utf-8")
    (work / "ui.cjs").write_text(ui, encoding="utf-8")


def main():
    """Run only local fixtures and retain the measurements in a new temporary folder."""
    parser = argparse.ArgumentParser()
    parser.add_argument("phase", choices=["before", "after"])
    phase = parser.parse_args().phase
    work = Path(tempfile.mkdtemp(prefix="an-replay-"))
    print(work, flush=True)
    tree = ROOT
    if phase == "before":
        archive = work / "reference.zip"
        subprocess.run(["rtk", "proxy", "git", "archive", "--format=zip", "-o", str(archive), BASE],
                       cwd=ROOT, check=True)
        tree = work / "reference"
        with zipfile.ZipFile(archive) as source:
            source.extractall(tree)
    instrument(REPORT.read_text(encoding="utf-8"), tree, work, phase == "after")
    env = dict(os.environ, AGENTNEXUS_HOME=str(work / "home"), GOPROXY="off",
               GOTELEMETRY="off", NODE_PATH=str(ROOT / "desktop/node_modules"))
    commands = {
        "go": ["go", "test", "-count=1", "-timeout=5m", "-v", "-overlay=" + str(work / "overlay.json"),
               "-run", "^TestProbe", "./integration"],
        "desktop": ["node", str(work / "ui.cjs")],
    }
    with (work / "measurements.jsonl").open("w", encoding="utf-8", newline="\n") as data:
        for folder, command in commands.items():
            run = subprocess.run(["rtk", "proxy", *command], cwd=tree / folder, env=env, capture_output=True)
            (work / (folder + ".txt")).write_bytes(run.stdout + run.stderr)
            run.check_returncode()
            rows = [json.loads(line[6:]) for line in run.stdout.splitlines() if line.startswith(b"PROBE ")]
            if not rows:
                raise RuntimeError("Missing measurement records in " + folder)
            for row in rows:
                print(json.dumps(dict(phase=phase, **row), ensure_ascii=False), file=data)
            data.flush()
            print(phase, folder, len(rows), flush=True)


if __name__ == "__main__":
    main()
