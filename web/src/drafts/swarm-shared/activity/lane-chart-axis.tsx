/**
 * Shared time axis for `ActivityLaneChart`: the header with offset ticks, collapsed-break chips,
 * and the playhead tag, plus the track background with guides, break bands, the future veil,
 * mention curves, and the playhead line.
 */
import type { RefObject } from "react";

import { Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import {
  BREAK_PX,
  axisLabelBox,
  boxesOverlap,
  formatAxisOffset,
  formatSpanDuration,
  type AxisScale,
} from "./activity-axis";
import type { MentionCurveModel } from "./activity-model";
import { MentionCurvesOverlay } from "./lane-chart-parts";

type LabelBox = ReturnType<typeof axisLabelBox>;
type PlayheadAlign = "left" | "center" | "right";

export interface LanePlayhead {
  left: string | number;
  frac: number;
  tag: string;
  showLiveDot: boolean;
}

function playheadAlign(frac: number): PlayheadAlign {
  if (frac > 0.88) return "right";
  if (frac < 0.08) return "left";
  return "center";
}

const PLAYHEAD_TRANSLATE: Record<PlayheadAlign, string> = {
  right: "-translate-x-full",
  left: "translate-x-0",
  center: "-translate-x-1/2",
};

function collidingLabelBoxes(
  scale: AxisScale,
  trackWidth: number,
  playheadMs: number,
  playhead: LanePlayhead,
  visibleBreakChips: ReadonlySet<number>
): { cursorBox: LabelBox; breakBoxes: LabelBox[] } {
  const cursorBox = axisLabelBox(
    scale.xPx(playheadMs, trackWidth),
    playhead.tag,
    playheadAlign(playhead.frac),
    playhead.showLiveDot ? 16 : 10
  );
  const breakBoxes = scale.breaks.flatMap(item =>
    visibleBreakChips.has(item.start)
      ? [
          axisLabelBox(
            scale.xPx(item.start, trackWidth),
            `+${formatSpanDuration(item.end - item.start)}`,
            "left",
            10
          ),
        ]
      : []
  );
  return { cursorBox, breakBoxes };
}

function AxisBreakChip({ scale, start, end }: { scale: AxisScale; start: number; end: number }) {
  const collapsedText = formatSpanDuration(end - start);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <span
            className="absolute top-1/2 z-10 inline-flex h-4.5 -translate-y-1/2 items-center rounded-xxs border border-dashed border-line-strong bg-surface-2 px-1 text-micro text-muted-foreground whitespace-nowrap tabular-nums"
            data-testid="lane-axis-break-chip"
            style={{ left: scale.left(start) }}
          />
        }
      >
        +{collapsedText}
      </TooltipTrigger>
      <TooltipContent side="top">{collapsedText} idle stretch collapsed</TooltipContent>
    </Tooltip>
  );
}

function PlayheadTag({ playhead }: { playhead: LanePlayhead }) {
  return (
    <span
      className={cn(
        "pointer-events-none absolute top-1/2 z-20 inline-flex h-4.5 -translate-y-1/2 items-center gap-1 rounded-xxs bg-primary px-1.5 text-micro font-medium whitespace-nowrap text-primary-foreground tabular-nums",
        PLAYHEAD_TRANSLATE[playheadAlign(playhead.frac)]
      )}
      data-testid="lane-playhead-label"
      style={{ left: playhead.left }}
    >
      {playhead.showLiveDot ? (
        <span
          aria-hidden="true"
          className="size-1.5 rounded-pill bg-primary-foreground"
          data-testid="lane-live-now-dot"
        />
      ) : null}
      {playhead.tag}
    </span>
  );
}

