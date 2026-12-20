import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Empty,
  LaneChart,
  type LaneChartLegendItem,
  type LaneChartMark,
  type LaneChartSpan,
  type LaneChartSpanTone,
  PillGroup,
  Slider,
  formatDuration,
} from "@compozy/ui";
import { ChartBar, Pause, Play, RotateCcw } from "@compozy/ui/icons";
import { use } from "react";

import { PanelGraphViewContext } from "../../contexts/panel-block-context";
import type { PanelReplayPreset, usePanelReplay } from "../../hooks/use-panel-replay";
import { panelTimelineAt, usePanelTimeline } from "../../hooks/use-panel-timeline";
import { laneSpanTone, panelRefLabel, panelShortName } from "../../lib/panel-format";
import {
  replayClock,
  replayConcurrency,
  replayEntries,
  timelineEntriesWithIds,
} from "../../lib/panel-timeline-replay";
import { laneArcsModel, laneMilestonesModel, panelIsoAt } from "../../lib/panel-viz-adapters";
import type { PanelBlock, PanelMark, PanelSpan } from "../../types";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelVizHelp } from "./panel-viz-parts";
import { TimelineInspector } from "./timeline-inspector";

const LEGEND_LABELS: Record<LaneChartSpanTone, typeof m.panels_done> = {
  running: m.panels_active,
  done: m.panels_done,
  attention: m.panels_needs_you,
  waiting: m.panels_waiting,
  failed: m.panels_failed_2,
};

/** The prototype key: these three always show, so the swatches read the same in every state. */
const LEGEND_CORE: readonly LaneChartSpanTone[] = ["running", "done", "attention"];
/** Extra tones show only when a span uses them. */
const LEGEND_EXTRA: readonly LaneChartSpanTone[] = ["waiting", "failed"];

// "" is no preset: the cursor sits between them and no segment reads as active.

