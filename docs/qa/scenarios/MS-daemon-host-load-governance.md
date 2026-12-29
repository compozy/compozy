---
id: MS-daemon-host-load-governance
area: MS
title: Keep the host responsive while many agent sessions run
persona: Dora
journey: J-drain-daemon-safely
expected: Agent ACP process groups and every tool they spawn run at `daemon.load.agent_niceness` (default 10, `ps -o nice` shows it on the agent tree); with normalized 1-minute load above `daemon.load.admission_threshold`, scheduled/trigger automation runs, Loop sessions/prompts, and scheduler wakes wait up to `daemon.load.admission_max_wait` while user prompts, user-created sessions and manual automation runs start immediately. Delegations queue before worktree setup when the host lacks capacity; `compozy doctor -o json` reports the `runtime.load` item (pressured as warning); threshold `0` disables sampling and niceness `0` keeps normal priority. An idle daemon with bound hosted-MCP clients stays near zero CPU (no 100ms projection polling, no 30s model-catalog full hydration for fresh sources).
entry_points: config.toml [daemon.load]; compozy config get|set daemon.load.*; HTTP/UDS GET /api/doctor; compozy doctor -o json; ps/top on the agent process tree
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report:
overlaps: MS-daemon-memory-reporting
---

Added 2026-10-18 for branch `perf/daemon-load-mitigations`. The walk starts ≥5 managed sessions in an
isolated home, saturates the host (e.g. parallel `yes > /dev/null`), and proves the niceness of each
agent tree, the background-only admission hold (a scheduled automation waits, a user prompt does not),
the doctor item, both disable switches after restart, and idle daemon CPU with sessions bound.


Review remediation 2026-10-18: include ACP `terminal/create` commands in the
priority inspection. Agent-owned groups use the configured niceness, while human
and system terminal groups retain inherited priority. Exercise an existing Goal
session through work, continuation, and compaction: each waits before a durable
submission under pressure, and cancellation releases the wait without dispatch.
Enqueue more than three full Goal outbox batches, send one nudge, and verify that
all ready events and session cleanups drain before the next fallback sweep. A
failed acknowledgement or Stop remains durable and is retried on a later wake.
The terminal manager uses real process groups for the priority regression; managed
input and relay suites own cancellation, exact dispatch counts, and batch retry
boundaries. The full multi-session CPU saturation walk above remains unverified.


Hosted MCP fan-out regression: with multiple bound peers in the same profile/workspace and
identical effective policies and native availability, one epoch change builds one shared
projection. Each stream retains its own digest suppression and receives a private copy of
changed tools. Repeat with different lineage grants, agent allowlists (including an explicitly
empty grant), session-specific availability, profiles, and workspaces; views must remain isolated.
Change a consuming peer's policy while another peer builds or supplies a cached result;
the consumer must receive only its newly authorized tools. Release or cancel a peer during a
build and confirm other peers continue. Unversioned state
still refreshes at the existing fallback interval; providers without a declared projection scope
retain per-bind isolation.

Focused evidence: `TestHostedServiceProjectionGenerationCache` covers fan-out, policy and
availability isolation, caller mutation, epoch changes, cancellation, and release;
`TestHostedMCPProjectionStreamGenerationCache` and `TestHostedMCPProjectionStreamPush` exercise
the existing UDS SSE path. `BenchmarkHostedStreamProjectionFanout` compares 1 and 16 streams
with and without sharing. These checks do not certify the CPU-saturation journey above;
its full walk remains unverified because local full/E2E execution is prohibited for this change.

SQLite contention acceptance (#1227): in an isolated home, run approximately 30 concurrent
sessions producing streaming transcripts, health updates, process observations and event
summaries. During the load, send messages, update session state and repeatedly read transcript
pages and the session catalog. Record before/after p99 read latency, transaction count per
second and bytes written per minute to the global database on the same machine. Interactive
requests must have zero cancellation/contention failures caused by background writes, and
none of the reported hot operations may hold a write transaction for one second. Stop cleanly,
reopen, and confirm accepted telemetry and latest health/cache state survive. Upgrade a large
pre-relocation database and compare Observe results. This walk remains unverified until the
[contention report](../reports/2026-11-03-sqlite-contention.md) contains its receipts.


Launch inheritance (#1374): on Linux, inspect a command that forks children immediately at
startup through managed subprocesses and both agent terminal modes. The launch thread and all
children must already have at least the configured niceness before any post-start adjustment;
the daemon's launching thread remains unchanged. Repeat `TestSetProcessGroupNiceness` under
`-count` stress in Linux CI. Include visible and hidden `terminal.exec` requests for agent, human, and system actors;
only agent requests receive the configured priority. Priority failure diagnostics must use
the service logger and identify the child PID when launch succeeds. Human/system terminals
retain inherited priority. macOS retains
best-effort post-start group adjustment (including its in-flight fork limitation); Windows
continues to ignore niceness. The canonical procutil suite owns the deterministic pre-exec
boundary; subprocess and terminal suites own launch-path wiring. Full host saturation remains
outside focused local validation.

Agent limit 2026-12-24: set `limits.max_concurrent_agents = 1` in the user `config.toml` and restart. Keep one
session in a long turn. A scheduled automation creates no session until that turn ends, and the log has
`session.start.agent_slot_wait` and then `session.start.agent_slot_acquired`. A spawn from the working session fails after
20 seconds with `agent_limit_reached`. The due check of an always-on agent stays due and runs after the turn. A new
session of the user starts at once and the log has `session.start.over_agent_limit`. Remove the key and restart. The configured agent limit no longer delays new work. Open a home whose earlier General save wrote `max_concurrent_agents = 20` and both
`daemon.reload_timeouts` keys: the first load changes the three lines into comments, no limit applies, and a new
explicit `20` stays.

## Delegated starts

1. Set `limits.max_concurrent_agents = 1`. Restart the daemon.
2. Delegate 50 async tasks in one active turn. Keep that turn active for more than 20 seconds.
3. Verify 50 distinct `queued` rows without child sessions or new worktrees. Repeat one idempotency key.
4. Cancel one queued request. End the parent turn normally.
5. Verify that 49 requests start in order, one at a time. Confirm one result per task.
6. Repeat with CPU sampling enabled and a limit above the logical CPU count.
7. Verify at most three concurrent starts across parents, including worktree setup.
8. Raise normalized load above the threshold. Confirm that user prompts still start immediately.
9. Keep the host under pressure through `admission_max_wait`. Verify at most one new delegated start per sample.
10. Verify that a drain, parent stop or turn interruption prevents pending requests from starting.
