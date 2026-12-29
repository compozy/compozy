---
id: ET-compozy-native-tool-invocation
area: ET
title: Invoke native tools through the CompozyOS namespaces
persona: Ada
journey: J-validate-compozy-hard-cut
expected: A managed session, including Codex on a macOS CGO-disabled build, and the operator CLI discover and invoke compozy__ native tools; hosted MCP advertises only compozy_host__ façade names from compozy-hosted-tools, and retired identifiers resolve as unknown without aliases.
entry_points: compozy tool list|search|info|invoke -o json; managed session tool call; compozy mcp serve; hosted MCP tools/list and tools/call
qa_status: untested
bug_ids: BUG-20260727-runtime-legacy-identity;BUG-20260910-idle-session-high-cpu
fix_status: fixed
retest_status: pass
fix_commits: e4df8634;ed2f523b8c5e85b54f0be70accf81ff011255ff3;4368ae4a6078fe16f50a528a687a70726fba9a61;0308fe9617f08ce8c6de8ace9ffca4659ee00b6f;b75ab2c2bb54ba7a7ce5b6c6cafe73a6b0b337a4;e016417aac4fbef9f79a025743b54d98b57b55dd;3b5a22ee3287316afd213bad3afc7dd6e0a2f852;66100544f88d6ce9b0c2b5a8affec78a2a2fb9c9
evidence: unpublished-local-artifact/qa/skill-sources/tool-info-skill-list.json;unpublished-local-artifact/qa/skill-sources/tool-skill-list.json;unpublished-local-artifact/qa/skill-sources/tool-skill-view.json;unpublished-local-artifact/qa/logs/final-policy-go1264-clean-state-canary-canary.json;unpublished-local-artifact/qa/logs/final-policy-go1264-clean-state-representative-metrics.json;unpublished-local-artifact/qa/qa-audit-report.json;unpublished-local-artifact/qa/teardown.json;unpublished-local-artifact/qa/logs/watcher-final-clean-state-canary-canary.json;unpublished-local-artifact/qa/logs/watcher-final-clean-state-representative-metrics.json
last_report: docs/qa/reports/2026-09-10-beta24-daemon-cpu.md
overlaps: ET-native-tool-approval-grants; ET-workspace-host-api-mcp
---

Passed in the 2026-07-30 final rerun: a real Codex-managed session bound nine hosted native
descriptors in 4 ms, claimed run `run-d24b7bddfc76b2d4`, maintained its lease with two heartbeats,
and completed it through the pre-v0.9.0 run-completion tool (retired in v0.9.0; Loop execution
inspection now uses `compozy__loop_executions` and `compozy__loop_execution_result`). The resulting
Go canary service passed three tests; Python and shell verification also passed. This directly
exercises managed session calls through `compozy-hosted-tools` without a CLI lease substitute.

QA impact 2026-07-26: native ToolIDs, ToolsetIDs, and the hosted MCP façade now
use the CompozyOS namespaces. Planning flag only; the next QA cycle owns real
managed-session invocation plus explicit legacy-identifier rejection.

QA impact 2026-08-13: reset because `compozy__config_get` now distinguishes an absent key with `config_path_not_found`, and extension-agent sessions share one skill resolver across native calls.

QA evidence correction 2026-08-13: the prior pass is not valid evidence for PR #372 because its build predates this PR head. It is historical only and does not set this scenario status.

QA verdict 2026-08-13 (fresh native-CLI lab): passed. The real operator-home Codex reviewer invoked hosted skill-list, empty skill-search, all ten skill views, and `compozy__config_get`; the missing `loops.inputs.batuta-deliver.auto_commit` path returned `config_path_not_found`. This is a substantive persona-walk verdict only: the QA report remains blocked on C14 until a successful final gate exists.

QA impact 2026-08-25 (skill sources): reset because the skill native-tool descriptors changed in this cycle. `compozy__skill_list` and `compozy__skill_search` now require `origin` and `owner_scope`, `compozy__skill_view` additionally requires `exposures[]`, the descriptions were rewritten, and the recorded native-tool catalog and schema digests were regenerated. Re-walk discovery and invocation across the managed session, the operator CLI, and hosted MCP against the new digests. Charter: `CH-skill-sources-agent-plane`.

