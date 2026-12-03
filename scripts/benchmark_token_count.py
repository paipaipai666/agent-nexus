"""Measure context token estimation on pathological but realistic payloads."""

import argparse
import json
import statistics
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))

from agentnexus.core.context_usage import estimate_context_usage
from agentnexus.core.text_tokens import get_token_encoding

CASES = {
    "cjk": [{"role": "user", "content": "你好世界" * 4000}],
    "unbroken": [{"role": "user", "content": "x" * 20000} for _ in range(10)],
    "long_cjk": [{"role": "user", "content": "本地智能体上下文压缩与检索。" * 500} for _ in range(20)],
}


def measure(messages):
    started = time.perf_counter()
    snapshot = estimate_context_usage(
        messages=messages,
        tools=None,
        fragments=(),
        mcp_tool_names=frozenset(),
    )
    return time.perf_counter() - started, sum(tokens for _, tokens in snapshot.categories)


def measure_exact(messages):
    encoding = get_token_encoding()
    started = time.perf_counter()
    total = sum(len(encoding.encode(message["content"], disallowed_special=())) for message in messages)
    return time.perf_counter() - started, total


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--case", choices=sorted(CASES), action="append")
    parser.add_argument("--repeat", type=int, default=5)
    parser.add_argument("--baseline", action="store_true")
    parser.add_argument("--output", type=Path)
    args = parser.parse_args()
    cases = args.case or list(CASES)
    report = {"repeat": args.repeat, "cases": {}}
    for name in cases:
        messages = CASES[name]
        measure(messages)
        samples = [measure(messages) for _ in range(args.repeat)]
        seconds = [item[0] for item in samples]
        tokens = [item[1] for item in samples]
        entry = {
            "chars": sum(len(message["content"]) for message in messages),
            "messages": len(messages),
            "seconds": seconds,
            "median_seconds": statistics.median(seconds),
            "min_seconds": min(seconds),
            "max_seconds": max(seconds),
            "tokens": tokens,
        }
        line = f"{name}: median={statistics.median(seconds):.6f}s range={min(seconds):.6f}-{max(seconds):.6f}s tokens={tokens[0]}"
        if args.baseline:
            measure_exact(messages)
            exact_samples = [measure_exact(messages) for _ in range(args.repeat)]
            exact_seconds = [sample[0] for sample in exact_samples]
            entry["baseline_seconds"] = exact_seconds
            entry["baseline_median_seconds"] = statistics.median(exact_seconds)
            entry["baseline_tokens"] = exact_samples[0][1]
            entry["speedup"] = statistics.median(exact_seconds) / statistics.median(seconds)
            line += f" baseline={statistics.median(exact_seconds):.6f}s speedup={entry['speedup']:.1f}x"
        report["cases"][name] = entry
        print(line)
    if args.output:
        args.output.parent.mkdir(parents=True, exist_ok=True)
        args.output.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
