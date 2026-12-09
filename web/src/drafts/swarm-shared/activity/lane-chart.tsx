/**
 * Signature Activity lane chart (S10).
 * Ports anatomy from AffectUI `agent-lanes-clean.tsx`, hatch/legend/sr-only summaries from
 * Worqio `modules/clock-lanes.tsx`, idle-stretch axis breaks from `modules/span-waterfall-axis.ts`,
 * and single-tab-stop keyboard grid navigation from AffectUI `critical-path-clean.tsx`.
 * Fits container width with zero horizontal scroll and fills available panel height cleanly
 * across compact (693 px) and tall (900 / 1050 px) viewports.
 */
import { useRef, useState } from "react";

import { Tooltip, TooltipContent, TooltipTrigger, cn, type StateGlyphState } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import type { SwarmLaneSpan, SwarmMember } from "../model";
import {
  BREAK_PX,
  axisLabelBox,
  boxesOverlap,
  durationTicks,
  formatAxisOffset,
  formatSpanDuration,
  labeledBreaks,
  thinTicks,
  type AxisScale,
} from "./activity-axis";
import { LANE_ROW_HEIGHT, type LaneRowModel, type MentionCurveModel } from "./activity-model";
import { useElementSize } from "./hooks/use-element-width";
import { useLaneGridKeyboard } from "./hooks/use-lane-grid-keyboard";
import { LaneBlockPopover, NEEDS_YOU_FLAG_WIDTH_PX } from "./lane-block-popover";
import { LaneLegend, LaneMilestoneTicks, MentionCurvesOverlay } from "./lane-chart-parts";
import { LaneRetiredRow } from "./lane-retired-row";

export interface LaneChartProps {
  rows: readonly LaneRowModel[];
  curves: readonly MentionCurveModel[];
  scale: AxisScale;
  fromMs: number;
  toMs: number;
  playheadMs: number;
  retiredMembers: readonly SwarmMember[];
  retiredPreviewSpans?: readonly SwarmLaneSpan[];
  /** `"live"` animates running spans; `"still"` freezes animation and renders static running marks. */
  motionMode: "live" | "still";
  clockState: "live" | "replay" | "paused";
}

function memberAvatarState(row: LaneRowModel): StateGlyphState | undefined {
  if (row.currentTone === "needs_you") return "attention";
  if (row.currentTone === "failed") return "failed";
  if (row.currentTone === "working") return "running";
  if (row.currentTone === "waiting") return "delegated";
  return undefined;
}

