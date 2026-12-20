import csv
import json
import sys
from itertools import pairwise
from math import ceil
from statistics import mean, median

from prepare import LOG


def resource_metrics(rows, phase):
    samples = [(t, entries) for label, t, entries in rows if label == phase]
    assert len(samples) >= 10, (phase, len(samples))
    assert all(
        v[0] != "denied" and v[4] is not None
        for _, procs in samples
        for v in procs.values()
    )
    assert all(
        any(v[0] == "agentnexus.exe" for v in procs.values()) for _, procs in samples
    )
    elapsed = samples[-1][0] - samples[0][0]
    cpu = 0
    last = {}
    for _, entries in samples:
        for pid, (_, seconds, *_rest) in entries.items():
            cpu += seconds - last.get(pid, seconds)
            last[pid] = seconds
    result = {
        "cpu": 100 * cpu / elapsed,
        "seconds": elapsed,
        "processes": median(len(group) for _, group in samples),
    }
    for i, metric in enumerate(["rss", "commit", "uss"], start=2):
        series = [sum(v[i] for v in group.values()) / 2**20 for _, group in samples]
        result[metric] = mean(series)
        result["peak_" + metric] = max(series)
    for name in [
        "agentnexus.exe",
        "msedgewebview2.exe",
        "mygo-desktop.exe",
        "electron.exe",
    ]:
        result[name[:-4] + "_uss"] = mean(
            sum(v[4] for v in group.values() if v[0] == name) / 2**20
            for _, group in samples
        )
    return {phase + "_" + key: value for key, value in result.items()}


def summarize(r):
    assert r["ok"] and not r["alive_after"] and r["exit"] == 0
    assert not any(e[1] == "hidden" for e in r["hidden"])
    output = {
        k: r[k]
        for k in [
            "pair",
            "shell",
            "kind",
            "navigation_ms",
            "mounted_ms",
            "ready_ms",
            "exit_ms",
        ]
    }
    output["renderer_ms"] = r["info"]["ready"]
    output["remaining_1s"] = len(r["after"]["1"])
    output["remaining_10s"] = len(r["remaining"])
    if r["kind"] == "fresh":
        return output
    assert r["viewport"] == [1260, 780, 1.5]
    assert [page[0] for page in r["history"]["pages"]] == [50, 100, 150, 200]
    assert len(r["chunks"]) == 1 and len(r["chunks"][0]) == 101
    updates = r["stream"]["changes"]
    assert len(updates) > 1 and updates[-1][1] == 100
    output.update(
        history_ms=r["history"]["elapsed"],
        first_page_ms=r["history"]["pages"][0][1],
        history_height=r["history"]["height"],
        stream_first_ms=updates[0][0],
        stream_ms=r["stream"]["elapsed"],
        stream_updates=len(updates),
        model_ms=r["chunks"][0][-1],
        stream_gap_ms=max(b[0] - a[0] for a, b in pairwise(updates)),
    )
    for phase in ["idle", "stream", "scroll"]:
        output.update(resource_metrics(r["resources"], phase))
    for phase in ["stream", "scroll"]:
        frames = r[phase]["frames"]
        intervals = sorted(b - a for a, b in pairwise(frames))
        output[phase + "_fps"] = 1000 / mean(intervals)
        output[phase + "_p95_ms"] = intervals[ceil(len(intervals) * 0.95) - 1]
        output[phase + "_max_ms"] = max(intervals)
        output[phase + "_over33"] = sum(delta > 100 / 3 for delta in intervals)
        output[phase + "_over50"] = sum(delta > 50 for delta in intervals)
    return output


def control_metrics(row):
    assert row["exit"] == 0 and not row["remaining"] and not row["done"]["hidden"]
    assert len(row["chunks"]) == 2 and all(len(call) == 101 for call in row["chunks"])
    out = {
        "shell": row["shell"],
        "mode": row["mode"],
        **resource_metrics(row["resources"], "idle"),
    }
    for n in [1, 2]:
        key = f"turn{n}"
        stream = row[key]
        changes = [
            (ts, count) for ts, count in stream["changes"] if count > (n - 1) * 100
        ]
        assert len(changes) > 1 and changes[-1][1] == n * 100
        out[key + "_first_ms"] = changes[0][0]
        out[key + "_elapsed_ms"] = stream["elapsed"]
        out[key + "_updates"] = len(changes)
        out[key + "_gap_ms"] = max(b[0] - a[0] for a, b in pairwise(changes))
        out[key + "_max_ms"] = max(b - a for a, b in pairwise(stream["frames"]))
        out[key + "_model_max_ms"] = max(
            b - a for a, b in pairwise(row["chunks"][n - 1])
        )
        tasks = [
            t
            for t in row["done"]["tasks"]
            if 0 <= t["start"] - stream["start"] < stream["elapsed"]
        ]
        for event in ["longtask", "long-animation-frame"]:
            out[key + "_" + event] = max(
                (t["duration"] for t in tasks if t["type"] == event), default=0
            )
    return out