export function LaneAxisHeader({
  ticks,
  scale,
  trackWidth,
  toMs,
  playheadMs,
  playhead,
  visibleBreakChips,
}: {
  ticks: readonly number[];
  scale: AxisScale;
  trackWidth: number;
  toMs: number;
  playheadMs: number;
  playhead: LanePlayhead;
  visibleBreakChips: ReadonlySet<number>;
}) {
  const { cursorBox, breakBoxes } = collidingLabelBoxes(
    scale,
    trackWidth,
    playheadMs,
    playhead,
    visibleBreakChips
  );
  return (
    <div className="grid h-7 shrink-0 grid-cols-[44px_minmax(0,1fr)] items-center border-b border-line bg-canvas @min-[480px]/activity:grid-cols-[156px_minmax(0,1fr)]">
      <div className="flex items-center px-2.5 text-micro text-subtle">
        <span className="sr-only @min-[480px]/activity:not-sr-only">Member</span>
      </div>
      <div className="relative h-full overflow-hidden">
        {ticks.map((tick, index) => {
          const label = formatAxisOffset(tick, toMs);
          const tickBox = axisLabelBox(
            scale.xPx(tick, trackWidth),
            label,
            index === 0 ? "left" : "center",
            4
          );
          const collides =
            boxesOverlap(tickBox, cursorBox, 3) ||
            breakBoxes.some(box => boxesOverlap(tickBox, box, 4));
          if (collides) return null;
          return (
            <span
              className={cn(
                "absolute top-1/2 -translate-y-1/2 text-micro text-subtle whitespace-nowrap tabular-nums",
                index === 0 ? "translate-x-0 pl-1" : "-translate-x-1/2"
              )}
              key={tick}
              style={{ left: scale.left(tick) }}
            >
              {label}
            </span>
          );
        })}

        {scale.breaks.map(item =>
          visibleBreakChips.has(item.start) ? (
            <AxisBreakChip
              end={item.end}
              key={`brk-chip-${item.start}`}
              scale={scale}
              start={item.start}
            />
          ) : null
        )}

        <PlayheadTag playhead={playhead} />
      </div>
    </div>
  );
}

export function LaneTrackBackground({
  trackBoxRef,
  ticks,
  scale,
  curves,
  highlightedLaneId,
  playheadMs,
  playhead,
  live,
  rowCount,
  rowHeight,
  trackWidth,
}: {
  trackBoxRef: RefObject<HTMLDivElement | null>;
  ticks: readonly number[];
  scale: AxisScale;
  curves: readonly MentionCurveModel[];
  highlightedLaneId: string | null;
  playheadMs: number;
  playhead: LanePlayhead;
  live: boolean;
  rowCount: number;
  rowHeight: number;
  trackWidth: number;
}) {
  return (
    <div className="pointer-events-none absolute inset-0 grid grid-cols-[44px_minmax(0,1fr)] @min-[480px]/activity:grid-cols-[156px_minmax(0,1fr)]">
      <span aria-hidden="true" className="border-r border-line-soft" />
      <div className="relative h-full overflow-hidden" ref={trackBoxRef}>
        {ticks.map(tick => (
          <span
            aria-hidden="true"
            className="absolute inset-y-0 w-px border-l border-dashed border-line-soft"
            key={`guide-${tick}`}
            style={{ left: scale.left(tick) }}
          />
        ))}

        {scale.breaks.map(item => (
          <span
            aria-hidden="true"
            className="absolute inset-y-0 z-10 border-x border-dashed border-line-strong bg-sunken/80"
            data-testid="lane-axis-break-band"
            key={`brk-band-${item.start}`}
            style={{ left: scale.left(item.start), width: BREAK_PX }}
          />
        ))}

        {live ? null : (
          <span
            aria-hidden="true"
            className="absolute inset-y-0 right-0 bg-sunken/45"
            style={{ left: playhead.left }}
          />
        )}

        <MentionCurvesOverlay
          clipAtPlayhead={!live}
          curves={curves}
          highlightedLaneId={highlightedLaneId}
          playheadMs={playheadMs}
          rowCount={rowCount}
          rowHeight={rowHeight}
          scale={scale}
          trackWidth={trackWidth}
        />

        <span
          aria-hidden="true"
          className={cn(
            "absolute inset-y-0 z-20 w-px bg-fg-2",
            playhead.frac > 0.99 && "-translate-x-full"
          )}
          data-testid="lane-playhead-line"
          style={{ left: playhead.left }}
        />
      </div>
    </div>
  );
}
