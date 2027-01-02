---
id: ET-native-tool-approval-grants
area: ET
title: Set, remember, and revoke native-tool approval decisions
persona: Théo
journey: J-answer-agent-requests
expected: Allow-always and reject-always decisions survive daemon restart only for the exact workspace, agent, tool, and input digest; explicit agent-wide and tool-wide decisions set through Web, CLI, HTTP, UDS, and native tools survive restart without an input digest; every surface lists the same rows; revocation removes each decision everywhere and wider allows never exceed the configured tool-policy ceiling. Always ask can override a remembered allow. A held approval executes the stored version once after a fresh policy check.
entry_points: Native-tool permission prompt; Web Settings / General; compozy tool approvals set/list/revoke; PUT/GET/DELETE /api/tool-approval-grants; compozy__tool_approvals_set/list/revoke; compozy approvals; compozy agent instance decisions; approval and operation native tools
qa_status: untested
bug_ids:
fix_status:
retest_status:
fix_commits:
evidence: /Users/pedronauck/dev/qa-labs/compozy-qa-et-current-source-20260730-061655-910372-lab/qa-artifacts/qa; docs/qa/reports/artifacts/2026-11-03-stays-on-hardening-qa/ (2026-11-03 always-on QA walk)
last_report: docs/qa/reports/2026-11-03-stays-on-hardening-qa.md
overlaps: ET-037; ET-038
---

Trigger native-tool approvals for allow and reject decisions from two agents and with distinct
inputs in one workspace. Restart the daemon and confirm only an exact workspace, agent, tool, and
input-digest match is reused without a second prompt. Set one agent-wide decision and one tool-wide
decision through each management surface, restart, and verify the wider keys contain no input
digest. Confirm another workspace sees no rows. Compare Web, CLI, HTTP, UDS, and native-tool list
output, revoke each row through a different management surface, then confirm the next matching
invocation prompts again. Under every tool mode, verify wider allows remain below the policy ceiling
and that one-shot approval tokens, and ACP subprocess permissions remain unchanged.

Web follow-up (untested). In Settings → General → Remembered decisions, open Add rule at
desktop and narrow widths. Check that neither scope nor decision starts selected. Tab between
groups, use the arrow keys to switch between One agent and Every agent, and confirm the Agent
field appears only for One agent. Keep the policy limit and both decision consequences visible.
Check that a pending save locks the draft and that a failed save announces the error without
discarding input. Open Revoke for a cross-project read owned by User scope. Compare the owner,
target project, profile, decision and agent to the original grant. The confirmation must identify
the read scope even if a digest is present. Cancel and check the grant remains.

QA impact 2026-07-15: new durable workspace-scoped native-tool approval decisions, management
surfaces, and Web revoke flow. Planning flag only; no QA session ran in this implementation slice.

QA impact 2026-07-19: explicit agent-wide and tool-wide creation now spans native, CLI, HTTP, UDS,
and Web surfaces. Reset to `untested`; this is a planning flag, not a retest result.

Phase C planning 2026-07-19: linked to J-answer-agent-requests; settles US-001 (D1, ADR-001).

Forensic evidence contract (SD-006) — each item cites timestamp, exact command, observed output:

- Grant row before and after daemon restart via `compozy__tool_approvals_list`, CLI `-o json`, and HTTP
  parity (identical data).
- Explicit agent-wide and tool-wide set requests (native, CLI, HTTP, UDS, Web) with their persisted
  no-digest keys.
- Zero-prompt transcript for a matching call, a prompt for a non-matching agent, and the
  revoke → re-prompt transcript.
- A deny-all run proving a stored allow grant never overrides the mode ceiling, and a grant-store
  read-error run falling to the prompt (never auto-approve).

2026-08-13 Global runtime-binding re-walk: the focused daemon-served E2E created an allow-always
decision from a Global session, rendered the exact row in Web Settings / General through the hidden
operator-home runtime binding, revoked it, and confirmed the workspace-scoped HTTP list was empty.
`web/e2e/__tests__/tool-approval-grants.spec.ts` passed against a production Web build. The scenario
remains `blocked-verify` for its wider cross-surface and restart matrix, which this focused regression
walk did not claim to cover.

src: .compozy/tasks/hermes-comparison/_user_stories.md#us-001-durable-approval-grants-for-native-tools

