import {
  Button,
  Empty,
  LaneChart,
  type LaneChartLegendItem,
  type LaneChartMark,
  type LaneChartSpan,
  type LaneChartSpanTone,
  PillGroup,
} from "@compozy/ui";
import { ChartBar, Pause, Play, RotateCcw } from "@compozy/ui/icons";

import { usePanelReplay, type PanelReplayPreset } from "../../hooks/use-panel-replay";
import { PANEL_REPLAY_HANDLER, panelReplayArgs } from "../../lib/panel-events";
import { panelSignalTone } from "../../lib/panel-format";
import type { PanelBlock, PanelMark, PanelSpan } from "../../types";
import { usePanelBlockHost } from "./panel-block-context";
import { PanelMemberAvatar } from "./panel-member-avatar";

const LEGEND_LABELS: Record<LaneChartSpanTone, string> = {
  running: "Working",
  waiting: "Waiting",
  attention: "Needs you",
  failed: "Failed",
  done: "Done",
};

const LEGEND_ORDER: readonly LaneChartSpanTone[] = [
  "running",
  "waiting",
  "attention",
  "failed",
  "done",
];

// "" is no preset: the cursor sits between them and no segment reads as active.
const POSITION_ITEMS: { value: PanelReplayPreset | ""; label: string }[] = [
  { value: "start", label: "Start" },
  { value: "mid", label: "Mid" },
  { value: "live", label: "Live" },
];

/** Wire tones are free strings; the chart draws five. Anything unknown reads as finished work. */
export function laneSpanTone(tone: string | undefined): LaneChartSpanTone {
  switch (tone) {
    case "running":
    case "working":
    case "active":
      return "running";
    case "waiting":
    case "delegated":
    case "queued":
    case "blocked":
      return "waiting";
    default: {
      const signal = panelSignalTone(tone);
      if (signal === "attention") return "attention";
      if (signal === "danger") return "failed";
      return "done";
    }
  }
}

/** Block times are Unix milliseconds; the chart reads ISO 8601. */
function isoAt(ms: number | undefined): string | null {
  if (typeof ms !== "number" || !Number.isFinite(ms)) return null;
  const date = new Date(ms);
  return Number.isNaN(date.getTime()) ? null : date.toISOString();
}

function markLabel(ref: string): string {
  return /^\d+$/.test(ref) ? `#${ref}` : ref;
}

function chartSpans(spans: readonly PanelSpan[]): LaneChartSpan[] {
  const out: LaneChartSpan[] = [];
  spans.forEach((span, index) => {
    const from = isoAt(span.from);
    const to = isoAt(span.to ?? span.from);
    if (!span.lane || !from || !to) return;
    out.push({
      id: span.id ?? `${span.lane}-${index}`,
      lane: span.lane,
      from,
      to,
      tone: laneSpanTone(span.tone),
      label: span.text,
    });
  });
  return out;
}

function chartMarks(marks: readonly PanelMark[]): LaneChartMark[] {
  const out: LaneChartMark[] = [];
  marks.forEach((mark, index) => {
    const at = isoAt(mark.at);
    if (!at) return;
    out.push({
      id: `${mark.lane}-${mark.ref}-${index}`,
      lane: mark.lane,
      at,
      label: markLabel(mark.ref),
    });
  });
  return out;
}

/** The axis: the block's `range`, else the bounds of its spans and marks. */
function timelineRange(block: PanelBlock): { from: number; to: number } | null {
  if (block.range && block.range.to > block.range.from) return block.range;
  const times = [
    ...(block.spans ?? []).flatMap(span => [span.from, span.to]),
    ...(block.marks ?? []).map(mark => mark.at),
  ].filter((value): value is number => typeof value === "number" && Number.isFinite(value));
  if (times.length === 0) return null;
  const from = Math.min(...times);
  const to = Math.max(...times);
  return to > from ? { from, to } : { from, to: from + 60_000 };
}

