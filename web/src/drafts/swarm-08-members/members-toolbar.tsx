/**
 * Sticky single-row toolbar for `swarm-08-members` (`_uiux.md` §S9, brief §10):
 * - Left: single state filter legend (shared by List and Grid views) sized to fit cleanly
 *   at 1396x693 (~480 px panel) without clipping words mid-letter, and scrolling under an
 *   edge fade with trailing cushion whenever a narrower panel overflows.
 * - Right: compact segmented List / Grid toggle.
 */
import "../swarm-shared/swarm.css";

import { LayoutGrid, LayoutList } from "@compozy/ui/icons";

import { Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import type { SwarmMember } from "../swarm-shared/model";
import { NumberTicker } from "../swarm-shared/number-ticker";
import type { MembersViewMode } from "../swarm-shared/members/hooks/use-members-state";
import { useOverflowFade } from "../swarm-shared/members/hooks/use-overflow-fade";
import {
  countFailedAndStuck,
  countMembersForGrid,
  type GridFilterBucket,
} from "../swarm-shared/members/roster-model";

export interface MembersToolbarProps {
  members: readonly SwarmMember[];
  bucketFilter: GridFilterBucket | null;
  viewMode: MembersViewMode;
  onSelectBucket: (bucket: GridFilterBucket | null) => void;
  onViewModeChange: (mode: MembersViewMode) => void;
}

const LIVE_FILTER_ORDER: readonly GridFilterBucket[] = [
  "needs_you",
  "failed",
  "working",
  "waiting",
  "standing_by",
];

const DOT_CLASS: Record<GridFilterBucket, string> = {
  needs_you: "bg-attn",
  failed: "bg-destructive",
  working: "bg-fg-3",
  waiting: "bg-viz-bar",
  standing_by: "bg-surface-2 border border-line-strong",
  retired: "bg-viz-other",
};

function simpleBucketLabel(bucket: GridFilterBucket, count: number): string {
  switch (bucket) {
    case "needs_you":
      return count === 1 ? "needs you" : "need you";
    case "working":
      return "working";
    case "waiting":
      return "waiting";
    case "standing_by":
      return "standing by";
    case "retired":
      return "retired";
    case "failed":
      return "failed";
  }
}

export function MembersToolbar({
  members,
  bucketFilter,
  viewMode,
  onSelectBucket,
  onViewModeChange,
}: MembersToolbarProps) {
  const counts = countMembersForGrid(members);
  const failedSplit = countFailedAndStuck(members);
  const liveTotal =
    counts.needs_you + counts.failed + counts.working + counts.waiting + counts.standing_by;
  const order: readonly GridFilterBucket[] =
    viewMode === "grid" && counts.retired > 0
      ? [...LIVE_FILTER_ORDER, "retired"]
      : LIVE_FILTER_ORDER;
  const contentKey = `${viewMode}:${counts.needs_you}:${failedSplit.failed}:${failedSplit.stuck}:${counts.working}:${counts.waiting}:${counts.standing_by}:${counts.retired}`;
  const fade = useOverflowFade(contentKey);

  return (
    <div
      className="flex h-10 shrink-0 items-center justify-between gap-1.5 border-b border-line bg-canvas px-3"
      data-slot="swarm-members-toolbar"
      data-testid="members-toolbar"
    >
      <div
        aria-label="Filter members by state"
        className={cn(
          "flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto [scrollbar-width:none]",
          fade.hasRight && "pr-5",
          fade.maskClass
        )}
        onScroll={fade.handleScroll}
        ref={fade.scrollRef}
        role="group"
      >
        {liveTotal === 0 && !(viewMode === "grid" && counts.retired > 0) ? (
          <span className="shrink-0 px-1 text-micro text-subtle">No live members</span>
        ) : (
          order.map(bucket => {
            const count = counts[bucket];
            if (count === 0) return null;
            const active = bucketFilter === bucket;
            const faded = bucketFilter !== null && !active;
            const showFailedAndStuck =
              bucket === "failed" && failedSplit.failed > 0 && failedSplit.stuck > 0;
            const onlyStuck =
              bucket === "failed" && failedSplit.failed === 0 && failedSplit.stuck > 0;

            return (
              <button
                aria-pressed={active}
                className={cn(
                  "inline-flex h-6 shrink-0 items-center gap-1 rounded-sm px-1 text-micro whitespace-nowrap tabular-nums outline-none",
                  "transition-[opacity,background-color,color] duration-fast ease-out motion-reduce:transition-none",
                  "hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring",
                  active
                    ? "bg-selected font-medium text-fg-strong"
                    : "text-muted-foreground",
                  faded && "opacity-45"
                )}
                data-testid={`members-filter-${bucket}`}
                key={bucket}
                onClick={() => onSelectBucket(active ? null : bucket)}
                type="button"
              >
                <span
                  aria-hidden="true"
                  className={cn("size-1.5 shrink-0 rounded-pill", DOT_CLASS[bucket])}
                />
                {showFailedAndStuck ? (
                  <span>
                    <NumberTicker className="font-medium text-fg" value={failedSplit.failed} />{" "}
                    failed,{" "}
                    <NumberTicker className="font-medium text-fg" value={failedSplit.stuck} />{" "}
                    stuck
                  </span>
                ) : (
                  <>
                    <NumberTicker className="font-medium text-fg" value={count} />
                    <span>{onlyStuck ? "stuck" : simpleBucketLabel(bucket, count)}</span>
                  </>
                )}
              </button>
            );
          })
        )}
      </div>

      <div
        aria-label="Roster view mode"
        className="inline-flex shrink-0 items-center rounded-md border border-line bg-sunken p-0.5"
        role="group"
      >
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                aria-label="List view"
                aria-pressed={viewMode === "list"}
                className={cn(
                  "grid size-5.5 place-items-center rounded-xxs outline-none transition-colors duration-fast",
                  "focus-visible:shadow-focus-ring",
                  viewMode === "list"
                    ? "bg-selected text-fg-strong"
                    : "text-muted-foreground hover:text-fg"
                )}
                data-testid="members-view-list"
                onClick={() => onViewModeChange("list")}
                type="button"
              />
            }
          >
            <LayoutList aria-hidden="true" className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent side="bottom">List view</TooltipContent>
        </Tooltip>

        <Tooltip>
          <TooltipTrigger
            render={
              <button
                aria-label="Grid view"
                aria-pressed={viewMode === "grid"}
                className={cn(
                  "grid size-5.5 place-items-center rounded-xxs outline-none transition-colors duration-fast",
                  "focus-visible:shadow-focus-ring",
                  viewMode === "grid"
                    ? "bg-selected text-fg-strong"
                    : "text-muted-foreground hover:text-fg"
                )}
                data-testid="members-view-grid"
                onClick={() => onViewModeChange("grid")}
                type="button"
              />
            }
          >
            <LayoutGrid aria-hidden="true" className="size-3.5" />
          </TooltipTrigger>
          <TooltipContent side="bottom">Grid view</TooltipContent>
        </Tooltip>
      </div>
    </div>
  );
}
