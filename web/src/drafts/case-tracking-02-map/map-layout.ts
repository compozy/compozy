/**
 * A fixed grid instead of a force or rank layout: one column per path stop, the path on the first
 * row, other runs below. The same case always draws the same map.
 */
import type { Evidence, Attempt, Case, Link, Step } from "../case-tracking-shared/model";
import { pathStops, stepOf, type GroupRow, type PathStop } from "../case-tracking-shared/selectors";

export const NODE_W = 160;
export const NODE_H = 78;
const COLUMN = 226;
const ROW = 98;
const TOP = 16;
const LEFT = 16;

export type MapNodeSpec =
  | { id: string; kind: "stop"; x: number; y: number; stop: PathStop }
  | { id: string; kind: "group"; x: number; y: number; stop: PathStop }
  | { id: string; kind: "run"; x: number; y: number; step: Step; attempt: Attempt };

export interface MapEdgeSpec {
  id: string;
  from: string;
  to: string;
  evidence: Evidence;
  main: boolean;
  label?: string;
}

export interface MapLayout {
  nodes: MapNodeSpec[];
  edges: MapEdgeSpec[];
  width: number;
  height: number;
}

const place = (column: number, row: number) => ({ x: LEFT + column * COLUMN, y: TOP + row * ROW });

/** A run of an agent outside the path sits one column before the stop it feeds. */
function runColumn(row: GroupRow, stop: PathStop, column: number): number {
  return row.step.agent_name === stop.step.agent_name ? column : Math.max(0, column - 1);
}

/** A hop that passes through another agent says so: the link itself starts there. */
function hopLabel(data: Case, link: Link, previous: PathStop): string | undefined {
  const source = stepOf(data, link.from);
  if (!source || source === previous.step.id) return undefined;
  return `via ${data.steps.find(step => step.id === source)?.label ?? source}`;
}

export function buildMap(data: Case, openGroups: ReadonlySet<string>): MapLayout {
  const stops = pathStops(data);
  const nodes: MapNodeSpec[] = [];
  const edges: MapEdgeSpec[] = [];
  const nextRow = new Map<number, number>();
  const nodeOf = new Map<string, string>();

  stops.forEach((stop, column) => {
    nodes.push({ id: stop.step.id, kind: "stop", stop, ...place(column, 0) });
    nodeOf.set(stop.step.id, stop.step.id);
    if (stop.attempt) nodeOf.set(stop.attempt.id, stop.step.id);
    const previous = stops[column - 1];
    if (previous && stop.inbound) {
      edges.push({
        id: `hop-${stop.step.id}`,
        from: previous.step.id,
        to: stop.step.id,
        evidence: stop.inbound.evidence,
        main: true,
        label: hopLabel(data, stop.inbound, previous),
      });
    }
  });

  stops.forEach((stop, column) => {
    if (stop.group.length === 0) return;
    if (!openGroups.has(stop.step.id)) {
      const id = `group-${stop.step.id}`;
      nodes.push({ id, kind: "group", stop, ...place(column, nextRow.get(column) ?? 1) });
      edges.push({ id: `to-${id}`, from: stop.step.id, to: id, evidence: "recorded", main: false });
      nextRow.set(column, (nextRow.get(column) ?? 1) + 1);
      return;
    }
    for (const row of stop.group) {
      const target = runColumn(row, stop, column);
      const line = nextRow.get(target) ?? 1;
      nextRow.set(target, line + 1);
      nodeOf.set(row.attempt.id, row.attempt.id);
      nodes.push({ id: row.attempt.id, kind: "run", ...row, ...place(target, line) });
    }
  });

  for (const link of data.links) {
    const from = nodeOf.get(link.from);
    const to = nodeOf.get(link.to);
    if (!from || !to || from === to || link.kind === "returned") continue;
    // One end is missing, so the card shows a loose end instead of a connection.
    if (link.evidence === "unknown") continue;
    const onPath = nodes.some(node => node.id === from && node.kind === "stop");
    const toPath = nodes.some(node => node.id === to && node.kind === "stop");
    if (onPath && toPath) continue;
    edges.push({ id: link.id, from, to, evidence: link.evidence, main: false });
  }

  const rows = Math.max(1, ...nextRow.values());
  return {
    nodes,
    edges,
    width: LEFT * 2 + (stops.length - 1) * COLUMN + NODE_W,
    height: TOP * 2 + (rows - 1) * ROW + NODE_H,
  };
}
