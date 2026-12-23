/** Lanes, a time axis that folds spans with no recorded work, and the hand-overs between lanes. */
import type { Attempt, AttemptStatus, Case, Evidence, Step } from "../case-tracking-shared/model";
import {
  allRows,
  looseEnds,
  outcomesOf,
  stepOf,
  type GroupRow,
} from "../case-tracking-shared/selectors";

/** Width of a folded span, as a share of the axis, and the most that all of them can take. */
const FOLD = 0.06;
const FOLD_MAX = 0.4;
/** A closed lane with more attempts than this shows one span: thinner bars cannot be read. */
const DENSE = 8;

export interface Lane {
  id: string;
  /** The agent, origin or result that this lane belongs to. */
  step: Step;
  /** Every step of the same agent. An earlier period has steps of its own. */
  steps: Step[];
  rows: GroupRow[];
  /** Every attempt, also the ones that are not loaded. */
  total: number;
  /** A sub-lane shows one attempt of an open lane. */
  child: boolean;
}

export interface TimeFold {
  from: number;
  to: number;
  left: number;
  right: number;
  /** `false`: an end is not recorded, so the span has no known length. */
  complete: boolean;
}

export interface TimeAxis {
  at: (iso: string | number) => number;
  folds: TimeFold[];
  ticks: number[];
}

export const isFoldable = (lane: Lane) => !lane.child && lane.total > 1;
export const isDense = (lane: Lane) => !lane.child && lane.total > DENSE;
export const laneOutcomes = (lane: Lane) => outcomesOf(lane.steps, null);

/** One lane for each agent and role. A review is not another try of the implementation. */
export const laneKey = ({ agent_name, id, role }: Step) =>
  role ? `${agent_name ?? id}/${role}` : (agent_name ?? id);

/** One lane per agent and role in order of first work; the origin opens the list and the result ends it. */
export function buildLanes(data: Case, open: ReadonlySet<string>): Lane[] {
  const agents = new Map<string, GroupRow[]>();
  for (const row of allRows(data)) {
    const key = laneKey(row.step);
    agents.set(key, [...(agents.get(key) ?? []), row]);
  }
  const points = (kind: Step["kind"]) =>
    data.steps.flatMap((step): Lane[] =>
      step.kind === kind
        ? [{ id: step.id, step, steps: [step], rows: [], total: 0, child: false }]
        : []
    );
  const lanes = [...agents].flatMap(([agent, rows]): Lane[] => {
    const steps = [...new Set(rows.map(row => row.step))];
    const step = steps.find(item => item.on_main_path) ?? steps[0];
    if (!step) return [];
    const total = steps.reduce((sum, item) => sum + item.attempts_total, 0);
    const parent: Lane = { id: agent, step, steps, rows, total, child: false };
    if (total < 2 || !open.has(agent)) return [parent];
    return [
      parent,
      ...rows.map(row => ({
        id: row.attempt.id,
        step: row.step,
        steps: [row.step],
        rows: [row],
        total: 1,
        child: true,
      })),
    ];
  });
  return [...points("origin"), ...lanes, ...points("outcome")];
}

const ms = (iso: string) => Date.parse(iso);
const LIVE = new Set<AttemptStatus>(["queued", "running", "waiting"]);

/** Live work draws up to now. Ended work with no recorded end has no length to draw. */
export function attemptEnd(data: Case, attempt: Attempt): number | null {
  if (attempt.ended_at) return ms(attempt.ended_at);
  return LIVE.has(attempt.status) ? ms(data.updated_at) : null;
}

const MINUTE = 60_000;
const TICK_STEPS = [5, 10, 20, 30, 60, 120, 240, 720, 1440].map(minutes => minutes * MINUTE);

function ticksOf(from: number, to: number, workMs: number, axis: Omit<TimeAxis, "ticks">) {
  const step = TICK_STEPS.find(size => workMs / size <= 9) ?? 1440 * MINUTE;
  const ticks: number[] = [];
  for (let time = Math.ceil(from / step) * step; time < to; time += step) {
    const x = axis.at(time);
    const folded = axis.folds.some(
      fold =>
        (time > fold.from && time < fold.to) || (x > fold.left - 0.03 && x < fold.right + 0.03)
    );
    const crowded = ticks.some(tick => Math.abs(axis.at(tick) - x) < 0.08);
    if (!folded && !crowded && x > 0.02 && x < 0.97) ticks.push(time);
  }
  return ticks;
}

