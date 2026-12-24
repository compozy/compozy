import type { ReactNode } from "react";

import type { RunChartColor } from "./shared/chart-color";
import { timeToX, type RunChartRange, type TimeScale } from "./shared/time-scale";

export type RunSpanState = "work" | "wait" | "attention" | "failed";

export interface RunTimelineLane {
  id: string;
  title: string;
  color: RunChartColor;
  /** Face or logo of the lane, about 22 px wide. */
  mark?: ReactNode;
  /** Text under the title. Without it, the chart tells what the lane does at the clock position. */
  note?: string;
  /** False when `onOpenLane` has no target for this lane. */
  canOpen?: boolean;
}

/** A period of one lane. All times are epoch milliseconds. */
export interface RunTimelineSpan {
  id: string;
  lane: string;
  state: RunSpanState;
  from: number;
  /** `null` while the period is open. */
  to: number | null;
  label?: string;
  /** The label is known from this time. An open period has no label before it. */
  labelFrom?: number;
}

/** A message from one lane to another. A message with three readers has three edges. */
export interface RunTimelineEdge {
  id: string;
  source: string;
  target: string;
  at: number;
  label?: string;
}

export const TIMELINE_ROW_H = 54;
/** Baseline of a row, from its top. */
export const TIMELINE_BASE_Y = 44;
const LEVEL_Y: Record<RunSpanState, number> = { work: 10, wait: 30, attention: 24, failed: 24 };
const CORNER = 5;
/** Two periods closer than this share of the range touch each other. */
const TOUCH_SHARE = 0.002;

export interface PlacedLane {
  lane: RunTimelineLane;
  /** First row of the lane. */
  row: number;
  rows: number;
}

/** A neighbour that touches the span in the same row, so both make one line. */
interface Joint {
  y: number;
  length: number;
}

export interface PlacedSpan {
  span: RunTimelineSpan;
  lane: RunTimelineLane;
  laneIndex: number;
  from: number;
  to: number | null;
  y: number;
  base: number;
  before: Joint | null;
  after: Joint | null;
}

export interface PlacedEdge {
  edge: RunTimelineEdge;
  source: RunTimelineLane;
  target: RunTimelineLane;
  /** The upper one of the two lanes. The arrow keys find the edge there. */
  laneIndex: number;
  y1: number;
  y2: number;
}

export interface TimelineLayout {
  lanes: readonly PlacedLane[];
  spans: readonly PlacedSpan[];
  edges: readonly PlacedEdge[];
  height: number;
  /** Every time at which the set of finished items changes, in order. */
  moments: readonly number[];
}

function isPlaceable(span: RunTimelineSpan): boolean {
  return Number.isFinite(span.from) && (span.to === null || Number.isFinite(span.to));
}

function groupByLane(spans: readonly RunTimelineSpan[]): Map<string, RunTimelineSpan[]> {
  const byLane = new Map<string, RunTimelineSpan[]>();
  for (const span of spans) {
    if (!isPlaceable(span)) continue;
    const list = byLane.get(span.lane);
    if (list) list.push(span);
    else byLane.set(span.lane, [span]);
  }
  return byLane;
}

/** Puts each period in the first row that is free. Periods that overlap get their own rows. */
function packRows(spans: readonly RunTimelineSpan[], touch: number): RunTimelineSpan[][] {
  const rows: { end: number; spans: RunTimelineSpan[] }[] = [];
  for (const span of [...spans].sort((a, b) => a.from - b.from)) {
    const end = span.to === null ? Infinity : Math.max(span.from, span.to);
    const free = rows.find(row => row.end <= span.from + touch);
    if (free) {
      free.spans.push(span);
      free.end = end;
    } else {
      rows.push({ end, spans: [span] });
    }
  }
  return rows.map(row => row.spans);
}

function placeRow(
  row: readonly RunTimelineSpan[],
  top: number,
  touch: number,
  place: { lane: RunTimelineLane; laneIndex: number }
): PlacedSpan[] {
  const bounds = row.map((span, index) => {
    const next = row[index + 1];
    const end = span.to === null ? null : Math.max(span.from, span.to);
    return end !== null && next ? Math.min(end, next.from) : end;
  });
  const joint = (index: number): Joint | null => {
    const span = row[index];
    if (!span) return null;
    const end = bounds[index] ?? null;
    return {
      y: top + LEVEL_Y[span.state],
      length: end === null ? Infinity : end - span.from,
    };
  };
  const touches = (index: number): boolean => {
    const next = row[index + 1];
    const end = bounds[index];
    return next !== undefined && typeof end === "number" && end >= next.from - touch;
  };
  return row.map((span, index) => ({
    ...place,
    span,
    from: span.from,
    to: bounds[index] ?? null,
    y: top + LEVEL_Y[span.state],
    base: top + TIMELINE_BASE_Y,
    before: index > 0 && touches(index - 1) ? joint(index - 1) : null,
    after: touches(index) ? joint(index + 1) : null,
  }));
}

