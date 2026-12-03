"""Report tracked line counts by top-level path so deletions stay measurable."""

import argparse
import subprocess
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--top", type=int, default=12)
    args = parser.parse_args()
    names = subprocess.check_output(["git", "ls-files", "-z"], cwd=ROOT).split(b"\0")
    counts = Counter()
    files = Counter()
    total = 0
    for raw in names:
        if not raw:
            continue
        relative = raw.decode("utf-8")
        path = ROOT / relative
        try:
            lines = sum(1 for _ in path.open("rb"))
        except OSError:
            continue
        top = relative.split("/", 1)[0]
        counts[top] += lines
        files[top] += 1
        total += lines
    print(f"tracked_lines\t{total}")
    for name, lines in counts.most_common(args.top):
        print(f"{name}\t{lines}\t{files[name]} files")


if __name__ == "__main__":
    main()
