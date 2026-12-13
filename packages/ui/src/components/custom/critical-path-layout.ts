import type { ReactNode } from "react";

import {
  buildCriticalEdges,
  CRITICAL_PATH_HEADER_H,
  CRITICAL_PATH_ROW_H,
  packLaneSubRows,
  type CriticalConnectorEdge,
} from "./critical-path-routing";

export type CriticalPathSpanStatus =
  | "done"
  | "running"
  | "waiting"
  | "attention"
  | "failed"
  | "queued";

export interface CriticalPathLane {
  id: string;
  label: string;
}

export interface CriticalPathSpan {
  id: string;
  /** Short code rendered inside compact bars (for example `"S5"`). */
  code?: string;
  /** Concise 1 to 2 word label that fits cleanly inside the bar next to `code`. */
  shortLabel?: string;
  /** Full title shown on hover, focus, and inspection. */
  label: string;
  lane: string;
  status: CriticalPathSpanStatus;
  /**
   * Measured elapsed time in ms. Omit it for unstarted work: the span then takes a
   * nominal slot and shows no duration.
   */
  durationMs?: number;
  /** True when `durationMs` is a nominal slot rather than measured runtime. */
  estimatedSlot?: boolean;
  /** Upstream span IDs that must finish before this span starts. */
  deps?: readonly string[];
  /** Optional owner avatar rendered in the inspection strip. */
  owner?: ReactNode;
  ownerName?: string;
  /** Concise detail shown when inspected. */
  detail?: string;
  /** Optional count of repair or retry rounds. */
  rounds?: number;
}

/** A span after layout normalization: it always carries a positive axis weight. */
export type NormalizedCriticalSpan = CriticalPathSpan & { durationMs: number };

export interface PlacedCriticalSpan {
  span: NormalizedCriticalSpan;
  laneId: string;
  row: number;
  topPx: number;
  startMs: number;
  endMs: number;
  startPct: number;
  widthPct: number;
  slackMs: number;
  isCritical: boolean;
  preds: string[];
  succs: string[];
}

export interface PlacedCriticalLaneBand {
  lane: CriticalPathLane;
  headerTopPx: number;
  startRow: number;
  rowCount: number;
  heightPx: number;
}

export interface CriticalPathLayout {
  placed: PlacedCriticalSpan[];
  laneBands: PlacedCriticalLaneBand[];
  edges: CriticalConnectorEdge[];
  rowSpanIds: string[][];
  totalHeightPx: number;
  runEndMs: number;
  criticalChain: string[];
  criticalSet: ReadonlySet<string>;
  totalCount: number;
  remainingCriticalCount: number;
  bottleneck: PlacedCriticalSpan | null;
}

/** Axis weight of a span without a measured duration. */
const NOMINAL_SLOT_MS = 60_000;

/**
 * Pure topological scheduler and critical-chain solver ported from AffectUI
 * `critical-path-clean.tsx`. Uses character-fitted bars so short titles never truncate,
 * packs sequential chains onto clean wrapped sub-rows, and aligns cross-lane exits.
 */
