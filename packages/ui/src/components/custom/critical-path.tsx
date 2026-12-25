"use client";
import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import type { Locale } from "@compozy/i18n";

import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { hasKeyModifier } from "../../lib/key-modifier";
import { cn } from "../../lib/utils";
import {
  computeCriticalPath,
  type CriticalPathLayout,
  type CriticalPathLane,
  type CriticalPathSpan,
  type PlacedCriticalSpan,
} from "./critical-path-layout";
import { CriticalSpanBar, CriticalSpanInspector } from "./critical-path-parts";
import { CRITICAL_PATH_HEADER_H, CRITICAL_PATH_VIEW_W } from "./critical-path-routing";

export type {
  CriticalPathLane,
  CriticalPathSpan,
  CriticalPathSpanStatus,
} from "./critical-path-layout";

export interface CriticalPathProps {
  /** Optional sentence-case heading above the plot. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  /** Ordered lanes (for example layers or groups). */
  lanes: readonly CriticalPathLane[];
  /** Dependency-linked spans across the lanes. */
  spans: readonly CriticalPathSpan[];
  /** Start focused on the critical chain alone (useful for high-volume runs). */
  defaultCriticalOnly?: boolean;
  /** Optional initial selected span ID. */
  defaultSelectedId?: string | null;
  /** Fired when a span is inspected or cleared. */
  onSelect?: (spanId: string | null) => void;
  /** Optional action button in the inspection strip (for example `"Open slice"`). */
  onInspectAction?: (spanId: string) => void;
  inspectActionLabel?: string;
  /** Empty copy when there are no spans yet. */
  emptyMessage?: string;
  ariaLabel?: string;
  className?: string;
}

function findVerticalNeighbor(
  rowSpanIds: readonly string[][],
  currentRow: number,
  direction: -1 | 1,
  centerPct: number,
  byId: ReadonlyMap<string, PlacedCriticalSpan>
): string | null {
  for (let row = currentRow + direction; row >= 0 && row < rowSpanIds.length; row += direction) {
    const ids = rowSpanIds[row];
    if (!ids || ids.length === 0) continue;
    let bestId = ids[0]!;
    let bestDist = Infinity;
    for (const candidateId of ids) {
      const candidate = byId.get(candidateId);
      if (!candidate) continue;
      const dist = Math.abs(candidate.startPct + candidate.widthPct / 2 - centerPct);
      if (dist < bestDist) {
        bestDist = dist;
        bestId = candidateId;
      }
    }
    return bestId;
  }
  return null;
}

function resolveRovingId(layout: CriticalPathLayout, rovingId: string | null): string | null {
  if (rovingId && layout.placed.some(item => item.span.id === rovingId)) return rovingId;
  return layout.bottleneck?.span.id ?? layout.placed[0]?.span.id ?? null;
}

function criticalSummaryText(layout: CriticalPathLayout, locale: Locale): string {
  if (layout.remainingCriticalCount === 0) {
    return m.ui_controls_in_chain_all_done(
      { count: layout.criticalChain.length.toLocaleString(locale) },
      { locale }
    );
  }
  const bottleneck = layout.bottleneck;
  if (bottleneck && bottleneck.succs.length > 0) {
    const name = bottleneck.span.shortLabel ?? bottleneck.span.label;
    if (layout.remainingCriticalCount === 1)
      return m.ui_controls_remaining_step(
        { name, count: bottleneck.succs.length.toLocaleString(locale) },
        { locale }
      );
    return m.ui_controls_remaining_steps(
      {
        remainingCriticalCount: layout.remainingCriticalCount.toLocaleString(locale),
        name,
        count: bottleneck.succs.length.toLocaleString(locale),
      },
      { locale }
    );
  }
  return layout.remainingCriticalCount === 1
    ? m.ui_controls_1_left_on_critical_path({}, { locale })
    : m.ui_controls_left_on_critical_path(
        { remainingCriticalCount: layout.remainingCriticalCount.toLocaleString(locale) },
        { locale }
      );
}

