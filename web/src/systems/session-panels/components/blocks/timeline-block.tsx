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

import type { PanelReplayPreset, usePanelReplay } from "../../hooks/use-panel-replay";
import { panelTimelineAt, usePanelTimeline } from "../../hooks/use-panel-timeline";
import { laneSpanTone, panelRefLabel, panelShortName } from "../../lib/panel-format";
import { laneArcsModel, laneMilestonesModel, panelIsoAt } from "../../lib/panel-viz-adapters";
import type { PanelBlock, PanelMark, PanelSpan } from "../../types";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelVizHelp } from "./panel-viz-parts";

const LEGEND_LABELS: Record<LaneChartSpanTone, string> = {
  running: "Active",
  done: "Done",
  attention: "Needs you",
  waiting: "Waiting",
  failed: "Failed",
};

/** The prototype key: these three always show, so the swatches read the same in every state. */
const LEGEND_CORE: readonly LaneChartSpanTone[] = ["running", "done", "attention"];
/** Extra tones show only when a span uses them. */
const LEGEND_EXTRA: readonly LaneChartSpanTone[] = ["waiting", "failed"];

// "" is no preset: the cursor sits between them and no segment reads as active.
const POSITION_ITEMS: { value: PanelReplayPreset | ""; label: string }[] = [
  { value: "start", label: "Start" },
  { value: "mid", label: "Mid" },
  { value: "live", label: "Live" },
];

function chartSpans(spans: readonly PanelSpan[]): LaneChartSpan[] {
  const out: LaneChartSpan[] = [];
  spans.forEach((span, index) => {
    const from = panelIsoAt(span.from);
    const to = panelIsoAt(span.to ?? span.from);
    if (!span.lane || !from || !to) return;
    const tone = laneSpanTone(span.tone);
    out.push({
      id: span.id ?? `${span.lane}-${index}`,
      lane: span.lane,
      from,
      to,
      tone,
      // Running work is still going, so its bar runs to the live edge whatever its `to` says.
      open: tone === "running",
      label: span.label ?? span.text,
      note: span.detail,
    });
  });
  return out;
}

function markTone(tone: string | undefined): LaneChartMark["tone"] {
  const span = laneSpanTone(tone);
  if (span === "attention") return "attention";
  if (span === "failed") return "failed";
  return undefined;
}

function chartMarks(marks: readonly PanelMark[]): LaneChartMark[] {
  const out: LaneChartMark[] = [];
  marks.forEach((mark, index) => {
    const at = panelIsoAt(mark.at);
    if (!at) return;
    out.push({
      id: `${mark.lane}-${mark.ref}-${index}`,
      lane: mark.lane,
      at,
      label: mark.label || panelRefLabel(mark.ref),
      tone: markTone(mark.tone),
    });
  });
  return out;
}

function legendFor(spans: readonly LaneChartSpan[]): LaneChartLegendItem[] {
  const present = new Set(spans.map(span => span.tone));
  const tones = [...LEGEND_CORE, ...LEGEND_EXTRA.filter(tone => present.has(tone))];
  return tones.map(tone => ({ tone, label: LEGEND_LABELS[tone] }));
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

function ReplayPosition({
  replay,
  cursorMs,
}: {
  replay: ReturnType<typeof usePanelReplay>;
  cursorMs: number;
}) {
  return (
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
  );
}

/**
 * One lane chart over a `timeline` or `lanes` block, with an operator-driven replay cursor when
 * the block asks for `replay` (US-023 AC-1, AC-2). Each new cursor position goes to the program as
 * a `replay` event, so other blocks can show the state at that time. `lanes` adds cross-lane arcs
 * and milestones.
 */
function PanelLaneChart({ block }: { block: PanelBlock }) {
  const { range, initialRatio, replay } = usePanelTimeline(block);
  const lanes = block.lanes ?? [];
  if (!range || lanes.length === 0) {
    return <Empty icon={ChartBar} size="compact" title="No activity yet." />;
  }

  const spans = chartSpans(block.spans ?? []);
  const marks = chartMarks(block.marks ?? []);
  const replayable = block.replay === true;
  const cursor = replayable ? replay.ratio : initialRatio;
  const cursorMs = panelTimelineAt(range, cursor);
  const visibleMarks = marks.filter(mark => Date.parse(mark.at) <= cursorMs).length;
  const caption =
    block.type === "lanes"
      ? `${lanes.length} ${lanes.length === 1 ? "lane" : "lanes"}`
      : `${visibleMarks} ${visibleMarks === 1 ? "mark" : "marks"}`;

  return (
    <LaneChart
      arcs={laneArcsModel(block)}
      axisCaption={caption}
      cursor={cursor}
      lanes={lanes.map(lane => ({
        id: lane.id,
        title: lane.title,
        shortTitle: panelShortName(lane),
        subtitle: lane.subtitle,
        leading: <PanelMemberAvatar name={lane.title} size={22} />,
      }))}
      legend={legendFor(spans)}
      marks={marks}
      milestones={laneMilestonesModel(block)}
      onCursorChange={replayable ? replay.scrubTo : undefined}
      range={{ from: new Date(range.from).toISOString(), to: new Date(range.to).toISOString() }}
      scrubberLabel="Replay position"
      scrubberLeading={replayable ? <ReplayControls replay={replay} /> : undefined}
      scrubberTrailing={
        replayable ? <ReplayPosition cursorMs={cursorMs} replay={replay} /> : undefined
      }
      spans={spans}
    />
  );
}

/** `timeline`: one lane per entry over a time axis, with spans and marks. */
export function TimelineBlock({ block }: { block: PanelBlock }) {
  return (
    <div
      className="min-w-0"
      data-replay={block.replay === true ? "true" : undefined}
      data-slot="panel-timeline-block"
    >
      <PanelLaneChart block={block} />
    </div>
  );
}

/**
 * `lanes`: the parallel timeline of `_uiux.md` S3.3, framed under its title, with handoff and
 * send-back arcs between lanes and milestone marks.
 */
export function LanesBlock({ block }: { block: PanelBlock }) {
  return (
    <section
      aria-label={block.title || "Parallel timeline"}
      className="flex min-w-0 flex-col gap-3"
      data-replay={block.replay === true ? "true" : undefined}
      data-slot="panel-lanes-block"
    >
      {block.title || block.subtitle ? (
        <div className="flex items-center gap-1">
          {block.title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{block.title}</h3>
          ) : null}
          <PanelVizHelp block={block} />
        </div>
      ) : null}
      {block.summary ? (
        <p className="m-0 text-small-body leading-relaxed text-muted-foreground">{block.summary}</p>
      ) : null}
      <div className="rounded-lg border border-line-soft bg-canvas-soft p-3.5">
        <PanelLaneChart block={block} />
      </div>
    </section>
  );
}