QA impact 2026-09-10 (daemon CPU): keep two hosted MCP clients connected to a
workspace with skills and extensions. Compare catalog output, repeated discovery,
and daemon CPU before and after the fix. Native availability and policy must
remain live; extension workspace aliases must resolve to the same registered
identity, and invalid identity or missing roots must remain rejected. Use
`docs/qa/reports/2026-09-10-beta24-daemon-cpu.md` for this bounded performance pass;
it does not replace the historical provider-specific journeys above.

QA verdict 2026-09-10: passed. Two real hosted MCP clients on the Go 1.26.4,
CGO-disabled production build retained the exact 237-tool catalog. Config and
extension changes updated both connected clients, nested skill changes converged
within the existing watcher contract, native calls and UDS succeeded, and daemon
CPU fell from 186.867% to 21.157% on the controlled representative fixture.
The final canary also covers directory membership/type changes and in-place
invalid-to-valid and valid-to-invalid definition edits with preserved metadata.
The original local gate and strict QA audit passed; final delivery gates run
exclusively in CI at the user's request. The owning report records both lab runs.

QA impact 2026-10-09 (Subagents tools slice): verify the four `compozy__subagent_*` tools in the
`sessions` toolset, active-turn rejection, narrowing-only budgets, and status acknowledgement.
Scoped evidence: `TestNativeSubagentBindings`, `TestNativeSubagentPermissionBoundary`, and
`TestHostedSubagentAnnotations`. The integrated provider-backed walk remains owned by the spec QA slice.

QA impact and focused verification 2026-10-23 (harness dogfood): call `monitor_create` with
an overlong description through hosted MCP. Expect stable `tool_invalid_input` / `schema_invalid`
and safe `operator_cause` / `operator_recovery` naming description and its 200-character bound,
without echoing its submitted value. Missing required schema fields likewise identify their
declared path; arbitrary unknown keys and backend details stay masked. Existing native validation,
shared transport, and real hosted-stdio daemon tests pass. Separately, the inline skill router
requires Task guidance only when exercising daemon Task authority: ordinary delegated provider
coding/review work can continue without unavailable native manuals, while capability bypass
remains forbidden. Static instruction review is not a model-compliance score. See
[focused verification](../reports/2026-10-23-harness-dogfood.md).

