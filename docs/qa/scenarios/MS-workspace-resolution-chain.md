---
id: MS-workspace-resolution-chain
area: MS
title: Resolve workspace context through one precedence chain
persona: Ada
journey: J-operate-workspace-context
expected: Workspace-scoped CLI commands resolve positional ref, flag, environment, validated session identity, then nearest enclosing cwd in that order without registering a nested directory.
entry_points: compozy workspace info; compozy loop run; compozy session new; compozy config set --scope workspace
qa_status: untested
bug_ids: BUG-20260729-nearest-workspace-case-alias
fix_status: fixed
retest_status: pass
fix_commits: 4e81f17
evidence: /Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260729-124649-419333-lab/qa-artifacts/qa/notes/cross-workspace-access-results.md
last_report: docs/qa/reports/2026-07-29-cross-workspace-access.md
overlaps: MS-workspace-resolution-provenance; ET-native-workspace-scope-isolation; RT-session-cwd-resume
---

Graduated from seed `cfg-07-workspace-resolver-modes`.

In one isolated `COMPOZY_HOME`, register `ws-alpha` at `/tmp/alpha`, a nested workspace at
`/tmp/alpha/packages/nested`, and `ws-beta` at `/tmp/beta`. From a subdirectory of each root, run
workspace info, Loop, config, and session creation without `--workspace`; confirm the nearest
registered root wins and the catalog does not gain a subdirectory registration.

Repeat with `COMPOZY_WORKSPACE=ws-beta`, an explicit `--workspace`, and a positional workspace ref.
Confirm precedence is positional over flag, flag over environment, environment over validated
session identity, and identity over cwd. Partial, stale, global, or workspace-less credentials must
fall through. From an unregistered directory, expect the shared parseable error and registration
guidance; only `session new` may auto-register that genuinely new directory.

QA impact 2026-07-28: workspace resolution changed across CLI, HTTP/UDS lookup, and session creation.
Planning flag only; no QA replay ran in this implementation slice.

QA 2026-07-29: the live precedence walk returned positional, flag, env, session_identity, and cwd
from the expected workspaces. CWD selected the nearest nested root across a filesystem case alias;
the unregistered-directory error named every tier and the registration fix; the catalog stayed at
11 with no minted subdirectory.

QA 2026-09-10: Concurrent registration now publishes one stable workspace identity and reuses the winner instead of overwriting it. Existing boot/resolver and detached reentry integrations passed three race-enabled repetitions; the identity persistence suite passed 50 repetitions. This covers stable identity lookup during registration, without replacing the prior CLI precedence evidence. See [release integration recovery](../reports/2026-09-10-release-integration-repair.md).

With historical sessions present, resolve the workspace by ID, name, and nested directory.
A registration read on HTTP or UDS accepts `registration_only=true` and returns the workspace fields.
Run `compozy workspace info` with a profile that owns a session. Confirm that its detail still includes that session.
Repeat the registration request with conflicting profile selectors. Expect HTTP 400.
Read the detail with `include_sessions=false`. Confirm that it keeps agents, skills, and providers, and omits `sessions`.

Run `task list --workspace <id>` with an active managed session identity. Compare its workspace with the operator result.
Request the session by ID with `skip_mcp_summary=true`. Verify its ID, profile, and workspace, and verify the response omits `mcp_summary`.

QA impact 2026-12-21 (#2408): the `include_sessions=false` read is new and was not walked.
The earlier pass covers the other steps.