function CriticalPathHeading({ title, accessory }: { title: string; accessory: ReactNode }) {
  return (
    <div className="flex shrink-0 items-center gap-1">
      {title ? (
        <h3 className="m-0 text-meta font-medium whitespace-nowrap text-muted-foreground">
          {title}
        </h3>
      ) : null}
      {accessory}
    </div>
  );
}

function CriticalOnlyToggle({
  criticalOnly,
  chainCount,
  totalCount,
  onToggle,
}: {
  criticalOnly: boolean;
  chainCount: number;
  totalCount: number;
  onToggle: () => void;
}) {
  const locale = useLocale();
  return (
    <button
      aria-pressed={criticalOnly}
      className={cn(
        "inline-flex h-5.5 shrink-0 items-center rounded-sm px-1.5 text-micro tabular-nums outline-none",
        "transition-colors duration-fast hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-ring",
        criticalOnly ? "bg-selected font-medium text-fg-strong" : "text-muted-foreground"
      )}
      data-slot="critical-path-filter"
      onClick={onToggle}
      type="button"
    >
      {criticalOnly
        ? m.ui_controls_critical_chain_of({ chainCount, totalCount }, { locale })
        : m.ui_controls_all({ totalCount }, { locale })}
    </button>
  );
}

/**
 * Full-width dependency critical-path lane plot ported from AffectUI `critical-path-clean.tsx`.
 * Uses inline lane dividers (no wasted side label column), non-crossing critical-chain curves,
 * on-demand neighbor dependency links on hover/select, and single-tab-stop keyboard navigation.
 */