2026-09-27 scope update: retired product surfaces were removed from this active scenario. Historical evidence remains in the dated reports; this revised contract requires a fresh walk.

QA impact 2026-09-28: the Web rows read plain words (session normie pass). Tool ids render humanized
(`compozy__task_list` → "task list", raw id on hover); the decision pill reads "Allowed"/"Blocked";
scope reads "Only this exact request", "Every request from this agent", or "Every request, any agent";
the set action and dialog read "Add rule" / "Add a rule". The approval dock asks "Allow {agent} to …?"
with "Don't allow" / "Never allow". Contracts, test ids, and persisted data are unchanged.

2026-10-05: Deferred from this QA cycle by the user's explicit scope reduction.
Coverage remains outstanding; this skip is not a passing result. Resume from the dated
report's session matrix in a future QA cycle.

QA impact 2026-11-01 (B4 unattended approval waits): configure
`agents.always_on.approval_timeout` (default `12h`, range `1m` through `72h`).
For an always-on main and its child, trigger a native approval and verify the
request appears in pending interactions with the original request identity.
Approve through the existing session approval route. Repeat after adoption and
after archiving the instance while the process remains running: subsequent
requests must resolve current membership and use the applicable wait. Ordinary
sessions retain their existing native approval timeout and terminal policy.
This scenario remains pending execution; unit coverage alone is not a QA pass.

B4 deadline projection: pending permission interactions expose optional `expires_at`.
Verify that new ACP requests show their resolved approval deadline and that old
rows remain readable without a fabricated deadline after upgrading. Confirm the
same stored value in direct and descendant lists. Expiry/report atomicity and
native bridge deadline alignment require their remaining B4 checks.

B4 external initiators: sessions created by scheduled jobs and triggers retain
the automation definition ID. App-token requests retain the authenticated token
session ID without gaining an unrestricted grant. Agent-created sessions retain
the authenticated caller ID; descendants still inherit their root initiator.
Check attribution in permission audit reads for each origin, including a
cross-workspace agent creation without lineage. Manual QA remains pending.

B4 audit filter: the observe permission query's unattended filter includes only
`automation`, `daemon`, and `extension` initiators. Unknown historical rows,
operator, app, and agent-session initiators are excluded. Filtering precedes
the row limit and composes with session and decision filters. Public transport
and CLI exposure remain outstanding.

B4 CLI relay: run `compozy session pending <main-session-id> --descendants`
and compare its SESSION and EXPIRES AT columns with `-o json` fields
`session_id` and `expires_at`. The deadline is UTC; an absent deadline remains
absent in JSON and displays a dash in the table. Answer using the displayed
original session and provider request IDs.

B4 native relay: call `compozy__session_pending_interactions` with the main `session_id`,
its `workspace`, and `descendants: true`. Compare `interactions` with the CLI
JSON read, including original session/request IDs and optional `expires_at`.
A foreign workspace must fail before reading interactions.

B4 daily audit aggregate: group permission decisions by UTC day, agent and
decision across the complete filtered population. The service requires an
explicit profile read scope and a bounded half-open time interval; workspace
and unattended filters apply before grouping. Compare counts for human and
automation requests and confirm another profile's decisions are excluded.
HTTP and CLI expose this aggregate through the rollup endpoint and activity command below.

B4 permission rollup API: `GET /api/permissions/rollup?days=7&unattended=true`
returns `since`, `until`, and `rollups` grouped by UTC day, agent and decision.
Add `tz=America/Sao_Paulo`: the days and `since` follow that zone, and an unknown zone fails with 400.
Use `profile` or `all_profiles` for the profile lens and optional `agent` for
a single agent. Verify invalid days (outside 1–90) and invalid booleans fail,
and compare the totals with persisted decisions in the selected profile.
The endpoint is available over HTTP and UDS to operators and granted agents.

B4 activity CLI: `compozy observe activity --days 7 --unattended -o json`
reads the permission rollup endpoint; `--agent` narrows the agent and the
existing `--profile` / `--all-profiles` flags select the profile lens. Compare
the JSON envelope and table totals with the API. Days outside 1–90 must fail
before transport; omitting `--unattended` includes every initiator kind.

B4 provider expiry (IT-034): end a provider permission request before its
CompozyOS deadline. Its persisted interaction must read `status: timed_out`,
`resolution: expired-by-provider`, and `resolved_by: provider`, with no pending
approval badge. A canceled daemon-originated native approval remains
`status: canceled` and `resolved_by: system`. Neither accepts a later answer.

