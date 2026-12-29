---
id: ET-workspace-access-prompt-outcomes
area: ET
title: Approve or refuse one destination for a session
persona: Bruno
journey: J-cross-workspace-access
expected: The source asks once for the destination and displayed action. Only eligible local reads offer permanent approval.
entry_points: compozy__workspace_info; compozy__session_status; compozy__loop_executions; compozy tool approvals list; compozy tool approvals revoke; Settings → Tool approvals; compozy spawn --workspace; compozy session approve <session-id> --request-id <request-id> --decision <allow-once|allow-session|allow-always|reject-always>; POST /api/workspaces/:workspace_id/sessions/:session_id/approve; compozy logs --type workspace.access_granted; GET /api/logs; compozy__logs; compozy__observe_search; /docs/sessions/permissions#the-cross-workspace-prompt
qa_status: untested
bug_ids: BUG-20260730-tool-invoke-202-empty-success
fix_status: fixed
retest_status:
fix_commits: 7285bf3c
evidence: /Users/pedronauck/dev/qa-labs/compozy-northstar-pay-20260729-124649-419333-lab/qa-artifacts/qa/notes/cross-workspace-access-results.md
last_report: docs/qa/reports/2026-10-02-untested.md
overlaps: ET-workspace-access-mode-matrix; ET-native-tool-approval-grants
---

## Agent reach (2026-12-28)

1. At Approve reads, request a change in B from A. Check the source question for agent, destination and action.
2. Select Allow once. Verify one execution, no second approval for this action and a new question on the next crossing.
3. Select Allow for this session. Repeat at B. Other risky actions can still require approval.
4. Select Reject for another destination. Confirm all pending and later requests there fail. B remains available.
5. Repeat with two concurrent calls to one new destination. Expect one destination question and separate approvals for additional actions.
6. Let a question expire. Confirm neither call runs and the next crossing asks again.
7. Restart the daemon. Confirm session decisions expire. Repeat with a new session after stop.
8. Select Always allow for an eligible local read. Check the agent, tool and destination in Settings → Tool approvals.
9. Repeat after restart, then revoke the approval. Expect a new question. Remote calls and writes never offer Always allow.
10. Repeat through CLI and HTTP with the offered decisions. Compare the access audit with the actual calls.
11. Select Allow once for an instance pause in another workspace. Verify the pause and repeat the call.
12. Repeat with `session_messages` for one workspace and for `scope: "all"`. Check receipts and hidden senders.
13. Confirm each repeat requires a new decision.

No manual walk for this change. CI coverage: Verify `TestAllowOnceInstanceDispatch`, `TestAllowOnceMessageDispatch`, `TestDispatchPlaceIsolation`, `TestReachWaiters`, `TestCombinedReachApproval`, `TestWorkspaceAccessPromptBridgeSessionConsent` and Go integration `TestDaemonComputerAgentLevels`.

## Earlier coverage

These records describe previous releases. Use the steps above for the current version.

QA impact 2026-07-29: new behavior from the cross-workspace access program (ADR-007). Planning flag
only; no QA replay ran in this documentation slice.

Planning 2026-07-29 (task 06): re-homed to `J-cross-workspace-access` and re-assigned from Ada to
Bruno — the agent triggers the prompt, but the answering, the consent lifetime, and the audit read
are all operator work. Entry points widened to the cross-seam reuse surfaces, both answer surfaces,
and all four audit readers. Settled by charter `CH-cross-workspace-consent-audit`.

QA 2026-07-29: allow/reject once and session answers passed through both operator answer surfaces.
Session grants crossed task and spawn seams, expired on stop and daemon restart, and
an unanswered request timed out without storing consent. CLI, HTTP, native logs, and native search
agreed on the attributable audit trail.

2026-09-27 scope update: current coverage follows the surviving product surfaces; a fresh walk is required.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-11-03 (#1169): an `approve-reads` session that calls a session tool with only a
foreign `session_id` raises one prompt titled `Read session <id> outside this workspace or
profile`, with the same title and options whether or not the session exists; `reject_once` returns
the consent-rejected denial and `allow_once` returns the session (redacted) or `session_not_found`.
A `profile` or `all_profiles` read raises the same four options titled `Read profile <id>` or
`Read all profiles`.


QA result 2026-11-03 (#1169): targeted isolated acpmock walk over hosted MCP and HTTP passed for the journeys above; Web and live providers were not walked. Evidence: `docs/qa/evidence/2026-11-03-issue-1169/verification-report.md`.

QA impact 2026-11-04 (#1270): an operator "Always allow" on a read prompt (`allow_always`) now
persists. Walk: answer `allow-always` on `Read session <id> outside this workspace or profile` from
an always-on agent, then confirm `compozy tool approvals list --workspace <actor-ws>` shows one
grant with `ACCESS SCOPE read:workspace:<target-ws>@<profile>` for that agent and tool, and Web
Settings → Tool approvals labels it `Reads in project <target-ws>`. A later read of another session
in the same target project — including from a new session of the same agent or after a daemon
restart — does not prompt. A different tool, target project, profile, or agent, and any write,
still prompts; writes still offer `allow_session`. Revoke the grant and confirm the next read
prompts again. An always-on agent answering another session's prompt with `allow-always` leaves no
grant. A missing session id raises the same read prompt and leaves no grant.

Review follow-up (#1270): repeat the remembered-read walk with the actor in User scope. List and
revoke with `--workspace @user` and Settings while focused on User; project-owned grants must not
appear in that list. Confirm concrete target profiles are distinguishable in the grant rows.
After each successful remembered read, confirm a `workspace.access_granted` event with source
`tool_consent` follows the initial policy miss without authorizing another seam.

Review follow-up: a profile-switch read prompt identifies both the selected profile and its
target workspace (or `@user`) in the title and raw input before consent can be remembered.
Cancel the originating request while its permission is pending, approve it, and confirm the
final consent audit is retained alongside the durable grant.

Audit review follow-up: consent recording applies its own bounded facts-lookup deadline after
originating-request cancellation. A read approved with session consent also emits the final
`tool_consent` granted event; a rejected cached consent emits no granted event.

Fallback review follow-up (#1270): a resolved read without a durable agent identity offers
`allow_session` and reuses that temporary answer. An unresolved session retains the opaque read
prompt. User-target profile reads say `in User scope`. The User-owned read integration journey
creates consent over hosted MCP, compares the `@user` HTTP list with the native list omitting its
workspace selector, replays without prompting, and revokes through `@user` before a new rejection.
