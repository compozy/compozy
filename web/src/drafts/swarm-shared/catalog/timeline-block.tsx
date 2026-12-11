/**
 * `timeline` block renderer (`_dx.md` §Block catalog (v1)) over the `@compozy/ui` `LaneChart`.
 * The block adds lane identity (avatars), the Start/Mid/Live replay transport around the
 * chart's scrubber, the visible marks count, and the loading and error states.
 */
import { AlertCircle, Pause, Play, RotateCcw } from "@compozy/ui/icons";

import {
  Button,
  LaneChart,
  type LaneChartLegendItem,
  type LaneChartMarkTone,
  PillGroup,
  Skeleton,
} from "@compozy/ui";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { formatClockMs } from "./catalog-time-format";
import type {
  CatalogTimelineLane,
  CatalogTimelineMark,
  CatalogTimelineSpan,
} from "./catalog-types";
import { useTimelineReplay, type TimelinePositionPreset } from "./hooks/use-timeline-replay";

export interface TimelineBlockProps {
  lanes: readonly CatalogTimelineLane[];
  spans: readonly CatalogTimelineSpan[];
  marks: readonly CatalogTimelineMark[];
  range: { from: string; to: string };
  replay: boolean;
  initialPosition?: TimelinePositionPreset;
  loading?: boolean;
  error?: string;
}

const LEGEND: readonly LaneChartLegendItem[] = [
  { tone: "running", label: "Running" },
  { tone: "waiting", label: "Waiting" },
  { tone: "attention", label: "Needs you" },
  { tone: "failed", label: "Failed" },
];

function markTone(kind: CatalogTimelineMark["kind"]): LaneChartMarkTone {
  if (kind === "attention" || kind === "failed") return kind;
  return "neutral";
}

const POSITION_ITEMS = [
  { value: "start" as const, label: "Start" },
  { value: "mid" as const, label: "Mid" },
  { value: "live" as const, label: "Live" },
];

export function TimelineBlock({
  lanes,
  spans,
  marks,
  range,
  replay,
  initialPosition = "live",
  loading = false,
  error,
}: TimelineBlockProps) {
  const scrubber = useTimelineReplay(initialPosition);

  if (loading) {
    return (
      <div aria-busy="true" className="flex flex-col gap-2.5" data-slot="catalog-timeline-block">
        <Skeleton className="h-8 w-full rounded-md" />
        <Skeleton className="h-11 w-full rounded-md" />
        <Skeleton className="h-11 w-full rounded-md" />
      </div>
    );
  }

  if (error) {
    return (
      <div
        className="flex items-center gap-2 border-b border-line py-2.5 text-meta text-destructive"
        data-slot="catalog-timeline-block"
        role="alert"
      >
        <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
        <span>{error}</span>
      </div>
    );
  }

  const fromMs = Date.parse(range.from);
  const toMs = Date.parse(range.to);
  const cursorMs = Math.round(fromMs + (toMs - fromMs) * scrubber.ratio);
  const visibleMarksCount = marks.filter(m => Date.parse(m.at) <= cursorMs).length;

  return (
    <div className="min-w-0" data-slot="catalog-timeline-block">
      <LaneChart
        axisCaption={`${visibleMarksCount} ${visibleMarksCount === 1 ? "mark" : "marks"}`}
        cursor={scrubber.ratio}
        lanes={lanes.map(lane => ({
          id: lane.id,
          title: lane.title,
          subtitle: lane.subtitle,
          leading: (
            <AgentAvatar
              appearance={{ avatar: "generated", seed: lane.title }}
              label={lane.title}
              quietIdle
              size={22}
              still
            />
          ),
        }))}
        legend={LEGEND}
        marks={marks.map(mark => ({
          id: mark.id,
          lane: mark.lane,
          at: mark.at,
          label: mark.label,
          tone: markTone(mark.kind),
        }))}
        onCursorChange={replay ? scrubber.scrubTo : undefined}
        range={range}
        scrubberLabel="Timeline replay cursor"
        scrubberLeading={
          <>
            <Button
              aria-label={scrubber.playing ? "Pause replay" : "Play replay"}
              onClick={scrubber.togglePlay}
              size="icon-xs"
              type="button"
              variant="secondary"
            >
              {scrubber.playing ? (
                <Pause aria-hidden="true" className="size-3" />
              ) : (
                <Play aria-hidden="true" className="size-3" />
              )}
            </Button>
            <Button
              aria-label="Reset replay to start"
              onClick={() => scrubber.selectPreset("start")}
              size="icon-xs"
              type="button"
              variant="quiet"
            >
              <RotateCcw aria-hidden="true" className="size-3" />
            </Button>
            <Button
              aria-label={`Playback speed ${scrubber.speed}x`}
              onClick={scrubber.toggleSpeed}
              size="xs"
              type="button"
              variant="quiet"
            >
              {scrubber.speed}×
            </Button>
          </>
        }
        scrubberTrailing={
          <>
            <PillGroup
              aria-label="Timeline position"
              items={POSITION_ITEMS}
              onChange={scrubber.selectPreset}
              size="sm"
              value={scrubber.activePreset ?? "mid"}
            />
            {scrubber.activePreset !== "live" ? (
              <span className="shrink-0 text-micro text-subtle tabular-nums">
                {formatClockMs(cursorMs)}
              </span>
            ) : null}
          </>
        }
        spans={spans}
      />
    </div>
  );
}
