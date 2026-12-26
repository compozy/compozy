---
id: RT-session-parent-provenance
area: RT
title: Session creation provenance recorded and queryable across CLI/HTTP/tool
persona: Ada
journey: J-15
expected: compozy session new --parent <id> creates a user-type session whose lineage carries parent_session_id, root_session_id inherited from the parent's tree, and a server-computed spawn_depth, with no TTL, auto-stop, budget, or permission narrowing; a cross-workspace or missing parent is rejected with a deterministic error. POST /api/sessions accepts parent_session_id and infers the caller session when validated agent identity headers arrive without an explicit parent. compozy session new in the shell of a managed session records that session as the parent; --from-session none records the operator and no parent, and --from-session <id> records the named session. An inferred creator in another workspace or profile, or in a side chat, does not refuse the creation; the new session has no parent and its initiator names the creator. compozy__session_create records the bound caller automatically (same workspace only). session list --parent <id> returns direct children, --root <id> returns the whole tree including the root, and the human table shows a Parent column; the same parent/root filters work on GET /api/sessions (HTTP+UDS) and compozy__session_list. Governed spawn (compozy spawn) semantics are unchanged, and the reaper never touches user-type provenance sessions.
entry_points: compozy session new --parent; compozy session new --from-session; compozy session list --parent/--root; POST /api/sessions; compozy__session_create; compozy__session_list
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-session-sidebar-parent-20260806-212647-734931-lab/qa-artifacts/qa/journey-log.jsonl
last_report:
overlaps: ET-session-command-catalog-parity; RT-session-list-row-actions
---

Added by the session parent-provenance backend (2026-08-06): provenance-light lineage on user
sessions across native tool, CLI, and HTTP/UDS create paths plus parent/root catalog filters.
Flag only — walk in the next QA cycle.

Release v0.7.1 regression: create a worktree-bound user session with `parent_session_id`,
then call `compozy__session_changes` through its hosted MCP connection. The granted native
tool remains callable and agrees with HTTP, UDS, and CLI. A provenance link must not turn
the session's inherited native tools into an empty delegated ceiling. The existing
`TestDaemonSearchSessionFilesWorktreeBoundIT005` Changes parity case owns this check;
release-mode validation runs in CI.

Creator identity of `compozy session new` (issue #2336): ask an agent to run `compozy session new`
from its shell, with no flag. The command must omit the old operator hint.
Repeat with `--from-session auto`. Both sessions appear below the calling session, and
`compozy session status <id> -o json` gives the parent and `lineage.kind: provenance`. Repeat with
`--from-session none` and see a top-level session of the operator. Repeat with `--cwd` of another
workspace and see a session with no parent. Its entries in `GET /api/permissions` have
`initiator_kind: agent_session` and the id of the creator. Then name the first session with
`--parent` for the other workspace and see the refusal. Last, let the new session of an always-on
agent finish and see the wake in the session that created it.

Run `compozy session new` outside a managed session. Verify that the operator creates the session.
Repeat with `--from-session auto` and expect a refusal. Check the creation help in English and Brazilian Portuguese.
Send a plain `compozy session prompt` inside a managed session. Verify that this prompt still uses operator input.

2026-08-06 walked in lab compozy-session-sidebar-parent-20260806-212647: CLI explicit --parent (parent/root/depth-1, user type, no governance fields), chained depth 2 under the original root, list --parent/--root filters (JSON + human Parent column), missing-parent and distinct-workspace rejections, HTTP explicit parent_session_id, and HTTP identity-header inference all passed live. Native-tool auto-link and reaper exclusion are covered by race-enabled suites (TestDaemonNativeTools, TestSpawnReaperSweep) since the lab carries no provider credentials. Verdict: pass.
