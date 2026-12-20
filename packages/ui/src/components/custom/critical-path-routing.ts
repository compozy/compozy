import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_controls";
export const CRITICAL_PATH_VIEW_W = 1000;
export const CRITICAL_PATH_ROW_H = 40;
export const CRITICAL_PATH_BAR_H = 30;
export const CRITICAL_PATH_HEADER_H = 24;
export const CRITICAL_PATH_GAP_PCT = 2.8;

export interface CriticalConnectorEdge {
  id: string;
  fromId: string;
  toId: string;
  isCritical: boolean;
  path: string;
}

export interface RoutableSpanBox {
  id: string;
  topPx: number;
  startPct: number;
  widthPct: number;
  isCritical: boolean;
  preds: readonly string[];
}

export interface PackableLaneSpan {
  id: string;
  code?: string;
  shortLabel?: string;
  durationMs: number;
}

export interface PackedLaneSpan<T extends PackableLaneSpan> {
  span: T;
  startMs: number;
  endMs: number;
  startPct: number;
  widthPct: number;
  isCritical: boolean;
}

export function formatCompactDuration(ms: number, locale = getLocale()): string {
  const sec = Math.max(0, Math.round(ms / 1000));
  if (sec < 60) return `${sec}s`;
  const mins = Math.floor(sec / 60);
  if (mins < 60) return m.ui_controls_minutes_short({ mins }, { locale });
  const hrs = Math.floor(mins / 60);
  const rem = mins % 60;
  return rem > 0 ? m.ui_controls_hours_minutes({ hrs, rem }, { locale }) : `${hrs}h`;
}

/**
 * Computes a guaranteed readable minimum width percentage for a bar so its visible label
 * (`shortLabel` when present, otherwise `code`) never truncates inside a 390 to 480 px panel.
 */
export function minSpanWidthPct(code?: string, shortLabel?: string): number {
  const visibleText = shortLabel || code || "";
  // px-2.5 (20) + border (2) + glyph (12) + gap (6) + breathing (10) = 50px
  const neededPx = 50 + visibleText.length * 7.5;
  return Math.min(46, Math.max(20, (neededPx / 368) * 100));
}

function findUnobstructedVerticalX(
  from: RoutableSpanBox,
  to: RoutableSpanBox,
  allBoxes: readonly RoutableSpanBox[],
  ovLeft: number,
  ovRight: number
): number {
  const minY = Math.min(from.topPx, to.topPx);
  const maxY = Math.max(from.topPx, to.topPx);
  const between = allBoxes.filter(
    box => box.id !== from.id && box.id !== to.id && box.topPx > minY + 1 && box.topPx < maxY - 1
  );
  const mid = (ovLeft + ovRight) / 2;
  if (between.length === 0) return mid;

  const candidates = [mid, ovLeft + 14, ovRight - 14, (ovLeft + mid) / 2, (mid + ovRight) / 2];
  for (const x of candidates) {
    if (x < ovLeft + 6 || x > ovRight - 6) continue;
    const blocked = between.some(box => {
      const bLeft = (box.startPct / 100) * CRITICAL_PATH_VIEW_W - 6;
      const bRight = ((box.startPct + box.widthPct) / 100) * CRITICAL_PATH_VIEW_W + 6;
      return x >= bLeft && x <= bRight;
    });
    if (!blocked) return x;
  }
  return mid;
}

function successorsOf(placed: readonly RoutableSpanBox[], id: string): RoutableSpanBox[] {
  const next: RoutableSpanBox[] = [];
  for (const box of placed) {
    for (const predId of box.preds) {
      if (predId === id) {
        next.push(box);
        break;
      }
    }
  }
  return next;
}

/**
 * Builds clean, non-crossing connectors between consecutive critical-chain spans and direct
 * neighbors of the focused span. Uses straight horizontal links on the same row, short
 * horizontal-tangent S-curves for forward row steps, and clean vertical stems when adjacent
 * lane hops overlap horizontally.
 */
