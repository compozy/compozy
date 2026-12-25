"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import { useState, type ReactNode } from "react";

import { cn } from "../../lib/utils";
import {
  CHECKS_GRID_CLASS,
  findSlowestPassedId,
  formatCheckTime,
  hasCheckDetail,
  hasCheckTiming,
  resolveCheckScaleMs,
  type CheckTrackItem,
} from "./checks-track-model";
import { CheckTrackRow } from "./checks-track-parts";
import { useRovingRows } from "./hooks/use-roving-rows";

export type { CheckTrackItem, CheckTrackStatus } from "./checks-track-model";

export interface ChecksTrackProps {
  /** Optional sentence-case heading above the track. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  summary?: string;
  items: readonly CheckTrackItem[];
  /** Optional explicit axis end in ms; defaults to max item end rounded cleanly. */
  totalDurationMs?: number;
  defaultExpandedId?: string | null;
  emptyMessage?: string;
  className?: string;
}

/**
 * Time-axis check run track ported from AffectUI `trace-waterfall-clean.tsx` and
 * `decision-pipeline-clean.tsx`. Calm >= 40 px rows, un-truncated times, single destructive
 * glyph on failures, and an inline detail card. Read-only: rows only expand and collapse.
 * Checks without any timing (product journeys, review bots) drop the time axis and wrap labels.
 */
export function ChecksTrack({
  title: providedTitle,
  headerAccessory,
  summary,
  items,
  totalDurationMs,
  defaultExpandedId = null,
  emptyMessage: providedEmptyMessage,
  className,
}: ChecksTrackProps) {
  const locale = useLocale();
  const title =
    providedTitle === undefined ? m.ui_controls_automated_checks({}, { locale }) : providedTitle;
  const emptyMessage =
    providedEmptyMessage === undefined
      ? m.ui_controls_no_checks_reported_yet({}, { locale })
      : providedEmptyMessage;
  const [expandedId, setExpandedId] = useState<string | null>(defaultExpandedId);
  const roving = useRovingRows({
    count: items.length,
    onEscape: () => {
      if (!expandedId) return false;
      setExpandedId(null);
      return true;
    },
  });

  const timed = hasCheckTiming(items);
  const scaleMs = resolveCheckScaleMs(items, totalDurationMs);
  const slowestId = findSlowestPassedId(items);

  return (
    <section
      aria-label={title || m.ui_controls_automated_checks({}, { locale })}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="checks-track"
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          {headerAccessory}
        </div>
        {summary ? <span className="text-xs text-subtle tabular-nums">{summary}</span> : null}
      </div>

      {items.length === 0 ? (
        <p className="m-0 text-small-body text-muted-foreground">{emptyMessage}</p>
      ) : (
        <div className="flex flex-col overflow-hidden rounded-lg border border-line bg-canvas">
          {timed ? (
            <div
              aria-hidden="true"
              className={cn(
                "grid items-center gap-2.5 border-b border-line-soft bg-canvas-soft px-3 py-2 text-xs text-subtle tabular-nums",
                CHECKS_GRID_CLASS
              )}
            >
              <span>{m.ui_controls_check({}, { locale })}</span>
              <div className="flex items-center justify-between">
                <span>0s</span>
                <span>{formatCheckTime(scaleMs / 2, locale)}</span>
                <span>{formatCheckTime(scaleMs, locale)}</span>
              </div>
              <span className="text-right">{m.ui_controls_time({}, { locale })}</span>
            </div>
          ) : null}

          <ol
            className="m-0 flex list-none flex-col divide-y divide-line-soft p-0"
            data-slot="checks-track-list"
          >
            {items.map((item, idx) => {
              const expanded = hasCheckDetail(item) && expandedId === item.id;
              return (
                <CheckTrackRow
                  expanded={expanded}
                  isSlowest={item.id === slowestId}
                  item={item}
                  key={item.id}
                  onKeyDown={event => roving.handleKeyDown(event, idx)}
                  onToggle={() => {
                    roving.setActiveIndex(idx);
                    if (hasCheckDetail(item)) setExpandedId(expanded ? null : item.id);
                  }}
                  rowRef={roving.registerRow(idx)}
                  scaleMs={scaleMs}
                  tabIndex={roving.tabIndexFor(idx)}
                  timed={timed}
                />
              );
            })}
          </ol>
        </div>
      )}
    </section>
  );
}
