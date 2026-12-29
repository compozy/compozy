---
id: MS-daemon-memory-reporting
area: MS
title: Configure and inspect daemon memory reports
persona: Dora
journey: J-drain-daemon-safely
expected: With daemon.memory_report_interval above zero, Compozy emits baseline, periodic, and joined-shutdown process-memory snapshots and exposes the same latest runtime.memory evidence through HTTP, UDS, and compozy doctor -o json. Setting the interval to 0s requires a daemon restart, starts no periodic worker, and produces an explicit disabled diagnostic.
entry_points: Web General Settings > Advanced > Memory usage logging; config.toml; compozy config; HTTP/UDS GET /api/doctor; compozy doctor -o json; daemon logs
qa_status: skipped
bug_ids:
fix_status:
retest_status: pass
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-ms-wave2-current-20260730-061842-796290-lab/qa-artifacts/qa
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: RT-002
---

Set the interval to a short positive duration, restart, and compare two `[memory]` log records with
the `runtime.memory` item from HTTP, UDS, and CLI. Confirm heap, goroutine, uptime, and resident
fields are populated. On macOS, Linux and Windows, confirm `resident_memory_kind=current`. Give the
daemon a short load, then wait for two reports: `resident_memory_bytes` goes down, and
`resident_memory_peak_bytes` keeps the highest value. On macOS, `resident_memory_bytes` is close to
the Memory column of Activity Monitor. Confirm `heap_idle_bytes`, `heap_released_bytes` and
`runtime_sys_bytes` in both the log record and the doctor item. Set the value to `0s`, restart,
confirm no periodic record appears, and verify doctor reports a deterministic disabled state. Stop
the daemon and confirm teardown joins cleanly.

## Memory by owner

1. Disable telemetry export. Set `daemon.memory_report_interval` to `10s` and restart the daemon.
2. Start sessions over HTTP and stdio. Open the session list and read transcripts with completed tool calls.
3. Compare the latest `[memory]` log and `runtime.memory` evidence for the same snapshot over HTTP, UDS and CLI.
4. Check `tool_catalogs`, `tool_catalog_bytes`, `session_rows`, `session_rows_bytes` and `history_cache_bytes`. The history limit is 67,108,864 bytes.
5. Compare `hosted_sessions_http` and `hosted_sessions_stdio` with the live sessions on each transport.
6. Subtract `runtime_sys_bytes - heap_released_bytes` from `resident_memory_bytes`. Compare the result with `non_go_memory_bytes`, with a minimum of zero.
7. When `resident_memory_available` is false, verify that the report omits `non_go_memory_bytes`.
8. Keep the sessions open. Stop reads and writes for two minutes.
9. Check the next report for a decrease in `sqlite_cache_bytes`. Read the same transcripts and compare the data.
10. Submit a prompt during cache release. Check that the session records the prompt and the reply without an error.
11. Enable metric export and restart the daemon. Compare each available gauge with its snapshot field.
12. On macOS, record the peak and idle footprints for three equal cycles with 40 open session databases.
13. Check that each idle footprint stays below half of its peak.
14. Check that the third idle footprint stays within 110% of the first idle footprint.

QA impact 2026-12-24: macOS reports the current memory. Before, it reported only the peak as
`resident_memory_kind=peak`. The peak has its own field on each system. This change is not walked.

QA impact 2026-07-15: new config, Web, logs, lifecycle, and doctor behavior. Planning flag only; no
QA session ran in this implementation slice.

Phase C planning 2026-07-19: persona normalized to Dora and linked to J-drain-daemon-safely;
companion to the §3.5 memory-observability probe. Forensic contract (SD-006): timestamped `[memory]`
log records compared with `runtime.memory` from HTTP, UDS, and `compozy doctor -o json`; the `0s`
disabled diagnostic; and the clean teardown join.

src: .compozy/tasks/hermes-comparison/_techspec.md#35-reliability-adr-010-fixes-d5

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

Under sustained load, compare idle and released Go heap bytes after a burst of session reads.
The monitor can request a release after one minute with at least 256 MiB idle and unreleased.
That amount must also reach half of the in-use heap. Check for a five-minute cooldown between requests.
Confirm four concurrent session reads still work and a later read can reopen an idle connection.
Stream text and verify live activity advances between the one-second metadata checkpoints. A tool change must persist immediately.