export function buildCriticalEdges(
  placed: readonly RoutableSpanBox[],
  criticalChain: readonly string[],
  focusedSpanId: string | null
): CriticalConnectorEdge[] {
  const byId = new Map(placed.map(item => [item.id, item]));
  const edges: CriticalConnectorEdge[] = [];
  const seen = new Set<string>();
  const fmt = (n: number) => Math.round(n * 10) / 10;

  const addCurve = (from: RoutableSpanBox, to: RoutableSpanBox, isCritical: boolean) => {
    const id = `${from.id}->${to.id}`;
    if (seen.has(id)) return;
    seen.add(id);

    const fromLeft = (from.startPct / 100) * CRITICAL_PATH_VIEW_W;
    const fromRight = ((from.startPct + from.widthPct) / 100) * CRITICAL_PATH_VIEW_W;
    const toLeft = (to.startPct / 100) * CRITICAL_PATH_VIEW_W;
    const toRight = ((to.startPct + to.widthPct) / 100) * CRITICAL_PATH_VIEW_W;

    const y1 = from.topPx + CRITICAL_PATH_ROW_H / 2;
    const y2 = to.topPx + CRITICAL_PATH_ROW_H / 2;
    const dy = y2 >= y1 ? 1 : -1;

    let path: string;
    if (Math.abs(y1 - y2) < 1 && toLeft >= fromRight - 4) {
      path = `M ${fmt(fromRight)} ${fmt(y1)} L ${fmt(toLeft)} ${fmt(y2)}`;
    } else if (toLeft >= fromRight - 4) {
      const midX = (fromRight + toLeft) / 2;
      path = `M ${fmt(fromRight)} ${fmt(y1)} C ${fmt(midX)} ${fmt(y1)} ${fmt(midX)} ${fmt(y2)} ${fmt(toLeft)} ${fmt(y2)}`;
    } else {
      const ovLeft = Math.max(fromLeft, toLeft);
      const ovRight = Math.min(fromRight, toRight);
      const sy = y1 + dy * (CRITICAL_PATH_BAR_H / 2);
      const ey = y2 - dy * (CRITICAL_PATH_BAR_H / 2);
      if (ovRight - ovLeft >= 24) {
        const anchorX = findUnobstructedVerticalX(from, to, placed, ovLeft, ovRight);
        path = `M ${fmt(anchorX)} ${fmt(sy)} L ${fmt(anchorX)} ${fmt(ey)}`;
      } else {
        const startX = fromLeft + (fromRight - fromLeft) * 0.72;
        const endX = toLeft + (toRight - toLeft) * 0.28;
        const midY = (sy + ey) / 2;
        path = `M ${fmt(startX)} ${fmt(sy)} C ${fmt(startX)} ${fmt(midY)} ${fmt(endX)} ${fmt(midY)} ${fmt(endX)} ${fmt(ey)}`;
      }
    }

    edges.push({ id, fromId: from.id, toId: to.id, isCritical, path });
  };

  for (let i = 0; i < criticalChain.length - 1; i += 1) {
    const from = byId.get(criticalChain[i]!);
    const to = byId.get(criticalChain[i + 1]!);
    if (from && to) addCurve(from, to, true);
  }

  if (focusedSpanId) {
    const focused = byId.get(focusedSpanId);
    if (focused) {
      for (const predId of focused.preds) {
        const pred = byId.get(predId);
        if (pred) addCurve(pred, focused, pred.isCritical && focused.isCritical);
      }
      for (const next of successorsOf(placed, focused.id)) {
        addCurve(focused, next, focused.isCritical && next.isCritical);
      }
    }
  }

  return edges;
}

/**
 * Packs a lane's spans onto wrapped sub-rows without overlapping labels, keeping
 * critical chains unbroken where room permits and aligning downward exits to the
 * bottom sub-row so cross-lane connectors do not cross empty rows.
 */