function legendFor(spans: readonly LaneChartSpan[]): LaneChartLegendItem[] {
  const present = new Set(spans.map(span => span.tone));
  return LEGEND_ORDER.filter(tone => present.has(tone)).map(tone => ({
    tone,
    label: LEGEND_LABELS[tone],
  }));
}

function formatCursor(ms: number): string {
  return new Date(ms).toLocaleTimeString(undefined, {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
}

function ReplayControls({ replay }: { replay: ReturnType<typeof usePanelReplay> }) {
  return (
    <>
      <Button
        aria-label={replay.playing ? "Pause replay" : "Play replay"}
        onClick={replay.togglePlay}
        size="icon-xs"
        type="button"
        variant="secondary"
      >
        {replay.playing ? (
          <Pause aria-hidden="true" className="size-3" />
        ) : (
          <Play aria-hidden="true" className="size-3" />
        )}
      </Button>
      <Button
        aria-label="Replay from the start"
        onClick={() => replay.selectPreset("start")}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <RotateCcw aria-hidden="true" className="size-3" />
      </Button>
      <Button
        aria-label={`Replay speed ${replay.speed}x`}
        onClick={replay.toggleSpeed}
        size="xs"
        type="button"
        variant="quiet"
      >
        {replay.speed}×
      </Button>
    </>
  );
}

/**
 * `timeline`: one lane per entry over a time axis, with spans, marks and, when the block asks for
 * `replay`, an operator-driven replay cursor (US-023 AC-1, AC-2). Each new cursor position goes to
 * the program as a `replay` event, so other blocks can show the state at that time.
 */
export function TimelineBlock({ block }: { block: PanelBlock }) {
  const { sendEvent } = usePanelBlockHost();
  const range = timelineRange(block);
  const initialRatio =
    range && typeof block.playhead === "number"
      ? (block.playhead - range.from) / (range.to - range.from)
      : 1;
  const replay = usePanelReplay(ratio => {
    if (!range) return;
    const at = Math.round(range.from + (range.to - range.from) * ratio);
    sendEvent?.(PANEL_REPLAY_HANDLER, panelReplayArgs(block.id, at, ratio >= 1));
  }, initialRatio);
  const lanes = block.lanes ?? [];
  if (!range || lanes.length === 0) {
    return (
      <div data-slot="panel-timeline-block">
        <Empty icon={ChartBar} size="compact" title="No activity yet." />
      </div>
    );
  }

  const spans = chartSpans(block.spans ?? []);
  const marks = chartMarks(block.marks ?? []);
  const replayable = block.replay === true;
  const cursor = replayable ? replay.ratio : initialRatio;
  const cursorMs = Math.round(range.from + (range.to - range.from) * cursor);
  const visibleMarks = marks.filter(mark => Date.parse(mark.at) <= cursorMs).length;

  return (
    <div
      className="min-w-0"
      data-replay={replayable ? "true" : undefined}
      data-slot="panel-timeline-block"
    >
      <LaneChart
        axisCaption={`${visibleMarks} ${visibleMarks === 1 ? "mark" : "marks"}`}
        cursor={cursor}
        lanes={lanes.map(lane => ({
          id: lane.id,
          title: lane.title,
          leading: <PanelMemberAvatar name={lane.title} size={22} />,
        }))}
        legend={legendFor(spans)}
        marks={marks}
        onCursorChange={replayable ? replay.scrubTo : undefined}
        range={{ from: new Date(range.from).toISOString(), to: new Date(range.to).toISOString() }}
        scrubberLabel="Replay position"
        scrubberLeading={replayable ? <ReplayControls replay={replay} /> : undefined}
        scrubberTrailing={
          replayable ? (
            <>
              <PillGroup
                aria-label="Replay position preset"
                items={POSITION_ITEMS}
                onChange={next => {
                  if (next !== "") replay.selectPreset(next);
                }}
                size="sm"
                value={replay.activePreset ?? ""}
              />
              {replay.activePreset !== "live" ? (
                <span className="shrink-0 text-micro text-subtle tabular-nums">
                  {formatCursor(cursorMs)}
                </span>
              ) : null}
            </>
          ) : undefined
        }
        spans={spans}
      />
    </div>
  );
}