export function CriticalPath({
  title: providedTitle,
  headerAccessory,
  lanes,
  spans,
  defaultCriticalOnly,
  defaultSelectedId = null,
  onSelect,
  onInspectAction,
  inspectActionLabel,
  emptyMessage: providedEmptyMessage,
  ariaLabel: providedAriaLabel,
  className,
}: CriticalPathProps) {
  const locale = useLocale();
  const title =
    providedTitle === undefined ? m.ui_controls_critical_path_2({}, { locale }) : providedTitle;
  const emptyMessage =
    providedEmptyMessage === undefined
      ? m.ui_controls_no_dependency_path_yet({}, { locale })
      : providedEmptyMessage;
  const ariaLabel =
    providedAriaLabel === undefined
      ? m.ui_controls_critical_path_2({}, { locale })
      : providedAriaLabel;
  const [criticalOnly, setCriticalOnly] = useState(() =>
    defaultCriticalOnly !== undefined ? defaultCriticalOnly : spans.length > 10
  );
  const [selectedId, setSelectedId] = useState<string | null>(defaultSelectedId);
  const [hoveredId, setHoveredId] = useState<string | null>(null);
  const [rovingId, setRovingId] = useState<string | null>(null);
  const barRefs = useRef(new Map<string, HTMLButtonElement>());

  const focusedSpanId = hoveredId ?? selectedId;
  const layout = computeCriticalPath(lanes, spans, criticalOnly, focusedSpanId);
  const placedById = new Map(layout.placed.map(item => [item.span.id, item]));
  const selectedItem = selectedId ? (placedById.get(selectedId) ?? null) : null;
  const activeRovingId = resolveRovingId(layout, rovingId);

  const selectSpan = (id: string | null) => {
    setSelectedId(id);
    onSelect?.(id);
  };

  const handleSpanKeyDown = (event: KeyboardEvent<HTMLButtonElement>, item: PlacedCriticalSpan) => {
    if (hasKeyModifier(event)) return;
    const rowIds = layout.rowSpanIds[item.row] ?? [];
    const idx = rowIds.indexOf(item.span.id);
    const center = item.startPct + item.widthPct / 2;
    let nextId: string | null = null;

    if (event.key === "ArrowLeft") nextId = rowIds[idx - 1] ?? null;
    else if (event.key === "ArrowRight") nextId = rowIds[idx + 1] ?? null;
    else if (event.key === "Home") nextId = rowIds[0] ?? null;
    else if (event.key === "End") nextId = rowIds[rowIds.length - 1] ?? null;
    else if (event.key === "ArrowUp") {
      nextId = findVerticalNeighbor(layout.rowSpanIds, item.row, -1, center, placedById);
    } else if (event.key === "ArrowDown") {
      nextId = findVerticalNeighbor(layout.rowSpanIds, item.row, 1, center, placedById);
    } else if (event.key === "Escape" && selectedId) {
      event.preventDefault();
      selectSpan(null);
      return;
    } else {
      return;
    }

    if (nextId) {
      event.preventDefault();
      setRovingId(nextId);
      barRefs.current.get(nextId)?.focus();
    }
  };

  if (spans.length === 0) {
    return (
      <section
        aria-label={ariaLabel}
        className={cn("flex min-w-0 flex-col gap-2", className)}
        data-slot="critical-path"
      >
        {title || headerAccessory ? (
          <CriticalPathHeading accessory={headerAccessory} title={title} />
        ) : null}
        <p className="m-0 text-small-body text-muted-foreground">{emptyMessage}</p>
      </section>
    );
  }

  const hasNonCritical = layout.totalCount > layout.criticalChain.length;
  const summaryText = criticalSummaryText(layout, locale);

  return (
    <section
      aria-label={ariaLabel}
      className={cn("@container/critical-path flex min-w-0 flex-col gap-2.5", className)}
      data-slot="critical-path"
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <CriticalPathHeading accessory={headerAccessory} title={title} />
          <span className="truncate text-xs text-subtle tabular-nums">{summaryText}</span>
        </div>

        {hasNonCritical ? (
          <CriticalOnlyToggle
            chainCount={layout.criticalChain.length}
            criticalOnly={criticalOnly}
            onToggle={() => setCriticalOnly(prev => !prev)}
            totalCount={layout.totalCount}
          />
        ) : null}
      </div>

      <div
        className="w-full min-w-0 overflow-hidden rounded-lg border border-line-soft bg-canvas-soft px-3 py-2"
        data-slot="critical-path-plot"
      >
        <div className="relative w-full" style={{ height: layout.totalHeightPx }}>
          {layout.laneBands.map((band, idx) => (
            <div
              className={cn(
                "pointer-events-none absolute inset-x-0 flex items-center px-0.5",
                idx > 0 && "border-t border-line-soft"
              )}
              key={band.lane.id}
              style={{ top: band.headerTopPx, height: CRITICAL_PATH_HEADER_H }}
            >
              <span className="text-xs font-medium text-subtle">{band.lane.label}</span>
            </div>
          ))}

          <svg
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 h-full w-full"
            preserveAspectRatio="none"
            viewBox={`0 0 ${CRITICAL_PATH_VIEW_W} ${layout.totalHeightPx}`}
          >
            {layout.edges.map(edge => (
              <path
                className={cn(
                  "fill-none transition-colors duration-fast",
                  edge.isCritical ? "stroke-fg-2" : "stroke-line-strong"
                )}
                d={edge.path}
                key={edge.id}
                strokeDasharray={edge.isCritical ? undefined : "3 3"}
                strokeWidth={edge.isCritical ? 1.5 : 1.15}
                vectorEffect="non-scaling-stroke"
              />
            ))}
          </svg>

          {layout.placed.map(item => (
            <CriticalSpanBar
              buttonRef={el => {
                if (el) barRefs.current.set(item.span.id, el);
                else barRefs.current.delete(item.span.id);
              }}
              item={item}
              key={item.span.id}
              onHoverChange={on => setHoveredId(on ? item.span.id : null)}
              onKeyDown={event => handleSpanKeyDown(event, item)}
              onSelect={() => {
                setRovingId(item.span.id);
                selectSpan(selectedId === item.span.id ? null : item.span.id);
              }}
              selected={selectedId === item.span.id}
              tabIndex={item.span.id === activeRovingId ? 0 : -1}
            />
          ))}
        </div>
      </div>

      {selectedItem ? (
        <CriticalSpanInspector
          allById={placedById}
          inspectActionLabel={inspectActionLabel}
          item={selectedItem}
          onClose={() => selectSpan(null)}
          onInspectAction={onInspectAction}
          onSelectSpan={id => {
            setRovingId(id);
            selectSpan(id);
          }}
        />
      ) : null}
    </section>
  );
}
