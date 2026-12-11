import { Button, Disclosure, Empty, HelpTip, PillGroup, StateGlyph, cn } from "@compozy/ui";
import { GitBranch, RotateCcw } from "@compozy/ui/icons";

import {
  selectSpecCounts,
  sliceStateToCriticalStatus,
} from "../spec-cycle-shared/fixtures/snapshots";
import type { SpecCycleSnapshot, SpecSlice, SpecSliceLayer } from "../spec-cycle-shared/model";
import { SpecFilesDialog } from "../spec-cycle-shared/spec-files-dialog";
import { SpecCyclePanel } from "../spec-cycle-shared/spec-panel";
import { SpecWindow } from "../spec-cycle-shared/spec-window";
import { useSlicesScreenState, type SlicesLayerFilter } from "./hooks/use-slices-screen-state";
import { SliceDagCanvas } from "./slice-dag-canvas";
import { buildSliceDagLayout } from "./slice-dag-layout";
import { SliceDetailCard } from "./slice-detail-card";

export interface SlicesPreset {
  snapshot: SpecCycleSnapshot;
  defaultView?: "graph" | "table";
  defaultSelectedId?: string | null;
  defaultCriticalOnly?: boolean;
}

const VIEW_ITEMS = [
  { value: "graph", label: "Map" },
  { value: "table", label: "List" },
] as const;

const LAYER_ITEMS: readonly { value: SlicesLayerFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "backend", label: "Backend" },
  { value: "frontend", label: "Interface" },
  { value: "docs", label: "Guide" },
];

const PLAIN_LAYER: Record<SpecSliceLayer, string> = {
  backend: "Backend",
  frontend: "Interface",
  docs: "Guide",
};

const PLAIN_STATE: Record<SpecSlice["state"], string> = {
  proposed: "Planned",
  queued: "Up next",
  running: "Building",
  waiting: "Waiting",
  blocked: "Paused",
  conflict: "Conflict",
  integrating: "Combining",
  integrated: "Done",
  failed: "Stopped",
};

function partsStorySentence(snapshot: SpecCycleSnapshot): string {
  const counts = selectSpecCounts(snapshot);
  if (counts.slicesTotal === 0) {
    return "The work breakdown will appear here once the spec is ready.";
  }
  if (snapshot.state === "plan_waiting") {
    return `The build plan splits this work into ${counts.slicesTotal} parts. Independent parts run in parallel after the first step lands.`;
  }
  if (snapshot.state === "blocked") {
    return "One part paused and is holding up downstream work. Select a highlighted part to inspect what waits on it.";
  }
  if (counts.slicesIntegrated === counts.slicesTotal) {
    return `All ${counts.slicesTotal} parts are built and combined onto the shared branch.`;
  }
  const hasFix = snapshot.slices.some(slice => slice.state === "running" && slice.sendBacks > 0);
  if (hasFix) {
    return `${counts.slicesIntegrated} of ${counts.slicesTotal} parts are done while one part is being fixed and re-checked.`;
  }
  return `${counts.slicesIntegrated} of ${counts.slicesTotal} parts are done and ${counts.slicesRunning} are being built in parallel right now.`;
}

function PartsList({
  slices,
  selectedId,
  criticalIds,
  onSelect,
}: {
  slices: readonly SpecSlice[];
  selectedId: string | null;
  criticalIds: ReadonlySet<string>;
  onSelect: (id: string) => void;
}) {
  return (
    <ul
      aria-label="Parts list"
      className="m-0 flex list-none flex-col gap-1.5 p-0"
      data-slot="parts-list"
    >
      {slices.map(slice => {
        const status = sliceStateToCriticalStatus(slice.state);
        const glyphState = status === "waiting" ? "delegated" : status;
        const selected = selectedId === slice.id;
        return (
          <li key={slice.id}>
            <button
              aria-pressed={selected}
              className={cn(
                "flex min-h-11 w-full items-center gap-3 rounded-lg border px-3.5 py-2.5 text-left outline-none",
                "transition-colors duration-fast focus-visible:shadow-focus-ring",
                selected
                  ? "border-line-strong bg-selected text-fg-strong"
                  : "border-line-soft bg-canvas text-fg hover:bg-surface-2"
              )}
              onClick={() => onSelect(slice.id)}
              type="button"
            >
              <StateGlyph size="sm" state={glyphState} still={slice.state !== "running"} />
              <span className="flex min-w-0 flex-1 items-center gap-1.5">
                <span className="min-w-0 truncate text-small-body font-medium text-fg-strong">
                  {slice.scope}
                </span>
                {criticalIds.has(slice.id) ? (
                  <span className="shrink-0 whitespace-nowrap rounded-xs bg-surface-2 px-1.5 py-0.5 text-xs font-normal text-muted-foreground">
                    Key path
                  </span>
                ) : null}
              </span>
              <span className="shrink-0 text-xs text-subtle">{PLAIN_LAYER[slice.layer]}</span>
              {slice.sendBacks > 0 ? (
                <span className="inline-flex shrink-0 items-center gap-1 text-xs text-muted-foreground tabular-nums">
                  <RotateCcw aria-hidden="true" className="size-3" />
                  {slice.sendBacks}
                </span>
              ) : (
                <span className="shrink-0 text-xs text-muted-foreground">
                  {PLAIN_STATE[slice.state]}
                </span>
              )}
            </button>
          </li>
        );
      })}
    </ul>
  );
}

