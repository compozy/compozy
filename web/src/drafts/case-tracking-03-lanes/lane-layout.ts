/** Lanes, a time axis that folds idle time, and the hand-overs between lanes. */
import type { Case, Evidence, Step } from "../case-tracking-shared/model";
import {
  allRows,
  looseEnds,
  outcomesOf,
  stepOf,
  type GroupRow,
} from "../case-tracking-shared/selectors";

export const LANE_H = 48;
/** Width of a folded idle stretch, as a share of the axis. */
const FOLD = 0.06;
/** Idle time longer than this folds. */
const FOLD_AFTER_MS = 15 * 60_000;

export interface Lane {
  id: string;
  /** The agent, origin or outcome this lane belongs to. */
  step: Step;
  rows: GroupRow[];
  /** A sub-lane shows one run of an open agent lane. */
  child: boolean;
  /** Runs that an agent lane can open into sub-lanes. */
  foldable: boolean;
}

export interface TimeFold {
  from: number;
  to: number;
  left: number;
  right: number;
}

export interface TimeAxis {
  at: (iso: string | number) => number;
  folds: TimeFold[];
  ticks: number[];
}

/** One lane per agent in order of first work; the origin opens the list and the outcome ends it. */
export function buildLanes(data: Case, open: ReadonlySet<string>): Lane[] {
  const rows = allRows(data);
  const agents = new Map<string, GroupRow[]>();
  for (const row of rows) {
    const key = row.step.agent_name ?? row.step.id;
    agents.set(key, [...(agents.get(key) ?? []), row]);
  }
  const lanes: Lane[] = [];
  const points = (kind: Step["kind"]) =>
    data.steps.flatMap((step): Lane[] =>
      step.kind === kind ? [{ id: step.id, step, rows: [], child: false, foldable: false }] : []
    );
  lanes.push(...points("origin"));
  for (const [agent, own] of agents) {
    const lead = own.find(row => row.step.on_main_path) ?? own[0];
    if (!lead) continue;
    const foldable = own.length > 1;
    lanes.push({ id: agent, step: lead.step, rows: own, child: false, foldable });
    if (foldable && open.has(agent)) {
      lanes.push(
        ...own.map(row => ({
          id: row.attempt.id,
          step: row.step,
          rows: [row],
          child: true,
          foldable: false,
        }))
      );
    }
  }
  lanes.push(...points("outcome"));
  return lanes;
}

const ms = (iso: string) => Date.parse(iso);

export function runEnd(data: Case, row: GroupRow): number {
  return ms(row.attempt.ended_at ?? data.updated_at);
}

/** Work keeps its true length; long stretches where nothing ran fold to one fixed width. */
export function buildAxis(data: Case): TimeAxis {
  const from = Math.min(ms(data.opened_at), ...data.events.map(event => ms(event.at)));
  const to = ms(data.updated_at);
  const busy = allRows(data)
    // A run without an end is not proof of work, so it does not hold the axis open.
    .flatMap(({ attempt }): [number, number][] =>
      attempt.started_at && attempt.ended_at ? [[ms(attempt.started_at), ms(attempt.ended_at)]] : []
    )
    .sort((a, b) => a[0] - b[0]);
  const idle: [number, number][] = [];
  let edge = from;
  for (const [start, end] of busy) {
    if (start - edge > FOLD_AFTER_MS) idle.push([edge, start]);
    edge = Math.max(edge, end);
  }
  if (to - edge > FOLD_AFTER_MS) idle.push([edge, to]);
  const idleMs = idle.reduce((sum, [start, end]) => sum + end - start, 0);
  const scale = (1 - idle.length * FOLD) / Math.max(1, to - from - idleMs);
  const at = (value: string | number) => {
    const time = Math.min(to, Math.max(from, typeof value === "string" ? ms(value) : value));
    let x = 0;
    let cursor = from;
    for (const [start, end] of idle) {
      if (time <= start) break;
      x += (start - cursor) * scale;
      if (time < end) return x + ((time - start) / (end - start)) * FOLD;
      x += FOLD;
      cursor = end;
    }
    return x + (time - cursor) * scale;
  };
  const folds = idle.map(([start, end]) => ({
    from: start,
    to: end,
    left: at(start),
    right: at(end),
  }));
  const step = 20 * 60_000;
  const ticks: number[] = [];
  for (let time = Math.ceil(from / step) * step; time < to; time += step) {
    const x = at(time);
    const folded = folds.some(fold => time > fold.from && time < fold.to);
    const crowded =
      ticks.some(tick => Math.abs(at(tick) - x) < 0.07) ||
      folds.some(fold => Math.abs((fold.left + fold.right) / 2 - x) < 0.08);
    if (!folded && !crowded && x < 0.97) ticks.push(time);
  }
  return { at, folds, ticks };
}

/** Hand-overs from one lane within this share of the axis draw as one line. */
const NEAR = 0.008;

export interface HandOver {
  id: string;
  /** `null` is a loose end: no record says what started the run. */
  fromLane: number | null;
  toLane: number;
  at: string;
  evidence: Evidence;
  main: boolean;
}

/** Vertical links between lanes. A link inside one lane is the lane itself. */
export function buildHandOvers(data: Case, lanes: readonly Lane[]): HandOver[] {
  const indexOf = (end: string) => {
    const child = lanes.findIndex(lane => lane.child && lane.id === end);
    if (child >= 0) return child;
    return lanes.findIndex(
      lane => !lane.child && (lane.id === end || lane.rows.some(row => row.attempt.id === end))
    );
  };
  const pathIds = new Set(data.main_path);
  const items = data.links.flatMap((link): HandOver[] => {
    // A retry stays in the lane of its agent; the detail of the attempt names it.
    if (link.kind === "retried") return [];
    if (
      !link.at ||
      link.evidence === "unknown" ||
      (link.kind === "returned" && !pathIds.has(link.to))
    )
      return [];
    const fromLane = indexOf(link.from);
    const toLane = indexOf(link.to);
    if (fromLane < 0 || toLane < 0 || fromLane === toLane) return [];
    const target = data.steps.find(step => step.id === stepOf(data, link.to));
    const main =
      target?.on_main_path === true &&
      (target.chosen_attempt_id === undefined || target.chosen_attempt_id === link.to);
    return [{ id: link.id, fromLane, toLane, at: link.at, evidence: link.evidence, main }];
  });
  const loose = looseEnds(data).flatMap(({ attemptId, at }): HandOver[] => {
    const toLane = indexOf(attemptId);
    if (!at || toLane < 0) return [];
    // A folded lane already counts the missing record and draws its dotted bar.
    if ((lanes[toLane]?.rows.length ?? 0) > 1) return [];
    return [
      { id: `loose-${attemptId}`, fromLane: null, toLane, at, evidence: "unknown", main: false },
    ];
  });
  return [...joinNear(items, buildAxis(data)), ...loose];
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

export function laneOutcomes(lane: Lane) {
  return outcomesOf(lane.rows).filter(item => item.status !== "completed");
}
