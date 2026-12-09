/**
 * Folded "Previous members N" lane row for volume swarms (e.g. 82 retired members).
 * Merges retired activity into finished historical cohort waves with completion dots so they
 * read as archived work rather than loading skeletons, and keeps `› 82` untruncated at 390 px.
 */
import { Archive, ArrowUpRight, ChevronDown, ChevronRight } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { goToDraft } from "../go-to-state";
import type { SwarmLaneSpan, SwarmMember } from "../model";
import type { AxisScale } from "./activity-axis";

export interface LaneRetiredRowProps {
  retiredMembers: readonly SwarmMember[];
  previewSpans: readonly SwarmLaneSpan[];
  scale: AxisScale;
  trackWidth: number;
  playheadMs: number;
}

interface RetiredWave {
  id: string;
  startMs: number;
  endMs: number;
  label: string;
}

/** Merges overlapping preview spans into distinct finished historical waves. */
function buildFinishedWaves(
  spans: readonly SwarmLaneSpan[],
  playheadMs: number,
  totalRetired: number
): RetiredWave[] {
  const intervals: { start: number; end: number }[] = [];
  for (const span of spans) {
    const start = Date.parse(span.from);
    if (start >= playheadMs) continue;
    const end = Math.min(Date.parse(span.to), playheadMs);
    if (end > start) intervals.push({ start, end });
  }
  if (intervals.length === 0) return [];
  intervals.sort((a, b) => a.start - b.start);

  const merged: { start: number; end: number }[] = [intervals[0]!];
  for (let i = 1; i < intervals.length; i += 1) {
    const next = intervals[i]!;
    const tail = merged[merged.length - 1]!;
    if (next.start <= tail.end + 60_000) {
      tail.end = Math.max(tail.end, next.end);
    } else {
      merged.push({ ...next });
    }
  }

  const perWave = Math.floor(totalRetired / merged.length);
  const remainder = totalRetired - perWave * merged.length;
  return merged.map((wave, idx) => {
    const count = perWave + (idx === 0 ? remainder : 0);
    return {
      id: `retired-wave-${idx}`,
      startMs: wave.start,
      endMs: wave.end,
      label: `${count} finished`,
    };
  });
}

