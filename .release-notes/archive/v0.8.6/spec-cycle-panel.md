---
title: Spec Cycle session panel and visualization panel blocks
type: feat
---

**Spec Cycle panel.** A `spec_conductor` session now shows a **Spec Cycle** panel in the session head. Open it to see where a spec run is and whether it needs you. The panel has six tabs: **Overview**, **Parts**, **Activity**, **Integration**, **Review** and **Delivery**. Its facts come from the spec files, `_run.md`, the integration branch history, the run's sessions and, when available, the `gh` CLI.

- The panel is read-only. It has links to sessions, tabs and the pull request. Answer the conductor in its chat.
- **Needs your input** shows only at three stops: plan acceptance, a part blocked on something only you can fix, and merge. The toggle badge counts them.
- Overlapping changes, failed checks and must-fix findings show as **Handled by conductor**. They need no answer from you.
- Without a usable `gh`, the Delivery tab shows no checks and the rest of the panel stays live. A verified local branch still reaches the merge stop.
- A missing or malformed file gives a partial panel. **Technical details** lists the sources it could not read.
- Read the panel as data with `compozy session panel read <session> ext.spec-cycle.spec-cycle` or the `compozy__session_panel_read` tool.

The conductor, implementer and reviewer agents call the new `ext__spec_cycle__attach` tool with the spec directory. The panel source tool is `ext__spec_cycle__panel_read`. The `spec-cycle` extension now runs its own process from the `compozy` binary. The conductor's `_run.md` gains optional lines for the plan state, reviewers, the pull request, delivery, journeys, repairs, overlaps and a token cap. Older `_run.md` files still read.

**Visualization panel blocks.** Session panels gain 11 experimental blocks: `stage_track`, `critical_path`, `budget_meter`, `dag`, `activity_log`, `lanes`, `branch_graph`, `conflict_matrix`, `findings`, `checks` and `run_transit`. Each block must carry a `fallback` to one of the base blocks. The daemon rejects a block without it. A host that cannot draw a block draws its fallback. The Go SDK adds `panel.StageTrack` and the other builders. The TypeScript SDK adds the matching `panelBlocks` builders. See the Session Panels guide.

**Upgrade.** No database migration. Existing panels and `_run.md` files keep working. The panel surfaces stay experimental.

QA: `docs/qa/scenarios/ET-spec-cycle-panel.md` walks the panel. `docs/qa/scenarios/ET-session-panels.md` adds the visualization block walk. Both are pending a live walk on this head.
