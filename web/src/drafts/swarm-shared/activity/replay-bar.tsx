/**
 * Replay scrubber and event ticker bar for S10 Activity.
 * Ported from AffectUI `handoff-relay-clean.tsx` controls (Play/Pause, Restart, Speed,
 * live event readout readable without animation) composed with CompozyOS `Slider`, `Button`,
 * `FeedClockTime`, and `Tooltip`.
 *
 * Fixed non-overlapping order: play, restart, flexible slider (min 96 px), speed, clock time,
 * optional Live jump, flexible truncated event text (full text on hover/focus), prev, next.
 * Drops the event text to a second row below the single-row width budget before anything overlaps.
 */
import { ChevronLeft, ChevronRight, Pause, Play, RotateCcw } from "@compozy/ui/icons";

import { Button, Slider, Tooltip, TooltipContent, TooltipTrigger, cn } from "@compozy/ui";

import type { SwarmLaneMark } from "../model";
import { FeedClockTime } from "../swarm-time";
import type { ActivityClockState } from "./hooks/use-activity-clock";

export interface ReplayBarProps {
  clock: ActivityClockState;
  allMarks: readonly SwarmLaneMark[];
  visibleMarks: readonly SwarmLaneMark[];
}

interface ReplayLayoutClasses {
  outerRow: string;
  controls: string;
  divider: string;
  event: string;
}

// Live has no "Live" button (~44 px narrower), so single-row fits from 440 px; replay needs 464 px.
const LIVE_LAYOUT: ReplayLayoutClasses = {
  outerRow:
    "@min-[440px]/replay:h-10 @min-[440px]/replay:flex-row @min-[440px]/replay:items-center @min-[440px]/replay:gap-2 @min-[440px]/replay:px-2.5",
  controls:
    "@min-[440px]/replay:h-full @min-[440px]/replay:min-w-[228px] @min-[440px]/replay:flex-1 @min-[440px]/replay:px-0",
  divider: "@min-[440px]/replay:block",
  event:
    "@min-[440px]/replay:h-full @min-[440px]/replay:min-w-0 @min-[440px]/replay:flex-1 @min-[440px]/replay:border-t-0 @min-[440px]/replay:px-0",
};

const REPLAY_LAYOUT: ReplayLayoutClasses = {
  outerRow:
    "@min-[464px]/replay:h-10 @min-[464px]/replay:flex-row @min-[464px]/replay:items-center @min-[464px]/replay:gap-2 @min-[464px]/replay:px-2.5",
  controls:
    "@min-[464px]/replay:h-full @min-[464px]/replay:min-w-[270px] @min-[464px]/replay:flex-1 @min-[464px]/replay:px-0",
  divider: "@min-[464px]/replay:block",
  event:
    "@min-[464px]/replay:h-full @min-[464px]/replay:min-w-0 @min-[464px]/replay:flex-1 @min-[464px]/replay:border-t-0 @min-[464px]/replay:px-0",
};

/** Sorted marks plus the nearest mark more than 1 s before and after the playhead. */
function replayMarks(allMarks: readonly SwarmLaneMark[], playheadMs: number) {
  const sortedMarks = [...allMarks].sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
  const prevMark = sortedMarks.filter(mark => Date.parse(mark.at) < playheadMs - 1_000).at(-1);
  const nextMark = sortedMarks.find(mark => Date.parse(mark.at) > playheadMs + 1_000);
  return { sortedMarks, prevMark, nextMark };
}

function playLabelFor(clock: ActivityClockState): string {
  if (clock.playing) return "Pause replay";
  return clock.isAtLive ? "Replay from start" : "Resume replay";
}

function statusLineFor(
  latestMark: SwarmLaneMark | undefined,
  clock: ActivityClockState,
  totalMarks: number
): string {
  if (latestMark) return latestMark.label;
  return clock.isAtStart ? `Start · 0 of ${totalMarks} events` : "No events before this point";
}

function ReplayPlayButton({ clock }: { clock: ActivityClockState }) {
  const playLabel = playLabelFor(clock);
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={playLabel}
            className="shrink-0"
            data-testid="replay-play-toggle"
            onClick={clock.togglePlay}
            size="icon-xs"
            type="button"
            variant="quiet"
          />
        }
      >
        {clock.playing ? (
          <Pause aria-hidden="true" className="size-3.5" />
        ) : (
          <Play aria-hidden="true" className="size-3.5" />
        )}
      </TooltipTrigger>
      <TooltipContent>{playLabel}</TooltipContent>
    </Tooltip>
  );
}

