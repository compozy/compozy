import * as m from "@compozy/i18n/messages/ui_content";
import { getLocale } from "@compozy/i18n";
import { placeOnLaneAxis, type LaneAxisBreak, type LaneAxisPoint } from "./lane-chart-axis";

export type LaneChartArcKind = "handoff" | "return";

export type LaneChartArcLine = "solid" | "dashed" | "dotted";

export interface LaneChartArc {
  id: string;
  /** Absent: the source is not known, and the arc is a loose end above its target. */
  fromLane?: string;
  toLane: string;
  /** ISO 8601 timestamp when the handoff or return occurred. */
  at: string;
  /** Short name of the connector. Defaults to a plain word for its `kind`. */
  label?: string;
  /** `handoff` (default) passes work forward. `return` sends work back. */
  kind?: LaneChartArcKind;
  detail?: string;
  /** Line style. Defaults to the style of its `kind`. */
  line?: LaneChartArcLine;
}

function arcKindLabel(kind: LaneChartArcKind, locale = getLocale()) {
  return {
    handoff: m.ui_content_handoff({}, { locale }),
    return: m.ui_content_sent_back({}, { locale }),
  }[kind];
}

/** One arc of a group: its time and the index of its target lane. */
export interface LaneArcMember {
  arc: LaneChartArc;
  atMs: number;
  toIdx: number;
}

/**
 * Arcs of one kind that leave one lane at nearly the same moment, in the same direction. They
 * draw as one connector, so a burst of dispatches does not stack many lines at one time.
 */
export interface LaneArcGroup {
  /** The first arc's ID, so a group of one keeps its arc's identity. */
  id: string;
  kind: LaneChartArcKind;
  line: LaneChartArcLine | undefined;
  fromLane: string;
  fromIdx: number;
  /** Time and axis point of the first arc; the connector draws there. */
  atMs: number;
  point: LaneAxisPoint;
  members: LaneArcMember[];
  /** The target lane closest to the source; the handle sits between the two. */
  nearIdx: number;
  /** The target lane farthest from the source; the connector ends there. */
  farIdx: number;
  label: string;
}

/** Two arcs closer than this share of the axis can join one connector. */
const GROUP_STEP_FRAC = 0.035;
/** A connector never covers more than this share of the axis. */
const GROUP_SPAN_FRAC = 0.1;

interface PlacedArc extends LaneArcMember {
  fromIdx: number;
  point: LaneAxisPoint;
}

function placeArcs(
  arcs: readonly LaneChartArc[],
  laneIndex: ReadonlyMap<string, number>,
  axis: { fromMs: number; toMs: number; cursorMs: number; breaks: readonly LaneAxisBreak[] }
): PlacedArc[] {
  const placed: PlacedArc[] = [];
  for (const arc of arcs) {
    const atMs = Date.parse(arc.at);
    const fromIdx = arc.fromLane === undefined ? undefined : laneIndex.get(arc.fromLane);
    const toIdx = laneIndex.get(arc.toLane);
    if (!Number.isFinite(atMs) || atMs > axis.cursorMs) continue;
    if (fromIdx === undefined || toIdx === undefined || fromIdx === toIdx) continue;
    const point = placeOnLaneAxis(atMs, axis.fromMs, axis.toMs, axis.breaks);
    placed.push({ arc, atMs, fromIdx, toIdx, point });
  }
  // A stable sort keeps the wire order for arcs at the same time.
  return placed.sort((a, b) => a.atMs - b.atMs);
}

function groupLabel(
  kind: LaneChartArcKind,
  members: readonly LaneArcMember[],
  locale = getLocale()
): string {
  const first = members[0]?.arc.label;
  if (first && members.every(member => member.arc.label === first)) return first;
  return arcKindLabel(kind, locale);
}

function finishGroup(
  group: Omit<LaneArcGroup, "nearIdx" | "farIdx" | "label">,
  locale = getLocale()
): LaneArcGroup {
  const distances = group.members.map(member => Math.abs(member.toIdx - group.fromIdx));
  const near = group.members[distances.indexOf(Math.min(...distances))];
  const far = group.members[distances.indexOf(Math.max(...distances))];
  return {
    ...group,
    nearIdx: near?.toIdx ?? group.fromIdx,
    farIdx: far?.toIdx ?? group.fromIdx,
    label: groupLabel(group.kind, group.members, locale),
  };
}

/**
 * The visible arcs up to the cursor, grouped: arcs of one kind from one lane in one direction
 * join while each is within a small share of the axis from the one before it.
 */
export function groupLaneArcs(
  arcs: readonly LaneChartArc[],
  laneIndex: ReadonlyMap<string, number>,
  axis: { fromMs: number; toMs: number; cursorMs: number; breaks: readonly LaneAxisBreak[] },
  locale = getLocale()
): LaneArcGroup[] {
  const groups: Omit<LaneArcGroup, "nearIdx" | "farIdx" | "label">[] = [];
  const latest = new Map<string, { index: number; frac: number }>();
  for (const item of placeArcs(arcs, laneIndex, axis)) {
    const kind = item.arc.kind ?? "handoff";
    const direction = item.toIdx > item.fromIdx ? "down" : "up";
    const key = `${item.arc.fromLane}|${kind}|${item.arc.line ?? ""}|${direction}`;
    const member: LaneArcMember = { arc: item.arc, atMs: item.atMs, toIdx: item.toIdx };
    const last = latest.get(key);
    const group = last ? groups[last.index] : undefined;
    if (
      last &&
      group &&
      group.point.breaks === item.point.breaks &&
      item.point.frac - last.frac <= GROUP_STEP_FRAC &&
      item.point.frac - group.point.frac <= GROUP_SPAN_FRAC
    ) {
      group.members.push(member);
      latest.set(key, { index: last.index, frac: item.point.frac });
      continue;
    }
    latest.set(key, { index: groups.length, frac: item.point.frac });
    groups.push({
      id: item.arc.id,
      kind,
      line: item.arc.line,
      fromLane: item.arc.fromLane ?? "",
      fromIdx: item.fromIdx,
      atMs: item.atMs,
      point: item.point,
      members: [member],
    });
  }
  return groups.map(group => finishGroup(group, locale));
}