B4 persistence proof (IT-019/IT-020): the canonical
`TestPendingInteractionReportsAtomicity` suite injects report/transition failures,
then runs a subprocess that exits without database cleanup before and after the
transition. Reopening the real SQLite database preserves the pending request
before commit and exactly one expiry/interruption report after commit. Repeated
process exits do not duplicate reports; terminal requests reject a late answer.
`TestInstanceApprovalCrashRestartDaemonIntegration` additionally kills the daemon-hosting
process with one expired and one pending child interaction, boots the same isolated
home, and boots it again. It checks terminal decisions, the preserved expiry report,
one interruption report, and `already-resolved` responses retaining the original
decision. The original subagent continuation journey remains unchanged.

B4 surface verification: `TestSessionPendingDescendants`,
`TestNativeSessionPending`, and `TestSessionInteractionDescendants` cover the CLI,
native registry, and HTTP handlers. `TestObserveActivityCommand`,
`TestPermissionRollupClient`, and `TestPermissionRollupHandler` cover unattended
rollups. OpenAPI, generated Go operation parameters, and generated TypeScript
operation types expose `descendants` and `unattended`; the Go generated-operation
suite and the TypeScript client typecheck pass. IT-018 provider timing is covered by
`TestInstancePermissionBeyondDefaultTimeout` using eleven minutes of virtual time;
`TestInstanceNativeApprovalBeyondDefaultTimeout` covers the native bridge's same
wait. `TestSubagentPermissionDaemonIntegration` boots a real daemon and ACP child,
adopts its parent into an instance, reads the child request through the main
session's native descendants query, and answers through the main session's native
approval tool. It also opens a native approval in the same child through the real
permission manager, lists both requests, and answers the native request from the
main session before completing the provider approval.

The repository `make codegen-check` passed after retrying with cache access.
The test-shape checker reports existing cases outside the changed region in
`handlers_test.go`; both new timeout cases follow the canonical subtest shape.

N-23 canonical surfaces: invoke `compozy__session_pending_interactions` for pending
requests and `compozy agent draft "<goal>" --provider <provider>` to draft without
saving. The former unshipped names have no aliases. Native relay and CLI command
suites cover dispatch and the unchanged HTTP drafting boundary.

B2 extension — always-on grant authority (verification pending): from an always-on
main and a nested child, call `compozy__tool_approvals_set` and
`compozy__tool_approvals_revoke` with otherwise valid input. Both must be denied
without changing the grant store. Repeat through the HTTP and UDS grant mutation
routes with daemon-validated agent credentials; expect 403 and
`tool_approval_grants_denied`. Operators and unrelated on-demand callers at
`approve-all` retain their existing grant behavior.

QA verification 2026-11-03 (always-on hardening, soh/qa 583415ef5, isolated acpmock lab): Partial. From two always-on mains (`gatekeeper` at approve-edits, `gatekeeper2` at approve-all) native `compozy__tool_approvals_set` and `compozy__tool_approvals_revoke` with valid input both failed `tool_denied`/`policy_denied`. With the always-on main's agent credentials, HTTP and UDS `PUT /api/tool-approval-grants` and `DELETE /api/tool-approval-grants/:id` each returned 403 `tool_approval_grants_denied`; the grant list was byte-identical before and after. The operator still set and revoked a `compozy__notify` grant. Not walked: a nested child of an always-on main, and an unrelated on-demand caller. Evidence: `grants-agent-routes.txt`.

Focused integration receipt 2026-11-03: `TestInstanceNativeCreateJourney` passed using the
real daemon, SQLite and ACP fixture. The restricted child requests native instance creation,
the operator resolves its pending permission with `allow-once`, and creation plus conversation
replacement retain the child's narrower policy ceiling. The fixture no longer treats an
untrusted `ApprovalGranted` field as an approval decision. No production approval policy changed.

## Automatic approvals in the transcript

1. Trigger `allow-once` and `allow-always` with `resolved_by` set to `policy` or `rule`. Record each request and call ID.
2. Run two identical tools in parallel. Match one approval by `tool_call_id` and another by `provider_tool_call_id`.
   Each inspector contains its own approval once. Neither approval creates a separate inline receipt or increases the tool count.