Budgeted variant (#1869): open a Claude ACP session with a small and a deferred external MCP server.
Confirm all permitted native names are still listed and callable. Use a multi-word
`compozy__tool_search` query and call a newly listed external tool in that same prompt. Confirm
the transcript, risk annotation, and any approval prompt identify the external tool by its real
name. Repeat discovery with an agent-denied tool and confirm its diagnostic never adds it to
`tools/list`. A Codex session with the same daemon setting receives the full listing.

## Native error parity — 2026-10-28

Native error parity (#1012): exercise archive/worktree refusals through both the CLI and native gateway. Registered domain codes must survive generic adapter wrapping, existing specialized reasons/partial results must remain compatible, and backend failures must retain a bounded sanitized cause. Do not infer a transport outage from `tool_backend_failed` alone.

The [targeted report](../reports/2026-10-28-native-tool-errors.md) records the real isolated-daemon re-walk, automated evidence, and limits. Broader scenario status is unchanged.


QA impact 2026-10-30 (Claude hosted MCP startup): verify both a fresh Claude ACP
session and a resumed session. Capture only redacted `mcpServers` shape: stdio has
no `type` discriminator and preserves the executable, arguments, and environment.
Require an established hosted bind and a successful native tool invocation on each
runtime. A controlled missing executable must fail the later `mcp_bind` startup
stage before native-tool guidance is delivered; `mcp_activation` alone only arms
the launch. Never restart the operator daemon for this walk. WSL2 ENOENT behavior
requires separate platform evidence when the local lab is macOS.

The [targeted report](../reports/2026-10-30-claude-hosted-mcp-startup.md) records fresh/load payload evidence, a controlled bind failure, and the unreproduced WSL2 limit.

QA impact 2026-11-01 (responsiveness audit): a toolset-list request now discovers
the scoped tool universe once and expands every toolset against that snapshot.
Re-walk toolset discovery with multiple toolsets and dynamic MCP tools, change the
available tools, and repeat discovery. All toolsets in each response must agree;
the later request must reflect the changed catalog while preserving workspace,
profile, authorization, and unknown-tool diagnostics.

Focused evidence: `TestRuntimeRegistryToolsets` and the canonical registry tests
pass with the race detector. The
[performance report](../reports/2026-11-01-performance/events-settings.md) records
before/after registry measurements without synthetic network delay. Real
CLI/HTTP/hosted-MCP verification and current-head CI remain pending for this
audit; this entry does not change historical passing verdicts above.

QA impact 2026-11-02 (terminal descriptor follow-up): terminal execution approval
now constructs only its terminal descriptor instead of rebuilding the entire
native catalog. Re-walk a terminal command requiring consent and a rejected
command through the existing native-tool surface. The displayed tool/risk,
acting profile/workspace/session/run, approval choices and typed rejection must
remain unchanged. Observe-only agents must still be unable to execute commands.

The same [performance report](../reports/2026-11-01-performance/events-settings.md)
records canonical before/after CPU and allocation measurements, plus descriptor
ownership and approval boundary checks. Focused race verification passed for the canonical descriptor and approval
suites; real terminal/transport execution and current-head CI remain root-owned
pending work. This impact note preserves all historical scenario verdicts.

QA impact 2026-11-09 (harness token efficiency): hosted descriptions keep the tool's authored
instructions and canonical ID, with search tags, hints and toolset names in search metadata and
`tool_info`. Existing MCP names, schemas, approvals, hook identities and routing remain unchanged.
Verify search by an alias/tag still finds the tool and invoking it has the same result.

QA scope for bounded reads: seed more than 50 automation runs for a job and trigger. Walk native
and HTTP/UDS histories using `page.next_cursor`; assert every matching ID appears once, page sizes
stay bounded, and changing filters/profile/workspace rejects a cursor from another population.
Search a tool catalog larger than 100 entries; follow `next_offset` under the same query and
confirm every diagnostic descriptor appears once. Check zero, negative and oversized page inputs.
Verify CLI JSON retains history/search continuation metadata and its continuation flags round-trip.

QA impact 2026-11-13 (#1628 / #1629): keep multiple hosted MCP sessions open in one
workspace, including peers with different tool policies, and a peer in another
workspace/profile. Repeated stream wakes within one refresh window must discover
each provider listing scope once while retaining each peer's policy and availability.
Change an upstream tool without advancing the epoch; both early and late projection
builds must refresh at the end of the original listing window. Also exercise epoch
advances, bind release, concurrent discovery, waiter cancellation and leader failure;
failed listings must never be reused. Compare CPU and allocation profiles with the
same sessions and providers before and after, checking that discovery scales with
listing scopes rather than sessions. Canonical automated coverage is in
`TestHostedServiceProjectionGenerationCache`, `TestRuntimeRegistryProjections` and
`TestDaemonExtensionToolProvider`. This follow-up has no local QA or performance
verdict: the operator forbids local verification on the saturated machine, so CI
owns automated validation and the live profile remains unmeasured. Historical
scenario verdicts above are unchanged.

QA impact #1545 (CI-only verification; no local runtime walk; updated for v0.9.0 loop-substrate
cutover): retired `compozy__task_*` tools (formerly including the operator-only task recover tool)
no longer appear in tool info/search; surviving operator-gated native tools still declare
operator-only requirements before approval. Native terminal exec/open reject a whitespace-only
`worktree` before approval/root resolution. Heartbeat wake accepts omitted `source` as manual and
exact documented enum members; explicit empty/padded native values fail schema validation. For
legacy scheduler and harness wakes, edit policy A→B→A and then remove it: each wake follows the
current policy, reuses A's immutable snapshot, and stops policy dispatch after deletion. Dry run
reuses an existing matching snapshot ID without writing any snapshot or revision.
Scheduler batches with mixed resolved limits use one shared sent count: a lower target limit
blocks excess wakes, and a higher target limit cannot exceed the daemon cap. Rate-limited
requests retain their ordered decision and persisted audit state without dispatching a prompt.

QA impact 2026-11-16 (#1772): with 1 and 16 equivalent hosted peers, exercise the production
native authority resolver re-entering dynamic listing. Require one expensive provider listing per
scope/epoch/refresh window, unchanged catalogs, isolated permissions, and live revocation/build
race fences. Cancellation must remain retryable and a released bind must remain inaccessible.

Verification (#1772): the canonical hosted projection-generation suite and production native
policy-resolver regression exercise the dynamic authority/listing interaction, 1/16 equivalent
peers, policy isolation, revocation, invalidation, cancellation and released binds. The focused
suites passed; the benchmark measured 3/33 provider listings per epoch before and 1/1 after.
The full end-to-end journey remains owned by CI.

QA impact 2026-11-17 (#1794, daemon CPU hot paths):
Known read-only native calls do not wake unrelated hosted streams. Invoked potentially mutating or external backends retain conservative invalidation, including partial failures. The targeted real hosted transport invokes `compozy__session_spawn`; focused registry suites cover admission, policy and invalidation.
See [targeted runtime evidence](../reports/2026-11-17-daemon-cpu-hot-paths.md).

## Session-scoped tool errors — 2026-12-09

Session tools classify a missing caller session internally and preserve the public error during the transition. `compozy__monitor_create`,
`compozy__monitor_list`, `compozy__monitor_cancel`, `compozy__notify`, and
`compozy__agent_memory_*` invoked without `--session` return HTTP 400 / `tool_invalid_input` / `schema_invalid` with
`operator_cause: session_id is required` and recovery warning of the v0.8.8 transition to `tool_denied` / `session_required`. `tool info`/`tool list` report
the affected tools as `unavailable` with `callable: false` until a session is in scope.

Re-walk: `tool invoke compozy__monitor_list --input '{}'` without a session shows the new contract;
the same call with `--session` keeps the current behavior; `compozy__tool_info {}` still returns
`schema_invalid` with `$.tool_id`; and `monitor_cancel {}` with a session still returns
`schema_invalid` with `$.monitor_id`. Canonical automated coverage is
`TestNativeSessionScopedToolsRequireCallerSession`, `TestNativeSessionScopedToolsKeepSessionBehavior`,
`TestNativeSessionAwareAvailability`, `TestNativeSessionAwareToolInfo`,
`TestDenialErrorForSessionRequired`, and the API tool error envelope suite. Current-head CI owns the
integrated CLI/HTTP/UDS walk.

## Native tool labels and child steps

1. Invoke a catalogued tool such as `compozy__tool_search`. Compare the active and completed labels with the localized catalog.
   The header shows the action and target. The inspector preserves the canonical ID.
2. Use a fixture with an uncatalogued `compozy__*` ID. Expect `Using <name>` during execution and `Used <name>` on completion.
   In `pt-BR`, expect `Usando <name>` and `Usou <name>`. The name omits the prefix and replaces underscores with spaces.
3. Compare an MCP tool with an author-supplied `friendly_verb`. Its label stays verbatim across states and locales.
4. Delegate work to a subagent that invokes two tools. Expand the parent row.
   Each child connects to its parent through a curved branch. Check order and the absence of duplicate top-level steps.
5. Inspect a successful read of a known MCP schema cache outside the workspace.
   The internal reads disclosure retains the call. The default rows and work count exclude it.
6. Repeat with a workspace JSON file and a failed cache read. Both stay visible.
7. Reload in `en` and `pt-BR`. Compare labels, accessible names, child order and counts with the live session.

## Hosted tools on local Codex and Claude sessions

Use local ACP adapters that advertise HTTP. Disable proxy variables in the test environment.
Record process counts and response statuses. Exclude authorization headers, launch nonces, and process arguments from evidence.

1. Start one Codex session and one Claude session in different workspaces.
2. Check that each session lists its permitted tools without a separate hosted MCP helper process.
3. Call an allowed tool. Deny a second call that requires approval and confirm that it makes no change.
4. Request a tool outside the workspace scope. Verify that the daemon denies access.
5. Change a tool grant. Send another prompt and check the updated tool list.
6. Simulate a `session/new` timeout after the initial bind. Verify a fresh launch and one active endpoint after recovery.
7. Stop the session during a tool call. Verify cancellation and closure of its endpoint. Keep the other session active.
8. Repeat with `session_mcp_transport = "stdio"`. Verify a helper process and the same tool permissions.
9. Repeat with an adapter that lacks HTTP support. Verify the original provider transport.

### Hosted call identity and bearer confinement

1. Use isolated provider homes and the locked Claude and Codex adapters. Record the versions and advertised MCP capabilities.
2. Use a unique canary bearer. Inspect descendant arguments, adapter output, logs and files from startup through shutdown.
3. Record counts only. Fail the run if any of these locations contain the bearer.
4. Compare successful calls, errors, approval requests, large results and images over direct HTTP and stdio.
5. Delegate twice in one turn from two clients. Use JSON-RPC ID 1 and omit provider IDs and idempotency keys.
6. Verify two distinct delegations. Repeat with a shared provider call ID and then with a shared `idempotency_key`.
7. Verify one delegation per shared identity. Repeat with distinct stdio binds of the same parent.
8. Drop the response to an HTTP delegation. Record whether the adapter repeats the POST without a new prompt.
9. Verify that a second POST with no explicit identity creates a separate call. Check that a reused key prevents duplication.
