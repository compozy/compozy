---
id: RT-session-catalog-server-scope
area: RT
title: Session catalog scope is enforced by the daemon
persona: Lea
journey: J-15
expected: Session list and catalog-stream requests require exactly one of workspace_id or all_workspaces, carry the selected profile or all_profiles scope, and preserve it through initial reads, live events, and Last-Event-ID replay. A workspace-scoped list or stream never includes sessions from another workspace or profile; aggregate scope includes every requested workspace and profile, including sessions without a workspace.
entry_points: compozy session list; GET /api/sessions and GET /api/sessions/catalog-stream over HTTP and UDS; web session catalog; profile=<name>; all_profiles=true; all_workspaces=true
qa_status: skipped
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence:
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-profile-stream-isolation; RT-session-attention-catalog
---

story: As an operator, I can choose one project or Global and trust the daemon to enforce that catalog boundary for pages and live updates.

2026-08-21 qa-impact: list and stream scope moved to the shared server handler, including replay. Task 13 owns the live walk.

The profile-stream scenario owns the profile-filtered initial, live, and replay assertions; this row
must still compare CLI, HTTP, and UDS for the workspace/all-workspaces contract and cross-link that
owner rather than silently omitting profile and transport coverage.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

SQLite audit 2026-10-09: While another connection owns the SQLite writer, list sessions and agent metrics with an expired attach lease. Reads must complete, expose the lease as detached, preserve workspace/profile filters and durable ordering, and leave cleanup to the explicit sweep. The existing global session list/page/metrics suites own this backend check.

See [SQLite performance and contention evidence](../reports/2026-10-09-sqlite-performance.md)
for exact verification and limits. These backend checks do not replace or promote the
scenario's historical browser/provider verdict.

Issue #756 acceptance: with both active and persisted verdict-only `system` judges, the default CLI/HTTP/UDS catalog, sidebar, sessions modal, facets and attention summary exclude them before pagination. `--type system` / `type=system` returns them under the same profile/workspace scope. Direct session reads remain available; no archive/delete/migration is required. Verify a user session whose name resembles a gate stays visible.

Issue #933 backend acceptance: after boot reconciliation, repeat list/status reads
with hundreds of stopped sessions. Reads must not repair metadata, update the
catalog, or create stop receipts. Warm lists must reuse unchanged metadata while
observing current catalog ownership, transcript epochs and attention. Replace,
corrupt and remove one metadata file; verify invalidation, stable creation-time/ID
ordering, and unchanged workspace/profile filtering. Backend evidence and limits:
[session inventory performance](../reports/2026-10-23-session-inventory.md).

SQLite pool isolation (#1227): occupy the global writer pool while reading scoped catalog
pages, workspace resolution and health. Those reads must still complete from independent
read-only connections, preserving the existing scoped results. The global open suite owns
the storage invariant; the concurrent-session journey belongs to
`MS-daemon-host-load-governance`.

Session annotation acceptance. Read a catalog page filtered by `annotation_namespace` and
`annotation_key` over HTTP and UDS. Verify the exact scoped total and reject a cursor reused with
another key. On a page containing only the annotated parent, verify that `annotated` counts matching
unarchived descendants, including grandchildren, and `children` still counts unrelated direct
children. Verify the parent's `annotation` through `compozy__session_describe`.

## Session labels

Use the same profile in two projects and User. Create Release in one project and verify that
each catalog returns the same ID. Assign it to one root. A workspace-bound caller with the
read grant can discover the definition. Verify that it cannot manage the catalog, name a
foreign root to change it, or obtain conflict examples. Repeat without the tool grant.
A foreign profile with its own Release must have a different ID. Check an authorized
`include_labels=true` aggregate and reject a scoped predicate with `all_profiles=true`.

Subscribe in both projects and the other profile. A rename wakes both projects through
`session_catalog_changed` with kind `label_catalog`. An assignment wakes the owning project
and its aggregate. Verify replay from the last event ID and silence for stale or unchanged writes.
