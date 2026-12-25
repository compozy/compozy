---
id: LP-goal-command-judge
area: LP
title: Approve a Loop goal through a command-only judge
persona: Bruno
journey: J-26
expected: A command-only Goal judge runs from the selected workspace on every settled turn; exit 0 advances the Run, a non-zero exit routes one informed revision with durable criterion diagnostics, and neither path reports goal_judge_unavailable or pauses for human approval.
entry_points: compozy loop run; compozy loop status; compozy loop runs; HTTP/UDS loop-run routes; web /loop-runs/:run_id detail; loop_goal_judge_attempts diagnostics
qa_status: pass
bug_ids: BUG-20260808-goal-command-judge-unavailable
fix_status: fixed
retest_status: pass
fix_commits: 9eaaf30
evidence: docs/qa/evidence/2026-08-10-loop-convergence/run-detail-goal-diagnostics.png; /Users/pedronauck/dev/qa-labs/compozy-loop-convergence-20260810-034845-371840-lab/qa-artifacts/qa/evidence/run-proof.json; /Users/pedronauck/dev/qa-labs/compozy-loop-convergence-20260810-034845-371840-lab/qa-artifacts/qa/qa-audit-report.md; /Users/pedronauck/dev/qa-labs/compozy-loop-convergence-20260810-034845-371840-lab/qa-artifacts/qa/teardown.json; docs/qa/evidence/2026-12-10-goal-report-exposure/run-proof.json
last_report: docs/qa/reports/2026-12-10-goal-report-exposure.md
overlaps: LP-ratchet-climb-restore
---

Run a loop whose goal node declares a deterministic `command` judge (no agent-judge criterion) and
a downstream action node. The judge command must actually execute at each turn settlement: a passing
check approves the goal and the run proceeds past the goal node; a failing check produces a
`rejected` verdict and one revision turn, never `goal_judge_unavailable`.

2026-08-08 blocked-decision: the live reproduction (`looprun-0693ff2130ebb9ce`, workspace
imersao-aovivo) is paused at `needs-approval` and resuming it consumes the operator's real provider
tokens — walking this scenario needs the operator to approve the paused gate on the rebuilt daemon
or authorize a fresh provider-backed run. Unit regression already pins the gate construction.

QA impact 2026-08-10: reset after fixing command-judge policy, workspace-root execution, catalog-run
Goal reporting, and durable per-criterion diagnostics. The new walk uses a fresh isolated Run and
must not resume or mutate the historical operator Run.

QA result 2026-08-10: Bruno ran `looprun-63a9f3bae9fa958d` in a fresh isolated workspace. Turn 1
persisted a rejected command verdict with exit code 1, workspace stdout, stderr, blockers, criteria,
and warnings. Turn 2 persisted an approved verdict with exit code 0, the successor node completed,
and the Run reached `done`. The bound catalog-origin Goal session recorded `compozy__goal_report`.

### User scope (U3 integration leg)

Run `/goal` in a User session. Confirm the run keeps an empty workspace and the session's concrete
profile, its checkpoint is valid, and Goal status remains visible after the command. Repeat under
another profile and verify run/request lists and `@user&all_profiles=true` retain exact User scope
and owner labels. Worker coverage lives in the canonical Goal command and SQLite loop suites; the
full User-session transport journey waits for U2 integration.

QA impact 2026-12-25: in the same User session, pause, resume, stop, and clear the Goal. Then ask the
agent to use `compozy__goal_get`, `compozy__goal_control`, and `compozy__goal_report`. The three tools
must be available without a `workspace` input, and a project workspace in `compozy__goal_control` must
be refused.

### Verified external waits (#1149)

Use a provider-free acpmock worker that calls the real `compozy__monitor_create` tool during its
first Goal turn, then ends without a terminal claim. Keep a 180-second timer active and make the
judge reject unfinished work. Verify `status: waiting`, a flat started-turn count, and no judge
attempt for the yielded turn; after the wake, verify one queued wake turn followed by resumed Goal
work. Repeat with an asynchronous delegated child and with a terminal monitor. For the child,
retain the wait across terminal publication and queued/dispatched result delivery; resume only
after delivery, acknowledgement, or disposal.

