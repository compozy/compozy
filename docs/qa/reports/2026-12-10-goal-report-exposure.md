# QA Run Report — 2026-12-10 — Goal report exposure to the bound prompt (#2224)

Branch run for PR #2224 at `99c4b1204`. Targeted isolated lab (provider, runtime, CLI). This pass
closes the remaining Oracle blocker for AC-6: a `compozy__loops` agent calls
`compozy__goal_report` on the first Goal turn with a live provider.

## Personas

- Bruno, an operator whose Goal agents must be able to report completion on the first turn.

## Flows in Scope

- J-26, scenario `LP-goal-command-judge`, section "Callable Goal tools inside the bound prompt":
  native-tool projection, provider rebind, and first-turn report delivery.

## Session Matrix & Results

| Charter | Persona | Journey | Surface | Result |
| --- | --- | --- | --- | --- |
| Native `compozy__goal_report` enters the bound projection | Bruno | J-26 | runtime, provider, CLI | Pass |
| First Goal turn calls `compozy__goal_report` before any other tool | Bruno | J-26 | provider, runtime | Pass |
| Provider accepts the tool call and the report is recorded | Bruno | J-26 | provider, runtime | Pass |
| Codex first provider attempt | Bruno | J-26 | provider | Blocked (external: workspace out of credits) |
| Claude Code second provider attempt | Bruno | J-26 | provider | Blocked (external: account on hold) |

## Session Debriefs

### First-turn Goal report — Bruno

The lab had its own home, socket, HTTP port and provider home, allocated before boot. The CLI was
built from `99c4b1204`; the workspace agent declared `toolsets: ["compozy__loops"]`; the Goal had
`max_turns: 1` and a `command` judge so the judge could not stand in for report delivery.

Codex was authenticated but its workspace was out of credits, and Claude Code was on hold; both are
external account blockers and their runs were not approved. The walk completed on the live
Antigravity CLI (`agy`, `claude-opus-5-5`). Before the Goal prompt the daemon recorded
`session.mcp_reload` with `reason: native_fingerprint` and `outcome: applied`, confirming the new
native-tool fingerprint drives the rebind instead of the external-only catalog digest.

On the first Goal turn the session logged a `tool_call` for
`mcp__compozy-hosted-tools__compozy__goal_report` before any other tool. The first attempt was
rejected by the tool input schema because the model sent an extra `summary` field; the provider
read the exposed schema file and retried in the same turn. The retry completed and the result
recorded the durable report with an `evidence_ref`. The run reached `done` through the command
judge, but that status is reported separately and is not used as proof.

## What Was Fixed

Nothing in this pass; the change under test is the native-fingerprint rebind from `36d29fc95` plus
the post-claim projection invalidation from `21b96742d`.

## Paper Cuts

- The Goal report schema does not accept a free-form `summary`; the first model attempt guessed it
  and needed a schema read before the accepted retry. This is a first-call detour, not a
  projection or delivery failure.

## Runtime Errors Observed

- Codex: `usageLimitExceeded` ("Your workspace is out of credits").
- Claude Code: `account_on_hold`.
- Antigravity: no provider or runtime error; the first `goal_report` call failed input-schema
  validation and the same turn recovered.

## Human Verifications Needed

- Restore Codex credits or the Claude Code account if a Codex-specific rewalk of this scenario is
  required later. The provider-facing behavior in scope passed on Antigravity.

## Decisions for a Human

- None for AC-6. The provider choice is recorded above; the defect was provider-agnostic
  projection/rebind, and the accepted first-turn call is the binary objective.

## Evidence

- `docs/qa/evidence/2026-12-10-goal-report-exposure/run-proof.json`
- `docs/qa/evidence/2026-12-10-goal-report-exposure/README.md`
- `docs/qa/evidence/2026-12-10-goal-report-exposure/qa-audit-report.md` (strict audit: PASS)
- Lab (scratch, not committed): `compozy-goal-report-exposure-99c4b120-20261210-174409-864165-lab`.
