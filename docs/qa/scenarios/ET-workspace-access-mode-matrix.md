---
id: ET-workspace-access-mode-matrix
area: ET
title: Decide cross-workspace requests from the session permission mode
persona: Ada
journey: J-cross-workspace-access
expected: The effective level, folder limits and consent for the selected destination control access. The audit identifies each crossing.
entry_points: compozy__session_status; compozy__session_history; GET /api/sessions?all_workspaces=true (agent identity); compozy__workspace_info; compozy__loop_executions; compozy spawn --workspace; POST /api/agent/spawn (HTTP+UDS); GET /api/agent/me (HTTP+UDS); compozy logs --type workspace.access_denied; /docs/cli/spawn; /docs/agents/spawning; /docs/sessions/safe-spawn; /docs/configuration/config-toml; /docs/hooks/event-catalog; /docs/sessions/permissions#cross-workspace-access; /docs/workspaces; /docs/workspaces/resolver#isolation-and-cross-workspace-access; skills/compozy/references/native-tools.md; skills/compozy/references/agent-definitions.md
qa_status: untested
bug_ids: BUG-20260730-tool-invoke-202-empty-success; BUG-20260910-cursor-mcp-error-schema; BUG-20260910-cursor-denial-hides-workspace-policy; BUG-20260910-task-claim-workspace-identity
fix_status: pending
retest_status:
fix_commits: 4ef8e8c;7285bf3c
evidence: docs/qa/evidence/2026-09-10-qa-execution-unblock/cross-deny-events-final.json; docs/qa/evidence/2026-09-10-qa-execution-unblock/cross-deny-audit.json
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-workspace-access-prompt-outcomes; ET-native-workspace-scope-isolation; MS-workspace-resolution-chain
---

## Agent reach (2026-12-28)

1. Start in project A. Repeat a native read and change in B, another profile, User scope and All projects.
2. At Full access, expect both operations without a destination question. Include workspace folders and a stopped-session archive preview.
3. At Approve reads, Accept edits and Auto-review, expect one question per new destination. Choose Allow for this session.
4. Check that separate tool approvals still apply. Repeat the same destination through the agent API before and after consent.
5. At Deny all, expect refusal without a question. Confirm that an unknown session reveals no target details.
6. Repeat with wider access. Check the grant source in the audit. Confirm explicit folder limits still restrict Full access.
7. Compare CLI, native, HTTP and UDS outcomes. Check actor, destination, mode and source in the access events.
8. Repeat on a linked computer with RT-agent-reach-two-computers.

No manual walk for this change. CI coverage: Verify `TestPlaceReach`, `TestNativeSessionTargetAccess` and Go integration `TestWorkspaceAccessIntegration`, `TestDaemonComputerAgentLevels`.

## Earlier coverage

These records describe previous releases. Use the steps above for the current version.

2026-09-27 scope update: current coverage follows the surviving product surfaces; a fresh walk is required.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-10-07 (memory removal): the native read seam used for the read-decision matrix moved from the retired `compozy__memory_list` to `compozy__task_list`; the mode matrix itself is unchanged. The skip above still stands.

QA impact 2026-12-09 (v0.9.0 loop-substrate / Tasks removal): `compozy__task_list`, `compozy__task_run_claim_next`, `compozy task next`, and `POST /api/agent/tasks/claim-next` were removed, and `/docs/autonomy/safe-spawn` moved to `/docs/sessions/safe-spawn`; use `compozy__loop_executions` / `compozy__workspace_info` for the native read-decision seam. The mode matrix itself is unchanged.


2026-10-21 U5 grant coverage: repeat the matrix with an operator-authored
`workspace_access: unrestricted` definition under `deny-all` and `approve-reads`.
Project, User and cross-profile reads must succeed with `source=agent_grant` and
actor/target profile plus target kind in the audit. Aggregate session/task/Loop
reads accept granted sessions. Global and foreign-profile desktop partitions remain denied.
Agent-credentialed definition writes setting the grant return
`workspace_access_operator_only`. A child definition alone cannot elevate an ordinary
creator. Resume preserves the effective grant; deferred execution uses its persisted
ceiling, including after an agent edits executable fields and the daemon restarts.
Extension-provided grants are discarded. U5 targeted evidence is recorded in
`docs/qa/reports/2026-10-21-all-projects-user-scope.md`; the integrated browser walk remains pending.

