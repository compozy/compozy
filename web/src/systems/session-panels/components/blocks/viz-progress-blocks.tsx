import { CriticalPath, RunTransit, StageTrack, TickMeter } from "@compozy/ui";

import {
  budgetMeterModel,
  criticalPathModel,
  runTransitModel,
  stageTrackModel,
} from "../../lib/panel-viz-adapters";
import type { PanelBlock } from "../../types";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelVizHelp, PanelVizLinkScope } from "./panel-viz-parts";

/** `stage_track`: ordered stages on one rail with folded return arcs; click opens the detail. */
export function StageTrackBlock({ block }: { block: PanelBlock }) {
  const { stages, loops } = stageTrackModel(block);
  return (
    <div className="min-w-0" data-slot="panel-stage-track-block">
      <StageTrack
        ariaLabel={block.title || "Stages"}
        headerAccessory={<PanelVizHelp block={block} />}
        loops={loops}
        stages={stages}
        summary={block.summary}
        title={block.title ?? ""}
      />
    </div>
  );
}

/** `critical_path`: dependency-linked spans across lanes, with the chain that sets the finish. */
export function CriticalPathBlock({ block }: { block: PanelBlock }) {
  const { lanes, spans, criticalOnly } = criticalPathModel(block);
  return (
    <div className="min-w-0" data-slot="panel-critical-path-block">
      <CriticalPath
        ariaLabel={block.title || "Critical path"}
        defaultCriticalOnly={criticalOnly}
        emptyMessage="Nothing is planned yet."
        headerAccessory={<PanelVizHelp block={block} />}
        lanes={lanes}
        spans={spans.map(span =>
          span.ownerName
            ? { ...span, owner: <PanelMemberAvatar name={span.ownerName} size={18} /> }
            : span
        )}
        title={block.title ?? ""}
      />
    </div>
  );
}

/** `budget_meter`: usage by part as a tick strip against an optional limit. */
export function BudgetMeterBlock({ block }: { block: PanelBlock }) {
  const model = budgetMeterModel(block);
  return (
    <div className="min-w-0" data-slot="panel-budget-meter-block">
      <TickMeter
        ariaLabel={block.title || "Usage"}
        complete={model.complete}
        headerAccessory={<PanelVizHelp block={block} />}
        limit={model.limit}
        limitLabel={model.limitLabel}
        live={model.live}
        missingSources={model.missingSources}
        segments={model.segments}
        summaryNote={block.summary}
        title={block.title ?? ""}
        totalLabel={model.totalLabel}
      />
    </div>
  );
}

/** `run_transit`: progress between two named ends with one status pill and a navigation link. */
export function RunTransitBlock({ block }: { block: PanelBlock }) {
  const model = runTransitModel(block);
  return (
    <div className="min-w-0" data-slot="panel-run-transit-block">
      <PanelVizLinkScope>
        <RunTransit
          {...model}
          headerAccessory={<PanelVizHelp block={block} />}
          title={block.title ?? ""}
        />
      </PanelVizLinkScope>
    </div>
  );
}
