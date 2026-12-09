/**
 * Single lane row for `TimelineBlock`: responsive avatar + title column at 440 px and above,
 * collapsed idle stretches, plain/labeled span plates (labels render only when they fit
 * cleanly without cutting), edge-aligned marks, and neutral playhead.
 */
import { Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type {
  CatalogSpanTone,
  CatalogTimelineLane,
  CatalogTimelineMark,
  CatalogTimelineSpan,
} from "./catalog-types";
import {
  axisCssAt,
  axisCssBetween,
  BREAK_PX,
  formatAxisTime,
  formatBreakDuration,
  placeOnAxis,
  type TimelineAxisBreak,
  type TimelineAxisPoint,
} from "./timeline-axis";

const SPAN_CLASS: Record<CatalogSpanTone, string> = {
  done: "bg-surface-2 border border-line text-muted-foreground",
  running: "bg-viz-bar border border-line-strong text-fg-strong",
  waiting:
    "border border-dashed border-line-strong text-muted-foreground bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_4px,transparent_4px_8px)]",
  attention: "bg-attn-tint border border-attn text-attn",
  failed: "bg-destructive-tint border border-destructive text-destructive",
};

const MARK_DOT_CLASS: Record<NonNullable<CatalogTimelineMark["kind"]>, string> = {
  event: "bg-subtle",
  handoff: "bg-subtle",
  attention: "bg-attn",
  failed: "bg-destructive",
};

/**
 * Estimates whether a span's label fits cleanly inside its bar at a 440 px panel width
 * without clipping. When it does not fit, the span renders as a plain plate and its text
 * lives in the hover/focus/click popover.
 */
function labelFitsSpan(label: string | undefined, a: TimelineAxisPoint, b: TimelineAxisPoint): boolean {
  if (!label) return false;
  const visibleFrac = Math.max(0, b.frac - a.frac);
  const conservativeTrackPx = 225;
  const estimatedBarPx = visibleFrac * conservativeTrackPx;
  const neededPx = label.length * 7.2 + 16;
  return estimatedBarPx >= neededPx;
}

export interface TimelineInspection {
  id: string;
  laneTitle: string;
  label: string;
  detail: string;
}

export interface TimelineLaneRowProps {
  lane: CatalogTimelineLane;
  spans: readonly CatalogTimelineSpan[];
  marks: readonly CatalogTimelineMark[];
  breaks: readonly TimelineAxisBreak[];
  fromMs: number;
  toMs: number;
  cursorMs: number;
  playheadPoint: TimelineAxisPoint;
  inspectedId?: string | null;
  onInspect?: (item: TimelineInspection) => void;
}

export function TimelineLaneRow({
  lane,
  spans,
  marks,
  breaks,
  fromMs,
  toMs,
  cursorMs,
  playheadPoint,
  inspectedId = null,
  onInspect,
}: TimelineLaneRowProps) {
  return (
    <li className="grid min-h-10 grid-cols-[40px_minmax(0,1fr)] items-center gap-2.5 py-0.5 @min-[22rem]/timeline:grid-cols-[118px_minmax(0,1fr)]">
      <div className="flex min-w-0 items-center gap-2">
        <Tooltip>
          <TooltipTrigger render={<span className="shrink-0" tabIndex={0} />}>
            <AgentAvatar
              appearance={{ avatar: "generated", seed: lane.title }}
              label={lane.title}
              quietIdle
              size={22}
              still
            />
          </TooltipTrigger>
          <TooltipContent>
            {lane.subtitle ? `${lane.title} · ${lane.subtitle}` : lane.title}
          </TooltipContent>
        </Tooltip>
        <div className="hidden min-w-0 flex-1 flex-col @min-[22rem]/timeline:flex">
          <span className="truncate text-meta font-medium text-fg" title={lane.title}>
            {lane.title}
          </span>
          {lane.subtitle ? (
            <span className="truncate text-micro text-subtle">{lane.subtitle}</span>
          ) : null}
        </div>
      </div>

      <div className="relative h-8 rounded-sm bg-canvas-soft">
        <span className="sr-only">
          {lane.title}: {spans.length} spans, {marks.length} marks
        </span>

        {breaks.map(gap => {
          const startPt = placeOnAxis(gap.start, fromMs, toMs, breaks);
          return (
            <Tooltip key={`${lane.id}-gap-${gap.start}`}>
              <TooltipTrigger
                render={
                  <span
                    className="absolute inset-y-0 z-10 flex items-center justify-center border-x border-dashed border-line-strong bg-sunken text-micro text-faint"
                    style={{
                      left: axisCssAt(startPt, breaks.length),
                      width: BREAK_PX,
                    }}
                    tabIndex={0}
                  />
                }
              >
                //
              </TooltipTrigger>
              <TooltipContent>
                Collapsed gap: {formatBreakDuration(gap.end - gap.start)}
              </TooltipContent>
            </Tooltip>
          );
        })}

        {spans.map(span => {
          const sFrom = Date.parse(span.from);
          const sTo = Math.min(Date.parse(span.to), cursorMs);
          if (sFrom > cursorMs || sTo <= sFrom) return null;
          const a = placeOnAxis(sFrom, fromMs, toMs, breaks);
          const b = placeOnAxis(sTo, fromMs, toMs, breaks);
          const showLabel = labelFitsSpan(span.label, a, b);
          const title = span.label ?? span.tone;
          const detail =
            span.note ?? `${title} (${formatAxisTime(sFrom)} to ${formatAxisTime(sTo)})`;
          const isSelected = inspectedId === span.id;

          return (
            <Tooltip key={span.id}>
              <TooltipTrigger
                render={
                  <button
                    aria-label={`${lane.title}: ${title}`}
                    aria-pressed={isSelected}
                    className={cn(
                      "absolute top-1 bottom-2.5 flex items-center overflow-hidden rounded-xs px-1.5 text-micro font-medium outline-none focus-visible:shadow-focus-ring",
                      SPAN_CLASS[span.tone],
                      isSelected && "ring-1 ring-line-focus"
                    )}
                    onClick={() =>
                      onInspect?.({
                        id: span.id,
                        laneTitle: lane.title,
                        label: title,
                        detail: `${detail} · ${formatAxisTime(sFrom)} to ${formatAxisTime(sTo)}`,
                      })
                    }
                    style={{
                      left: axisCssAt(a, breaks.length),
                      width: axisCssBetween(a, b, breaks.length),
                    }}
                    type="button"
                  />
                }
              >
                {showLabel ? <span className="whitespace-nowrap">{span.label}</span> : null}
              </TooltipTrigger>
              <TooltipContent>
                {title}: {detail}
              </TooltipContent>
            </Tooltip>
          );
        })}

        {marks.map(mark => {
          const atMs = Date.parse(mark.at);
          if (atMs > cursorMs) return null;
          const pt = placeOnAxis(atMs, fromMs, toMs, breaks);
          const isSelected = inspectedId === mark.id;

          return (
            <Tooltip key={mark.id}>
              <TooltipTrigger
                render={
                  <button
                    aria-label={mark.label}
                    aria-pressed={isSelected}
                    className="absolute bottom-0 z-20 -translate-x-1/2 translate-y-1/2 rounded-pill p-1 outline-none focus-visible:shadow-focus-ring"
                    onClick={() =>
                      onInspect?.({
                        id: mark.id,
                        laneTitle: lane.title,
                        label: mark.label,
                        detail: `Logged at ${formatAxisTime(atMs)}`,
                      })
                    }
                    style={{ left: axisCssAt(pt, breaks.length) }}
                    type="button"
                  />
                }
              >
                <span
                  className={cn(
                    "block size-2 rounded-pill ring-2 ring-canvas",
                    MARK_DOT_CLASS[mark.kind ?? "event"],
                    isSelected && "scale-125"
                  )}
                />
              </TooltipTrigger>
              <TooltipContent>
                {mark.label} · {formatAxisTime(atMs)}
              </TooltipContent>
            </Tooltip>
          );
        })}

        <span
          aria-hidden="true"
          className="pointer-events-none absolute -inset-y-0.5 z-20 w-px bg-fg-strong"
          style={{ left: axisCssAt(playheadPoint, breaks.length) }}
        />
      </div>
    </li>
  );
}
