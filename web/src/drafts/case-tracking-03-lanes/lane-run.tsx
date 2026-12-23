/** The runs of one lane. A failed run stays visible on a folded lane, at the time it happened. */
import { cn, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import { attemptDuration, attemptLabel, clock } from "../case-tracking-shared/labels";
import { OutcomeMark } from "../case-tracking-shared/marks";
import type { AttemptStatus, Case } from "../case-tracking-shared/model";
import type { GroupRow } from "../case-tracking-shared/selectors";
import { runEnd, type Lane, type TimeAxis } from "./lane-layout";

const MIN_PX = 18;
/** A run whose end is not known gets a fixed stub: a longer bar would claim a duration. */
const UNKNOWN_PX = 44;

const TONE: Partial<Record<AttemptStatus, string>> = {
  failed: "border-destructive bg-surface-2",
  stalled: "border-warning bg-surface-2",
  waiting: "border-attn bg-attn-tint",
  unknown: "border-dotted border-line-focus bg-transparent",
  interrupted: "border-line-strong bg-surface-2",
};

function toneOf(row: GroupRow): string {
  const tone = TONE[row.attempt.status];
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
  /** Vertical share of a folded lane that several parallel runs divide. */
  slot: { index: number; count: number };
  selected: boolean;
  onSelect: () => void;
}) {
  const { attempt, step } = row;
  if (!attempt.started_at) return null;
  const left = axis.at(attempt.started_at) * width;
  const size =
    attempt.status === "unknown"
      ? UNKNOWN_PX
      : Math.max(MIN_PX, axis.at(runEnd(data, row)) * width - left);
  const thin = slot.count > 1;
  const length = attemptDuration(attempt);
  const label = attemptLabel(attempt);
  const inside = attempt.status === "completed" ? (length ?? label) : label;
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            aria-label={`${step.label}: ${attempt.title}. ${label}`}
            aria-pressed={selected}
            className={cn(
              "absolute z-10 flex items-center gap-1.5 overflow-hidden border text-micro font-medium text-fg outline-none transition-colors duration-fast hover:border-fg-strong focus-visible:shadow-focus-ring motion-reduce:transition-none",
              thin ? "rounded-xxs px-0" : "rounded-xs px-1.5",
              toneOf(row),
              selected && "border-fg-strong shadow-focus-ring"
            )}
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
            {attempt.status === "completed" ? null : (
              <OutcomeMark className="size-3" status={attempt.status} />
            )}
            {size > inside.length * 6.5 + 34 ? (
              <span className="truncate tabular-nums">{inside}</span>
            ) : null}
          </>
        )}
      </TooltipTrigger>
      <TooltipContent className="max-w-72 whitespace-normal">
        <span className="flex flex-col gap-0.5">
          <span>{attempt.title}</span>
          <span className="text-muted-foreground">
            {label}, {clock(attempt.started_at)}
            {length ? `, ${length}` : ", no end recorded"}
          </span>
        </span>
      </TooltipContent>
    </Tooltip>
  );
}

/** Parallel runs share the height of a folded lane; runs in sequence each take all of it. */
function slotsOf(data: Case, rows: readonly GroupRow[]) {
  const span = (row: GroupRow) =>
    [Date.parse(row.attempt.started_at ?? data.opened_at), runEnd(data, row)] as const;
  const overlap = rows.some((row, index) =>
    rows.slice(index + 1).some(other => {
      const [a, b] = [span(row), span(other)];
      return a[0] < b[1] && b[0] < a[1];
    })
  );
  return rows.map((_, index) => (overlap ? { index, count: rows.length } : { index: 0, count: 1 }));
}

export function LaneRun({
  data,
  lane,
  axis,
  width,
  open,
  selectedId,
  onSelect,
}: {
  data: Case;
  lane: Lane;
  axis: TimeAxis;
  width: number;
  open: boolean;
  selectedId: string | null;
  onSelect: (attemptId: string) => void;
}) {
  // An open agent lane hands its runs to the sub-lanes below it.
  if (width === 0 || (open && !lane.child)) return null;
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
