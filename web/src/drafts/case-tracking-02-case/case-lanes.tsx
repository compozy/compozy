/**
 * Agent lanes over time. `LaneChart` cannot draw a link by evidence, open a lane into its attempts,
 * draw a loose end or stack its labels, so the draft draws its own lanes with the same tokens.
 */
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { ChevronRight } from "@compozy/ui/icons";

import { cn, useMeasure } from "@compozy/ui";

import { clock, day, duration, number, plural } from "../case-tracking-shared/format";
import {
  attemptsLabel,
  attemptTime,
  attemptTitle,
  outcomeCount,
  outcomeLabel,
  stepLabel,
} from "../case-tracking-shared/labels";
import { OutcomeMark, StepFace } from "../case-tracking-shared/marks";
import type { Case } from "../case-tracking-shared/model";
import { badOutcomes } from "../case-tracking-shared/selectors";
import { outcomeOf } from "../case-tracking-shared/statement";
import { useRovingRegion } from "../case-tracking-shared/use-roving-region";
import { useTextScale } from "../case-tracking-shared/use-text-scale";
import { AttemptPager } from "./attempt-group";
import { LaneConnectors } from "./lane-connectors";
import {
  buildAxis,
  buildHandOvers,
  buildLanes,
  isFoldable,
  laneOutcomes,
  ticksThatFit,
  type Lane,
  type TimeAxis,
  type TimeFold,
} from "./lane-layout";
import { LaneRun } from "./lane-run";
import type { CaseViewModel } from "./use-case-view";

/** Below this content width a lane puts its label above its bar. It grows with the text. */
const STACK_BELOW = 480;
/** Room that the sentence of a folded span needs. */
const FOLD_TEXT_PX = 190;

const WIDE = "grid grid-cols-[calc(18rem*var(--user-text-scale)+1.5rem)_minmax(0,1fr)]";
const LANE_HEIGHT = "h-[calc(3rem*var(--user-text-scale))]";

function foldText(fold: TimeFold, short: boolean, locale: Locale): string {
  if (!fold.complete) return m.cases_idle_open({}, { locale });
  const length = duration(fold.to - fold.from, locale);
  return short ? length : m.cases_idle_complete({ duration: length }, { locale });
}

function Axis({ axis, width, scale }: { axis: TimeAxis; width: number; scale: number }) {
  const locale = useLocale();
  const room = FOLD_TEXT_PX * scale;
  const centers = axis.folds.map(fold => ((fold.left + fold.right) / 2) * width);
  const tight = centers.some((x, index) => index > 0 && x - (centers[index - 1] ?? 0) < room);
  const days = new Set(axis.ticks.map(tick => day(new Date(tick).toISOString(), locale)));
  const ticks = ticksThatFit(axis, width, (days.size > 1 ? 88 : 38) * scale);
  return (
    <div aria-hidden="true" className="relative h-[calc(2.5rem*var(--user-text-scale))]">
      {axis.folds.map((fold, index) => (
        <span
          className="absolute top-0 -translate-x-1/2 text-micro font-medium whitespace-nowrap text-fg-2 tabular-nums"
          key={fold.from}
          style={{
            left: tight
              ? centers[index]
              : Math.max(room / 2, Math.min(centers[index] ?? 0, width - room / 2)),
          }}
          title={foldText(fold, false, locale)}
        >
          {foldText(fold, tight, locale)}
        </span>
      ))}
      {ticks.map(tick => {
        const iso = new Date(tick).toISOString();
        return (
          <span
            className="absolute bottom-1 -translate-x-1/2 text-micro whitespace-nowrap text-subtle tabular-nums"
            key={tick}
            style={{ left: `${axis.at(tick) * 100}%` }}
          >
            {days.size > 1 ? `${day(iso, locale)}, ${clock(iso, locale)}` : clock(iso, locale)}
          </span>
        );
      })}
    </div>
  );
}

