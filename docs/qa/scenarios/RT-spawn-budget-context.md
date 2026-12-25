---
id: RT-spawn-budget-context
area: RT
title: Report the enforced spawn budget to agents
persona: Cora
journey: J-15
expected: An agent's situation context and lineage read models show only the spawn budget the daemon enforces (no unset `0` caps), `limits` names the session's governed depth and whether it can spawn, and a refused spawn names the cap that refused it (max_children, max_active_per_workspace, max_depth, or a model override without provider) with a recovery that matches it.
entry_points: situation context (startup and per-prompt); compozy__session_status; compozy__session_spawn; POST /api/agent/spawn
qa_status: untested
bug_ids: "#1046, #2379"
fix_status: fixed
retest_status: passed
fix_commits:
evidence: docs/qa/reports/2026-10-29-issue-1046-spawn-budget-context.md; internal/situation/service_test.go; internal/session/spawn_test.go; internal/daemon/native_tools_test.go
last_report: docs/qa/reports/2026-10-29-issue-1046-spawn-budget-context.md
overlaps: RT-session-spawn-wake; RT-spawn-ttl-cleanup
---

Create a user session, then a second session with `--parent` on it (provenance lineage, display
`spawn_depth: 1`, stored budget all zeros). Ask the second session to do "frontend with model A
and backend with model B in parallel" in child sessions. Confirm its context shows
`lineage.spawn_budget` as `max_children: 5, max_depth: 1` and `limits.governed_spawn_depth: 0,
can_spawn_children: true`, that it does not cite `max_children: 0`, and that both children run on
the requested models.

Ask one spawned child to spawn a governed child of its own. Confirm its `limits` show
`can_spawn_children: false` with a `spawn_blocked_reason` pointing at `compozy__subagent_delegate`,
and that a forced spawn fails with cause `max_depth 1 reached` and the subagent recovery, not the
"stop a live child" recovery.

Set `[session.spawn] max_children = 2` in the global `config.toml` and restart the daemon. Confirm a
user session reports `limits.max_children: 2` and `lineage.spawn_budget.max_children: 2` in its
situation context, that a third live governed child fails with `max_children 2 reached` and a
recovery naming `session.spawn.max_children`, and that each spawned child stores `max_children: 2`.
QA impact 2026-12-24 (unverified, #2379): read the same user session with `compozy__session_status`,
`compozy__session_list`, `compozy session status <id> -o json` and `GET /api/agent/me`. Each read must report
`lineage.spawn_budget.max_children: 2`, not `5`. A child that stores `2` must keep `2` after a change to `3`.
Confirm a workspace `config.toml` with `[session.spawn]` fails to load as global-only.

Call `compozy__session_spawn` with `model` but no `provider`. Confirm the refusal reads
`provider is required when model is set` instead of the generic `invalid tool request`.

## Start children at the same time (planned, not walked)

1. Use a provider fixture that needs 20 seconds to start. Set `max_children = 3`.
2. Send four spawn requests of one parent together. Verify that three children start at the same time.
3. Verify that the fourth request fails at once with `max_children 3 reached`.
4. Stop the parent during the starts. Verify that no child stays active.

`TestManagerSpawnAdmissionReleasesBeforeProviderStart` covers the limits and the parallel starts.

## Prompt reuse

Capture the first ordinary ACP prompt and a later turn for a session with a 330-tool
permission policy. The first message contains one situation block. Later turns keep
changed session names, states and timestamps, but reuse the unchanged top-level
`lineage` prompt section; the block stays below 1000 characters. Change the policy,
compact the provider, lower its observed context usage, and replace the ACP session:
each invalidation delivers full lineage again. HTTP/UDS `/agent/context` retains
its original nested `session.lineage` payload.
