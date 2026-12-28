# QA Run Report — 2026-12-28 — Spec delivery through Swarm

Targeted run on `68b56f98ca2f949d053b8f0d48a8e42feab97899` from 18:56 to 19:19 UTC.
The isolated lab used a private daemon, socket, home and Git repository without a remote.
The operator authorized one build. CI covers subsequent changes.

## Personas and flows

Bruno used the desktop Web client in English and Brazilian Portuguese, the CLI and the session API.
[Deliver through agents](../journeys/J-deliver-through-agents.md) covers the conductor, its members and the Swarm panel.

## Session matrix and results

| Charter | Scenario | Tour | Result |
| --- | --- | --- | --- |
| [Swarm recovery](../charters/CH-swarm-spec-recovery.md) | TA-spec-conductor-delivery | Interrupt | Pass for dependent slices and the plan gate |
| Same | ET-extension-child-sessions | Interrupt | Pass for landing and review |
| Same | ET-session-panels | Interrupt | Pass for the Swarm panel in both languages |
| Same | ET-swarm | Interrupt | Pass for recovery, stop attribution and repair by mention |

## Session debriefs

### Child conductor and daemon restart

With Swarm disabled, the conductor requested activation. It created no checkout or run.
A Codex child led `sw_ep7uz` from the workspace root with integration checkout `wt_a0fcf1629fc3ba28`.
The first builder used the specified Codex runtime. The conductor set an unsolicited token cap.
The lab operator cleared the cap with `limits` and resumed the Swarm.

The conductor merged `1165178` as `ed8db1e` and paused for title confirmation.
After SIGKILL and daemon restart, the same lead resumed the same Swarm and integration checkout.
The second builder started from `ed8db1e`. The conductor merged `9249474` as `b296d04`.
Git showed one trailer for each slice. The feed contained no duplicate stop notice.

The reviewer shared the integration checkout and wrote only its findings file.
The manual review covered both requirements. Two passed, zero failed and zero were skipped.
The lead retired three members and recorded `delivered`. Swarm retained both unpushed builder copies without force.

Evidence in the lab includes `recovered.json`, `trees-after.json`, `git-final.txt`, `reviewer-api.json`, `final.json` and `feed-end.json`.

### Root conductor and interrupted revision

A Claude conductor opened `sw_js7ap` with no members while the plan awaited acceptance.
After acceptance, the writer inherited the Claude runtime. The operator interrupted a revision.
Status showed `stopped_by_you`. Event 41 closed the turn before escalation and session stop at events 42 and 43.
This interruption did not establish that a tool call was in progress.

A mention woke the same writer in the original checkout. The writer committed `93c1056`.
After inspection, the conductor merged it once as `231e8d7`, retired the writer and recorded `delivered`.
The lab kept both deliveries local.

Evidence includes `slip-proposed.json`, `slip-events.json`, `slip-stopped.json`, `slip-repaired.json` and `slip-result.json`.

### Panel inspection

The panel translated controls and preserved author text. No rate limit appeared during the walk.
Inspect the [wide English](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/spec-cycle-on-swarm/68b56f98ca/01-swarm-en-wide-dark.png)
and [wide Portuguese](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/spec-cycle-on-swarm/68b56f98ca/02-swarm-pt-wide-light.png) views at 1600 × 1000.
The [narrow English](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/spec-cycle-on-swarm/68b56f98ca/03-swarm-en-narrow-dark.png)
and [narrow Portuguese](https://pub-6cb601c36b3b4de9bc57fae6b15686d0.r2.dev/spec-cycle-on-swarm/68b56f98ca/04-swarm-pt-narrow-light.png) views use 900 × 820.

## Runtime errors and limits

Some Codex root sessions could not discover hosted tools. The daemon reported `nonce_invalid` during MCP binding.
These sessions stopped before dispatch. The successful root run used Claude Sonnet 5.6.
The child run used Codex. The provider-specific binding failure remains unexplained.

The conductor also wrote extra checkpoint fields. The revised instructions restrict the checkpoint and prohibit implicit token caps.
The lab did not repeat the run after those edits.

## Final status

The four targeted observations passed. The full scenarios remain partial.
CI owns the automated cases for legacy annotations, saved layouts, wrong scope, concurrent stops and escalation during a tool call.
The walk did not replay a legacy squash or challenge another active owner.
Repository instructions prohibit a local verification gate.
