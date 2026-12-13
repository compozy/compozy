import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  NumberTicker,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
  toast,
  type StateGlyphState,
} from "@compozy/ui";
import { ChevronDown, Copy, FileText, FolderOpen, MoreHorizontal } from "@compozy/ui/icons";

import { selectSpecCounts } from "./fixtures/snapshots";
import type { SpecCycleSnapshot } from "./model";

export interface SpecCycleHeaderProps {
  snapshot: SpecCycleSnapshot;
  condensed?: boolean;
  expanded?: boolean;
  onToggleExpand?: () => void;
  onOpenFiles: () => void;
}

function headerGlyphState(snapshot: SpecCycleSnapshot): StateGlyphState {
  if (snapshot.state === "delivering" && snapshot.delivery.checksFailed > 0) return "idle";
  if (snapshot.attention.some(item => item.status !== "answered")) return "attention";
  switch (snapshot.state) {
    case "authoring":
    case "running":
    case "review":
    case "delivering":
      return "running";
    case "plan_waiting":
    case "blocked":
      return "attention";
    case "delivered":
      return "done";
    case "failed":
      return "failed";
  }
}

function headerPhaseLabel(snapshot: SpecCycleSnapshot): string {
  switch (snapshot.state) {
    case "authoring":
      return "Planning";
    case "plan_waiting":
      return "Waiting on you";
    case "running":
      return snapshot.conductorNotice?.kind === "conflict" ? "Combining" : "Building";
    case "blocked":
      return "Waiting on you";
    case "review":
      return "Reviewing";
    case "delivering":
      if (snapshot.delivery.checksFailed > 0) return "A check failed";
      if (snapshot.attention.some(item => item.kind === "merge_ready")) return "Ready to merge";
      return "Shipping";
    case "delivered":
      return "Shipped";
    case "failed":
      return "Stopped";
  }
}

function HeaderProgressFact({ snapshot }: { snapshot: SpecCycleSnapshot }) {
  const counts = selectSpecCounts(snapshot);

  if (snapshot.state === "authoring") {
    return <span>Drafting the plan</span>;
  }
  if (snapshot.state === "plan_waiting") {
    return <span>{counts.slicesTotal} parts ready to review</span>;
  }
  if (snapshot.state === "review") {
    return snapshot.delivery.openBlockers > 0 ? (
      <span>
        {snapshot.delivery.openBlockers} {snapshot.delivery.openBlockers === 1 ? "issue" : "issues"}{" "}
        to fix
      </span>
    ) : (
      <span>All {counts.slicesTotal} parts combined</span>
    );
  }
  if (snapshot.state === "delivering") {
    const totalChecks =
      snapshot.delivery.checksPassed +
      snapshot.delivery.checksFailed +
      snapshot.delivery.checksPending;
    if (totalChecks > 0) {
      return (
        <span>
          {snapshot.delivery.checksPassed} of {totalChecks} checks passing
        </span>
      );
    }
    return <span>All {counts.slicesTotal} parts combined</span>;
  }
  if (snapshot.state === "delivered") {
    return <span>All {counts.slicesTotal} parts shipped</span>;
  }

  return (
    <span className="inline-flex items-baseline gap-1" data-testid="spec-header-slices">
      <NumberTicker className="font-medium text-fg-2" value={counts.slicesIntegrated} />
      <span>of {counts.slicesTotal} parts done</span>
    </span>
  );
}

function HeaderMoreMenu({
  snapshot,
  onOpenFiles,
}: {
  snapshot: SpecCycleSnapshot;
  onOpenFiles: () => void;
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button
            aria-label="Run links"
            data-testid="spec-header-more"
            size="icon-xs"
            type="button"
            variant="quiet"
          />
        }
      >
        <MoreHorizontal aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onClick={onOpenFiles}>
          <FileText aria-hidden="true" className="size-3.5" />
          Open plan files ({snapshot.files.length})
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => toast.success(`Copied ${snapshot.integrationBranch}`)}>
          <Copy aria-hidden="true" className="size-3.5" />
          Copy branch name
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/**
 * Quiet read-only Spec Cycle panel header: title and navigation links on row 1; phase,
 * one progress fact, and attention count (only for the 3 real operator wait cases) on row 2.
 */
export function SpecCycleHeader({
  snapshot,
  condensed = false,
  expanded = false,
  onToggleExpand,
  onOpenFiles,
}: SpecCycleHeaderProps) {
  const counts = selectSpecCounts(snapshot);
  const glyph = headerGlyphState(snapshot);
  const showFull = !condensed || expanded;
  const phaseLabel = headerPhaseLabel(snapshot);

  return (
    <div
      className={cn(
        "@container/spec-header flex min-w-0 flex-col bg-canvas px-5",
        showFull ? "gap-1.5 py-3" : "h-11 justify-center"
      )}
      data-slot="spec-cycle-header"
    >
      <div className="flex min-w-0 items-center gap-2">
        <StateGlyph
          aria-hidden="true"
          className="shrink-0"
          size="sm"
          state={glyph}
          still={glyph !== "running"}
        />
        <span className="min-w-0 truncate text-item-title font-medium text-fg-strong">
          {snapshot.title}
        </span>

        <div className="ml-auto flex shrink-0 items-center gap-1">
          {condensed && onToggleExpand ? (
            <Button
              aria-expanded={expanded}
              aria-label={expanded ? "Collapse header details" : "Expand header details"}
              onClick={onToggleExpand}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <ChevronDown
                aria-hidden="true"
                className={cn(
                  "size-3.5 transition-transform duration-fast motion-reduce:transition-none",
                  expanded && "rotate-180"
                )}
              />
            </Button>
          ) : null}
          <Tooltip>
            <TooltipTrigger
              render={
                <Button
                  aria-label={`Open plan files (${snapshot.files.length})`}
                  data-testid="spec-header-files"
                  onClick={onOpenFiles}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <FolderOpen aria-hidden="true" className="size-3.5 text-muted-foreground" />
            </TooltipTrigger>
            <TooltipContent>Plan files ({snapshot.files.length})</TooltipContent>
          </Tooltip>
          <HeaderMoreMenu onOpenFiles={onOpenFiles} snapshot={snapshot} />
        </div>
      </div>

      {showFull ? (
        <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-meta text-muted-foreground tabular-nums">
          <span
            className={cn(
              "shrink-0",
              snapshot.state === "failed" ? "font-medium text-destructive" : "text-fg-2"
            )}
            data-testid="spec-header-state"
          >
            {phaseLabel}
          </span>
          <span aria-hidden="true" className="text-faint">
            ·
          </span>
          <HeaderProgressFact snapshot={snapshot} />
          {counts.openAttention > 0 ? (
            <>
              <span aria-hidden="true" className="text-faint">
                ·
              </span>
              <span className="font-medium text-fg-2">
                {counts.openAttention === 1 ? "1 needs you" : `${counts.openAttention} need you`}
              </span>
            </>
          ) : null}
        </div>
      ) : null}
    </div>
  );
}
