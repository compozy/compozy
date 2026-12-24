/** Pure model of the trace charts: the tree of lines, the model time between calls, and the filters. */
import type { ReactNode } from "react";

import type {
  TraceCall,
  TraceCallKind,
  TraceCallState,
  TraceFilter,
  TraceRow,
  TraceTarget,
  TraceTurn,
  TraceTurnDetails,
  TraceTurnKind,
  TraceTurnState,
} from "./trace-types";

/** A shorter gap between two calls is overhead of the tool, not time of the model. */
const MIN_MODEL_GAP_MS = 1_000;

export type TraceNodeKind = "root" | "row" | "turn" | "call" | "model" | "note";

export interface TraceNode {
  id: string;
  kind: TraceNodeKind;
  /** `null` for model time and for a note without its own words. The view translates these. */
  label: string | null;
  detail?: string;
  mark?: ReactNode;
  color?: string;
  turnKind?: TraceTurnKind;
  callKind?: TraceCallKind;
  /** Set on a note only. */
  details?: TraceTurnDetails;
  state: TraceCallState;
  start: number;
  end: number | null;
  /** The span has no end yet, although it does not run. */
  holds?: boolean;
  error?: string;
  startsClosed?: boolean;
  target: TraceTarget;
  children: readonly TraceNode[];
}

export interface TraceGap {
  id: string;
  start: number;
  end: number | null;
}

interface OpenSpan {
  state: TraceCallState | TraceTurnState;
  start: number;
  end: number | null;
  holds?: boolean;
}

/** The span grows with the clock. */
export function reachesNow(span: OpenSpan): boolean {
  return span.end === null && (span.state === "running" || span.holds === true);
}

/** Last known moment of a span. A running span reaches `now`. A span without a known end has no length. */
export function spanEnd(span: OpenSpan, now: number): number {
  if (span.end !== null) return Math.max(span.start, span.end);
  return reachesNow(span) ? Math.max(span.start, now) : span.start;
}

/** A length is known only for a closed span with a result, or for a span that runs. */
export function hasLength(span: OpenSpan): boolean {
  if (span.state === "unknown" || span.state === "background") return false;
  return span.end !== null || reachesNow(span);
}

function byStart<T extends { start: number }>(items: readonly T[]): T[] {
  return [...items].sort((a, b) => a.start - b.start);
}

/**
 * Time of a turn in which no call ran. A call without a result has no known end, so the time after it
 * belongs to nobody until the next call with an end.
 */
export function modelGaps(turn: TraceTurn, now: number): TraceGap[] {
  if (turn.kind !== "work" || (turn.details ?? "ready") !== "ready" || turn.calls.length === 0) {
    return [];
  }
  const gaps: TraceGap[] = [];
  let cursor: number | null = turn.partial ? null : turn.start;
  const add = (start: number, until: number, end: number | null) => {
    if (until - start >= MIN_MODEL_GAP_MS) gaps.push({ id: `model-${start}`, start, end });
  };
  for (const call of byStart(turn.calls)) {
    if (cursor !== null) add(cursor, call.start, call.start);
    if (reachesNow(call)) cursor = Number.POSITIVE_INFINITY;
    else cursor = call.end === null ? null : Math.max(cursor ?? call.start, spanEnd(call, now));
  }
  if (cursor !== null) add(cursor, spanEnd(turn, now), turn.end);
  return gaps;
}

/**
 * The last moment until `now` at which the tree changes. A running turn gets its open model time one
 * gap after its last call. The caller cuts the calls, so each other change comes with new rows.
 */
export function settledTraceNow(rows: readonly TraceRow[], now: number): number {
  let settled = Number.NEGATIVE_INFINITY;
  for (const row of rows) {
    for (const turn of row.turns) {
      if (!reachesNow(turn) || turn.calls.length === 0) continue;
      const last = Math.max(...turn.calls.map(call => spanEnd(call, call.start)));
      const at = last + MIN_MODEL_GAP_MS;
      if (at <= now) settled = Math.max(settled, at);
    }
  }
  return settled;
}

function callNode(call: TraceCall, turnNodeId: string, target: TraceTarget): TraceNode {
  return {
    id: `${turnNodeId}/${call.id}`,
    kind: "call",
    label: call.label,
    detail: call.tool,
    callKind: call.kind,
    state: call.state,
    start: call.start,
    end: call.end,
    error: call.error,
    target: { ...target, callId: call.id },
    children: [],
  };
}