def stream_metrics(row):
    out = {k: row[k] for k in ("variant", "number", "full", "started")}
    out["renderer_ms"] = row["idle"]["ready"]
    out.update(control_metrics(row))
    for phase in ["start1", "start2"]:
        out.update(resource_metrics(row["resources"], phase))
    return out


def stream_summary(rows):
    groups = {}
    for row in rows:
        groups.setdefault(row["variant"], []).append(row)
    metrics = [k for k in rows[0] if k.endswith(("_ms", "_cpu", "_uss", "_updates"))]
    summary = {}
    for variant, group in groups.items():
        result = {"n": len(group)}
        for key in metrics:
            values = [r[key] for r in group]
            stats = {"median": median(values), "min": min(values), "max": max(values)}
            if "baseline" in groups and variant != "baseline":
                reference = median(r[key] for r in groups["baseline"])
                stats["delta"] = stats["median"] - reference
                stats["delta_pct"] = (
                    100 * stats["delta"] / reference if reference else None
                )
            result[key] = stats
        summary[variant] = result
        print(
            variant,
            len(group),
            {
                k: round(result[k]["median"], 2)
                for k in (
                    "turn1_first_ms",
                    "turn1_gap_ms",
                    "turn1_max_ms",
                    "turn2_gap_ms",
                    "idle_cpu",
                    "start1_cpu",
                    "start1_uss",
                )
            },
        )
    return summary


def report(name):
    raw = [
        json.loads(line)
        for line in (LOG / (name + ".jsonl")).read_text(encoding="utf8").splitlines()
    ]
    controls = "mode" in raw[0]
    stream = "variant" in raw[0]
    measure = stream_metrics if stream else control_metrics if controls else summarize
    rows = [measure(r) for r in raw]
    with (LOG / (name + "-runs.csv")).open("w", newline="") as file:
        writer = csv.DictWriter(
            file, fieldnames=list(dict.fromkeys(k for r in rows for k in r))
        )
        writer.writeheader()
        writer.writerows(rows)
    if stream:
        assert (
            len(
                {
                    (r["full"], tuple(r["idle"]["dimensions"]), r["shell"], r["mode"])
                    for r in raw
                }
            )
            == 1
        )
        (LOG / (name + "-summary.json")).write_text(
            json.dumps(stream_summary(rows), indent=2)
        )
        return
    if controls:
        for r in rows:
            print(
                r["shell"],
                r["mode"],
                {
                    k: round(v, 2)
                    for k, v in r.items()
                    if k in ("idle_cpu", "idle_uss") or k.startswith("turn")
                },
            )
        return
    assert len({(r["pair"], r["kind"], r["shell"]) for r in rows}) == len(rows)
    assert len(rows) == 4 * len({r["pair"] for r in rows}), "incomplete pairs"
    summary = {}
    for kind in ["fresh", "warm"]:
        groups = [
            {r["pair"]: r for r in rows if r["kind"] == kind and r["shell"] == shell}
            for shell in ["electron", "mygo"]
        ]
        pairs = sorted(groups[0].keys() & groups[1].keys())
        if not pairs:
            continue
        print(kind, len(pairs), "pairs, Electron / MyGo / relative change / MyGo lower")
        summary[kind] = {}
        for metric in groups[0][pairs[0]]:
            if metric in ("pair", "shell", "kind"):
                continue
            a, b = [[group[p][metric] for p in pairs] for group in groups]
            delta = 100 * (median(b) / median(a) - 1) if median(a) else None
            lower = sum(x > y for x, y in zip(a, b))

            def stats(values):
                return {
                    "n": len(values),
                    "mean": mean(values),
                    "median": median(values),
                    "min": min(values),
                    "max": max(values),
                }

            summary[kind][metric] = {
                "electron": stats(a),
                "mygo": stats(b),
                "delta_pct": delta,
                "lower": lower,
                "paired_delta": stats([y - x for x, y in zip(a, b)]),
            }
            print(
                f"{metric:28s} {median(a):8.2f} {median(b):8.2f} {f'{delta:+.1f}%' if delta is not None else '—':>8s} {lower}/{len(pairs)}"
            )
    (LOG / (name + "-summary.json")).write_text(json.dumps(summary, indent=2))


if __name__ == "__main__":
    report(sys.argv[1])