export function packLaneSubRows<T extends PackableLaneSpan>(
  laneSpans: readonly T[],
  laneIndex: number,
  laneIndexById: ReadonlyMap<string, number>,
  startMap: ReadonlyMap<string, number>,
  endMap: ReadonlyMap<string, number>,
  preds: ReadonlyMap<string, string[]>,
  criticalChain: readonly string[],
  criticalSet: ReadonlySet<string>,
  scaleMs: number
): PackedLaneSpan<T>[][] {
  const widthById = new Map<string, number>();
  for (const span of laneSpans) {
    const startMs = startMap.get(span.id) ?? 0;
    const endMs = endMap.get(span.id) ?? span.durationMs;
    const rawWidthPct = ((endMs - startMs) / scaleMs) * 100;
    widthById.set(span.id, Math.max(minSpanWidthPct(span.code, span.shortLabel), rawWidthPct));
  }

  const laneCritical = criticalChain.filter(id => widthById.has(id));
  const maxStartById = new Map<string, number>();
  let trailing = 0;
  for (let i = laneCritical.length - 1; i >= 0; i -= 1) {
    const id = laneCritical[i]!;
    trailing += (widthById.get(id) ?? 20) + (trailing > 0 ? CRITICAL_PATH_GAP_PCT : 0);
    maxStartById.set(id, Math.max(0, 100 - trailing));
  }

  const sameTimeShift = new Map<number, number>();
  for (const id of laneCritical) {
    const startMs = startMap.get(id) ?? 0;
    const cap = maxStartById.get(id);
    if (cap !== undefined) {
      const prev = sameTimeShift.get(startMs);
      sameTimeShift.set(startMs, prev === undefined ? cap : Math.min(prev, cap));
    }
  }

  const subRows: PackedLaneSpan<T>[][] = [];
  const placedEnd = new Map<string, number>();

  for (const span of laneSpans) {
    const startMs = startMap.get(span.id) ?? 0;
    const endMs = endMap.get(span.id) ?? span.durationMs;
    const widthPct = widthById.get(span.id) ?? 20;
    const rawStartPct = (startMs / scaleMs) * 100;
    const shiftedStart = sameTimeShift.has(startMs)
      ? Math.min(rawStartPct, sameTimeShift.get(startMs)!)
      : rawStartPct;

    let minFromPred = 0;
    for (const predId of preds.get(span.id) ?? []) {
      const end = placedEnd.get(predId);
      if (end !== undefined && end + CRITICAL_PATH_GAP_PCT > minFromPred) {
        minFromPred = end + CRITICAL_PATH_GAP_PCT;
      }
    }

    const desiredStart = Math.max(
      0,
      Math.min(
        100 - widthPct,
        Math.max(shiftedStart, minFromPred <= 100 - widthPct ? minFromPred : 0)
      )
    );

    const spanPreds = new Set(preds.get(span.id) ?? []);
    let chosenRow = -1;
    let chosenStart = desiredStart;
    for (let r = 0; r < subRows.length; r += 1) {
      const row = subRows[r]!;
      const last = row[row.length - 1];
      const lastEnd = last ? last.startPct + last.widthPct : -CRITICAL_PATH_GAP_PCT;
      if (lastEnd + CRITICAL_PATH_GAP_PCT <= desiredStart + 0.1) {
        chosenRow = r;
        chosenStart = desiredStart;
        break;
      }
      if (
        last &&
        spanPreds.has(last.span.id) &&
        lastEnd + CRITICAL_PATH_GAP_PCT + widthPct <= 100
      ) {
        chosenRow = r;
        chosenStart = lastEnd + CRITICAL_PATH_GAP_PCT;
        break;
      }
    }

    if (chosenRow === -1) {
      chosenRow = subRows.length;
      subRows.push([]);
      chosenStart = Math.max(0, Math.min(100 - widthPct, shiftedStart));
    }

    subRows[chosenRow]!.push({
      span,
      startMs,
      endMs,
      startPct: chosenStart,
      widthPct,
      isCritical: criticalSet.has(span.id),
    });
    placedEnd.set(span.id, chosenStart + widthPct);
  }

  if (subRows.length > 1 && laneCritical.length > 0) {
    const firstId = laneCritical[0]!;
    const lastId = laneCritical[laneCritical.length - 1]!;
    const firstIdx = criticalChain.indexOf(firstId);
    const lastIdx = criticalChain.indexOf(lastId);
    const prevSpanLane = firstIdx > 0 ? laneIndexById.get(criticalChain[firstIdx - 1]!) : undefined;
    const nextSpanLane =
      lastIdx >= 0 && lastIdx < criticalChain.length - 1
        ? laneIndexById.get(criticalChain[lastIdx + 1]!)
        : undefined;
    const entersFromAbove = prevSpanLane !== undefined && prevSpanLane < laneIndex;
    const exitsDownward = nextSpanLane !== undefined && nextSpanLane > laneIndex;

    if (exitsDownward && !entersFromAbove) {
      const exitRowIdx = subRows.findIndex(row => row.some(item => item.span.id === lastId));
      if (exitRowIdx >= 0 && exitRowIdx < subRows.length - 1) {
        const [exitRow] = subRows.splice(exitRowIdx, 1);
        subRows.push(exitRow!);
      }
    } else if (exitsDownward && entersFromAbove && firstId !== lastId) {
      const exitRowIdx = subRows.findIndex(row => row.some(item => item.span.id === lastId));
      const bottomRow = subRows[subRows.length - 1]!;
      if (exitRowIdx >= 0 && exitRowIdx < subRows.length - 1) {
        const sourceRow = subRows[exitRowIdx]!;
        const itemIdx = sourceRow.findIndex(item => item.span.id === lastId);
        const exitItem = itemIdx >= 0 ? sourceRow[itemIdx] : undefined;
        const bottomLast = bottomRow[bottomRow.length - 1];
        const bottomEnd = bottomLast
          ? bottomLast.startPct + bottomLast.widthPct
          : -CRITICAL_PATH_GAP_PCT;
        if (exitItem && bottomEnd + CRITICAL_PATH_GAP_PCT <= exitItem.startPct + 0.1) {
          sourceRow.splice(itemIdx, 1);
          bottomRow.push(exitItem);
        }
      }
    }
  }

  return subRows.filter(row => row.length > 0);
}