function turnChildren(
  turn: TraceTurn,
  filter: TraceFilter,
  now: number,
  id: string,
  target: TraceTarget
): TraceNode[] {
  const details = turn.details ?? "ready";
  if (details !== "ready") {
    if (filter === "errors") return [];
    return [
      {
        id: `${id}/note`,
        kind: "note",
        label: turn.detailsNote ?? null,
        details,
        state: "unknown",
        start: turn.start,
        end: null,
        target,
        children: [],
      },
    ];
  }
  const kept =
    filter === "errors" ? turn.calls.filter(call => call.state === "failed") : turn.calls;
  const calls = kept.map(call => callNode(call, id, target));
  if (filter !== "all") return byStart(calls);
  const model = modelGaps(turn, now).map<TraceNode>(gap => ({
    id: `${id}/${gap.id}`,
    kind: "model",
    label: null,
    state: gap.end === null ? "running" : "done",
    start: gap.start,
    end: gap.end,
    target,
    children: [],
  }));
  return byStart([...calls, ...model]);
}

function turnNode(turn: TraceTurn, row: TraceRow, filter: TraceFilter, now: number): TraceNode {
  const id = `${row.id}/${turn.id}`;
  const target = { rowId: row.id, turnId: turn.id };
  return {
    id,
    kind: "turn",
    label: turn.label,
    turnKind: turn.kind,
    color: turn.kind === "work" ? row.color : undefined,
    state: turn.state,
    start: turn.start,
    end: turn.end,
    holds: turn.holds,
    error: turn.error,
    target,
    children: turnChildren(turn, filter, now, id, target),
  };
}

/** One turn with its calls and its model time. */
export function buildTurnNode(turn: TraceTurn, color: string, now: number): TraceNode {
  const row: TraceRow = { id: "turn", name: "", color, state: turn.state, turns: [turn] };
  return turnNode(turn, row, "all", now);
}

/** The span of a parent covers its children. It stays open while one of them runs. */
function spanOf(
  children: readonly TraceNode[],
  state: TraceTurnState,
  now: number
): Pick<TraceNode, "start" | "end" | "holds"> {
  const start = Math.min(...children.map(child => child.start));
  if (state === "running" || children.some(reachesNow)) return { start, end: null, holds: true };
  return { start, end: Math.max(...children.map(child => spanEnd(child, now))) };
}

function rowNode(row: TraceRow, filter: TraceFilter, now: number): TraceNode | null {
  const turns = row.turns.map(turn => turnNode(turn, row, filter, now));
  const children =
    filter === "errors" ? turns.filter(turn => turn.children.length > 0) : byStart(turns);
  if (children.length === 0) return null;
  return {
    id: row.id,
    kind: "row",
    label: row.name,
    detail: row.detail,
    mark: row.mark,
    color: row.color,
    state: row.state,
    ...spanOf(turns, row.state, now),
    startsClosed: row.startsClosed,
    target: { rowId: row.id },
    children,
  };
}

/** The line above all rows. */
export interface TraceRoot {
  label: string;
  state: TraceTurnState;
  mark?: ReactNode;
}

/** State of all rows together: running wins, and one shared state stays that state. */
export function rowsState(rows: readonly TraceRow[]): TraceTurnState {
  if (rows.some(row => row.state === "running")) return "running";
  const first = rows[0]?.state ?? "done";
  return rows.every(row => row.state === first) ? first : "done";
}

export interface TraceTreeInput {
  rows: readonly TraceRow[];
  root?: TraceRoot;
  filter: TraceFilter;
  start: number;
  now: number;
}

/** Root, row, turn, call. `errors` keeps the failed calls and their parents, and nothing else. */
export function buildTraceTree({ rows, root, filter, start, now }: TraceTreeInput): TraceNode[] {
  const nodes = rows.flatMap(row => rowNode(row, filter, now) ?? []);
  if (!root || nodes.length === 0) return nodes;
  return [
    {
      id: "trace-root",
      kind: "root",
      label: root.label,
      mark: root.mark,
      state: root.state,
      ...spanOf(nodes, root.state, now),
      start,
      target: {},
      children: nodes,
    },
  ];
}

function rowsOf(tree: readonly TraceNode[]): readonly TraceNode[] {
  return tree[0]?.kind === "root" ? tree[0].children : tree;
}

/**
 * Lines that start closed: rows that do not run, and all turns except one. The open turn is the last
 * open one of the first open row, or the last turn when there is only one row. Errors start open.
 */
