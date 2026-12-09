/**
 * Replay scrubber and event ticker bar for S10 Activity.
 * Ported from AffectUI `handoff-relay-clean.tsx` controls (Play/Pause, Restart, Speed,
 * live event readout readable without animation) composed with Compozy `Slider`, `Button`,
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

export function ReplayBar({ clock, allMarks, visibleMarks }: ReplayBarProps) {
  const sortedMarks = allMarks.toSorted((a, b) => Date.parse(a.at) - Date.parse(b.at));
  const latestMark = visibleMarks.at(-1);
  const prevMark = sortedMarks.findLast(mark => Date.parse(mark.at) < clock.playheadMs - 1_000);
  const nextMark = sortedMarks.find(mark => Date.parse(mark.at) > clock.playheadMs + 1_000);

  const playLabel = clock.playing
    ? "Pause replay"
    : clock.isAtLive
      ? "Replay from start"
      : "Resume replay";

  const statusLine = latestMark
    ? latestMark.label
    : clock.isAtStart
      ? `Start · 0 of ${sortedMarks.length} events`
      : "No events before this point";

  const fullEventLabel = latestMark ? `${latestMark.laneId} ${statusLine}` : statusLine;

  // Live has no "Live" button (~44 px narrower), so single-row fits from 440 px; replay needs 464 px.
  const outerRowClass = clock.isAtLive
    ? "@min-[440px]/replay:h-10 @min-[440px]/replay:flex-row @min-[440px]/replay:items-center @min-[440px]/replay:gap-2 @min-[440px]/replay:px-2.5"
    : "@min-[464px]/replay:h-10 @min-[464px]/replay:flex-row @min-[464px]/replay:items-center @min-[464px]/replay:gap-2 @min-[464px]/replay:px-2.5";

  const controlsClass = clock.isAtLive
    ? "@min-[440px]/replay:h-full @min-[440px]/replay:min-w-[228px] @min-[440px]/replay:flex-1 @min-[440px]/replay:px-0"
    : "@min-[464px]/replay:h-full @min-[464px]/replay:min-w-[270px] @min-[464px]/replay:flex-1 @min-[464px]/replay:px-0";

  const dividerClass = clock.isAtLive
    ? "@min-[440px]/replay:block"
    : "@min-[464px]/replay:block";

  const eventClass = clock.isAtLive
    ? "@min-[440px]/replay:h-full @min-[440px]/replay:min-w-0 @min-[440px]/replay:flex-1 @min-[440px]/replay:border-t-0 @min-[440px]/replay:px-0"
    : "@min-[464px]/replay:h-full @min-[464px]/replay:min-w-0 @min-[464px]/replay:flex-1 @min-[464px]/replay:border-t-0 @min-[464px]/replay:px-0";

  return (
    <div
      className="@container/replay shrink-0 border-t border-line bg-canvas"
      data-slot="swarm-replay-bar"
    >
      <div className={cn("flex flex-col", outerRowClass)}>
        {/* Controls: Play, Restart, flexible Slider (min 96 px), Speed, Time, optional Live */}
        <div
          className={cn(
            "flex h-9 min-w-0 items-center gap-1 px-2.5",
            controlsClass
          )}
        >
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

        <span
          aria-hidden="true"
          className={cn("hidden h-4 w-px shrink-0 bg-line-soft", dividerClass)}
        />

        {/* Event text (flexible, truncates cleanly) + Previous / Next step buttons */}
        <div
          className={cn(
            "flex h-7 min-w-0 items-center gap-1 border-t border-line-soft px-2.5 text-micro text-muted-foreground",
            eventClass
          )}
        >
          <Tooltip>
            <TooltipTrigger
              render={
                <span
                  aria-label={fullEventLabel}
                  className="block min-w-0 flex-1 cursor-default truncate rounded-xxs outline-none focus-visible:shadow-focus-ring"
                  data-testid="replay-event-line"
                  tabIndex={0}
                />
              }
            >
              {latestMark ? (
                <span className="mr-1 font-medium text-fg">{latestMark.laneId}</span>
              ) : null}
              <span>{statusLine}</span>
            </TooltipTrigger>
            <TooltipContent side="top">
              <span className="text-subtle tabular-nums">
                {visibleMarks.length}/{sortedMarks.length}
              </span>
              {latestMark ? (
                <span className="ml-1.5 font-medium text-fg-strong">{latestMark.laneId}</span>
              ) : null}
              <span className="ml-1.5">{statusLine}</span>
            </TooltipContent>
          </Tooltip>

          <div className="flex shrink-0 items-center">
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    aria-label="Previous event"
                    disabled={!prevMark}
                    onClick={() => {
                      if (prevMark) clock.seekToMs(Date.parse(prevMark.at));
                    }}
                    size="icon-xs"
                    type="button"
                    variant="quiet"
                  />
                }
              >
                <ChevronLeft aria-hidden="true" className="size-3.5" />
              </TooltipTrigger>
              <TooltipContent>Previous event</TooltipContent>
            </Tooltip>
            <Tooltip>
              <TooltipTrigger
                render={
                  <Button
                    aria-label="Next event"
                    disabled={!nextMark}
                    onClick={() => {
                      if (nextMark) clock.seekToMs(Date.parse(nextMark.at));
                    }}
                    size="icon-xs"
                    type="button"
                    variant="quiet"
                  />
                }
              >
                <ChevronRight aria-hidden="true" className="size-3.5" />
              </TooltipTrigger>
              <TooltipContent>Next event</TooltipContent>
            </Tooltip>
          </div>
        </div>
      </div>
    </div>
  );
}
