/**
 * Single-row 40 px toolbar for S10 Activity.
 * Carries concise view summary on the left, optional retired-visibility toggle in Graph/Table
 * modes, and one segmented `Lanes | Graph | Table` switch on the right (`@compozy/ui` `PillGroup`).
 */
import { Eye } from "@compozy/ui/icons";

import { Button, PillGroup, type PillGroupItem } from "@compozy/ui";

import type { ActivityViewMode } from "./activity-model";

const VIEW_ITEMS: readonly PillGroupItem<ActivityViewMode>[] = [
  { value: "lanes", label: "Lanes", testId: "activity-view-lanes" },
  { value: "graph", label: "Graph", testId: "activity-view-graph" },
  { value: "table", label: "Table", testId: "activity-view-table" },
];

export interface ActivityToolbarProps {
  view: ActivityViewMode;
  onViewChange: (next: ActivityViewMode) => void;
  summaryText: string;
  hiddenRetiredCount: number;
  retiredVisible: boolean;
  onToggleRetired: () => void;
}

export function ActivityToolbar({
  view,
  onViewChange,
  summaryText,
  hiddenRetiredCount,
  retiredVisible,
  onToggleRetired,
}: ActivityToolbarProps) {
  const showRetiredToggle =
    (view === "graph" || view === "table") && (hiddenRetiredCount > 0 || retiredVisible);

  return (
    <div
      className="flex h-10 shrink-0 items-center justify-between gap-2 border-b border-line bg-canvas px-3"
      data-slot="swarm-activity-toolbar"
    >
      <div className="flex min-w-0 flex-1 items-center gap-2">
        {summaryText ? (
          <span
            className="min-w-0 truncate text-micro text-muted-foreground tabular-nums"
            data-testid="activity-toolbar-summary"
            title={summaryText}
          >
            {summaryText}
          </span>
        ) : null}

        {showRetiredToggle ? (
          <Button
            aria-pressed={retiredVisible}
            className="shrink-0"
            data-testid="graph-toggle-retired"
            onClick={onToggleRetired}
            size="xs"
            type="button"
            variant="quiet"
          >
            <Eye aria-hidden="true" className="size-3" />
            <span>{retiredVisible ? "Hide retired" : `${hiddenRetiredCount} retired`}</span>
          </Button>
        ) : null}
      </div>

      <PillGroup
        aria-label="Activity view"
        className="shrink-0"
        items={VIEW_ITEMS}
        onChange={onViewChange}
        size="sm"
        value={view}
      />
    </div>
  );
}