export function closedAtFirst(
  tree: readonly TraceNode[],
  filter: TraceFilter
): ReadonlySet<string> {
  const closed = new Set<string>();
  if (filter === "errors") return closed;
  const rows = rowsOf(tree);
  const single = rows.length === 1;
  let opened = false;
  for (const row of rows) {
    const open = single || (row.state === "running" && !row.startsClosed);
    if (!open) closed.add(row.id);
    const shown =
      open && !opened
        ? row.children
            .filter(turn => single || (turn.turnKind === "work" && turn.state === "running"))
            .at(-1)
        : undefined;
    if (shown) opened = true;
    for (const turn of row.children) if (turn !== shown) closed.add(turn.id);
  }
  return closed;
}

export interface TraceLine {
  node: TraceNode;
  depth: number;
  parentId: string | null;
  open: boolean;
  /** Number of lines that a closed line hides. */
  hidden: number;
}

function countLines(nodes: readonly TraceNode[]): number {
  return nodes.reduce((sum, node) => sum + 1 + countLines(node.children), 0);
}

/** The visible lines in order. */
export function traceLines(
  tree: readonly TraceNode[],
  isOpen: (id: string) => boolean
): TraceLine[] {
  const lines: TraceLine[] = [];
  const visit = (node: TraceNode, depth: number, parentId: string | null) => {
    const open = node.children.length > 0 && isOpen(node.id);
    lines.push({ node, depth, parentId, open, hidden: open ? 0 : countLines(node.children) });
    if (open) for (const child of node.children) visit(child, depth + 1, node.id);
  };
  for (const node of tree) visit(node, 0, null);
  return lines;
}

const DRAWN_KEYS = [
  "id",
  "kind",
  "label",
  "detail",
  "mark",
  "color",
  "turnKind",
  "callKind",
  "details",
  "state",
  "start",
  "end",
  "holds",
  "error",
] as const satisfies readonly (keyof TraceNode)[];

function sameNode(a: TraceNode, b: TraceNode): boolean {
  return a === b || DRAWN_KEYS.every(key => a[key] === b[key]);
}

/** Both lines draw the same. A closed line also draws its children, as marks on its bar. */
export function sameLine(a: TraceLine, b: TraceLine): boolean {
  if (a.depth !== b.depth || a.open !== b.open || a.hidden !== b.hidden) return false;
  if (!sameNode(a.node, b.node)) return false;
  const before = a.node.children;
  const after = b.node.children;
  if (a.open || before === after) return before.length > 0 === after.length > 0;
  return (
    before.length === after.length && before.every((node, index) => sameNode(node, after[index]!))
  );
}

function leavesOf(nodes: readonly TraceNode[]): TraceNode[] {
  return nodes.flatMap(node =>
    node.children.length > 0
      ? leavesOf(node.children)
      : node.kind === "call" || node.kind === "model"
        ? [node]
        : []
  );
}

/** The finished call or model time with the greatest length. One item alone has no rank. */
export function longestLeaf(tree: readonly TraceNode[], now: number): string | null {
  const done = leavesOf(tree).filter(node => node.state !== "running" && hasLength(node));
  if (done.length < 2) return null;
  const length = (node: TraceNode) => spanEnd(node, now) - node.start;
  return done.reduce((best, node) => (length(node) > length(best) ? node : best)).id;
}

export interface TraceCounts {
  turns: number;
  calls: number;
  errors: number;
}

export function traceCounts(rows: readonly TraceRow[]): TraceCounts {
  const counts: TraceCounts = { turns: 0, calls: 0, errors: 0 };
  for (const row of rows) {
    for (const turn of row.turns) {
      counts.turns += 1;
      counts.calls += turn.calls.length;
      for (const call of turn.calls) if (call.state === "failed") counts.errors += 1;
    }
  }
  return counts;
}

/**
 * What the rows know about their calls. `partial` has a turn whose calls are absent, so the rows
 * cannot tell that no call failed.
 */
export function callCoverage(rows: readonly TraceRow[]): "complete" | "loading" | "partial" {
  const turns = rows.flatMap(row => row.turns);
  if (turns.some(turn => turn.details === "loading")) return "loading";
  return turns.some(turn => turn.details === "unavailable" || turn.partial)
    ? "partial"
    : "complete";
}

export function countCalls(node: TraceNode): number {
  return node.children.reduce(
    (sum, child) => sum + (child.kind === "call" ? 1 : countCalls(child)),
    0
  );
}

/** Last known moment of the tree. An open span adds only its start. */
export function lastMoment(tree: readonly TraceNode[]): number {
  return tree.reduce(
    (latest, node) => Math.max(latest, spanEnd(node, node.start), lastMoment(node.children)),
    Number.NEGATIVE_INFINITY
  );
}