QA impact 2026-11-03 (#1169, owner decision reversing part of User Scope Work ADR-003): the mode
table now also covers reads of another profile and All projects aggregate reads. Walk it with an
`approve-all` session in workspace A and profile X: `compozy__session_status` and
`compozy__session_history` with only the `session_id` of a session in workspace B and profile Y
succeed, and a secret seeded in that session's name, messages, and tool input/output comes back as
`[REDACTED]` while the same read of an own-scope session is unchanged. An agent-identity
`GET /api/sessions?all_workspaces=true` succeeds; a write through an aggregate route
(`POST /api/workspaces/folders`) and a write tool aimed at the other profile stay denied and name
`workspace_access: unrestricted`. Under `deny-all` the same session-id read is denied, and the
denial is byte-identical for an existing foreign session and a missing id; the message names the
deny-all axis and no target. Audit events carry target kind `unresolved` for the missing id.


QA result 2026-11-03 (#1169): targeted isolated acpmock walk over hosted MCP and HTTP passed for the journeys above; Web and live providers were not walked. Evidence: `docs/qa/evidence/2026-11-03-issue-1169/verification-report.md`.

QA impact 2026-11-16 (#1779): extend the native matrix to `session_wait`, `session_stop`,
`session_approve`, `session_clarify_answer`, `session_prompt_cancel`, `session_compact` and
`monitor_create kind=session`. Verify same scope, same-profile foreign workspace under approve-all,
default-mode consent, deny-all, cross-profile reads versus mutations, unrestricted, and operator.
A monitor registered while access is allowed must hide a revoked target's name/state/match in both
full and compact wakes and native/agent-authenticated HTTP/UDS retained results (`access_denied`,
`unknown`, false). Seed a secret in the foreign name and verify redaction. `scope=global/all` task
reads and `all_profiles` retain
policy-readable rows; global definition and cross-profile writes remain denied without the grant.
Process tools stay in the caller workspace/profile, reparenting keeps source and parent together,
and moving profiles still requires target write authority. PR monitors and terminals remain local.
Agent-memory refusals identify the owning always-on main session requirement. Workspace folders and
cleanup across all workspaces retain the operator/unrestricted barrier.

Focused executable verification is owned by `TestNativeSessionTargetAccess`,
`TestPermissionModeReach`, `TestManagerCrossProfileReadClassification`, `TestMonitorSessionWaker`,
`TestSessionMonitorHandlers`,
and the isolated SQLite/real-session-manager journey in `TestWorkspaceAccessIntegration`.
The existing broader skipped QA status is unchanged; these checks do not claim a browser/provider walk.

QA result 2026-11-16 (#1779): the focused policy, native dispatch, task read/mutation, and monitor
wake suites passed. `GOMAXPROCS=2 go test -p 2 -tags integration ./internal/daemon -run
'^TestWorkspaceAccessIntegration$' -count=1 -timeout=120s` passed with real session managers,
isolated homes and SQLite catalogs: an approve-all owner registered a foreign-workspace monitor,
waited for the target, stopped it, and received the stopped-state wake. The HTTP/UDS monitor suite
also passed authenticated retained-target revocation, viewer authorization and operator reads.
No live daemon was used.

Review follow-up for #1779: under a prompted mode, select **Always allow** for a foreign
session monitor, then verify later results and full/compact wakes retain readable state. Revoke
the exact grant or switch to deny-all/session rejection and verify redaction. **Allow once**
admits only the current call. Delete an own-scope target and verify `gone`/matched remains
readable, including after restart. `TestGlobalDBSessionMonitors` owns the real SQLite migration
and target-scope round trip; `TestServiceSessionMonitorsAcrossRestart` owns recovered wakes.

QA result for the review follow-up: prompt grants/revocation, deleted-target full/compact wakes,
restart ownership, SQLite scope backfill and reopen passed in those owning suites. The isolated
real-session journey and authenticated HTTP monitor suite passed again after the repair.

Additional review coverage for #1779: list a readable task whose active run and blocking
dependency belong to a denied workspace. Its list and child summaries must omit the run,
current-run ID, dependency reference/count and dependency blocked reasons. Their status must
match the canonical task state even when a hidden relation keeps it running or blocked.
The public catalog must hide denied execution details while preserving the selected task page,
canonical status, ordering, totals, facets and cursor. Catalog child/dependency counts remain
task-owned aggregates; expanded task views count only readable relations. Inspecting the denied
run directly must refuse access, and task inspection must also hide that run, bound session,
run-associated events and dependency references. Operator reads retain the complete relations. Monitor registration
also owns its captured target scopes: mutating input, create, list, reused or cancel snapshots
must not alter later authorization ownership.

QA result for additional review coverage: task relation and run inspection regressions failed
before their fixes and passed afterward. Monitor scope mutation likewise failed before copying
and passed across create/list/reuse/cancel snapshots afterward. Existing real SQLite task
summary and monitor persistence suites passed; the permission-intent migration suite retained
its authority/idempotency checks through schema 205. Race validation remains assigned to CI.

QA result for the public-read closure: the real SQLite catalog regression reproduced denied
execution disclosure through both User `global` and `all` reads, then passed with pagination
and aggregate metadata unchanged. Task inspection reproduced the alternate-path disclosure,
then passed with denied runs, sessions, events and dependencies hidden. Task list and child
summaries preserve canonical running/blocked state and count only readable children. The
existing SQLite catalog authority, summary parity and expanded-read suites passed again.
