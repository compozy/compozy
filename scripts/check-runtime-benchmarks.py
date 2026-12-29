#!/usr/bin/env python3
"""Verify runtime workloads and summarize paired medians in GitHub Actions."""

import argparse
from collections import defaultdict
from datetime import datetime, timezone
import json
import math
import os
from pathlib import Path
import re
import sys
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


PACKAGES = {
    "acp", "daemon", "logger", "mcp", "procutil", "projectfiles", "session", "skills", "sse",
    "store/globaldb", "store/sessiondb", "terminal", "tools", "transcript", "workspacefiles",
}
# The daemon links most of the application. Select the production entry points
# exercised by runtime_perf_bench_test.go and provider_usage_perf_bench_test.go.
DAEMON_FILES = {
    "internal/daemon/runtime_perf_bench_test.go",
    "internal/daemon/provider_usage_perf_bench_test.go",
    "internal/daemon/hooks_bridge.go",
    "internal/daemon/hooks_bridge_extended_dispatch.go",
    "internal/daemon/boot_hooks.go",
    "internal/daemon/boot_worktrees.go",
    "internal/daemon/session_pull_requests.go",
    "internal/daemon/skill_injection_policy.go",
    "internal/daemon/runtime_mcp_inventory.go",
    "internal/daemon/session_mcp_read_model.go",
    "internal/daemon/session_mcp_summary_refresh.go",
    "internal/daemon/mcp_authorized_source_grants.go",
    "internal/daemon/browser_bridge.go",
    "internal/daemon/provider_usage_resolver.go",
    "internal/worktree/aggregate.go",
    "internal/api/core/conversions_session_events.go",
    "internal/config/config_load.go",
    "internal/workspace/resolver.go",
    "internal/workspace/resolver_skill_sources.go",
    "internal/session/catalog_facets.go",
    "internal/session/mcp_read_model.go",
    "sdk/go/transport.go",
}

# Include workloads that exercise a different package across a production boundary.
CONSUMERS = {
    "acp": {"session", "store/sessiondb"},
    "events": {"session"},
    "runtimemcp": {"mcp"},
    "store": {"store/globaldb", "store/sessiondb", "session"},
    "tools": {"mcp"},
    "transcript": {"store/sessiondb", "session"},
    "workspacefiles": {"projectfiles"},
}


def select_workloads(paths, scheduled):
    all_jobs = scheduled or bool(paths & {
        ".github/workflows/runtime-benchmarks.yml", "scripts/check-runtime-benchmarks.py",
        "scripts/test-runtime-benchmarks.py",
    })
    packages = set(PACKAGES) if all_jobs else set()
    search = web = all_jobs
    for path in paths:
        if path in DAEMON_FILES or (path.startswith("internal/daemon/") and path.endswith("_bench_test.go")):
            packages.add("daemon")
        if path.startswith(("web/scripts/session-", "web/scripts/runtime-measure.ts",
                            "web/src/systems/session/", "web/src/systems/os/lib/",
                            "packages/client-core/src/")) and "/__tests__/" not in path:
            web = True
        if path.startswith(("internal/sessionsearch/", "internal/store/searchdb/",
                            "internal/api/core/session_search", "internal/store/globaldb/global_db_session_searchable")):
            search = True
        if not path.startswith("internal/") or (path.endswith("_test.go") and
                not path.endswith("_perf_bench_test.go") and path not in SHARED):
            continue
        directory = path.removeprefix("internal/").rsplit("/", 1)[0]
        for package in PACKAGES - {"daemon"}:
            if directory == package or directory.startswith(package + "/"):
                packages.add(package)
        packages.update(CONSUMERS.get(directory, ()))
    return packages, search, web


def shared_workloads():
    selected = os.environ.get("GO_PACKAGES")
    for filename, names in SHARED.items():
        if selected is None or "./" + str(Path(filename).parent) in selected.split():
            yield filename, names


def check_workloads(base: Path):
    for filename, names in shared_workloads():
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
    head_date = datetime.fromtimestamp(int(os.environ["HEAD_TIME"]), tz=timezone.utc)
    lines = [
        "## Runtime benchmark medians",
        "",
        f"Base `{base_sha}` → head `{head_sha}` · committed {head_date:%Y-%m-%d %H:%M:%S} UTC",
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
    elif os.environ.get("WEB_CHECKSUMS") != "skipped":
        lines.extend(["", "Web measurements omitted because checksum verification did not complete successfully."])
    (report / "medians.md").write_text("\n".join(lines) + "\n", encoding="utf-8")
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
    if os.environ.get("GO_PACKAGES") == "":
        write_summary(report, {}, {})
        return
    base = go_medians(report / "base.txt")
    head = go_medians(report / "head.txt")
    missing = base.keys() ^ head.keys()
    if missing:
        raise SystemExit(f"Go cases differ between revisions: {sorted(missing)}")
    for selected in os.environ.get("GO_PACKAGES", "").split():
        package = "github.com/compozy/compozy/" + selected.removeprefix("./")
        if not any(pkg == package for pkg, _ in head):
            raise SystemExit(f"No results for {package}")
    for filename, names in shared_workloads():
        package = "github.com/compozy/compozy/" + str(Path(filename).parent)
        for name in names:
            if not any(pkg == package and case.split("/")[0] == name for pkg, case in head):
                raise SystemExit(f"No results for {package} {name}")
    print(f"Verified {len(head)} Go cases with {GO_SAMPLES} samples per revision")
    write_summary(report, base, head)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    target = parser.add_mutually_exclusive_group(required=True)
    target.add_argument("--select", action="store_true")
    target.add_argument("--base", type=Path)
    target.add_argument("--report", type=Path)
    target.add_argument("--search", type=Path)
    args = parser.parse_args()
    if args.select:
        packages, search, web = select_workloads(
            set(sys.stdin.read().split("\0")), os.environ.get("GITHUB_EVENT_NAME") == "schedule"
        )
        print("packages=" + " ".join("./internal/" + pkg for pkg in sorted(packages)))
        print("search=" + str(search).lower())
        print("web=" + str(web).lower())
        print("compare=" + str(bool(packages) or web).lower())
    elif args.base:
        check_workloads(args.base)
    elif args.search:
        check_search(args.search)
    else:
        check_samples(args.report)
