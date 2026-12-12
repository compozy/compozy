"use client";

import { useState, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import { Disclosure } from "./disclosure";
import { FindingActorRow, FindingItemRow } from "./findings-panel-parts";
import {
  agreementCount,
  firstOpenBlockerId,
  type FindingRecord,
  type FindingsActor,
  type FindingsSeverityFilter,
} from "./findings-panel-model";
import { useFindingsFilter } from "./hooks/use-findings-filter";
import { useRovingRows } from "./hooks/use-roving-rows";
import { PillGroup } from "./pill-group";

export type {
  FindingDisposition,
  FindingRecord,
  FindingsActor,
  FindingsActorStatus,
  FindingSeverity,
} from "./findings-panel-model";

export interface FindingsPanelProps {
  /** Optional sentence-case heading above the panel. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  actors: readonly FindingsActor[];
  findings: readonly FindingRecord[];
  defaultActorId?: string | null;
  defaultExpandedId?: string | null;
  defaultAgreedOnly?: boolean;
  /** Max findings shown before collapsing the rest behind a `Disclosure` (default 5). */
  maxVisible?: number;
  emptyMessage?: string;
  className?: string;
}

const SEVERITY_ITEMS: readonly { value: FindingsSeverityFilter; label: string }[] = [
  { value: "all", label: "All" },
  { value: "blocker", label: "Must fix" },
  { value: "nit", label: "Suggestions" },
  { value: "deferred", label: "Later" },
];

/** The disclosure label for findings past the first rows, singular for one. */
function moreFindingsLabel(count: number): string {
  return `Show ${count} more ${count === 1 ? "finding" : "findings"}`;
}

/**
 * Multi-actor agreement strip and expandable findings feed ported from AffectUI
 * `agent-consensus-clean.tsx` and `agent-findings-clean.tsx`. Keeps rows calm and plain,
 * flags independent agreement inline, and folds long lists behind a `Disclosure`.
 * Read-only: controls only filter, expand and collapse.
 */
export function FindingsPanel({
  title = "Reviewers & findings",
  headerAccessory,
  actors,
  findings,
  defaultActorId = null,
  defaultExpandedId = null,
  defaultAgreedOnly = false,
  maxVisible = 5,
  emptyMessage = "No review findings logged yet.",
  className,
}: FindingsPanelProps) {
  const filter = useFindingsFilter({ findings, defaultActorId, defaultAgreedOnly });
  const [expandedId, setExpandedId] = useState<string | null>(defaultExpandedId);
  const visible = filter.visible;
  const primaryCount = Math.min(visible.length, maxVisible);
  const roving = useRovingRows({
    count: primaryCount,
    onEscape: () => {
      if (!expandedId) return false;
      setExpandedId(null);
      return true;
    },
  });

  const sharedCount = filter.summary.sharedKeys.size;
  const actorNameById = new Map(actors.map(actor => [actor.id, actor.name]));
  const redGlyphId = firstOpenBlockerId(visible);

  // Primary rows share one roving tab stop. Rows behind the overflow disclosure stay plain tab
  // stops and only take Escape.
  const renderFindingRow = (finding: FindingRecord, idx: number) => {
    const isExpanded = expandedId === finding.id;
    const isPrimary = idx < primaryCount;
    return (
      <FindingItemRow
        actorName={actorNameById.get(finding.actorId) ?? finding.actorId}
        agreedCount={agreementCount(finding, filter.summary)}
        buttonRef={roving.registerRow(idx)}
        expanded={isExpanded}
        finding={finding}
        key={finding.id}
        onKeyDown={event => {
          if (isPrimary || event.key === "Escape") roving.handleKeyDown(event, idx);
        }}
        onToggle={() => {
          if (isPrimary) roving.setActiveIndex(idx);
          setExpandedId(isExpanded ? null : finding.id);
        }}
        showRedGlyph={finding.id === redGlyphId}
        tabIndex={isPrimary ? roving.tabIndexFor(idx) : 0}
      />
    );
  };

  return (
    <section
      aria-label={title || "Findings"}
      className={cn("@container/findings flex min-w-0 flex-col gap-4", className)}
      data-slot="findings-panel"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          {headerAccessory}
        </div>
        {sharedCount > 0 ? (
          <span className="text-xs text-subtle tabular-nums">
            {sharedCount} {sharedCount === 1 ? "shared spot" : "shared spots"}
          </span>
        ) : null}
      </div>

      {actors.length > 0 ? (
        <div className="flex flex-col gap-2" data-slot="findings-actors">
          {actors.map(actor => {
            const selected = filter.actorId === actor.id;
            return (
              <FindingActorRow
                actor={actor}
                blockerCount={filter.summary.openBlockersByActor.get(actor.id) ?? 0}
                dimmed={filter.actorId !== null && !selected}
                key={actor.id}
                onToggle={() => filter.toggleActor(actor.id)}
                selected={selected}
              />
            );
          })}
        </div>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <PillGroup
          aria-label="Filter findings"
          items={SEVERITY_ITEMS}
          onChange={filter.setSeverity}
          size="sm"
          value={filter.severity}
        />

        {sharedCount > 0 ? (
          <button
            aria-pressed={filter.agreedOnly}
            className={cn(
              "inline-flex h-7 items-center rounded-pill border px-2.5 text-xs tabular-nums outline-none",
              "transition-colors duration-fast focus-visible:shadow-focus-ring",
              filter.agreedOnly
                ? "border-line-strong bg-selected font-medium text-fg-strong"
                : "border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            data-slot="findings-agreed-toggle"
            onClick={filter.toggleAgreedOnly}
            type="button"
          >
            {actors.length > 2 ? "Shared spots" : "Both agree"} ({sharedCount})
          </button>
        ) : null}
      </div>

      {visible.length === 0 ? (
        <p className="m-0 rounded-lg border border-dashed border-line px-4 py-6 text-center text-small-body text-muted-foreground">
          {emptyMessage}
        </p>
      ) : (
        <div className="flex flex-col gap-2.5">
          <ul className="m-0 flex list-none flex-col gap-2 p-0" data-slot="findings-list">
            {visible.slice(0, primaryCount).map((finding, idx) => renderFindingRow(finding, idx))}
          </ul>

          {visible.length > primaryCount ? (
            <Disclosure
              label={moreFindingsLabel(visible.length - primaryCount)}
              size="sm"
              variant="inline"
            >
              <ul className="m-0 flex list-none flex-col gap-2 p-0">
                {visible
                  .slice(primaryCount)
                  .map((finding, idx) => renderFindingRow(finding, primaryCount + idx))}
              </ul>
            </Disclosure>
          ) : null}
        </div>
      )}
    </section>
  );
}
