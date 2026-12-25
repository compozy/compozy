---
id: RT-worktree-api-surface-parity
area: RT
title: Read and mutate identical worktree state across agent surfaces
persona: Bruno
journey: J-worktree-management
expected: HTTP, UDS, CLI, native tools, and both worktree streams pass name and ID references to one workspace-scoped runtime contract, report not-ready only for a real state refusal, and preserve canonical payloads, deterministic error codes, risk and approval metadata, ordered replay, redacted events, repository capability diagnostics, and cache isolation.
entry_points: HTTP/UDS GET|POST /api/workspaces/:workspace_id/worktrees; POST .../adopt; POST .../discovered/remove; GET .../:worktree_id; GET .../status|exit|stream; POST .../cancel|dismiss|exit/actions|exit/cancel; DELETE .../:worktree_id; GET /api/worktrees/catalog-stream; compozy__worktree_list|inspect|create|remove
qa_status: pass
bug_ids: BUG-20260813-base-ref-accepted-before-validation
fix_status: fixed
retest_status: pass
fix_commits: 0d54b6fe
evidence: /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/http-worktree-inspect.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/uds-worktree-inspect.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/native-worktree-inspect.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-support-20260813-083057-155448-lab/qa-artifacts/qa/base-ref-refusal-fixed.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/api-status-by-name.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/api-inspect-removed-by-name.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/api-inspect-old-id-tombstone.json; /Users/pedronauck/dev/qa-labs/compozy-worktree-lifecycle-fixes-20260815-004729-655016-lab/qa-artifacts/qa/logs/api-recreated-ready.json
last_report: docs/qa/reports/2026-08-14-worktree-lifecycle-fixes.md
overlaps: RT-worktree-cli-lifecycle
---

QA impact: Task 02 adds the full agent-operable worktree surface. The Phase C walk must compare
payloads and refusal bodies across transports, verify foreign-workspace calls disclose no target
data, assert native risk/approval/capability metadata, and reconnect through `after_sequence` and
`Last-Event-ID` without gaps, duplicate events, unredacted diagnostics, or cache crossover.

QA impact: Task 05 adds exit planning, actions, cancellation, and progress events. The Phase C walk
must compare the complete exit payload and deterministic failures across HTTP, UDS, and CLI.

2026-08-13 fix replay: an invalid base ref now returns HTTP `409` with the canonical
`base_ref_not_found` code before pending persistence; a refreshed listing contains no rejected row.
The complete cross-transport, stream replay, isolation, and exit matrix remains in this charter.

2026-08-14 lifecycle fix flag: repeat ref-taking reads and mutations by name across HTTP, UDS, CLI,
and the supported native tools; confirm the same canonical row and refusal code at every boundary.

2026-08-14 targeted walk: direct HTTP status returned canonical ID `wt_d6b01c5928bcc5fa` for the
name reference; remove and dismiss reached the same row; name lookup stopped resolving the dismissed
tombstone while ID lookup preserved it; recreation with the retained branch produced ready row
`wt_f593dc7d824caa9d`. UDS was exercised by the CLI journey, and the canonical transport suites own
the exhaustive name/ID and native-tool parity matrix.


2026-09-16 bulk-removal impact: both menubar and overview expose bounded selection and individual
missing-record resolution. Verify mixed and missing-only selections, Escape/Shift/select-all,
active/foreign/archived/discovered exclusions, immutable targets during live updates, per-item
partial results and failed-only retry. Metadata dismissal preserves replacements and history;
repeated dismissal and refresh/restart stay clean. No force or session stop is implicit.
Current run: `docs/qa/reports/2026-09-16-worktree-bulk-delete.md` (targeted rendered and API evidence recorded; final CI pending).

2026-10-19 #813 impact: HTTP/UDS `DELETE …/worktrees/{worktree_id}` and `POST …/dismiss` accept
`delete_branch` (dismiss also `force`) and answer `200 {"branch": {...}}` only when it is set;
requests without it keep `204`. `compozy__worktree_remove` accepts `delete_branch` and returns the
same outcome as `branch`. Parity is covered by the handler, transport-parity and native-tool suites.

2026-10-20 discovered-removal impact: `POST …/worktrees/discovered/remove` `{path, force?}` on HTTP
and UDS, and `compozy__worktree_remove` `path`. Isolated-lab walk: HTTP detached HEAD with a unique
commit → 409 `worktree_unpushed_requires_force` (1 commit), forced → 204; UDS clean live → 204;
registered path → 409 `worktree_registered` with checkout intact; main checkout → 409
`adoption_main_checkout`; unlisted → 404; blank → 400. Byte parity is owned by the transport-parity
suite; the native-tool suite owns the `path` input.

