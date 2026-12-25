import * as m from "@compozy/i18n/messages/ui_controls";
export type StageTrackStatus = "queued" | "running" | "attention" | "done" | "failed";

/** Plain status words shared by the node accessible names and the detail card. */
export const STAGE_STATUS_LABEL = {
  queued: m.ui_controls_up_next,
  running: m.ui_controls_in_progress,
  attention: m.ui_controls_needs_your_input,
  done: m.ui_controls_done,
  failed: m.ui_controls_needs_attention,
} satisfies Record<StageTrackStatus, () => string>;

export interface StageTrackStage {
  id: string;
  label: string;
  status: StageTrackStatus;
  /** Short counter (shown only when `showStageMeta` is enabled or inside inspection). */
  meta?: string;
  /** Concise status detail shown in the click-to-open card. */
  detail?: string;
  /** Elapsed duration label (for example `"18m"`). */
  duration?: string;
  /** Optional 0 to 1 progress fill on a running stage. */
  progress?: number;
}

export interface StageTrackLoop {
  id: string;
  /** Stage ID that sent work back. */
  from: string;
  /** Earlier (or same) stage ID that received the return. */
  to: string;
  /** Number of returns along this path. */
  count: number;
  /** Short name of the loop (shown in detail and accessible label). */
  label?: string;
  /** Ordered return reasons, oldest first. */
  reasons?: readonly string[];
  /** Optional metadata flag (visual arc stays strictly neutral per calm color discipline). */
  failed?: boolean;
}

export interface StageArcGeometry {
  /** Primary (latest or active) loop drawn as the single visible arc. */
  loop: StageTrackLoop;
  /** All valid return loops folded into this single chip's total count and detail card. */
  foldedLoops: readonly StageTrackLoop[];
  /** Combined count across all folded return loops. */
  totalCount: number;
  fromIndex: number;
  toIndex: number;
  path: string;
  headPath: string;
  chipLeftPct: number;
  chipTopPx: number;
}

export interface StageArcLayout {
  arcs: StageArcGeometry[];
  heightPx: number;
}

export const STAGE_ARC_VIEW_W = 1000;
const ARC_TOP_Y = 2;
const ARC_Y = 22;
const ARC_CORNER_R = 8;

/**
 * Computes a single calm non-crossing return arc under the stage rail.
 * Multiple return paths fold into the latest or active arc's count chip (for example
 * `"4 fixes"`) so lines and chips never stack or overlap; clicking the chip lists every path.
 */
export function buildStageArcLayout(
  stages: readonly StageTrackStage[],
  loops: readonly StageTrackLoop[]
): StageArcLayout {
  const indexById = new Map<string, number>();
  stages.forEach((stage, index) => {
    if (!indexById.has(stage.id)) indexById.set(stage.id, index);
  });

  const n = stages.length;
  if (n === 0 || loops.length === 0) return { arcs: [], heightPx: 0 };

  const seen = new Set<string>();
  const valid = loops.filter(loop => {
    if (loop.count <= 0) return false;
    const fromIdx = indexById.get(loop.from);
    const toIdx = indexById.get(loop.to);
    if (fromIdx === undefined || toIdx === undefined || toIdx > fromIdx) return false;
    if (seen.has(loop.id)) return false;
    seen.add(loop.id);
    return true;
  });

  if (valid.length === 0) return { arcs: [], heightPx: 0 };

  // Prefer the loop originating from a failed/attention/running stage, otherwise the latest stage.
  const primary = valid.reduce((best, candidate) => {
    const bestIdx = indexById.get(best.from) ?? 0;
    const candIdx = indexById.get(candidate.from) ?? 0;
    const bestStage = stages[bestIdx];
    const candStage = stages[candIdx];
    const rank = (s?: StageTrackStage) =>
      s?.status === "failed" || s?.status === "attention" ? 2 : s?.status === "running" ? 1 : 0;
    if (rank(candStage) !== rank(bestStage)) {
      return rank(candStage) > rank(bestStage) ? candidate : best;
    }
    return candIdx >= bestIdx ? candidate : best;
  });

  const totalCount = valid.reduce((sum, item) => sum + item.count, 0);
  const fromIndex = indexById.get(primary.from)!;
  const toIndex = indexById.get(primary.to)!;
  const centerX = (idx: number) => ((idx + 0.5) / n) * STAGE_ARC_VIEW_W;
  const xFrom = centerX(fromIndex);
  const xTo = centerX(toIndex);
  const y = ARC_Y;

  let path: string;
  let headPath: string;
  let chipLeftPct: number;

  if (fromIndex === toIndex) {
    const half = Math.min(34, STAGE_ARC_VIEW_W / (n * 3));
    const x1 = xFrom + half;
    const x2 = xFrom - half;
    const r = Math.min(ARC_CORNER_R, half * 0.6, (y - ARC_TOP_Y) / 2);
    path = `M ${x1} ${ARC_TOP_Y} V ${y - r} Q ${x1} ${y} ${x1 - r} ${y} H ${x2 + r} Q ${x2} ${y} ${x2} ${y - r} V ${ARC_TOP_Y + 4}`;
    headPath = `M ${x2 - 5} ${ARC_TOP_Y + 7} L ${x2} ${ARC_TOP_Y + 2} L ${x2 + 5} ${ARC_TOP_Y + 7}`;
    chipLeftPct = (xFrom / STAGE_ARC_VIEW_W) * 100;
  } else {
    const dir = xTo < xFrom ? -1 : 1;
    const r = Math.min(ARC_CORNER_R, Math.abs(xFrom - xTo) / 4, (y - ARC_TOP_Y) / 2);
    path = [
      `M ${xFrom} ${ARC_TOP_Y}`,
      `V ${y - r}`,
      `Q ${xFrom} ${y} ${xFrom + dir * r} ${y}`,
      `H ${xTo - dir * r}`,
      `Q ${xTo} ${y} ${xTo} ${y - r}`,
      `V ${ARC_TOP_Y + 4}`,
    ].join(" ");
    headPath = `M ${xTo - 5} ${ARC_TOP_Y + 7} L ${xTo} ${ARC_TOP_Y + 2} L ${xTo + 5} ${ARC_TOP_Y + 7}`;
    chipLeftPct = ((xFrom + xTo) / 2 / STAGE_ARC_VIEW_W) * 100;
  }

  return {
    arcs: [
      {
        loop: primary,
        foldedLoops: valid,
        totalCount,
        fromIndex,
        toIndex,
        path,
        headPath,
        chipLeftPct,
        chipTopPx: y,
      },
    ],
    heightPx: ARC_Y + 16,
  };
}