function placeEdges(
  edges: readonly RunTimelineEdge[],
  lanes: readonly PlacedLane[]
): readonly PlacedEdge[] {
  const indexOf = new Map(lanes.map((item, index) => [item.lane.id, index]));
  return edges
    .flatMap(edge => {
      const a = indexOf.get(edge.source);
      const b = indexOf.get(edge.target);
      if (a === undefined || b === undefined || a === b || !Number.isFinite(edge.at)) return [];
      const source = lanes[a]!;
      const target = lanes[b]!;
      return [
        {
          edge,
          source: source.lane,
          target: target.lane,
          laneIndex: Math.min(a, b),
          y1: source.row * TIMELINE_ROW_H + TIMELINE_BASE_Y,
          y2: target.row * TIMELINE_ROW_H + TIMELINE_BASE_Y,
        },
      ];
    })
    .sort((a, b) => a.edge.at - b.edge.at);
}

/** Places every item one time for each data change. The clock never changes the layout. */
export function buildTimelineLayout(
  lanes: readonly RunTimelineLane[],
  spans: readonly RunTimelineSpan[],
  edges: readonly RunTimelineEdge[],
  range: RunChartRange
): TimelineLayout {
  const touch = Math.max(0, range.to - range.from) * TOUCH_SHARE;
  const byLane = groupByLane(spans);
  const placedLanes: PlacedLane[] = [];
  const placedSpans: PlacedSpan[] = [];
  let row = 0;
  for (const [laneIndex, lane] of lanes.entries()) {
    const rows = packRows(byLane.get(lane.id) ?? [], touch);
    for (const [offset, items] of rows.entries()) {
      const top = (row + offset) * TIMELINE_ROW_H;
      placedSpans.push(...placeRow(items, top, touch, { lane, laneIndex }));
    }
    placedLanes.push({ lane, row, rows: Math.max(1, rows.length) });
    row += Math.max(1, rows.length);
  }
  const placedEdges = placeEdges(edges, placedLanes);
  const moments = new Set<number>();
  for (const { from, to, span } of placedSpans) {
    moments.add(from);
    if (to !== null) moments.add(to);
    if (span.labelFrom !== undefined) moments.add(span.labelFrom);
  }
  for (const { edge } of placedEdges) moments.add(edge.at);
  return {
    lanes: placedLanes,
    spans: placedSpans,
    edges: placedEdges,
    height: row * TIMELINE_ROW_H,
    moments: [...moments].sort((a, b) => a - b),
  };
}

/**
 * The last moment at or before the clock position. Between two moments nothing starts or ends, so
 * a layer that depends on this value stays the same while the playhead moves.
 */
export function settledMoment(layout: TimelineLayout, position: number | undefined): number {
  if (position === undefined) return Infinity;
  let low = 0;
  let high = layout.moments.length;
  while (low < high) {
    const middle = (low + high) >> 1;
    if ((layout.moments[middle] ?? Infinity) <= position) low = middle + 1;
    else high = middle;
  }
  return low === 0 ? -Infinity : (layout.moments[low - 1] ?? -Infinity);
}

export type SpanPhase = "later" | "open" | "done";

export function spanPhase(item: PlacedSpan, moment: number): SpanPhase {
  if (item.from > moment) return "later";
  return item.to !== null && item.to <= moment ? "done" : "open";
}

/** The item without a label that nobody could know at the moment. */
export function itemAt(item: PlacedSpan, moment: number): PlacedSpan {
  const { labelFrom } = item.span;
  if (labelFrom === undefined || labelFrom <= moment) return item;
  return { ...item, span: { ...item.span, label: undefined } };
}

export interface LaneFacts {
  /** The period that is open at the moment. A period that needs a person comes first. */
  open: PlacedSpan | null;
  /** Work time of the finished periods in milliseconds. */
  worked: number;
}

export function laneFacts(layout: TimelineLayout, moment: number): readonly LaneFacts[] {
  const facts = layout.lanes.map((): LaneFacts => ({ open: null, worked: 0 }));
  for (const item of layout.spans) {
    const fact = facts[item.laneIndex];
    if (!fact) continue;
    const phase = spanPhase(item, moment);
    if (phase === "open" && fact.open?.span.state !== "attention") fact.open = itemAt(item, moment);
    if (phase === "done" && item.span.state === "work") fact.worked += (item.to ?? 0) - item.from;
  }
  return facts;
}