export function LaneRetiredRow({
  retiredMembers,
  previewSpans,
  scale,
  trackWidth,
  playheadMs,
}: LaneRetiredRowProps) {
  const [expanded, setExpanded] = useState(false);
  if (retiredMembers.length === 0) return null;

  const visiblePreview = previewSpans.filter(span => Date.parse(span.from) < playheadMs);
  const previewByLane = new Map(visiblePreview.map(span => [span.laneId, span]));
  const waves = buildFinishedWaves(previewSpans, playheadMs, retiredMembers.length);
  const sampleMembers = retiredMembers.slice(0, 4);

  return (
    <div className="border-t border-line-soft" data-slot="lane-retired-group">
      <div className="grid h-8 grid-cols-[44px_minmax(0,1fr)] items-center bg-canvas @min-[480px]/activity:grid-cols-[156px_minmax(0,1fr)]">
        <Tooltip>
          <TooltipTrigger
            render={
              <button
                aria-expanded={expanded}
                aria-label={`Previous members, ${retiredMembers.length}`}
                className="flex h-full min-w-0 items-center justify-center gap-0.5 px-1 text-left text-micro font-medium text-muted-foreground outline-none transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-inset @min-[480px]/activity:justify-start @min-[480px]/activity:gap-1 @min-[480px]/activity:px-2.5"
                data-testid="lane-retired-toggle"
                onClick={() => setExpanded(prev => !prev)}
                type="button"
              />
            }
          >
            {expanded ? (
              <ChevronDown aria-hidden="true" className="size-3 shrink-0 text-subtle" />
            ) : (
              <ChevronRight aria-hidden="true" className="size-3 shrink-0 text-subtle" />
            )}
            <span className="shrink-0 tabular-nums @min-[480px]/activity:hidden">
              {retiredMembers.length}
            </span>
            <span className="hidden items-center gap-1.5 whitespace-nowrap @min-[480px]/activity:inline-flex">
              <span>Previous members</span>
              <span className="text-subtle tabular-nums">{retiredMembers.length}</span>
            </span>
          </TooltipTrigger>
          <TooltipContent side="right">
            Previous members · {retiredMembers.length}
          </TooltipContent>
        </Tooltip>

        <div className="relative h-full">
          <span className="sr-only">
            {retiredMembers.length} previous members folded into one summary row.
          </span>
          {waves.map(wave => {
            const widthPx = scale.xPx(wave.endMs, trackWidth) - scale.xPx(wave.startMs, trackWidth);
            const showWaveLabel = widthPx >= 64;
            return (
              <span
                aria-hidden="true"
                className="pointer-events-none absolute top-1.5 bottom-1.5 flex items-center justify-between gap-1 overflow-hidden rounded-xs border border-line bg-canvas-soft px-1.5 text-micro text-muted-foreground"
                key={wave.id}
                style={{
                  left: scale.left(wave.startMs),
                  width: scale.width(wave.startMs, wave.endMs),
                }}
              >
                {showWaveLabel ? (
                  <span className="min-w-0 truncate tabular-nums">{wave.label}</span>
                ) : null}
                <span className="ml-auto size-1.5 shrink-0 rounded-pill bg-subtle" />
              </span>
            );
          })}
        </div>
      </div>

      {expanded ? (
        <div className="border-t border-line-soft bg-sunken/50 py-0.5">
          {sampleMembers.map(member => {
            const span = previewByLane.get(member.name);
            const startMs = span ? Date.parse(span.from) : Date.parse(member.startedAt);
            const endMs = span
              ? Math.min(Date.parse(span.to), playheadMs)
              : Math.min(Date.parse(member.updatedAt), playheadMs);
            const widthPx = scale.xPx(endMs, trackWidth) - scale.xPx(startMs, trackWidth);

            return (
              <div
                className="grid h-8 grid-cols-[44px_minmax(0,1fr)] items-center @min-[480px]/activity:grid-cols-[156px_minmax(0,1fr)]"
                key={member.id}
              >
                <div className="flex min-w-0 items-center justify-center gap-2 px-2 @min-[480px]/activity:justify-start @min-[480px]/activity:pl-6">
                  <AgentAvatar
                    appearance={{ avatar: "generated", seed: member.name }}
                    label={member.name}
                    quietIdle
                    size={18}
                    still
                  />
                  <span
                    className="hidden min-w-0 truncate text-micro text-muted-foreground @min-[480px]/activity:inline"
                    title={member.name}
                  >
                    {member.name}
                  </span>
                </div>
                <div className="relative h-full">
                  {endMs > startMs ? (
                    <span
                      aria-hidden="true"
                      className="absolute top-1.5 bottom-1.5 flex items-center justify-between gap-1 overflow-hidden rounded-xs border border-line bg-canvas-soft px-1.5 text-micro text-muted-foreground"
                      style={{ left: scale.left(startMs), width: scale.width(startMs, endMs) }}
                    >
                      {widthPx >= 56 ? (
                        <span className="min-w-0 truncate">
                          {span?.label ?? member.assignmentTitle}
                        </span>
                      ) : null}
                      <span className="ml-auto size-1.5 shrink-0 rounded-pill bg-subtle" />
                    </span>
                  ) : null}
                </div>
              </div>
            );
          })}
          <div className="flex items-center justify-between gap-2 px-3 py-1.5 text-micro text-subtle">
            <span className="inline-flex items-center gap-1.5">
              <Archive aria-hidden="true" className="size-3" />
              Showing {sampleMembers.length} of {retiredMembers.length} previous members
            </span>
            <Button
              onClick={() => goToDraft("swarm-08-members")}
              size="xs"
              type="button"
              variant="quiet"
            >
              Open roster
              <ArrowUpRight aria-hidden="true" className="size-3" />
            </Button>
          </div>
        </div>
      ) : null}
    </div>
  );
}
