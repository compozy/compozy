#!/usr/bin/env python3
"""Verify runtime workloads and summarize paired medians in GitHub Actions."""

import argparse
from collections import defaultdict
import json
import math
import os
from pathlib import Path
import re
from statistics import median
from urllib.parse import quote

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
GO_SAMPLES = 6  # Two runs per revision, each with -count=3.
GO_UNITS = ("ns/op", "B/op", "allocs/op")
WEB_RUNS = 2
WEB_BATCHES = 9  # Timed batches after warmup in web/scripts/runtime-measure.ts.


def check_workloads(base: Path):
    for filename, names in SHARED.items():
        source = Path(filename).read_text()
        control = (base / filename).read_text()
        for name in names:
            pattern = re.compile(rf"^func {name}\(.*?^\}}$", re.MULTILINE | re.DOTALL)
            left, right = pattern.findall(control), pattern.findall(source)
            if len(left) != 1 or left != right:
                raise SystemExit(f"{filename}: {name} must have one identical workload on both revisions")


def go_medians(path: Path):
    runs = defaultdict(list)
    package = pending = None
    for line in path.read_text().splitlines():
        if line.startswith("pkg: "):
            package = line.removeprefix("pkg: ")
        if match := re.match(r"^(Benchmark\S+)-\d+\s", line):
            if not package or pending:
                raise SystemExit(f"{path}: incomplete benchmark before {match[1]}")
            pending = (package, match[1])
        # Fixture setup can print migration logs between a name and its results.
        if pending and " ns/op" in line:
            # Custom metrics can appear between ns/op and the allocation metrics.
            fields = line.split()
            if fields[0] in GO_UNITS or any(fields.count(unit) != 1 for unit in GO_UNITS):
                raise SystemExit(f"{path}: missing or duplicate metrics for {pending}")
            values = tuple(float(fields[fields.index(unit) - 1]) for unit in GO_UNITS)
            if any(not math.isfinite(value) or value < 0 for value in values):
                raise SystemExit(f"{path}: invalid measurements for {pending}")
            runs[pending].append(values)
            pending = None
    if pending or not runs:
        raise SystemExit(f"{path}: missing or incomplete benchmark results")
    for case, rows in runs.items():
        if len(rows) != GO_SAMPLES:
            raise SystemExit(f"{path}: {case} has {len(rows)} samples, expected {GO_SAMPLES}")
    return {case: tuple(map(median, zip(*rows))) for case, rows in runs.items()}


def web_medians(path: Path):
    runs = defaultdict(list)
    for line in path.read_text().splitlines():
        row = json.loads(line)
        name, times = row["name"], row["ms"]
        if not isinstance(name, str) or not name or not isinstance(times, list) or len(times) != WEB_BATCHES:
            raise SystemExit(f"{path}: expected a named Web case with {WEB_BATCHES} timed batches")
        if any(type(ms) not in (int, float) or not math.isfinite(ms) or ms < 0 for ms in times):
            raise SystemExit(f"{path}: invalid Web measurements for {name!r}")
        runs[name].extend(times)
    if not runs or any(len(values) != WEB_RUNS * WEB_BATCHES for values in runs.values()):
        raise SystemExit(f"{path}: expected {WEB_RUNS} complete runs per Web case")
    return {name: median(values) for name, values in runs.items()}


def number(value):
    if 0 < value < 1:
        return f"{value:.4g}"
    return f"{value:,.2f}".rstrip("0").rstrip(".")


def comparison(base, head):
    if base == head:
        delta = "0%"
    elif base == 0:
        delta = "n/a"
    else:
        delta = f"{(head / base - 1) * 100:+.1f}%"
    return f"{number(base)} → {number(head)} ({delta})"


def label(name):
    # A workload name must stay inside one Markdown code span and table cell.
    return "`" + quote(name, safe="/=:+") + "`"