3. Trigger two hosted approvals with independent IDs and no matching call. Expand `Turn permissions audit (2)` in the work group.
   Both approvals appear once. Neither attaches to a nearby call. The count in `Turn permissions audit (N)` includes only unmatched automatic approvals.
4. Repeat without a work group. Expect a compact audit row in the same turn.
5. Approve a request manually. Trigger a rule denial and a timeout. Each decision remains visible outside the automatic approval audit.
6. Reuse a call ID in another turn. Reload and switch between `en` and `pt-BR`.
   Confirm localized audit headings, the original counts and correct attribution in each turn.

QA impact 2026-12-24: `compozy tool approvals set` and `revoke` from the shell of an agent session now follow the
rule of the native tools. Below `approve-all` the daemon answers 403 `approval_self_denied`, the grant list does not
change, and `compozy__tool_approvals_set` asks the operator. An `approve-all` session that is not always-on can still
set and revoke. An always-on lineage still gets `tool_approval_grants_denied` at every level.

## Compare one-time and remembered permissions

Use an on-demand session at Approve reads in a disposable workspace.

1. Call `compozy__tool_approvals_revoke` for a nonexistent grant. Verify that the dock omits Always allow.
2. Allow the request once. Check the error and verify that the grant list stays empty.
3. Call `compozy__monitor_cancel` for a nonexistent monitor. Choose Always allow.
4. Check the error and verify one grant for the exact monitor input. Revoke it in Settings.

## Compare a held action with a remembered grant

Use a disposable workspace named `site` and an always-on agent named `assistant`.
Configure a hosted mail tool with a declared output schema and a test account. Record the initial grant list.

1. Request two identical sends together at Accept edits. Expect one `awaiting_approval` ID and one expiry.
2. Change the recipient in another request. Expect another ID. Check zero deliveries and no completed send.
3. Compare `compozy__approval_list` with `compozy approvals list --agent assistant --workspace site -o json` for the requesting session.
4. Cancel the second ID with `compozy__approval_cancel`. Verify cancellation without a denial or delivery.
5. Approve the first ID once. Check one delivery, one result wake and an unchanged grant list after restart.
6. Submit a second decision for the same ID. Expect `approval_terminal` with the winning state.
7. Repeat with a field outside the declared edit list. Expect `approval_edit_not_allowed` and an unchanged pending action.
8. Compare `compozy__agent_instance_decisions` with `compozy agent instance decisions assistant --workspace site --since 24h`.
9. Check the actor, reason and redacted summary. Verify delivery separately in the destination account.

### Recheck policy before execution

Use a fresh request for each case. Inspect the final receipt, destination count and requesting session after restart.

| Change while pending | Expected result |
| --- | --- |
| Add a deny rule or select Deny all | The action does not run. The agent receives the refusal. |
| Change Auto-review to Accept edits | The pending approval remains usable. |
| Pause the agent | The result waits for resume. No duplicate delivery occurs. |
| Archive the agent | The request is canceled. No delivery occurs. |
| Rotate the main session | The new main receives the result once. |

Add an Always ask rule for a permitted tool below Full access. Inspect `compozy__agent_instance_always_ask`.
Confirm that the rule requires a decision despite the remembered permission. Remove the rule and confirm the original permission still applies.
Repeat with a remembered rejection at Full access. Expect refusal.
Compare a secret-bearing request and a request without an always-on agent. Both retain the live wait.

### Limit decisions to the correct actor

1. Ask the requesting agent to approve and reject its own hold through `compozy__session_approve`. Both attempts must fail.
2. Start a direct child in the same profile and workspace. Choose an action the main can run without review.
3. Have the current main use the child's `approval_id` and `allow-once`. Check one execution.
4. Repeat with `reject-once`. Check zero executions. Neither decision creates a permanent grant.
5. Repeat when the main also needs review. Both decisions must fail. Check that the request stays pending.
6. Try an adopted session, a sibling and another profile. Check that none can decide or cancel the child's hold.
7. Cancel a direct child's pending request from the main. Verify that cancellation does not record an operator rejection.

### Require proof for an agent resolution

