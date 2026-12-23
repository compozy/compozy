/** The attempts of one lane. A failure stays visible on a closed lane, at the time it happened. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";

import { cn, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { facts } from "../case-tracking-shared/format";
import {
  agentText,
  attemptDuration,
  attemptLabel,
  attemptTime,
  attemptTitle,
  outcomeCount,
  type CountedStatus,
} from "../case-tracking-shared/labels";
import { OutcomeMark } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";
import { badOutcomes, rankOf, type GroupRow } from "../case-tracking-shared/selectors";
import {
  attemptEnd,
  isDense,
  laneKey,
  laneOutcomes,
  type Lane,
  type TimeAxis,
} from "./lane-layout";

const MIN_PX = 18;
/** An attempt whose end is not recorded gets a fixed stub: a longer bar would claim a duration. */
const UNKNOWN_PX = 44;

const TONE: Partial<Record<CountedStatus, string>> = {
  failed: "border-destructive bg-surface-2",
  stalled: "border-warning bg-surface-2",
  needs_you: "border-attn bg-attn-tint",
  unknown: "border-dotted border-line-focus bg-transparent",
};

const markOf = (row: GroupRow): CountedStatus =>
  row.attempt.waiting_on === "operator" ? "needs_you" : rankOf(row.attempt);

function toneOf(row: GroupRow): string {
  const tone = TONE[markOf(row)];
  if (tone) return tone;
  return row.step.chosen_attempt_id === row.attempt.id && row.step.on_main_path
    ? "border-fg-2 bg-viz-bar"
    : "border-line-strong bg-surface-2";
}

function Bar({
  data,
  row,
  axis,
  width,
  slot,
  selected,
  onSelect,
}: {
  data: Case;
  row: GroupRow;
  axis: TimeAxis;
  width: number;
  /** Vertical share of a closed lane that several parallel attempts divide. */
  slot: { index: number; count: number };
  selected: boolean;
  onSelect: () => void;
}) {
  const locale = useLocale();
  const { attempt, step } = row;
  if (!attempt.started_at) return null;
  const end = attemptEnd(data, attempt);
  const start = axis.at(attempt.started_at) * width;
  const size = end === null ? UNKNOWN_PX : Math.max(MIN_PX, axis.at(end) * width - start);
  // A bar at the end of the axis keeps its smallest width inside the lane.
  const left = Math.max(0, Math.min(start, width - size));
  const thin = slot.count > 1;
  const status = attemptLabel(attempt, locale);
  const mark = markOf(row);
  const title = attemptTitle(attempt, locale);
  const time = attemptTime(attempt, locale) ?? "";
  const inside = mark === "completed" ? (attemptDuration(attempt, locale) ?? status) : status;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-label={m.cases_bar_name(
              { agent: agentText(step, locale), title, status, time },
              { locale }
            )}
            aria-pressed={selected}
            className={cn(
              "absolute z-10 flex items-center gap-1.5 overflow-hidden border text-micro font-medium text-fg outline-none transition-colors duration-fast hover:border-fg-strong focus-visible:shadow-focus-ring motion-reduce:transition-none",
              thin ? "rounded-xxs" : "rounded-xs",
              thin || size < 28 ? "justify-center px-0" : "px-1.5",
              toneOf(row),
              // Without a recorded end the bar stays open, so it claims no end.
              end === null && "rounded-r-none border-r-0 border-dotted bg-transparent",
              selected && "border-fg-strong shadow-focus-ring"
            )}
            data-attempt={attempt.id}
            data-nav={attempt.id}
            data-nav-group={`lane-${laneKey(step)}`}
            onClick={onSelect}
            style={{
              left,
              width: size,
              top: `calc(20% + ${(slot.index * 60) / slot.count}%)`,
              height: `calc(${60 / slot.count}% - ${thin ? 1 : 0}px)`,
            }}
            type="button"
          />
        }
      >
        {thin ? null : (
          <>
            {mark === "completed" ? null : <OutcomeMark className="size-3" status={mark} />}
            {size > inside.length * 6.5 + 34 ? (
              <span className="truncate tabular-nums">{inside}</span>
            ) : null}
          </>
        )}
      </TooltipTrigger>
      <TooltipContent className="max-w-72 whitespace-normal">
        <span className="flex flex-col gap-0.5">
          <span>{title}</span>
          <span className="text-muted-foreground">{facts([status, time])}</span>
        </span>
      </TooltipContent>
    </Tooltip>
  );
}

/** Parallel attempts share the height of a closed lane; attempts in sequence each take all of it. */
function slotsOf(data: Case, rows: readonly GroupRow[]) {
  const spans = rows.map(({ attempt }) => {
    const start = Date.parse(attempt.started_at ?? data.opened_at);
    return [start, attemptEnd(data, attempt) ?? start + 60_000] as const;
  });
  const overlap = spans.some((a, index) =>
    spans.slice(index + 1).some(b => a[0] < b[1] && b[0] < a[1])
  );
  return rows.map((_, index) => (overlap ? { index, count: rows.length } : { index: 0, count: 1 }));
}

/** Many attempts as one span with its counts. Opening the lane shows them one by one. */
function DenseSpan({
  data,
  lane,
  axis,
  width,
  onOpen,
}: {
  data: Case;
  lane: Lane;
  axis: TimeAxis;
  width: number;
  onOpen: () => void;
}) {
  const locale = useLocale();
  const starts = lane.steps.flatMap(step => step.first_started_at ?? []).toSorted();
  const ends = lane.steps.flatMap(step => step.last_ended_at ?? []).toSorted();
  const live = lane.steps.some(step => (step.status_totals.running ?? 0) > 0);
  const end = live ? data.updated_at : ends.at(-1);
  if (!starts[0] || !end) return null;
  const left = axis.at(starts[0]) * width;
  return (
    <button
      aria-hidden="true"
      className="absolute top-[20%] z-10 flex h-[60%] items-center gap-3 overflow-hidden rounded-xs border border-line-strong bg-surface-2 px-2 text-micro font-medium text-fg-2 hover:border-fg-strong"
      onClick={onOpen}
      style={{ left, width: Math.max(MIN_PX, axis.at(end) * width - left) }}
      tabIndex={-1}
      type="button"
    >
      {badOutcomes(laneOutcomes(lane)).map(({ status, count }) => (
        <span className="inline-flex shrink-0 items-center gap-1.5" key={status}>
          <OutcomeMark className="size-3" status={status} />
          {outcomeCount(status, count, locale)}
        </span>
      ))}
    </button>
  );
}

export function LaneRun({
  data,
  lane,
  axis,
  width,
  open,
  selectedId,
  onSelect,
  onOpen,
}: {
  data: Case;
  lane: Lane;
  axis: TimeAxis;
  width: number;
  open: boolean;
  selectedId: string | null;
  onSelect: (attemptId: string) => void;
  onOpen: () => void;
}) {
  // An open lane hands its attempts to the sub-lanes below it.
  if (width === 0 || (open && !lane.child)) return null;
  if (isDense(lane)) {
    return <DenseSpan axis={axis} data={data} lane={lane} onOpen={onOpen} width={width} />;
  }
  const slots = slotsOf(data, lane.rows);
  return lane.rows.map((row, index) => (
    <Bar
      axis={axis}
      data={data}
      key={row.attempt.id}
      onSelect={() => onSelect(row.attempt.id)}
      row={row}
      selected={selectedId === row.attempt.id}
      slot={slots[index] ?? { index: 0, count: 1 }}
      width={width}
    />
  ));
}