def write_summary(report: Path, base, head):
    output = os.environ.get("GITHUB_STEP_SUMMARY")
    if not output:
        return
    base_sha, head_sha = os.environ["BASE_SHA"], os.environ["HEAD_SHA"]
    if not all(re.fullmatch(r"[0-9a-f]{40}", sha) for sha in (base_sha, head_sha)):
        raise SystemExit("Expected full base and head commit SHAs")
    lines = [
        "## Runtime benchmark medians",
        "",
        f"Base `{base_sha}` → head `{head_sha}`",
        "",
        "Lower is better. Deltas are relative to base and do not gate the build. "
        "A rise from zero has no percentage (n/a).",
        "",
        f"### Go · {len(base)} cases · {GO_SAMPLES} samples per case per revision",
        "",
        "| Package and benchmark | " + " | ".join(GO_UNITS) + " |",
        "| --- | ---: | ---: | ---: |",
    ]
    for case in sorted(base):
        package, name = case
        short = package.removeprefix("github.com/compozy/compozy/internal/")
        cells = [comparison(a, b) for a, b in zip(base[case], head[case])]
        lines.append(f"| {label(short + '/' + name)} | " + " | ".join(cells) + " |")

    # The Go step also runs after Web failures. Never compare unverified work.
    if os.environ.get("WEB_CHECKSUMS") == "success":
        control = web_medians(report / "base.jsonl")
        candidate = web_medians(report / "head.jsonl")
        if control.keys() != candidate.keys():
            raise SystemExit("Web cases differ between revisions")
        lines.extend([
            "",
            f"### Web (Bun / JavaScriptCore) · {len(control)} cases · "
            f"{WEB_RUNS * WEB_BATCHES} samples ({WEB_RUNS} × {WEB_BATCHES}) per case per revision",
            "",
            "| Transformation | ms/op |",
            "| --- | ---: |",
        ])
        for name in sorted(control):
            lines.append(f"| {label(name)} | {comparison(control[name], candidate[name])} |")
    else:
        lines.extend(["", "Web measurements omitted because checksum verification did not complete successfully."])
    with Path(output).open("a", encoding="utf-8") as summary:
        summary.write("\n".join(lines) + "\n")


def check_search(path: Path):
    cases = ("common", "common-in-newest-project", "common-in-oldest-project", "frequent", "rare", "two-words")
    measurements = {}
    for line in path.read_text().splitlines():
        if not line.startswith("BenchmarkSearch/"):
            continue
        fields = line.split()
        name = re.sub(r"-\d+$", "", fields[0].removeprefix("BenchmarkSearch/"))
        if name not in cases or name in measurements or fields.count("p95-ms") != 1:
            raise SystemExit(f"Unexpected or incomplete search result for {name}")
        if fields[1] != "100":
            raise SystemExit(f"Expected 100 search samples for {name}")
        value = float(fields[fields.index("p95-ms") - 1])
        if not math.isfinite(value) or value < 0:
            raise SystemExit(f"Invalid p95 for {name}")
        measurements[name] = value
    missing = set(cases) - measurements.keys()
    if missing:
        raise SystemExit(f"Missing search results for {sorted(missing)}")
    lines = [
        "## Session search latency",
        "",
        f"Head `{os.environ['HEAD_SHA']}` · 20,000 sessions · 250,000 messages · 100 searches per case",
        "",
        "| Case | p95 (ms) | Below 100 ms |",
        "| --- | ---: | --- |",
    ]
    for name, value in measurements.items():
        lines.append(f"| {label(name)} | {value:g} | {'Yes' if value < 100 else 'No'} |")
    with Path(os.environ["GITHUB_STEP_SUMMARY"]).open("a", encoding="utf-8") as summary:
        summary.write("\n".join(lines) + "\n")
    slow = [name for name, value in measurements.items() if value >= 100]
    if slow:
        raise SystemExit(f"Search p95 reached or exceeded 100 ms for {slow}")


def check_samples(report: Path):
    base = go_medians(report / "base.txt")
    head = go_medians(report / "head.txt")
    missing = base.keys() ^ head.keys()
    if missing:
        raise SystemExit(f"Go cases differ between revisions: {sorted(missing)}")
    for filename, names in SHARED.items():
        package = "github.com/compozy/compozy/" + str(Path(filename).parent)
        for name in names:
            if not any(pkg == package and case.split("/")[0] == name for pkg, case in head):
                raise SystemExit(f"No results for {package} {name}")
    print(f"Verified {len(head)} Go cases with {GO_SAMPLES} samples per revision")
    write_summary(report, base, head)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    target = parser.add_mutually_exclusive_group(required=True)
    target.add_argument("--base", type=Path)
    target.add_argument("--report", type=Path)
    target.add_argument("--search", type=Path)
    args = parser.parse_args()
    if args.base:
        check_workloads(args.base)
    elif args.search:
        check_search(args.search)
    else:
        check_samples(args.report)