Use the [uncertain email case](ET-web-session-permission-dock.md#resolve-an-uncertain-send-once).
Keep the operator answer pending. Attempt an identical send. Expect `operation_uncertain` and no second delivery.

1. Read the operation with `compozy__operation_list`. Ask the agent to report delivery without a destination read.
2. Expect `operation_proof_required`. Repeat with an older message, another account and a different recipient.
3. Confirm that partial matches from separate messages cannot prove delivery.
4. Read the exact receipt from the original account in the resolving session. Use `compozy__operation_resolve` with `sent:true`.
5. Check that the linked request closes without another send. Only the operator can record `sent:false`.

## SC-007 — Desktop app access on a local Mac (untested)

Use the signed build and the physical and synthetic reports from SC-010 in `desktop/src/native-apps/README.md`.
Use two agents in an isolated project, TextEdit, a disposable file and non-sensitive sample text.

1. Check the initial Off state. Enable desktop apps as the operator.
2. Close the desktop app. Confirm that each attempted action reports the missing app and sends no input.
3. Check the update state with an older desktop app. Start the current app.
4. Withhold each macOS permission. Check the missing permission and the link to its pane in System Settings.
5. Permit Read for one agent. List windows and read TextEdit. Confirm that this agent cannot open or control it.
6. Try another agent, project and app with Full access and saved approvals. Check each refusal.
7. Try to permit Terminal, Safari, a password manager, System Settings and CompozyOS. Check each refusal reason.
8. Permit Control and restart the daemon. Create a document, type several blocks, save it and compare its contents.
9. Check the agent name, app name and Stop above all windows. Stop input during typing and check the queue.
10. Change the target window after a read. Repeat after restarting TextEdit, locking the screen and opening a security prompt.
11. Check that no input arrives. Confirm that a new read is necessary after each target change.
12. Move the mouse before typing starts. Expect `operator_active`, zero characters, and `retryable: true`.
13. Press a key during typing. Expect `retryable: false`, `effect_may_have_committed: true` and the sent character count.
14. Wait three quiet seconds. Read the window again. Send only the rest and compare the complete document.
    Select 10 seconds in **Settings → Desktop apps → Wait after you use the computer**. Repeat the step and confirm the longer wait.
15. Check that synthetic input does not interrupt typing. Remove Control during typing and check that input stops.
16. Disconnect the driver after dispatch. Check the stopped state and confirm that the agent never repeats the action.
17. Inspect hooks, events, logs and telemetry for the sample text, window title and contents. None may appear.
18. Request an image of a protected field. Check that the image and protected value are absent.
19. Remove all test permissions. Disable desktop apps and delete the disposable file.

Record the build, platform, permission states, interruption counts and outcomes. Exclude window contents and typed text from evidence.

Check Stop with two sessions. Both must receive `stopped_by_person` until you send a message in each session.
Restart the daemon with automatic continuation enabled. Trigger a check and a monitor wake. Read each window again.
Verify that both sessions still refuse input. Repeat with a message from another agent.
Clear an editable field with `set_value` and `text: ""` after you resume input. Omit `text` and check for refusal before dispatch.
Approve a request on this Mac. Check the app, element and character count. Verify key and menu commands in their approvals.
After the click, verify the quiet interval and one dispatch. Change the window before approval and expect no dispatch.
Check 1,000 characters in TextEdit. Force a deadline between parts and compare the reported count with the document.

List permissions with `compozy native-apps list` as the operator. Check each agent and workspace in the selected profile.
Repeat as an agent. Check that the agent sees only its permissions in its workspace.
Run `compozy doctor --only runtime.native_apps` in both languages. Compare the result with `compozy native-apps status`.
On macOS, revoke Screen Recording. Expect `native_app_permission` with `state=permission_missing` and `screen_recording=false` in JSON.
Restore the permission. Verify the new state. Confirm that the report excludes app names and window titles.

Read `compozy native-apps status` between calls. Check the session, workspace and agent in `status.active`.
Move the mouse. Check that `waiting` stays true until the quiet interval ends.
Check that activity disappears after 15 idle seconds or at the end of the run.
Stop two sessions. Check both entries in `status.stopped`. Send a message to one session without an app call.
Check that only the other entry remains. Delete that session. Check that the list is empty.
Repeat from the web, the phone and the CLI. Queue a message and check that it releases input only when it starts.
Stop the input detector. Keep the relay open. Restore the permission and request status twice at the same time.
Check that one new detector starts. Expect no input before readiness and three quiet seconds.

### Check the screens of desktop apps

This part needs the signed desktop app and the daemon of the same build on one Mac. It also needs TextEdit, a second
computer or browser, two profiles, and two agents that can run a session. Walk it in `en` and `pt-BR`, in dark and light.
Steps 16 to 18 need the same build on a Windows computer and on a Linux computer.

1. Open **Settings → Desktop apps** before you enable it. Check that the switch is off and that each fixed refusal has a reason and no control.
2. Enable the switch without Input Monitoring on macOS. Let the detector exit during the first status read.
   Check that all three permission rows remain visible during the retry delay. Only Input Monitoring must show **Missing**.
3. Select **Open system settings** for each permission. Check that macOS opens the matching pane. Give the permission. Check the row within five seconds.
4. Use the mouse on the page with no active agent. Check that the page never says that an agent waits.
5. Add TextEdit for one agent in a project and for the other agent in User scope. Check two blocks. Change one access and check that the other block stays equal.
6. Change the profile. Check that no row of the first profile shows, also during the load.
7. Start a run that types in TextEdit. Check the strip above a maximized window, in another desktop, in another session and above an open dialog.
8. Move the mouse during the run. Check that the strip and the row say that the agent waits. With VoiceOver, check one announcement for the activity.
9. Reach **Stop** with the keyboard and press it two times quickly. Check that the strip disappears at once and that no error shows.
10. Check the stopped line in the block and its link to the session. Send a message there. Check that the line disappears.
11. Trigger an approval for `open` and for `act`. Check that the question names the agent and the app.
12. Open the page in a browser and from the second computer. Check that it asks for the desktop app and shows no error.
13. Open the page in a desktop app without `native_apps.open_permission`. Check that it asks for an update.
14. Stop the driver process. Check the message. Start one more action and check that the page recovers.
15. Repeat steps 1 to 5 at 390 px in `pt-BR`. Check that no text is cut and that no control is off the screen.
16. Repeat steps 1, 4, 5, 7 and 12 in the desktop app on Windows. Check that no permission step and no settings link shows, and that each app has a readable name.
17. Open the page on Windows through Remote Desktop. Check that it names the remote session. Sign in at the computer. Check that the notice disappears within five seconds.
18. On Linux, open the page in a Wayland session and in GNOME. Check that it asks for a local X11 session with a desktop such as Xfce.

## SC-008 — Desktop app access on Windows (untested)

Use the signed x64 package. Check the Authenticode results for the driver, UI Automation helper and detector.
Collect both SC-010 reports first. Use a local console and an installed editor such as Notepad++ in Program Files.

1. Repeat SC-007 with this editor. Omit the macOS permission steps.
2. Check that status reports `windows`. Check that no macOS permission or settings link appears.
3. Try Windows Terminal, Edge, KeePassXC, Settings, CompozyOS and a script host. Check that none accepts a grant.
4. Try a Store host and a shortcut with arguments. Check that neither identifies a permitted editor.
5. Open a second document. Change windows after a snapshot. Expect `stale_target` and no input.
6. Restart the editor as administrator. Keep CompozyOS at normal integrity. Confirm that the editor receives no input.
7. Repeat with a pending UAC prompt and a locked console. Confirm that no input reaches either desktop.
8. Connect through Remote Desktop. Expect `remote_session` and no input. Disconnect before the next local run.
9. Record each result with the build and OS version. Exclude text, window titles and images from the report.

### SC-008 — Desktop app access on Linux with X11 (untested)

Use the x64 package in a local Xfce session with Xorg, XI2, XRes 1.2, logind and AT-SPI.
Use a direct installation of Mousepad in `/usr/bin`. Collect both SC-010 reports first.

1. Repeat SC-007 with Mousepad. Omit the macOS permission steps.
2. Check that status reports `linux` without system permissions or a settings link.
3. Try Xfce Terminal, Firefox, KeePassXC, Settings and CompozyOS. Check each refusal.
4. Try a script, Flatpak, Snap and AppImage. Check that none can replace a permitted app.
5. Restart Mousepad after a snapshot. Check the refusal and verify that the new process receives no input.
6. Open a polkit prompt. Repeat with a locked screen and a session on another virtual console.
7. Check that no action reaches the editor or the prompt. Unlock the screen and read the window again.
8. Try a forwarded display and a remote login. Check for `remote_session` and no input.
9. Repeat on Wayland and with an XWayland app. Expect `unsupported_platform` in both cases.
10. Try GNOME Shell on Xorg. Expect `unsupported_platform` because the shell can hide its authentication dialog.
11. Record the package, session type, desktop, input counts and outcomes. Exclude text, window titles and images.