/** Work keeps its true length. Each span that the read marks as idle folds to one fixed width. */
export function buildAxis(data: Case): TimeAxis {
  const times = data.events.flatMap(event => (event.at ? [ms(event.at)] : []));
  const from = Math.min(ms(data.opened_at), ...times);
  const to = ms(data.updated_at);
  const idle = (data.idle ?? []).map(span => ({
    start: ms(span.from),
    end: span.to ? ms(span.to) : to,
    complete: span.complete,
  }));
  const idleMs = idle.reduce((sum, span) => sum + span.end - span.start, 0);
  const fold = Math.min(FOLD, FOLD_MAX / Math.max(1, idle.length));
  const workMs = Math.max(1, to - from - idleMs);
  const scale = (1 - idle.length * fold) / workMs;
  const at = (value: string | number) => {
    const time = Math.min(to, Math.max(from, typeof value === "string" ? ms(value) : value));
    let x = 0;
    let cursor = from;
    for (const { start, end } of idle) {
      if (time <= start) break;
      x += (start - cursor) * scale;
      if (time < end) return x + ((time - start) / (end - start)) * fold;
      x += fold;
      cursor = end;
    }
    return x + (time - cursor) * scale;
  };
  const folds = idle.map(({ start, end, complete }) => ({
    from: start,
    to: end,
    left: at(start),
    right: at(end),
    complete,
  }));
  return { at, folds, ticks: ticksOf(from, to, workMs, { at, folds }) };
}

/** Hand-overs from one lane within this share of the axis draw as one line. */
const NEAR = 0.008;

export interface HandOver {
  id: string;
  /** `null`: the caller has no lane. Unknown evidence draws a loose end with "?". */
  fromLane: number | null;
  toLane: number;
  at: string;
  evidence: Evidence;
  main: boolean;
}

/** Vertical links between lanes. A link inside one lane is the lane itself. */
export function buildHandOvers(data: Case, lanes: readonly Lane[], axis: TimeAxis): HandOver[] {
  const indexOf = (end: string) => {
    const child = lanes.findIndex(lane => lane.child && lane.id === end);
    if (child >= 0) return child;
    return lanes.findIndex(
      lane => !lane.child && (lane.id === end || lane.rows.some(row => row.attempt.id === end))
    );
  };
  const path = new Set(data.main_path);
  const items = data.links.flatMap((link): HandOver[] => {
    if (!link.at || link.evidence === "unknown") return [];
    if (link.kind === "returned" && !path.has(link.to)) return [];
    const fromLane = link.sender ? null : indexOf(link.from);
    const toLane = indexOf(link.to);
    const lane = lanes[toLane];
    if (!lane || fromLane === toLane || fromLane === -1) return [];
    // A dense lane is one span: its first request says who asked for all of it.
    if (isDense(lane) && lane.rows[0]?.attempt.id !== link.to) return [];
    const target = stepOf(data, link.to);
    const main =
      target?.on_main_path === true &&
      (target.chosen_attempt_id === undefined || target.chosen_attempt_id === link.to);
    return [{ id: link.id, fromLane, toLane, at: link.at, evidence: link.evidence, main }];
  });
  const loose = looseEnds(data).flatMap(({ attemptId, at }): HandOver[] => {
    const toLane = indexOf(attemptId);
    // A closed lane already counts the missing record and draws its dotted bar.
    if (!at || toLane < 0 || (lanes[toLane]?.total ?? 0) > 1) return [];
    return [
      { id: `loose-${attemptId}`, fromLane: null, toLane, at, evidence: "unknown", main: false },
    ];
  });
  return [...joinNear(items, axis), ...loose];
}

/** A burst from one lane keeps every target but shares one moment, so its lines do not smear. */
function joinNear(items: readonly HandOver[], axis: TimeAxis): HandOver[] {
  const joined: HandOver[] = [];
  for (const item of items) {
    const near = joined.find(
      other =>
        other.fromLane === item.fromLane &&
        other.evidence === item.evidence &&
        Math.abs(axis.at(other.at) - axis.at(item.at)) < NEAR
    );
    if (near && near.toLane === item.toLane) {
      near.main ||= item.main;
      continue;
    }
    joined.push(near ? { ...item, at: near.at } : { ...item });
  }
  return joined;
}

/** The ticks whose labels do not touch each other or leave the axis. `room` is one label, in px. */
export function ticksThatFit(axis: TimeAxis, width: number, room: number): number[] {
  const shown: number[] = [];
  let end = 0;
  for (const tick of axis.ticks) {
    const start = axis.at(tick) * width - room / 2;
    if (start < end || start + room > width) continue;
    shown.push(tick);
    end = start + room;
  }
  return shown;
}