Cancel the monitor, stop the child, and exercise a failed/undelivered wake: each must release the
Goal without operator resume. Restart the isolated daemon during a live wait and verify the
original wait deadline, stable turn audit, and eventual advance. Repeat with max-token compaction
pending, and with a prior queued input registering a monitor before the Goal ticket is claimed.
Neither may submit Goal work or compaction while the wait is live. Pause and Stop while waiting must
remain effective; an explicit complete claim must still reach the judge. Check Waiting and Pause
in the Web Goal strip and inspect the CLI/HTTP Goal snapshot. A stuck wait must pause with a reason.
Set a small token budget on the run and let a sibling node use it during the wait. The Goal must stop
with the budget cause within ten seconds after the sibling node ends. The next turn after a wake must
start within ten seconds.

2026-11-02 baseline: issue #1149 reproduced before the fix for timers and async children. Both
consumed 8/8 turns and exhausted before the wait ended. acpmock drove the real native-tool and
agent-judge paths; its judge always revised. The lab used a driver-only overlay allowing judge
sessions without hosted MCP.

Operator lab report at `304669183`: a 180.9-second monitor wait and a 149.5-second child wait
kept Goal turn counts flat with no waiting-state judge. The Goal completed at 3/8 turns with two
judges. CLI, HTTP, native, and Web exposed Waiting; 44 Goals had no duplicate turns or judges.
The child-only restart case failed because the stopped parent did not consume the queued wake.
The recovery, delivery-handoff, pending-compaction, queued-input deferral, pause deadline, and
narrow-screen fixes require a new-head runtime/rendered rewalk before delivery.

### Requested reasoning during Goal recovery

Start a run-owned Goal with empty/default reasoning intent and a provider reporting `medium`.
Force context recovery to rotate the binding. The replacement must retain empty reasoning intent,
pass pinned creation-profile validation, and resume Goal work. Repeat with explicit reasoning
intent and confirm it survives a differing provider observation. Borrowed-origin rotation keeps
its existing observed-runtime behavior and reseed approval requirement. Requested ACP options
must remain intact. Speed resolution is unchanged by this reasoning correction.

The focused automated boundary checks are
`TestExecutorShouldRecoverWithoutAnAdvertisedCompactionCommand` and
`TestValidatePinnedRuntimeShouldRejectRuntimeDivergence`; the managed runtime integration suite
owns durable binding creation/retry. These checks do not establish live-provider acceptance.

### Callable Goal tools inside the bound prompt

2026-12-09 impact: some providers reported `compozy__goal_report` as listed but not callable
on the first Goal turn. The work-prompt claim now invalidates the projection after the durable claim
and before provider submission; settlement and cancellation invalidate it again. `compozy__goal_get`
remains visible until the Goal is cleared.

Regression coverage checks the durable queued-to-prompting transition and the lifecycle invalidation
ordering. A live provider walk with the `compozy__loops` toolset remains pending for this head.

2026-12-10 provider rewalk (integrated candidate `2c5248d17`): a fresh isolated Codex
`gpt-6.1-terra` Goal ran one work turn. The session searched for `compozy__goal_report` and
`tool_info` reported it callable, but the provider said no callable reference was exposed and
returned `blocked` without invoking it. The command judge returned success and the Run became
`done`; that result does not establish report delivery. First-turn acceptance remains failed.

2026-12-10 cause and fix: the provider rebind fingerprint hashed only the external advertised
catalog, which excludes native builtins, so a callable `compozy__goal_report` never changed the
reload decision and a caching provider kept its pre-claim tool list. The activation decision now
fingerprints the callable native views (`AdvertisedCatalog.NativeDigest`) and requests a rebind
only when that set changes, never on every turn.

2026-12-10 provider-backed rewalk (head `99c4b1204`): a fresh isolated lab built from the head ran
one Goal with an agent declaring `toolsets: ["compozy__loops"]`. Before the Goal prompt the daemon
recorded `session.mcp_reload` with `reason: native_fingerprint` and `outcome: applied`. The first
Goal turn logged the `compozy__goal_report` tool call before any other tool; the first attempt was
rejected by the tool input schema for an extra `summary` field, the provider read the exposed
schema and retried in the same turn, and the retry completed with a durable `evidence_ref`. Run
`done` came from the command judge and is not used as proof. Codex was blocked by an exhausted
workspace and Claude Code by an account hold, so the walk used the host-authenticated Antigravity
CLI; both are external account blockers. Evidence:
`docs/qa/evidence/2026-12-10-goal-report-exposure/run-proof.json`. First-turn report acceptance
passes.
