/**
 * Signature Activity lane chart (S10).
 * Ports anatomy from AffectUI `agent-lanes-clean.tsx`, hatch/legend/sr-only summaries from
 * Worqio `modules/clock-lanes.tsx`, idle-stretch axis breaks from `modules/span-waterfall-axis.ts`,
 * and single-tab-stop keyboard grid navigation from AffectUI `critical-path-clean.tsx`.
 * Fits container width with zero horizontal scroll and fills available panel height cleanly
 * across compact (693 px) and tall (900 / 1050 px) viewports.
 */
import { useRef, useState } from "react";

import type { SwarmLaneSpan, SwarmMember } from "../model";
import {
  durationTicks,
  labeledBreaks,
  playheadTagFor,
  thinTicks,
  type AxisScale,
} from "./activity-axis";
import { LANE_ROW_HEIGHT, type LaneRowModel, type MentionCurveModel } from "./activity-model";
import { useElementSize } from "./hooks/use-element-width";
import { useLaneGridKeyboard } from "./hooks/use-lane-grid-keyboard";
import { LaneAxisHeader, LaneTrackBackground, type LanePlayhead } from "./lane-chart-axis";
import { LaneLegend } from "./lane-chart-parts";
import { ActivityLaneRow } from "./lane-chart-row";
import { LaneRetiredRow } from "./lane-retired-row";

const NO_PREVIEW_SPANS: readonly SwarmLaneSpan[] = [];

export interface ActivityLaneChartProps {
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

function isLaneRelated(
  laneId: string,
  highlightedLaneId: string | null,
  curves: readonly MentionCurveModel[]
): boolean {
  if (highlightedLaneId === null || highlightedLaneId === laneId) return true;
  return curves.some(
    curve =>
      (curve.fromLaneId === highlightedLaneId && curve.toLaneId === laneId) ||
      (curve.toLaneId === highlightedLaneId && curve.fromLaneId === laneId)
  );
}

export function ActivityLaneChart({
  rows,
  curves,
  scale,
  fromMs,
  toMs,
  playheadMs,
  retiredMembers,
  retiredPreviewSpans = NO_PREVIEW_SPANS,
  motionMode,
  clockState,
}: ActivityLaneChartProps) {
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
  const playhead: LanePlayhead = {
    left: scale.left(playheadMs),
    frac: scale.frac(playheadMs),
    tag: playheadTagFor(clockState, playheadMs, fromMs, toMs),
    showLiveDot: clockState === "live" && motionMode === "live",
  };
  const toggleHighlight = (laneId: string) =>
    setHighlightedLaneId(prev => (prev === laneId ? null : laneId));

  return (
    <figure
      aria-label="Member activity lanes over time"
      className="@container/activity m-0 flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas"
      data-slot="swarm-lane-chart"
    >
      {/* Shared time axis header */}
      <LaneAxisHeader
        playhead={playhead}
        playheadMs={playheadMs}
        scale={scale}
        ticks={ticks}
        toMs={toMs}
        trackWidth={trackWidth}
        visibleBreakChips={labeledBreaks(scale, trackWidth)}
      />

      {/* Scrollable lanes grid filling available panel height (never scrolls sideways) */}
      <div className="flex min-h-0 flex-1 flex-col overflow-x-hidden overflow-y-auto">
        <div className="flex min-h-full flex-col">
          <div className="relative flex flex-1 flex-col">
            {/* Background guides, collapsed break bands, future veil, curves, and playhead */}
            <LaneTrackBackground
              curves={curves}
              highlightedLaneId={highlightedLaneId}
              live={clockState === "live"}
              playhead={playhead}
              playheadMs={playheadMs}
              rowCount={rows.length}
              rowHeight={rowHeight}
              scale={scale}
              ticks={ticks}
              trackBoxRef={trackBoxRef}
              trackWidth={trackWidth}
            />

            {/* Live lanes (Lead first); expands gently up to 56 px on tall panels */}
            <ul
              aria-label="Activity lanes"
              className="relative z-10 m-0 flex flex-1 list-none flex-col p-0"
              data-testid="lane-rows-list"
            >
              {rows.map((row, rowIndex) => (
                <ActivityLaneRow
                  grid={grid}
                  highlighted={highlightedLaneId === row.id}
                  key={row.id}
                  motionMode={motionMode}
                  onToggleHighlight={toggleHighlight}
                  popoverSide={rowIndex >= rows.length / 2 ? "top" : "bottom"}
                  related={isLaneRelated(row.id, highlightedLaneId, curves)}
                  row={row}
                  scale={scale}
                  trackWidth={trackWidth}
                />
              ))}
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