export function computeCriticalPath(
  lanesInput: readonly CriticalPathLane[],
  spansInput: readonly CriticalPathSpan[],
  criticalOnly: boolean,
  focusedSpanId: string | null = null
): CriticalPathLayout {
  const byId = new Map<string, NormalizedCriticalSpan>();
  const spans: NormalizedCriticalSpan[] = [];
  for (const span of spansInput) {
    if (byId.has(span.id)) continue;
    const duration = span.durationMs;
    const measured = typeof duration === "number" && Number.isFinite(duration) && duration > 0;
    const normalized: NormalizedCriticalSpan = {
      ...span,
      durationMs: measured ? duration : NOMINAL_SLOT_MS,
      estimatedSlot: span.estimatedSlot === true || !measured,
    };
    byId.set(span.id, normalized);
    spans.push(normalized);
  }

  const lanes: CriticalPathLane[] = [...lanesInput];
  for (const span of spans) {
    if (!lanes.some(lane => lane.id === span.lane)) {
      lanes.push({ id: span.lane, label: span.lane });
    }
  }

  const visitState = new Map<string, 1 | 2>();
  const preds = new Map<string, string[]>();
  const order: string[] = [];

  for (const root of spans) {
    if (visitState.has(root.id)) continue;
    const stack: { id: string; deps: string[]; cursor: number; kept: string[] }[] = [
      {
        id: root.id,
        deps: (root.deps ?? []).filter(
          (dep, idx, arr) => dep !== root.id && byId.has(dep) && arr.indexOf(dep) === idx
        ),
        cursor: 0,
        kept: [],
      },
    ];
    visitState.set(root.id, 1);
    while (stack.length > 0) {
      const top = stack[stack.length - 1]!;
      if (top.cursor < top.deps.length) {
        const depId = top.deps[top.cursor++]!;
        const st = visitState.get(depId);
        if (st === 1) continue;
        top.kept.push(depId);
        if (!st) {
          const depSpan = byId.get(depId)!;
          visitState.set(depId, 1);
          stack.push({
            id: depId,
            deps: (depSpan.deps ?? []).filter(
              (d, idx, arr) => d !== depId && byId.has(d) && arr.indexOf(d) === idx
            ),
            cursor: 0,
            kept: [],
          });
        }
        continue;
      }
      visitState.set(top.id, 2);
      preds.set(top.id, top.kept);
      order.push(top.id);
      stack.pop();
    }
  }

  const startMap = new Map<string, number>();
  const endMap = new Map<string, number>();
  for (const id of order) {
    const span = byId.get(id)!;
    let earliest = 0;
    for (const dep of preds.get(id) ?? []) {
      const depEnd = endMap.get(dep) ?? 0;
      if (depEnd > earliest) earliest = depEnd;
    }
    startMap.set(id, earliest);
    endMap.set(id, earliest + span.durationMs);
  }

  let runEndMs = 0;
  for (const value of endMap.values()) {
    if (value > runEndMs) runEndMs = value;
  }

  const succs = new Map<string, string[]>(order.map(id => [id, []]));
  for (const id of order) {
    for (const dep of preds.get(id) ?? []) succs.get(dep)?.push(id);
  }

  const criticalChain: string[] = [];
  let current: string | undefined;
  for (const id of order) {
    if (current === undefined || (endMap.get(id) ?? 0) > (endMap.get(current) ?? 0) + 1e-6) {
      current = id;
    }
  }
  while (current !== undefined) {
    criticalChain.unshift(current);
    let nextPred: string | undefined;
    for (const dep of preds.get(current) ?? []) {
      if (nextPred === undefined || (endMap.get(dep) ?? 0) > (endMap.get(nextPred) ?? 0) + 1e-6) {
        nextPred = dep;
      }
    }
    current = nextPred;
  }
  const criticalSet = new Set(criticalChain);

  const latestFinish = new Map<string, number>();
  for (let i = order.length - 1; i >= 0; i -= 1) {
    const id = order[i]!;
    let lf = runEndMs;
    for (const nextId of succs.get(id) ?? []) {
      const nextSpan = byId.get(nextId)!;
      lf = Math.min(lf, (latestFinish.get(nextId) ?? runEndMs) - nextSpan.durationMs);
    }
    latestFinish.set(id, lf);
  }

  const visibleSpans = criticalOnly ? spans.filter(s => criticalSet.has(s.id)) : spans;
  const scaleMs = Math.max(runEndMs, 1);
  const activeLanes = lanes.filter(lane => visibleSpans.some(s => s.lane === lane.id));
  const spanLaneIndex = new Map<string, number>();
  activeLanes.forEach((lane, idx) => {
    for (const span of visibleSpans) {
      if (span.lane === lane.id) spanLaneIndex.set(span.id, idx);
    }
  });

  const laneBands: PlacedCriticalLaneBand[] = [];
  const placed: PlacedCriticalSpan[] = [];
  const rowSpanIds: string[][] = [];
  let nextRow = 0;
  let yCursor = 0;

  activeLanes.forEach((lane, laneIdx) => {
    const laneSpans = visibleSpans
      .filter(s => s.lane === lane.id)
      .sort((a, b) => {
        const diff = (startMap.get(a.id) ?? 0) - (startMap.get(b.id) ?? 0);
        if (diff !== 0) return diff;
        const critDiff = (criticalSet.has(a.id) ? 0 : 1) - (criticalSet.has(b.id) ? 0 : 1);
        return critDiff !== 0 ? critDiff : a.id.localeCompare(b.id);
      });

    const headerTopPx = yCursor;
    yCursor += CRITICAL_PATH_HEADER_H;
    const laneStartRow = nextRow;
    const subRows = packLaneSubRows(
      laneSpans,
      laneIdx,
      spanLaneIndex,
      startMap,
      endMap,
      preds,
      criticalChain,
      criticalSet,
      scaleMs
    );

    subRows.forEach((rowItems, subRow) => {
      const row = laneStartRow + subRow;
      while (rowSpanIds.length <= row) rowSpanIds.push([]);
      for (const item of rowItems) {
        rowSpanIds[row]!.push(item.span.id);
        placed.push({
          span: item.span,
          laneId: lane.id,
          row,
          topPx: yCursor + subRow * CRITICAL_PATH_ROW_H,
          startMs: item.startMs,
          endMs: item.endMs,
          startPct: item.startPct,
          widthPct: item.widthPct,
          slackMs: Math.max(0, (latestFinish.get(item.span.id) ?? item.endMs) - item.endMs),
          isCritical: item.isCritical,
          preds: preds.get(item.span.id) ?? [],
          succs: succs.get(item.span.id) ?? [],
        });
      }
    });

    const rowCount = Math.max(1, subRows.length);
    const rowsHeight = rowCount * CRITICAL_PATH_ROW_H;
    laneBands.push({
      lane,
      headerTopPx,
      startRow: laneStartRow,
      rowCount,
      heightPx: CRITICAL_PATH_HEADER_H + rowsHeight,
    });
    nextRow += rowCount;
    yCursor += rowsHeight + 4;
  });

  const edges = buildCriticalEdges(
    placed.map(item => ({
      id: item.span.id,
      topPx: item.topPx,
      startPct: item.startPct,
      widthPct: item.widthPct,
      isCritical: item.isCritical,
      preds: item.preds,
    })),
    criticalChain,
    focusedSpanId
  );

  const remainingCriticalCount = criticalChain.filter(id => byId.get(id)?.status !== "done").length;
  const bottleneck =
    placed.find(
      item =>
        item.isCritical &&
        (item.span.status === "failed" ||
          item.span.status === "attention" ||
          item.span.status === "running")
    ) ??
    placed.find(item => item.isCritical && item.span.status !== "done") ??
    null;

  return {
    placed,
    laneBands,
    edges,
    rowSpanIds,
    totalHeightPx: Math.max(CRITICAL_PATH_ROW_H, yCursor),
    runEndMs,
    criticalChain,
    criticalSet,
    totalCount: spans.length,
    remainingCriticalCount,
    bottleneck,
  };
}