Detached-worktree regression: request status details with explicit forge refresh while the stored
branch is empty. Return local status with no forge facts, without a Git/forge lookup or a spurious
cancellation. Repeat with the forge display service absent. Branched worktrees retain the existing
refresh and provider-unavailable behavior. Automated coverage: `TestServiceStatus`.

## Native error parity — 2026-10-28

Native refusal parity (#1012): duplicate creation returns `worktree_name_taken`; removal while session-bound returns `worktree_session_active` with a readable explanation. A real workspace prune failure retains `tool_backend_failed` / `backend_unhealthy` and a sanitized cause. Verify that refusals do not replace or remove the checkout.

The [targeted report](../reports/2026-10-28-native-tool-errors.md) records the real isolated-daemon re-walk, automated evidence, and limits. Broader scenario status is unchanged.

2026-11-01 responsiveness audit impact: compare HTTP and UDS aggregate worktree reads with
`all_workspaces=true`, a selected profile, and explicit `workspace_ids`. Only selected registered
workspaces may reach metadata hydration; an empty authorized selection returns no rows, and a
workspace-catalog failure stops before hydration. Verify unchanged owner labels, deterministic
ordering, default archived-workspace exclusion and explicitly selected history. The API admission
suite and real-SQLite worktree suite own automated evidence; this revision's transport/browser
scenario re-walk remains pending. Evidence and limits: [API and Tasks audit](../reports/2026-11-01-performance/api-tasks.md)
and [worktree audit](../reports/2026-11-01-performance/worktree-workspace.md).

2026-11-02 review follow-up: if one row encounters a transient workspace lookup
or uncached repository-identity failure, later rows must retry resolution and retain available
forge facts; after success, subsequent rows share that resolution. The existing
`TestGlobalDBWorktreeStore` fixture verifies three ordered rows using real SQLite
and Git, with a controlled lookup failure at the I/O boundary. It fails before the
correction and passes under race afterward. The repository variant makes the temporary
fixture root unavailable to the real Git runner, then restores it for the next row.
Stable negative identity caching remains unchanged. The aggregate benchmark also checks
local and forge status on every one of its 64 rows. These checks do not replace
the enclosing transport journey or alter its historical verdict.

2026-11-02 PR-cache failure-isolation follow-up: an unreadable cached PR row must not
hide independently readable forge facts for other authorized worktrees. Aggregate and
workspace listings share this behavior while preserving row order, local status and
workspace/repository/branch identity. The canonical `TestGlobalDBWorktreeStore` case
uses real SQLite and Git: one schema-valid JSON object that cannot decode as a list
previously suppressed all five other cached observations; the corrected listing retains
those five. Focused race coverage also verifies that cancellation stops individual
fallback reads and that a failed single-row read is not repeated. Normal 64-row reads
still use one PR batch and check every returned row's status and forge facts.
Evidence and exact commands: [worktree audit](../reports/2026-11-01-performance/worktree-workspace.md).
This adds service/store evidence; the enclosing HTTP/UDS/CLI/native transport re-walk
and current-head CI remain separately owned. Historical scenario status is unchanged.

Removed-record visibility: seed ready, failed, missing and removed records. Native, HTTP/UDS and
CLI list reads omit only removed records by default. Explicit `include_removed=true` (CLI
`--include-removed`) restores them, including All projects; discovered checkouts remain visible.

The Web adapter explicitly includes removed records for bound-session resolution, while the
visible catalog still hides them. Verify a stopped session bound to a removed worktree retains
its recorded name/state and Resolve control.

Open the project Worktrees palette with one ready and one removed record in the shared query.
Verify that only the ready record is offered and the total is one, while bound-session lookup
still retains the removed record. The `OsCommandPalette/WorktreesView` story covers this state.

Long list (2026-12-24): use a workspace with 40 ready worktrees, five removed records and one
checkout whose Git status does not return. A list with `refresh` must answer in less than 35 seconds
on HTTP, UDS, CLI and `compozy__worktree_list`. The blocked row has null `dirty`, `ahead` and `behind`,
its status gives `read_error`, and the other rows show live values. A second refresh without a change
in the checkouts must emit no `worktree.status_refreshed`. Then call `compozy__worktree_list` with
`state: "ready"` and `limit: 5`: it returns the five newest ready worktrees and `total: 40`.

2026-11-13 #1663 impact: HTTP/UDS `POST …/worktrees/remove` and native
`compozy__worktree_remove` accept 1–100 `targets` and `dry_run`. Compare ordered per-item risk,
errors and partial results for clean, dirty, unknown, foreign-profile and discovered targets.
Preview must not mutate registry/status/checkout or invoke hooks/teardown; actual removal repeats
authoritative checks. Reject ambiguous selectors and path plus branch deletion. Existing singular
DELETE/native calls retain their shapes. The existing handler, transport route and native suites
own coverage; CI is the only validation gate for this revision.
