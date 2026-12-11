#!/usr/bin/env python3
"""Reject mismatched benchmark workloads and partial Go comparison artifacts."""

import argparse
from collections import Counter
from pathlib import Path
import re

# These benchmarks share a file with tests that may require different APIs.
# Compare their gofmt-delimited functions instead of copying unrelated tests.
SHARED = {
    "internal/session/perf_bench_test.go": ["BenchmarkManagerCatalog"],
    "internal/projectfiles/reader_test.go": ["BenchmarkFileFinder100k"],
    "internal/workspacefiles/index_test.go": ["BenchmarkSnapshotRankBroadQuery"],
    "internal/terminal/ring_test.go": ["BenchmarkRingAppendRetention", "BenchmarkRingReadRetention"],
    "internal/sse/perf_bench_test.go": ["BenchmarkDecodeSingleLineEvents", "BenchmarkDecodeMultiLineDataEvents"],
    "internal/tools/perf_bench_test.go": ["BenchmarkRuntimeRegistryNativeSessionProjection"],
}
SAMPLES = 6  # Two runs per revision, each with -count=3.


def check_workloads(base: Path):
    for filename, names in SHARED.items():
        source = Path(filename).read_text()
        control = (base / filename).read_text()
        for name in names:
            pattern = re.compile(rf"^func {name}\(.*?^\}}$", re.MULTILINE | re.DOTALL)
            left, right = pattern.findall(control), pattern.findall(source)
            if len(left) != 1 or left != right:
                raise SystemExit(f"{filename}: {name} must have one identical workload on both revisions")


def samples(path: Path):
    counts = Counter()
    package = pending = None
    for line in path.read_text().splitlines():
        if line.startswith("pkg: "):
            package = line.removeprefix("pkg: ")
        if match := re.match(r"^(Benchmark\S+)-\d+\s", line):
            if not package or pending:
                raise SystemExit(f"{path}: incomplete benchmark before {match[1]}")
            pending = (package, match[1])
        # Fixture setup can print migration logs between a name and its results.
        if pending and " ns/op" in line and " B/op" in line and " allocs/op" in line:
            counts[pending] += 1
            pending = None
    if pending or not counts:
        raise SystemExit(f"{path}: missing or incomplete benchmark results")
    for case, count in counts.items():
        if count != SAMPLES:
            raise SystemExit(f"{path}: {case} has {count} samples, expected {SAMPLES}")
    return counts


def check_samples(report: Path):
    base = samples(report / "base.txt")
    head = samples(report / "head.txt")
    missing = base.keys() ^ head.keys()
    if missing:
        raise SystemExit(f"Go cases differ between revisions: {sorted(missing)}")
    for filename, names in SHARED.items():
        package = "github.com/compozy/compozy/" + str(Path(filename).parent)
        for name in names:
            if not any(pkg == package and case.split("/")[0] == name for pkg, case in head):
                raise SystemExit(f"No results for {package} {name}")
    print(f"Verified {len(head)} Go cases with {SAMPLES} samples per revision")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    target = parser.add_mutually_exclusive_group(required=True)
    target.add_argument("--base", type=Path)
    target.add_argument("--report", type=Path)
    args = parser.parse_args()
    if args.base:
        check_workloads(args.base)
    else:
        check_samples(args.report)