/** Parts tab (`spec-cycle-02-slices`): story sentence, calm dependency map or list, selection card, and Level 3 plan breakdown. */
export function SlicesScreen({ preset }: { preset: SlicesPreset }) {
  const ui = useSlicesScreenState({
    view: preset.defaultView,
    selectedId: preset.defaultSelectedId,
    criticalOnly: preset.defaultCriticalOnly,
  });

  const allSlices = preset.snapshot.slices;
  const fullGraph = buildSliceDagLayout(allSlices, ui.selectedId, ui.hoveredId);
  const filteredSlices = allSlices.filter(slice => {
    if (ui.layer !== "all" && slice.layer !== ui.layer) return false;
    if (ui.criticalOnly && !fullGraph.criticalIds.has(slice.id)) return false;
    return true;
  });
  const activeGraph = buildSliceDagLayout(filteredSlices, ui.selectedId, ui.hoveredId);
  const selectedSlice = ui.selectedId
    ? (allSlices.find(slice => slice.id === ui.selectedId) ?? null)
    : null;
  const backendCount = allSlices.filter(s => s.layer === "backend").length;
  const frontendCount = allSlices.filter(s => s.layer === "frontend").length;
  const docsCount = allSlices.filter(s => s.layer === "docs").length;

  return (
    <SpecWindow
      onPanelOpenChange={ui.setPanelOpen}
      overlay={
        <SpecFilesDialog
          files={preset.snapshot.files}
          onOpenChange={ui.setFilesOpen}
          open={ui.filesOpen}
          slug={preset.snapshot.slug}
          title={preset.snapshot.title}
        />
      }
      panel={
        <SpecCyclePanel
          activeTab="slices"
          onClose={() => ui.setPanelOpen(false)}
          onOpenFiles={() => ui.setFilesOpen(true)}
          snapshot={preset.snapshot}
        >
          <div
            className="@container/spec-parts flex flex-col gap-7 px-4 py-5 @min-[26rem]/spec-parts:px-6"
            data-testid="spec-slices-body"
          >
            <p className="m-0 text-body leading-relaxed text-fg" data-testid="spec-parts-story">
              {partsStorySentence(preset.snapshot)}
            </p>

            <section aria-label="Parts map" className="flex flex-col gap-3.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-1">
                  <h3 className="m-0 text-meta font-medium text-muted-foreground">Parts map</h3>
                  <HelpTip label="About parts and dependencies">
                    Work is split into smaller parts (called slices in code). Arrows show which
                    parts wait on earlier ones before they can start.
                  </HelpTip>
                </div>
                <PillGroup
                  aria-label="Parts view"
                  items={VIEW_ITEMS}
                  onChange={next => ui.setView(next as "graph" | "table")}
                  size="sm"
                  value={ui.view}
                />
              </div>

              {allSlices.length > 0 ? (
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <PillGroup
                    aria-label="Filter by area"
                    items={LAYER_ITEMS}
                    onChange={ui.setLayer}
                    size="sm"
                    value={ui.layer}
                  />
                  <button
                    aria-pressed={ui.criticalOnly}
                    className={cn(
                      "inline-flex h-7 items-center rounded-pill border px-2.5 text-xs tabular-nums outline-none",
                      "transition-colors duration-fast focus-visible:shadow-focus-ring",
                      ui.criticalOnly
                        ? "border-line-strong bg-selected font-medium text-fg-strong"
                        : "border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg"
                    )}
                    onClick={ui.toggleCriticalOnly}
                    type="button"
                  >
                    Key path ({fullGraph.criticalIds.size})
                  </button>
                </div>
              ) : null}

              {selectedSlice ? (
                <SliceDetailCard
                  allSlices={allSlices}
                  isCritical={fullGraph.criticalIds.has(selectedSlice.id)}
                  onClose={() => ui.setSelectedId(null)}
                  onSelectSlice={ui.setSelectedId}
                  slice={selectedSlice}
                />
              ) : null}

              {filteredSlices.length === 0 ? (
                <Empty
                  description="The work breakdown appears once the spec is ready."
                  icon={GitBranch}
                  size="compact"
                  title="No parts yet"
                />
              ) : ui.view === "table" ? (
                <PartsList
                  criticalIds={fullGraph.criticalIds}
                  onSelect={ui.toggleSelect}
                  selectedId={ui.selectedId}
                  slices={filteredSlices}
                />
              ) : (
                <SliceDagCanvas
                  graph={activeGraph}
                  layoutKey={`${preset.snapshot.id}-${ui.layer}-${ui.criticalOnly}-${filteredSlices.length}`}
                  onHoverSlice={ui.setHoveredId}
                  onSelectSlice={ui.toggleSelect}
                />
              )}
            </section>

            {allSlices.length > 0 ? (
              <Disclosure
                label={
                  <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
                    <span className="text-small-body font-medium text-fg-2">Technical details</span>
                    <span className="truncate text-xs font-normal text-subtle tabular-nums">
                      {backendCount} backend · {frontendCount} interface · {docsCount} guide
                    </span>
                  </span>
                }
                size="md"
                variant="framed"
              >
                <div className="flex flex-col gap-3 p-4 text-small-body text-muted-foreground">
                  <p className="m-0 leading-relaxed">
                    The key path has {fullGraph.criticalIds.size} linked parts that determine the
                    overall finish time. Click any part above to inspect its branch, commits, and
                    spec links.
                  </p>
                  <div className="flex items-center">
                    <Button
                      onClick={() => ui.setFilesOpen(true)}
                      size="xs"
                      type="button"
                      variant="secondary"
                    >
                      Open plan files
                    </Button>
                  </div>
                </div>
              </Disclosure>
            ) : null}
          </div>
        </SpecCyclePanel>
      }
      panelOpen={ui.panelOpen}
      snapshot={preset.snapshot}
    />
  );
}
