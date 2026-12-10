import {
  Button,
  HelpTip,
  LaneChart,
  cn,
  type LaneChartLane,
  type LaneChartLegendItem,
} from "@compozy/ui";
import { Pause, Play } from "@compozy/ui/icons";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import type { ActivityDataset, ActivityLaneFixture } from "../spec-cycle-shared/fixtures/activity";
import { formatActivityClock } from "./activity-story";
import type { useActivityReplay } from "./hooks/use-activity-replay";

export type ActivityReplay = ReturnType<typeof useActivityReplay>;

const LEGEND_ITEMS: readonly LaneChartLegendItem[] = [
  { tone: "running", label: "Active" },
  { tone: "done", label: "Done" },
  { tone: "attention", label: "Needs you" },
];

const REPLAY_STOPS = [
  { label: "Start", at: 0.15 },
  { label: "Mid", at: 0.55 },
  { label: "Live", at: 1 },
] as const;

function plainLaneTitle(title: string): string {
  return title.replace(/^Repair:\s*S\d+\s+/i, "Fix · ").replace(/^S\d+\s+/i, "");
}

function plainSpanLabel(label: string): string {
  return label
    .replace(/^S\d+\s+/i, "")
    .replace(/\bslices\b/gi, "parts")
    .replace(/\bFix F-\d+\b/i, "Fix");
}

function modelNote(lane: ActivityLaneFixture | undefined): string | undefined {
  if (lane?.subtitle && lane.subtitle !== "60 sessions total") return `Model: ${lane.subtitle}`;
  return lane?.subtitle;
}

/** Maps fixture lanes to chart lanes with plain titles and generated avatars. */
function toChartLanes(dataset: ActivityDataset): LaneChartLane[] {
  return dataset.lanes.map(lane => {
    const label = plainLaneTitle(lane.title);
    return {
      id: lane.id,
      title: label,
      leading: (
        <AgentAvatar
          appearance={{ avatar: "generated", seed: lane.avatarSeed }}
          label={label}
          quietIdle
          size={22}
          still
        />
      ),
    };
  });
}

/** Maps fixture spans to chart spans with plain labels and the lane model in the note. */
function toChartSpans(dataset: ActivityDataset) {
  const laneById = new Map(dataset.lanes.map(lane => [lane.id, lane]));
  return dataset.spans.map(span => {
    const noteParts = [span.note, modelNote(laneById.get(span.lane))].filter(Boolean);
    return {
      ...span,
      label: span.label === undefined ? undefined : plainSpanLabel(span.label),
      note: noteParts.join(" · "),
    };
  });
}

function ReplayLeading({ replay }: { replay: ActivityReplay }) {
  return (
    <div className="flex items-center gap-1">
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
        aria-label={`Playback speed ${replay.speed}x`}
        onClick={replay.cycleSpeed}
        size="xs"
        type="button"
        variant="quiet"
      >
        {replay.speed}×
      </Button>
    </div>
  );
}

function ReplayTrailing({ replay, cursorMs }: { replay: ActivityReplay; cursorMs: number }) {
  return (
    <div className="flex items-center gap-1">
      {REPLAY_STOPS.map(stop => {
        const active = Math.abs(replay.cursor - stop.at) < 0.04;
        return (
          <button
            className={cn(
              "rounded-xs px-1.5 py-0.5 text-xs tabular-nums outline-none transition-colors duration-fast focus-visible:shadow-focus-ring",
              active
                ? "bg-selected font-medium text-fg-strong"
                : "text-muted-foreground hover:bg-surface-2 hover:text-fg"
            )}
            key={stop.label}
            onClick={() => replay.jumpTo(stop.at)}
            type="button"
          >
            {stop.label}
          </button>
        );
      })}
      <span className="ml-1 font-mono text-mono-id text-subtle tabular-nums">
        {formatActivityClock(cursorMs)}
      </span>
    </div>
  );
}

/** Always-visible parallel timeline with the replay scrubber controls. */
export function ActivityTimelineSection({
  dataset,
  replay,
  cursorMs,
  highlightNote,
  defaultInspectedSpanId,
}: {
  dataset: ActivityDataset;
  replay: ActivityReplay;
  cursorMs: number;
  highlightNote?: string;
  defaultInspectedSpanId?: string | null;
}) {
  return (
    <section
      aria-label="Parallel timeline"
      className="flex flex-col gap-3"
      data-slot="activity-timeline"
    >
      <div className="flex items-center gap-1">
        <h3 className="m-0 text-meta font-medium text-muted-foreground">Parallel timeline</h3>
        <HelpTip label="About parallel timeline replay">
          Shows each part and reviewer on one shared clock. Drag the slider or press Play to replay
          earlier rounds. Click any bar to see its model and notes.
        </HelpTip>
      </div>

      {highlightNote ? (
        <p className="m-0 text-small-body leading-relaxed text-muted-foreground">{highlightNote}</p>
      ) : null}

      <div className="rounded-lg border border-line-soft bg-canvas-soft p-3.5">
        <LaneChart
          arcs={dataset.arcs}
          axisCaption={`${dataset.lanes.length} lanes`}
          cursor={replay.cursor}
          defaultInspectedSpanId={defaultInspectedSpanId}
          lanes={toChartLanes(dataset)}
          legend={LEGEND_ITEMS}
          milestones={dataset.milestones}
          onCursorChange={replay.setCursor}
          range={dataset.range}
          scrubberLabel="Replay timeline position"
          scrubberLeading={<ReplayLeading replay={replay} />}
          scrubberTrailing={<ReplayTrailing cursorMs={cursorMs} replay={replay} />}
          spans={toChartSpans(dataset)}
        />
      </div>
    </section>
  );
}