function chartSpans(spans: readonly PanelSpan[]): LaneChartSpan[] {
  const out: LaneChartSpan[] = [];
  const keyed = timelineEntriesWithIds(spans, span => [
    "turn",
    span.lane,
    span.from,
    span.ref,
    span.label ?? span.text,
  ]);
  keyed.forEach(({ entry: span, id }) => {
    const from = panelIsoAt(span.from);
    const to = panelIsoAt(span.to ?? span.from);
    if (!span.lane || !from || !to) return;
    const tone = laneSpanTone(span.tone);
    out.push({
      id,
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
  const keyed = timelineEntriesWithIds(marks, mark => ["mark", mark.lane, mark.ref, mark.at]);
  keyed.forEach(({ entry: mark, id }) => {
    const at = panelIsoAt(mark.at);
    if (!at) return;
    out.push({
      id,
      lane: mark.lane,
      at,
      label: mark.label || panelRefLabel(mark.ref),
      tone: markTone(mark.tone),
    });
  });
  return out;
}

function legendFor(spans: readonly LaneChartSpan[], locale: Locale): LaneChartLegendItem[] {
  const present = new Set(spans.map(span => span.tone));
  const tones = [...LEGEND_CORE, ...LEGEND_EXTRA.filter(tone => present.has(tone))];
  return tones.map(tone => ({ tone, label: LEGEND_LABELS[tone]({}, { locale }) }));
}

function ReplayControls({ replay }: { replay: ReturnType<typeof usePanelReplay> }) {
  const locale = useLocale();

  return (
    <>
      <Button
        aria-label={
          replay.playing
            ? m.panels_pause_replay({}, { locale })
            : m.panels_play_replay({}, { locale })
        }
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
        aria-label={m.panels_replay_from_the_start({}, { locale })}
        onClick={() => replay.selectPreset("start")}
        size="icon-xs"
        type="button"
        variant="quiet"
      >
        <RotateCcw aria-hidden="true" className="size-3" />
      </Button>
      <Button
        aria-label={m.panels_replay_speed_speed_x({ speed: replay.speed }, { locale })}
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

function TimelinePlayback({
  timeline,
  spans,
  cursorMs,
  historical,
}: {
  timeline: ReturnType<typeof usePanelTimeline>;
  spans: readonly LaneChartSpan[];
  cursorMs: number;
  historical: boolean;
}) {
  const locale = useLocale();
  const positionItems: { value: PanelReplayPreset | ""; label: string }[] = [
    { value: "start", label: m.panels_start({}, { locale }) },
    { value: "mid", label: m.panels_midpoint({}, { locale }) },
    { value: "live", label: m.panels_live({}, { locale }) },
  ];

  const { range, replay } = timeline;
  if (!range) return null;
  const { from, to } = range;
  const { active, peak, points } = replayConcurrency(spans, from, cursorMs);
  const x = (at: number) => ((at - from) / (to - from)) * 1000;
  const y = (value: number) => 36 - (value / Math.max(1, peak)) * 32;
  const trace = [
    "M0 36",
    ...points.map(point => `H${x(point.at)}V${y(point.active)}`),
    `H${x(cursorMs)}`,
  ].join(" ");
  const presets = historical
    ? positionItems.map(item =>
        item.value === "live" ? { ...item, label: m.panels_end({}, { locale }) } : item
      )
    : positionItems;
  return (
    <section
      aria-label={m.panels_activity_replay({}, { locale })}
      className="flex min-w-0 flex-col gap-2.5"
    >
      <div className="flex flex-wrap items-baseline justify-between gap-x-2 gap-y-1 text-meta tabular-nums">
        <div className="flex flex-wrap items-baseline gap-x-1.5 gap-y-0.5">
          <strong className="text-base font-medium text-brand-strong">{active}</strong>
          <span className="text-fg">{m.panels_active_2({}, { locale })}</span>
          <span className="text-muted-foreground">
            {m.panels_peak({}, { locale })} {peak}
          </span>
          <span className="text-micro text-subtle">
            {m.panels_visible_lanes_in_this_window({}, { locale })}
          </span>
        </div>
        <span className="font-mono text-micro text-muted-foreground">
          {replayClock(cursorMs, locale)} · {formatDuration(cursorMs - from)} /{" "}
          {formatDuration(to - from)}
        </span>
      </div>
      <div className="px-1.5">
        <svg
          className="block h-9 w-full overflow-visible text-brand-strong"
          role="img"
          aria-label={m.panels_concurrent_spans_on_visible_lanes_in_this_window(
            { active, peak },
            { locale }
          )}
          viewBox="0 0 1000 36"
          preserveAspectRatio="none"
        >
          {[250, 500, 750].map(at => (
            <path
              key={at}
              d={`M${at} 0V36`}
              className="stroke-line"
              vectorEffect="non-scaling-stroke"
              strokeDasharray="2 3"
            />
          ))}
          <path d={`${trace}V36Z`} fill="currentColor" fillOpacity={0.12} />
          <path
            d={trace}
            fill="none"
            stroke="currentColor"
            strokeWidth={1.5}
            vectorEffect="non-scaling-stroke"
          />
          <path
            d={`M${x(cursorMs)} 0V36`}
            stroke="currentColor"
            vectorEffect="non-scaling-stroke"
          />
        </svg>
        <Slider<number>
          aria-label={m.panels_replay_position({}, { locale })}
          className="-mx-1.5 data-horizontal:w-[calc(100%+0.75rem)] [&_[data-slot=slider-range]]:bg-brand-strong/85 [&_[data-slot=slider-thumb]]:border-brand-strong"
          getAriaValueText={() => replayClock(cursorMs, locale)}
          min={0}
          max={100}
          value={Math.round(replay.ratio * 100)}
          onValueChange={next => replay.scrubTo(next / 100)}
        />
      </div>
      <div className="flex flex-wrap items-center justify-between gap-1">
        <div className="flex items-center gap-1">
          <ReplayControls replay={replay} />
        </div>
        <PillGroup
          aria-label={m.panels_replay_position_preset({}, { locale })}
          items={presets}
          onChange={next => {
            if (next !== "") replay.selectPreset(next);
          }}
          size="sm"
          value={replay.activePreset ?? ""}
        />
      </div>
    </section>
  );
}

function timelinePresentation(block: PanelBlock, paired: boolean): "empty" | "turns" | "chart" {
  if (block.playhead == null && !block.lanes?.length) return "empty";
  if (!paired || !block.replay || block.type !== "timeline") return "chart";
  if (block.arcs?.length || block.milestones?.length) return "chart";
  if (block.playhead == null && !block.spans?.length && !block.marks?.length && !block.window) {
    return "empty";
  }
  return "turns";
}

function timelineAxisCaption(
  block: PanelBlock,
  marks: readonly LaneChartMark[],
  cursorMs: number,
  locale: Locale
) {
  if (block.type === "lanes") {
    const count = block.lanes?.length ?? 0;
    return `${count} ${count === 1 ? m.panels_lane({}, { locale }) : m.panels_lanes({}, { locale })}`;
  }
  const visible = marks.filter(mark => Date.parse(mark.at) <= cursorMs).length;
  return `${visible} ${visible === 1 ? m.panels_mark_count({}, { locale }) : m.panels_marks({}, { locale })}`;
}

/**
 * One lane chart over a `timeline` or `lanes` block, with an operator-driven replay cursor when
 * the block asks for `replay` (US-023 AC-1, AC-2). Each new cursor position goes to the program as
 * a `replay` event, so other blocks can show the state at that time. `lanes` adds cross-lane arcs
 * and milestones.
 */
function PanelLaneChart({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  const paired = use(PanelGraphViewContext) !== null;
  const timeline = usePanelTimeline(block);
  const { range, initialRatio, replay } = timeline;
  const presentation = timelinePresentation(block, paired);
  if (!range || presentation === "empty") {
    return (
      <Empty icon={ChartBar} size="compact" title={m.panels_no_activity_yet({}, { locale })} />
    );
  }

  const lanes = block.lanes ?? [];
  const known = new Set(lanes.map(lane => lane.id));
  const spans = chartSpans(block.spans ?? []).filter(span => known.has(span.lane));
  const marks = chartMarks(block.marks ?? []).filter(mark => known.has(mark.lane));
  const replayable = block.replay === true;
  const cursor = replayable ? replay.ratio : initialRatio;
  const cursorMs = panelTimelineAt(range, cursor);
  const historical = !!block.window && block.window.last < block.window.total;
  return (
    <div className="flex min-w-0 flex-col gap-4">
      {replayable ? (
        <TimelinePlayback
          timeline={timeline}
          spans={spans}
          cursorMs={cursorMs}
          historical={historical}
        />
      ) : null}
      {presentation === "turns" ? (
        <TimelineInspector
          lanes={lanes}
          entries={replayEntries(spans, marks, range.from, cursorMs, locale)}
          range={range}
          cursorMs={cursorMs}
          onSeek={historical ? replay.jumpToHistory : replay.scrubTo}
        />
      ) : (
        <LaneChart
          arcs={laneArcsModel(block)}
          axisCaption={timelineAxisCaption(block, marks, cursorMs, locale)}
          cursor={cursor}
          lanes={lanes.map(lane => ({
            id: lane.id,
            title: lane.title,
            shortTitle: panelShortName(lane),
            subtitle: lane.subtitle,
            leading: <PanelMemberAvatar name={lane.title} size={22} />,
          }))}
          legend={legendFor(spans, locale)}
          marks={marks}
          milestones={laneMilestonesModel(block)}
          range={{ from: new Date(range.from).toISOString(), to: new Date(range.to).toISOString() }}
          spans={spans}
        />
      )}
    </div>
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
      <PanelLaneChart
        key={block.window && block.window.last < block.window.total ? block.window.first : "latest"}
        block={block}
      />
    </div>
  );
}

/**
 * `lanes`: the parallel timeline of `_uiux.md` S3.3, framed under its title, with handoff and
 * send-back arcs between lanes and milestone marks.
 */
export function LanesBlock({ block }: { block: PanelBlock }) {
  const locale = useLocale();

  return (
    <section
      aria-label={block.title || m.panels_parallel_timeline({}, { locale })}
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
