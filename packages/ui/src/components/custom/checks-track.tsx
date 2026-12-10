"use client";

import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";

import { Check, ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import { Disclosure } from "./disclosure";
import { StateGlyph } from "./state-glyph";

export type CheckTrackStatus = "passed" | "running" | "pending" | "failed" | "skipped";

export interface CheckTrackItem {
  id: string;
  label: string;
  status: CheckTrackStatus;
  /** Offset from CI run start in ms (used to draw the time-axis waterfall bar). */
  startMs?: number;
  /** Elapsed or completed duration in ms. */
  durationMs?: number;
  duration?: string;
  detail?: string;
  /** Optional read-only status line describing autonomous repair progress. */
  repairNote?: string;
  excerpt?: string;
}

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

const STATUS_WORD: Record<CheckTrackStatus, string> = {
  passed: "Passed",
  running: "Running",
  pending: "Queued",
  failed: "Failed",
  skipped: "Skipped",
};

function formatAxisTime(ms: number): string {
  const sec = Math.max(0, Math.round(ms / 1000));
  if (sec < 60) return `${sec}s`;
  const mins = Math.floor(sec / 60);
  const rem = sec % 60;
  return rem > 0 ? `${mins}m ${rem}s` : `${mins}m`;
}

function resolveScaleMs(items: readonly CheckTrackItem[], explicit?: number): number {
  if (explicit && explicit > 0) return explicit;
  let maxEnd = 0;
  for (const item of items) {
    const end =
      (item.startMs ?? 0) + (item.durationMs ?? (item.status === "pending" ? 20_000 : 30_000));
    if (end > maxEnd) maxEnd = end;
  }
  const rounded = Math.ceil(maxEnd / 30_000) * 30_000;
  return Math.max(60_000, rounded);
}

function CheckStatusMark({ status }: { status: CheckTrackStatus }) {
  if (status === "passed") {
    return (
      <span className="grid size-4 shrink-0 place-items-center rounded-pill border border-line-strong bg-surface-2 text-fg-2">
        <Check className="size-2.5 stroke-[2.5]" />
      </span>
    );
  }
  if (status === "running") {
    return (
      <span className="grid size-4 shrink-0 place-items-center rounded-pill border border-fg-2 bg-canvas">
        <StateGlyph size="sm" state="running" />
      </span>
    );
  }
  if (status === "failed") {
    return (
      <span className="grid size-4 shrink-0 place-items-center rounded-pill border border-line-strong bg-canvas">
        <StateGlyph size="sm" state="failed" still />
      </span>
    );
  }
  return (
    <span className="grid size-4 shrink-0 place-items-center rounded-pill bg-canvas">
      <span className="size-2 rounded-pill border border-dashed border-line-strong bg-canvas" />
    </span>
  );
}

function CheckWaterfallBar({
  item,
  scaleMs,
  isSlowest,
}: {
  item: CheckTrackItem;
  scaleMs: number;
  isSlowest: boolean;
}) {
  const startMs = item.startMs ?? 0;
  const rawDuration =
    item.durationMs ?? (item.status === "pending" ? scaleMs * 0.14 : scaleMs * 0.2);
  const leftPct = Math.max(0, Math.min(92, (startMs / scaleMs) * 100));
  const widthPct = Math.max(6, Math.min(100 - leftPct, (rawDuration / scaleMs) * 100));

  return (
    <div
      aria-hidden="true"
      className="relative h-4 w-full overflow-hidden rounded-xs bg-canvas-soft"
      data-slot="checks-track-bar-rail"
    >
      <span className="pointer-events-none absolute inset-y-0 left-1/2 w-px bg-line-soft" />
      {item.status === "pending" || item.status === "skipped" ? (
        <span
          className="absolute top-1/2 h-2.5 -translate-y-1/2 rounded-xs border border-dashed border-line-strong bg-canvas"
          style={{ left: `${leftPct}%`, width: `${widthPct}%` }}
        />
      ) : (
        <span
          className={cn(
            "absolute top-1/2 flex h-2.5 -translate-y-1/2 items-center justify-end overflow-hidden rounded-xs border",
            item.status === "running"
              ? "border-fg-2 bg-viz-bar"
              : item.status === "failed"
                ? "border-line-strong bg-surface-2"
                : isSlowest
                  ? "border-line-strong bg-viz-bar/75"
                  : "border-line bg-surface-2"
          )}
          style={{ left: `${leftPct}%`, width: `${widthPct}%` }}
        >
          {item.status === "running" ? (
            <span className="h-full w-1 shrink-0 animate-pulse bg-fg-strong motion-reduce:animate-none" />
          ) : null}
        </span>
      )}
    </div>
  );
}

/**
 * Time-axis CI check run track ported from AffectUI `trace-waterfall-clean.tsx` and
 * `decision-pipeline-clean.tsx`. Calm >= 40 px rows, un-truncated times, single destructive
 * glyph on failures, and inline failure detail card.
 */
export function ChecksTrack({
  title = "Automated checks",
  headerAccessory,
  summary,
  items,
  totalDurationMs,
  defaultExpandedId = null,
  emptyMessage = "No checks reported yet.",
  className,
}: ChecksTrackProps) {
  const [expandedId, setExpandedId] = useState<string | null>(defaultExpandedId);
  const [rovingIdx, setRovingIdx] = useState(0);
  const rowRefs = useRef<(HTMLButtonElement | null)[]>([]);

  const scaleMs = resolveScaleMs(items, totalDurationMs);
  let slowestId: string | null = null;
  let slowestMs = 0;
  for (const item of items) {
    if (item.status === "passed" && (item.durationMs ?? 0) > slowestMs) {
      slowestMs = item.durationMs ?? 0;
      slowestId = item.id;
    }
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLButtonElement>, idx: number) => {
    if (event.key === "Escape" && expandedId) {
      event.preventDefault();
      setExpandedId(null);
      return;
    }
    const move: Record<string, number> = {
      ArrowDown: idx + 1,
      ArrowUp: idx - 1,
      Home: 0,
      End: items.length - 1,
    };
    const next = move[event.key];
    if (next === undefined || items.length === 0) return;
    event.preventDefault();
    const clamped = Math.max(0, Math.min(items.length - 1, next));
    setRovingIdx(clamped);
    rowRefs.current[clamped]?.focus();
  };

  return (
    <section
      aria-label={title || "Automated checks"}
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
          <div
            aria-hidden="true"
            className="grid grid-cols-[minmax(122px,44%)_minmax(0,1fr)_58px] items-center gap-2.5 border-b border-line-soft bg-canvas-soft px-3 py-2 text-xs text-subtle tabular-nums"
          >
            <span>Check</span>
            <div className="flex items-center justify-between">
              <span>0s</span>
              <span>{formatAxisTime(scaleMs / 2)}</span>
              <span>{formatAxisTime(scaleMs)}</span>
            </div>
            <span className="text-right">Time</span>
          </div>

          <ol
            className="m-0 flex list-none flex-col divide-y divide-line-soft p-0"
            data-slot="checks-track-list"
          >
            {items.map((item, idx) => {
              const hasDetail = Boolean(item.detail || item.repairNote || item.excerpt);
              const isExpanded = hasDetail && expandedId === item.id;
              const timeLabel =
                item.duration ??
                (item.durationMs !== undefined
                  ? formatAxisTime(item.durationMs)
                  : STATUS_WORD[item.status]);

              return (
                <li className="flex flex-col" key={item.id}>
                  <button
                    aria-expanded={hasDetail ? isExpanded : undefined}
                    className={cn(
                      "grid min-h-10 w-full grid-cols-[minmax(122px,44%)_minmax(0,1fr)_58px] items-center gap-2.5 px-3 py-2 text-left outline-none",
                      "transition-colors duration-fast focus-visible:shadow-focus-ring",
                      hasDetail && "hover:bg-surface-2",
                      isExpanded && "bg-selected"
                    )}
                    data-check-id={item.id}
                    data-status={item.status}
                    onClick={() => {
                      setRovingIdx(idx);
                      if (hasDetail) setExpandedId(isExpanded ? null : item.id);
                    }}
                    onKeyDown={event => handleKeyDown(event, idx)}
                    ref={el => {
                      rowRefs.current[idx] = el;
                    }}
                    tabIndex={idx === Math.min(rovingIdx, items.length - 1) ? 0 : -1}
                    type="button"
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <CheckStatusMark status={item.status} />
                      <span
                        className={cn(
                          "min-w-0 truncate text-meta",
                          item.status === "failed" || item.status === "running"
                            ? "font-medium text-fg-strong"
                            : item.status === "pending" || item.status === "skipped"
                              ? "text-muted-foreground"
                              : "text-fg"
                        )}
                        title={item.label}
                      >
                        {item.label}
                      </span>
                      {hasDetail ? (
                        <ChevronRight
                          aria-hidden="true"
                          className={cn(
                            "size-3 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none",
                            isExpanded && "rotate-90"
                          )}
                        />
                      ) : null}
                    </span>

                    <CheckWaterfallBar
                      isSlowest={item.id === slowestId}
                      item={item}
                      scaleMs={scaleMs}
                    />

                    <span
                      className={cn(
                        "shrink-0 whitespace-nowrap text-right text-xs tabular-nums",
                        item.status === "running" ? "font-medium text-fg" : "text-subtle"
                      )}
                    >
                      {timeLabel}
                    </span>
                  </button>

                  {isExpanded ? (
                    <div
                      className="flex flex-col gap-3 border-t border-line-soft bg-canvas-soft p-3.5 text-small-body"
                      data-slot="checks-track-detail"
                    >
                      {item.detail ? (
                        <p className="m-0 leading-relaxed text-fg">{item.detail}</p>
                      ) : null}
                      {item.repairNote ? (
                        <div className="flex items-center gap-2 text-xs text-fg-2">
                          <StateGlyph aria-hidden="true" size="sm" state="running" />
                          <span>{item.repairNote}</span>
                        </div>
                      ) : null}
                      {item.excerpt ? (
                        <Disclosure label="Technical details" size="sm" variant="inline">
                          <pre className="m-0 overflow-x-auto rounded-md border border-line bg-canvas px-3 py-2 font-mono text-xs leading-relaxed whitespace-pre-wrap text-fg">
                            {item.excerpt}
                          </pre>
                        </Disclosure>
                      ) : null}
                    </div>
                  ) : null}
                </li>
              );
            })}
          </ol>
        </div>
      )}
    </section>
  );
}