/** What went wrong in a lane, next to its name, so it stays visible while the lane is closed. */
function LaneOutcomes({ lane }: { lane: Lane }) {
  const locale = useLocale();
  return badOutcomes(laneOutcomes(lane)).map(({ status, count }) => (
    <span
      className="inline-flex shrink-0 items-center gap-1 text-xs font-normal text-muted-foreground tabular-nums"
      key={status}
      title={outcomeCount(status, count, locale)}
    >
      <OutcomeMark className="size-3" status={status} />
      <span aria-hidden="true">{number(count, locale)}</span>
      <span className="sr-only">{outcomeCount(status, count, locale)}</span>
    </span>
  ));
}

function LaneLabel({
  data,
  lane,
  open,
  stacked,
  onToggle,
}: {
  data: Case;
  lane: Lane;
  open: boolean;
  stacked: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();
  const [row] = lane.rows;
  const time = row && lane.total === 1 ? attemptTime(row.attempt, locale) : null;
  if (lane.child) {
    return (
      <div className={cn("flex min-w-0 flex-col justify-center pr-3", stacked ? "pl-3" : "pl-9")}>
        <span className="truncate text-xs text-fg-2">
          {row ? attemptTitle(row.attempt, locale) : null}
        </span>
        <span className="truncate text-xs text-subtle tabular-nums">{time}</span>
      </div>
    );
  }
  const attempts = isFoldable(lane) ? attemptsLabel(lane.steps, locale) : null;
  const face = (
    <>
      <StepFace result={outcomeOf(data, lane.step)} size={24} step={lane.step} />
      <span className="flex min-w-0 flex-1 flex-col">
        <span
          className={cn(
            "flex min-w-0 items-center gap-x-2 text-small-body font-medium text-fg-strong",
            stacked && "flex-wrap"
          )}
        >
          <span className={cn("min-w-0", stacked ? "wrap-break-word" : "truncate")}>
            {stepLabel(data, lane.step, locale)}
          </span>
          {isFoldable(lane) ? <LaneOutcomes lane={lane} /> : null}
        </span>
        {attempts ? (
          <span className="truncate text-xs text-muted-foreground tabular-nums" title={attempts}>
            {attempts}
          </span>
        ) : null}
        {stacked && time ? <span className="text-xs text-subtle tabular-nums">{time}</span> : null}
      </span>
    </>
  );
  if (!isFoldable(lane)) {
    return <div className="flex min-w-0 items-center gap-2.5 pr-3">{face}</div>;
  }
  return (
    <button
      aria-expanded={open}
      className="flex min-w-0 items-center gap-2.5 rounded-md pr-3 text-left outline-none hover:bg-surface-2 focus-visible:shadow-focus-ring"
      data-nav={`lane-${lane.id}`}
      onClick={onToggle}
      type="button"
    >
      {face}
      <ChevronRight
        aria-hidden="true"
        className={cn(
          "size-3.5 shrink-0 text-subtle transition-transform duration-fast motion-reduce:transition-none",
          open && "rotate-90"
        )}
      />
    </button>
  );
}

function PointMark({ data, lane, axis }: { data: Case; lane: Lane; axis: TimeAxis }) {
  const locale = useLocale();
  const origin = lane.step.kind === "origin";
  const outcome = origin ? null : outcomeOf(data, lane.step);
  const time = origin ? data.opened_at : outcome?.at;
  if (!time) return null;
  const x = axis.at(time);
  const { signals } = data.origin;
  const result = outcome ? outcomeLabel(outcome, locale) : null;
  const found =
    signals.length === 1
      ? signals[0]?.title
      : plural(signals.length, m.cases_signals_one, m.cases_signals_other, locale);
  return (
    <span
      className={cn(
        "absolute top-1/2 z-10 flex max-w-full -translate-y-1/2 items-center gap-2 text-xs text-fg-2",
        !origin && "flex-row-reverse"
      )}
      style={origin ? { left: `${x * 100}%` } : { right: `${(1 - x) * 100}%` }}
    >
      <span aria-hidden="true" className="size-2 shrink-0 rotate-45 rounded-xxs bg-fg-2" />
      <span className="truncate rounded-xs bg-canvas-soft px-1">
        {origin && !data.origin.accessible ? null : origin ? found : result}
      </span>
    </span>
  );
}

function Folds({ axis }: { axis: TimeAxis }) {
  return axis.folds.map(fold => (
    <span
      aria-hidden="true"
      className={cn(
        "absolute inset-y-0 border-x border-line-strong",
        fold.complete
          ? "border-dashed bg-[repeating-linear-gradient(135deg,var(--color-surface-2)_0_3px,transparent_3px_9px)]"
          : "border-dotted"
      )}
      key={fold.from}
      style={{ left: `${fold.left * 100}%`, width: `${(fold.right - fold.left) * 100}%` }}
    />
  ));
}

/** The group of the path that an agent lane opens, so a change of view keeps it open. */
function groupOfLane(lane: Lane): string {
  const own = lane.steps.find(step => step.on_main_path);
  return own?.id ?? lane.id;
}

export function CaseLanes({ model }: { model: CaseViewModel }) {
  const locale = useLocale();
  const { data, openGroups, selectedId } = model;
  const scale = useTextScale();
  const [ref, bounds] = useMeasure<HTMLDivElement>();
  const [listRef, listBounds] = useMeasure<HTMLOListElement>();
  const { ref: regionRef, onKeyDown } = useRovingRegion<HTMLDivElement>(() => model.select(null));
  const open = new Set(
    buildLanes(data, new Set()).flatMap(lane =>
      openGroups.has(groupOfLane(lane)) || openGroups.has(lane.id) ? [lane.id] : []
    )
  );
  const lanes = buildLanes(data, open);
  const axis = buildAxis(data);
  // Measured, so the arrows follow the label column whatever its width is.
  const labelWidth = listBounds.width - bounds.width;
  const total = listBounds.width;
  const stacked = total > 0 && total < STACK_BELOW * scale;
  const pending = lanes.filter(lane => open.has(lane.id) && !lane.child);
  return (
    <div className="flex min-w-0 flex-col gap-3" onKeyDown={onKeyDown} ref={regionRef}>
      <div className={cn("min-w-0", !stacked && WIDE)}>
        {stacked ? null : <span />}
        <div ref={ref}>
          <Axis axis={axis} scale={scale} width={bounds.width} />
        </div>
      </div>
      <div className="relative -mt-3">
        <ol
          aria-label={m.cases_lanes_label({}, { locale })}
          className="m-0 list-none border-t border-line-soft p-0"
          ref={listRef}
        >
          {lanes.map(lane => (
            <li
              className={cn(
                "border-b border-line-soft",
                stacked ? "flex flex-col gap-1 py-2" : cn(WIDE, LANE_HEIGHT)
              )}
              key={lane.id}
            >
              <LaneLabel
                data={data}
                lane={lane}
                onToggle={() => model.toggleGroup(groupOfLane(lane))}
                open={open.has(lane.id)}
                stacked={stacked}
              />
              <div
                className={cn(
                  "relative min-w-0",
                  stacked && (open.has(lane.id) ? "hidden" : "h-9")
                )}
              >
                <Folds axis={axis} />
                {lane.rows.length === 0 ? (
                  <PointMark axis={axis} data={data} lane={lane} />
                ) : (
                  <LaneRun
                    axis={axis}
                    data={data}
                    lane={lane}
                    onOpen={() => model.toggleGroup(groupOfLane(lane))}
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
        {stacked || total === 0 ? null : (
          <div
            className="pointer-events-none absolute inset-y-0 right-0"
            style={{ left: labelWidth }}
          >
            <LaneConnectors
              axis={axis}
              items={buildHandOvers(data, lanes, axis)}
              laneHeight={listBounds.height / lanes.length}
              width={bounds.width}
            />
          </div>
        )}
      </div>
      {pending.flatMap(lane =>
        lane.steps.map(step => <AttemptPager key={step.id} model={model} step={step} />)
      )}
      {selectedId ? null : (
        <p className="m-0 text-xs text-muted-foreground">
          {m.cases_select_attempt({}, { locale })}
        </p>
      )}
    </div>
  );
}