export interface SpanShape {
  x0: number;
  x1: number;
  line: string;
  area: string;
}

/** The stepped line of a period up to `end`, and the fill under it. */
export function spanShape(
  item: PlacedSpan,
  scale: TimeScale,
  end: number,
  open: boolean
): SpanShape {
  const { y, base, before, after } = item;
  const length = scale.to - scale.from;
  const px = (ms: number) => (length > 0 ? (ms / length) * scale.width : 0);
  const x0 = timeToX(scale, item.from);
  const x1 = Math.max(x0 + 1, timeToX(scale, end));
  const half = (x1 - x0) / 2;
  const start = before ? before.y : base;
  const rIn = Math.min(
    CORNER,
    half,
    before ? px(before.length) / 2 : CORNER,
    Math.abs(y - start) / 2
  );
  const rOut = after
    ? Math.min(CORNER, half, px(after.length) / 2, Math.abs(after.y - y) / 2)
    : Math.min(CORNER, half, (base - y) / 2);
  const turn = Math.sign(y - start);
  let line =
    start === y
      ? `M${x0} ${y}`
      : `M${x0 - rIn} ${start}Q${x0} ${start} ${x0} ${start + turn * rIn}L${x0} ${y - turn * rIn}Q${x0} ${y} ${x0 + rIn} ${y}`;
  if (open) line += `L${x1} ${y}`;
  else if (after) line += `L${x1 - (after.y === y ? 0 : rOut)} ${y}`;
  else {
    line += `L${x1 - rOut} ${y}Q${x1} ${y} ${x1} ${y + rOut}L${x1} ${base - rOut}Q${x1} ${base} ${x1 + rOut} ${base}`;
  }
  const a = start === y ? 0 : rIn;
  const b = open || (after && after.y <= y) ? 0 : rOut;
  const area = `M${x0} ${base}L${x0} ${y + a}Q${x0} ${y} ${x0 + a} ${y}L${x1 - b} ${y}Q${x1} ${y} ${x1} ${y + b}L${x1} ${base}Z`;
  return { x0, x1, line, area };
}

/** One stop of the arrow keys: a period or a message. */
export interface TimelineStop {
  id: string;
  laneIndex: number;
  at: number;
}

export const spanStopId = (id: string): string => `span:${id}`;
export const edgeStopId = (id: string): string => `edge:${id}`;

/** The items that are visible at the moment, in time order. */
export function timelineStops(layout: TimelineLayout, moment: number): readonly TimelineStop[] {
  const stops: TimelineStop[] = [];
  for (const { span, laneIndex, from } of layout.spans) {
    if (from <= moment) stops.push({ id: spanStopId(span.id), laneIndex, at: from });
  }
  for (const { edge, laneIndex } of layout.edges) {
    if (edge.at <= moment) stops.push({ id: edgeStopId(edge.id), laneIndex, at: edge.at });
  }
  return stops.sort((a, b) => a.at - b.at);
}

function nearest(stops: readonly TimelineStop[], at: number): TimelineStop | undefined {
  let best: TimelineStop | undefined;
  for (const stop of stops) {
    if (!best || Math.abs(stop.at - at) < Math.abs(best.at - at)) best = stop;
  }
  return best;
}

/** Left and right walk one lane in time. Up and down go to the nearest item of the next lane. */
export function nextTimelineStop(
  stops: readonly TimelineStop[],
  currentId: string,
  key: string
): TimelineStop | undefined {
  const current = stops.find(stop => stop.id === currentId);
  if (!current) return undefined;
  const own = stops.filter(stop => stop.laneIndex === current.laneIndex);
  const index = own.indexOf(current);
  if (key === "ArrowRight") return own[index + 1];
  if (key === "ArrowLeft") return own[index - 1];
  if (key === "Home") return own[0];
  if (key === "End") return own[own.length - 1];
  if (key !== "ArrowUp" && key !== "ArrowDown") return undefined;
  const lanes = [...new Set(stops.map(stop => stop.laneIndex))].sort((a, b) => a - b);
  const lane = lanes[lanes.indexOf(current.laneIndex) + (key === "ArrowDown" ? 1 : -1)];
  if (lane === undefined) return undefined;
  return nearest(
    stops.filter(stop => stop.laneIndex === lane),
    current.at
  );
}