/** Controls: Play, Restart, flexible Slider (min 96 px), Speed, Time, optional Live. */
function ReplayControls({ clock, className }: { clock: ActivityClockState; className: string }) {
  return (
    <div className={cn("flex h-9 min-w-0 items-center gap-1 px-2.5", className)}>
      <ReplayPlayButton clock={clock} />

      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              aria-label="Restart replay"
              className="shrink-0"
              data-testid="replay-restart"
              onClick={clock.restart}
              size="icon-xs"
              type="button"
              variant="quiet"
            />
          }
        >
          <RotateCcw aria-hidden="true" className="size-3.5" />
        </TooltipTrigger>
        <TooltipContent>Restart replay</TooltipContent>
      </Tooltip>

      {/* Wrapper scopes Slider's `data-horizontal:w-full` so it never overlaps siblings */}
      <div className="min-w-24 flex-1 px-1">
        <Slider
          aria-label="Replay timeline"
          data-testid="replay-scrubber"
          max={clock.totalMs}
          min={0}
          onValueChange={val => {
            const next = Array.isArray(val) ? val[0] : val;
            if (typeof next === "number") clock.scrubToElapsed(next);
          }}
          step={60_000}
          tone="neutral"
          value={clock.elapsedMs}
        />
      </div>

      <Tooltip>
        <TooltipTrigger
          render={
            <Button
              aria-label={`Replay speed ${clock.speed}x`}
              className="shrink-0 whitespace-nowrap tabular-nums"
              data-testid="replay-speed"
              onClick={clock.cycleSpeed}
              size="xs"
              type="button"
              variant="quiet"
            />
          }
        >
          {clock.speed}x
        </TooltipTrigger>
        <TooltipContent>Cycle replay speed (1x, 2x, 4x)</TooltipContent>
      </Tooltip>

      <FeedClockTime
        className="shrink-0 text-micro whitespace-nowrap text-muted-foreground"
        iso={clock.playheadIso}
      />

      {!clock.isAtLive ? (
        <Button
          className="shrink-0 whitespace-nowrap"
          data-testid="replay-jump-live"
          onClick={clock.jumpToLive}
          size="xs"
          type="button"
          variant="secondary"
        >
          Live
        </Button>
      ) : null}
    </div>
  );
}

/** Truncated event text with the full readout and visible/total count on hover or focus. */
function ReplayEventLine({
  latestMark,
  statusLine,
  visibleCount,
  totalCount,
}: {
  latestMark: SwarmLaneMark | undefined;
  statusLine: string;
  visibleCount: number;
  totalCount: number;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-label={latestMark ? `${latestMark.laneId} ${statusLine}` : statusLine}
            className="block min-w-0 flex-1 cursor-default truncate rounded-xxs text-left outline-none focus-visible:shadow-focus-ring"
            data-testid="replay-event-line"
            type="button"
          />
        }
      >
        {latestMark ? <span className="mr-1 font-medium text-fg">{latestMark.laneId}</span> : null}
        <span>{statusLine}</span>
      </TooltipTrigger>
      <TooltipContent side="top">
        <span className="text-subtle tabular-nums">
          {visibleCount}/{totalCount}
        </span>
        {latestMark ? (
          <span className="ml-1.5 font-medium text-fg-strong">{latestMark.laneId}</span>
        ) : null}
        <span className="ml-1.5">{statusLine}</span>
      </TooltipContent>
    </Tooltip>
  );
}

function ReplayStepButton({
  direction,
  mark,
  clock,
}: {
  direction: "previous" | "next";
  mark: SwarmLaneMark | undefined;
  clock: ActivityClockState;
}) {
  const label = direction === "previous" ? "Previous event" : "Next event";
  const Glyph = direction === "previous" ? ChevronLeft : ChevronRight;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            aria-label={label}
            disabled={!mark}
            onClick={() => {
              if (mark) clock.seekToMs(Date.parse(mark.at));
            }}
            size="icon-xs"
            type="button"
            variant="quiet"
          />
        }
      >
        <Glyph aria-hidden="true" className="size-3.5" />
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

export function ReplayBar({ clock, allMarks, visibleMarks }: ReplayBarProps) {
  const { sortedMarks, prevMark, nextMark } = replayMarks(allMarks, clock.playheadMs);
  const latestMark = visibleMarks.at(-1);
  const statusLine = statusLineFor(latestMark, clock, sortedMarks.length);
  const layout = clock.isAtLive ? LIVE_LAYOUT : REPLAY_LAYOUT;

  return (
    <div
      className="@container/replay shrink-0 border-t border-line bg-canvas"
      data-slot="swarm-replay-bar"
    >
      <div className={cn("flex flex-col", layout.outerRow)}>
        <ReplayControls className={layout.controls} clock={clock} />

        <span
          aria-hidden="true"
          className={cn("hidden h-4 w-px shrink-0 bg-line-soft", layout.divider)}
        />

        {/* Event text (flexible, truncates cleanly) + Previous / Next step buttons */}
        <div
          className={cn(
            "flex h-7 min-w-0 items-center gap-1 border-t border-line-soft px-2.5 text-micro text-muted-foreground",
            layout.event
          )}
        >
          <ReplayEventLine
            latestMark={latestMark}
            statusLine={statusLine}
            totalCount={sortedMarks.length}
            visibleCount={visibleMarks.length}
          />

          <div className="flex shrink-0 items-center">
            <ReplayStepButton clock={clock} direction="previous" mark={prevMark} />
            <ReplayStepButton clock={clock} direction="next" mark={nextMark} />
          </div>
        </div>
      </div>
    </div>
  );
}