export function LaneChart({
  rows,
  curves,
  scale,
  fromMs,
  toMs,
  playheadMs,
  retiredMembers,
  retiredPreviewSpans = [],
  motionMode,
  clockState,
}: LaneChartProps) {
  const trackBoxRef = useRef<HTMLDivElement>(null);
  const trackBox = useElementSize(trackBoxRef, {
    width: 320,
    height: Math.max(LANE_ROW_HEIGHT, rows.length * LANE_ROW_HEIGHT),
  });
  const [highlightedLaneId, setHighlightedLaneId] = useState<string | null>(null);
  const grid = useLaneGridKeyboard(rows);

  const trackWidth = trackBox.width;
  const rowHeight = rows.length > 0 ? trackBox.height / rows.length : LANE_ROW_HEIGHT;
  const ticks = thinTicks(durationTicks([fromMs, toMs], scale.breaks, 5), scale);
  const visibleBreakChips = labeledBreaks(scale, trackWidth);
  const playheadLeft = scale.left(playheadMs);
  const playheadFrac = scale.frac(playheadMs);
  const playheadTag =
    clockState === "live"
      ? "now"
      : playheadMs <= fromMs + 1
        ? "start"
        : formatAxisOffset(playheadMs, toMs);
  const playheadAlign: "left" | "center" | "right" =
    playheadFrac > 0.88 ? "right" : playheadFrac < 0.08 ? "left" : "center";
  const showLiveNowDot = clockState === "live" && motionMode === "live";
  const cursorBox = axisLabelBox(
    scale.xPx(playheadMs, trackWidth),
    playheadTag,
    playheadAlign,
    showLiveNowDot ? 16 : 10
  );
  const breakBoxes: { minX: number; maxX: number }[] = [];
  for (const item of scale.breaks) {
    if (!visibleBreakChips.has(item.start)) continue;
    breakBoxes.push(
      axisLabelBox(
        scale.xPx(item.start, trackWidth),
        `+${formatSpanDuration(item.end - item.start)}`,
        "left",
        10
      )
    );
  }

  const isLaneRelated = (laneId: string): boolean => {
    if (highlightedLaneId === null) return true;
    if (highlightedLaneId === laneId) return true;
    return curves.some(
      curve =>
        (curve.fromLaneId === highlightedLaneId && curve.toLaneId === laneId) ||
        (curve.toLaneId === highlightedLaneId && curve.fromLaneId === laneId)
    );
  };

  return (
    <figure
      aria-label="Member activity lanes over time"
      className="@container/activity m-0 flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas"
      data-slot="swarm-lane-chart"
    >
      {/* Shared time axis header */}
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

          {scale.breaks.map(item => {
            if (!visibleBreakChips.has(item.start)) return null;
            const collapsedText = formatSpanDuration(item.end - item.start);
            return (
              <Tooltip key={`brk-chip-${item.start}`}>
                <TooltipTrigger
                  render={
                    <span
                      className="absolute top-1/2 z-10 inline-flex h-4.5 -translate-y-1/2 items-center rounded-xxs border border-dashed border-line-strong bg-surface-2 px-1 text-micro text-muted-foreground whitespace-nowrap tabular-nums"
                      data-testid="lane-axis-break-chip"
                      style={{ left: scale.left(item.start) }}
                    />
                  }
                >
                  +{collapsedText}
                </TooltipTrigger>
                <TooltipContent side="top">
                  {collapsedText} idle stretch collapsed
                </TooltipContent>
              </Tooltip>
            );
          })}

          <span
            className={cn(
              "pointer-events-none absolute top-1/2 z-20 inline-flex h-4.5 -translate-y-1/2 items-center gap-1 rounded-xxs bg-primary px-1.5 text-micro font-medium whitespace-nowrap text-primary-foreground tabular-nums",
              playheadFrac > 0.88
                ? "-translate-x-full"
                : playheadFrac < 0.08
                  ? "translate-x-0"
                  : "-translate-x-1/2"
            )}
            data-testid="lane-playhead-label"
            style={{ left: playheadLeft }}
          >
            {showLiveNowDot ? (
              <span
                aria-hidden="true"
                className="size-1.5 rounded-pill bg-primary-foreground"
                data-testid="lane-live-now-dot"
              />
            ) : null}
            {playheadTag}
          </span>
        </div>
      </div>

      {/* Scrollable lanes grid filling available panel height (never scrolls sideways) */}
      <div className="flex min-h-0 flex-1 flex-col overflow-x-hidden overflow-y-auto">
        <div className="flex min-h-full flex-col">
          <div className="relative flex flex-1 flex-col">
            {/* Background guides, collapsed break bands, future veil, curves, and playhead */}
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

                {clockState !== "live" ? (
                  <span
                    aria-hidden="true"
                    className="absolute inset-y-0 right-0 bg-sunken/45"
                    style={{ left: playheadLeft }}
                  />
                ) : null}

                <MentionCurvesOverlay
                  clipAtPlayhead={clockState !== "live"}
                  curves={curves}
                  highlightedLaneId={highlightedLaneId}
                  playheadMs={playheadMs}
                  rowCount={rows.length}
                  rowHeight={rowHeight}
                  scale={scale}
                  trackWidth={trackWidth}
                />

                <span
                  aria-hidden="true"
                  className={cn(
                    "absolute inset-y-0 z-20 w-px bg-fg-2",
                    playheadFrac > 0.99 && "-translate-x-full"
                  )}
                  data-testid="lane-playhead-line"
                  style={{ left: playheadLeft }}
                />
              </div>
            </div>

            {/* Live lanes (Lead first); expands gently up to 56 px on tall panels */}
            <ul
              aria-label="Activity lanes"
              className="relative z-10 m-0 flex flex-1 list-none flex-col p-0"
              data-testid="lane-rows-list"
            >
              {rows.map((row, rowIndex) => {
                const related = isLaneRelated(row.id);
                const popoverSide = rowIndex >= rows.length / 2 ? "top" : "bottom";
                const isHelper = row.member.role === "helper";

                return (
                  <li
                    className={cn(
                      "grid min-h-8 flex-1 grid-cols-[44px_minmax(0,1fr)] items-center transition-opacity duration-fast ease-out hover:bg-surface-2/30 @min-[480px]/activity:grid-cols-[156px_minmax(0,1fr)]",
                      !related && "opacity-35"
                    )}
                    data-lane-id={row.id}
                    key={row.id}
                  >
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <button
                            aria-label={`${row.member.name}${row.member.role === "lead" ? ", lead" : isHelper ? ", helper" : ""}`}
                            aria-pressed={highlightedLaneId === row.id}
                            className={cn(
                              "flex h-full min-w-0 items-center justify-center gap-2 px-2 text-left outline-none transition-colors hover:bg-surface-2 focus-visible:shadow-focus-inset @min-[480px]/activity:justify-start @min-[480px]/activity:px-2.5",
                              isHelper && "@min-[480px]/activity:pl-5",
                              highlightedLaneId === row.id && "bg-selected"
                            )}
                            data-testid={`lane-label-${row.id}`}
                            onClick={() =>
                              setHighlightedLaneId(prev => (prev === row.id ? null : row.id))
                            }
                            type="button"
                          />
                        }
                      >
                        <AgentAvatar
                          appearance={{ avatar: "generated", seed: row.member.name }}
                          label={row.member.name}
                          quietIdle
                          size={20}
                          state={memberAvatarState(row)}
                          still={motionMode === "still" || row.currentTone !== "working"}
                        />
                        <span className="hidden min-w-0 flex-1 truncate text-small-body font-medium text-fg-strong @min-[480px]/activity:block">
                          {row.member.name}
                        </span>
                      </TooltipTrigger>
                      <TooltipContent side="right">
                        <span className="font-medium text-fg-strong">{row.member.name}</span>
                        {row.member.role === "lead" ? (
                          <span className="ml-1.5 text-subtle">Lead</span>
                        ) : isHelper && row.member.helperOf ? (
                          <span className="ml-1.5 text-subtle">
                            Helper of {row.member.helperOf}
                          </span>
                        ) : null}
                        <span className="block text-micro text-muted-foreground">
                          {row.member.statusLine}
                        </span>
                      </TooltipContent>
                    </Tooltip>

                    <div className="relative h-full">
                      <span className="sr-only">{row.srSummary}</span>
                      {row.spans.map((span, spanIdx) => {
                        const nextSpan = row.spans[spanIdx + 1];
                        let rightInsetPx = 0;
                        if (nextSpan && nextSpan.tone === "needs_you") {
                          const flagLeftPx =
                            scale.xPx(nextSpan.toMs, trackWidth) - NEEDS_YOU_FLAG_WIDTH_PX - 4;
                          const spanRightPx = scale.xPx(span.toMs, trackWidth);
                          rightInsetPx = Math.max(0, Math.ceil(spanRightPx - flagLeftPx));
                        }
                        return (
                          <LaneBlockPopover
                            key={span.id}
                            member={row.member}
                            motionMode={motionMode}
                            onFocus={grid.handleBlockFocus}
                            onKeyDown={grid.handleBlockKeyDown}
                            onOpenChange={next => grid.setOpenBlockId(next ? span.id : null)}
                            open={grid.openBlockId === span.id}
                            popoverSide={popoverSide}
                            registerEl={grid.registerBlockEl}
                            rightInsetPx={rightInsetPx}
                            scale={scale}
                            span={span}
                            tabIndex={grid.activeBlockId === span.id ? 0 : -1}
                            trackWidth={trackWidth}
                          />
                        );
                      })}
                      <LaneMilestoneTicks marks={row.marks} scale={scale} />
                    </div>
                  </li>
                );
              })}
            </ul>
          </div>

          <LaneRetiredRow
            playheadMs={playheadMs}
            previewSpans={retiredPreviewSpans}
            retiredMembers={retiredMembers}
            scale={scale}
            trackWidth={trackWidth}
          />

          <LaneLegend className="mt-auto" />
        </div>
      </div>
    </figure>
  );
}
