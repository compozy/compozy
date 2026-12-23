/**
 * Agent lanes over time. `LaneChart` cannot draw a link by evidence, open a lane into its runs or
 * show a run whose end is unknown, so the draft draws its own lanes with the same tokens.
 */
import { ChevronRight } from "@compozy/ui/icons";

import { cn, useMeasure } from "@compozy/ui";

import { clock, duration, plural } from "../case-tracking-shared/labels";
import { EVIDENCE_DASH, EVIDENCE_STROKE } from "../case-tracking-shared/evidence-style";
import { OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";
import type { CaseViewModel } from "../case-tracking-shared/use-case-view";
import { LaneRun } from "./lane-run";
import {
  buildAxis,
  buildHandOvers,
  buildLanes,
  LANE_H,
  laneOutcomes,
  type HandOver,
  type Lane,
  type TimeAxis,
} from "./lane-layout";

/** Length of a loose end: it stops short of the lane above. */
const LOOSE_PX = 38;

const middle = (lane: number) => lane * LANE_H + LANE_H / 2;

const GRID = "grid grid-cols-[2.75rem_minmax(0,1fr)] @2xl/case:grid-cols-[14.5rem_minmax(0,1fr)]";

function Axis({ axis }: { axis: TimeAxis }) {
  return (
    <div className={GRID}>
      <span />
      <div aria-hidden="true" className="relative h-7">
        {axis.ticks.map(tick => (
          <span
            className="absolute top-1 -translate-x-1/2 text-micro text-subtle tabular-nums"
            key={tick}
            style={{ left: `${axis.at(tick) * 100}%` }}
          >
            {clock(new Date(tick).toISOString())}
          </span>
        ))}
        {axis.folds.map(fold => (
          <span
            className="absolute top-1 -translate-x-1/2 text-micro font-medium whitespace-nowrap text-fg-2 tabular-nums"
            key={fold.from}
            style={{ left: `${((fold.left + fold.right) / 2) * 100}%` }}
          >
            {duration(fold.to - fold.from)} idle
          </span>
        ))}
      </div>
    </div>
  );
}

function LaneLabel({ lane, open, onToggle }: { lane: Lane; open: boolean; onToggle: () => void }) {
  if (lane.child) {
    const [row] = lane.rows;
    return (
      <div className="flex min-w-0 items-center gap-2 pr-3 pl-4 @2xl/case:pl-10">
        <span className="hidden min-w-0 truncate text-xs text-muted-foreground @2xl/case:block">
          {row?.attempt.title}
        </span>
      </div>
    );
  }
  const face = (
    <>
      <StepFace size={24} step={lane.step} />
      <span className="hidden min-w-0 flex-1 flex-col @2xl/case:flex">
        <span className="truncate text-small-body font-medium text-fg-strong">
          {lane.step.label}
        </span>
        {lane.foldable ? (
          <span className="flex items-center gap-2 text-xs whitespace-nowrap text-muted-foreground tabular-nums">
            {plural(lane.rows.length, "attempt", "attempts")}
            {laneOutcomes(lane).map(({ status, count }) => (
              <span className="inline-flex items-center gap-1" key={status}>
                <OutcomeMark className="size-3" status={status} />
                {count}
              </span>
            ))}
          </span>
        ) : null}
      </span>
    </>
  );
  if (!lane.foldable) return <div className="flex min-w-0 items-center gap-2.5 pr-3">{face}</div>;
  return (
    <button
      aria-expanded={open}
      aria-label={`${lane.step.label}, ${plural(lane.rows.length, "attempt", "attempts")}`}
      className="flex min-w-0 items-center gap-2.5 rounded-md pr-3 text-left outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
      onClick={onToggle}
      type="button"
    >
      {face}
      <ChevronRight
        aria-hidden="true"
        className={cn(
          "hidden size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none @2xl/case:block",
          open && "rotate-90"
        )}
      />
    </button>
  );
}

function PointMark({ data, lane, axis }: { data: Case; lane: Lane; axis: TimeAxis }) {
  const origin = lane.step.kind === "origin";
  const time = origin ? data.opened_at : data.outcome?.at;
  if (!time) return null;
  const x = axis.at(time);
  const text = origin
    ? data.origin.signals.length === 1
      ? data.origin.signals[0]?.title
      : plural(data.origin.signals.length, "signal", "signals")
    : data.outcome?.label;
  return (
    <span
      className={cn(
        "absolute top-1/2 z-10 flex max-w-[60%] -translate-y-1/2 items-center gap-2 text-xs text-fg-2",
        !origin && "flex-row-reverse"
      )}
      style={origin ? { left: `${x * 100}%` } : { right: `${(1 - x) * 100}%` }}
    >
      <span aria-hidden="true" className="size-2 shrink-0 rotate-45 rounded-xxs bg-fg-2" />
      <span className="truncate rounded-xs bg-canvas-soft px-1">{text}</span>
    </span>
  );
}

function HandOvers({
  items,
  axis,
  width,
  height,
}: {
  items: readonly HandOver[];
  axis: TimeAxis;
  width: number;
  height: number;
}) {
  return (
    <svg
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 overflow-visible"
      height={height}
      width={width}
    >
      {items.map(item => {
        const x = axis.at(item.at) * width;
        const down = item.fromLane === null || item.toLane > item.fromLane;
        const from =
          item.fromLane === null
            ? middle(item.toLane) - LOOSE_PX
            : middle(item.fromLane) + (down ? 12 : -12);
        const to = middle(item.toLane) + (down ? -14 : 14);
        return (
          <g key={item.id} opacity={item.main || item.evidence !== "recorded" ? 1 : 0.6}>
            <line
              stroke={EVIDENCE_STROKE[item.evidence]}
              strokeDasharray={EVIDENCE_DASH[item.evidence]}
              strokeLinecap="round"
              strokeWidth={item.evidence === "unknown" ? 2 : item.main ? 1.75 : 1.25}
              x1={x}
              x2={x}
              y1={from}
              y2={to}
            />
            <path
              d={
                down
                  ? `M${x - 3.5} ${to - 4}L${x} ${to}L${x + 3.5} ${to - 4}`
                  : `M${x - 3.5} ${to + 4}L${x} ${to}L${x + 3.5} ${to + 4}`
              }
              fill="none"
              stroke={EVIDENCE_STROKE[item.evidence]}
              strokeLinecap="round"
              strokeWidth="1.5"
            />
            {item.evidence === "unknown" ? (
              <text
                className="fill-muted-foreground text-xs"
                textAnchor="end"
                x={x - 6}
                y={from + 6}
              >
                ?
              </text>
            ) : null}
          </g>
        );
      })}
    </svg>
  );
}

export function CaseLanes({ model }: { model: CaseViewModel }) {
  const { data, view, openGroups, selectedId } = model;
  const [ref, bounds] = useMeasure<HTMLDivElement>();
  const agentOf = (stepId: string) =>
    data.steps.find(step => step.id === stepId)?.agent_name ?? stepId;
  const open = new Set((view === "all" ? data.main_path : [...openGroups]).map(agentOf));
  const lanes = buildLanes(data, open);
  const axis = buildAxis(data);
  const handOvers = buildHandOvers(data, lanes);
  return (
    <section aria-label="Timeline of this case" className="flex min-w-0 flex-col">
      <Axis axis={axis} />
      <div className="relative">
        <ol className="m-0 list-none divide-y divide-line-soft border-y border-line-soft p-0">
          {lanes.map(lane => (
            <li className={GRID} key={lane.id} style={{ height: LANE_H }}>
              <LaneLabel
                lane={lane}
                onToggle={() => {
                  const stop = data.main_path.find(id => agentOf(id) === lane.id);
                  if (view === "path" && stop) model.toggleGroup(stop);
                }}
                open={open.has(lane.id)}
              />
              <div className="relative min-w-0">
                {lane.rows.length === 0 ? (
                  <PointMark axis={axis} data={data} lane={lane} />
                ) : (
                  <LaneRun
                    axis={axis}
                    data={data}
                    lane={lane}
                    onSelect={model.select}
                    open={open.has(lane.id)}
                    selectedId={selectedId}
                    width={bounds.width}
                  />
                )}
              </div>
            </li>
          ))}
        </ol>
        <div className={cn(GRID, "pointer-events-none absolute inset-0")}>
          <span />
          <div className="relative" ref={ref}>
            {axis.folds.map(fold => (
              <div
                className="absolute inset-y-0 border-x border-dashed border-line-strong bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_3px,transparent_3px_9px)]"
                key={fold.from}
                style={{
                  left: `${fold.left * 100}%`,
                  width: `${(fold.right - fold.left) * 100}%`,
                }}
              />
            ))}
            <HandOvers
              axis={axis}
              height={lanes.length * LANE_H}
              items={handOvers}
              width={bounds.width}
            />
          </div>
        </div>
      </div>
    </section>
  );
}
