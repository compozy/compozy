export type TickMeterTone = "strong" | "mid" | "soft" | "attention" | "destructive";

export interface TickMeterSegment {
  id: string;
  label: string;
  value: number;
  /** Formatted display value (for example `"840k"` or `"$10.20"`). */
  formatted?: string;
  /** Optional secondary annotation (for example `"$10.20"` alongside token count). */
  secondary?: string;
  tone?: TickMeterTone;
}

export interface TickSlot {
  key: string;
  segmentId: string | null;
  tone: TickMeterTone | "empty";
  overLimit: boolean;
  isLiveEdge: boolean;
}

export interface TickAllocationResult {
  slots: TickSlot[];
  limitTickIndex: number | null;
  usedTotal: number;
  ratio: number | null;
  state: "ok" | "warn" | "limit";
}

const DEFAULT_TONE_ORDER: readonly TickMeterTone[] = ["strong", "mid", "soft", "soft"];

export function safeNonNegative(n: number | null | undefined): number {
  return typeof n === "number" && Number.isFinite(n) && n > 0 ? n : 0;
}

export function resolveSegmentTone(segment: TickMeterSegment, index: number): TickMeterTone {
  return (
    segment.tone ?? DEFAULT_TONE_ORDER[Math.min(index, DEFAULT_TONE_ORDER.length - 1)] ?? "soft"
  );
}

export function formatSharePercent(value: number, total: number): string {
  if (total <= 0 || value <= 0) return "0%";
  const pct = (value / total) * 100;
  if (pct < 1) return "<1%";
  return `${Math.round(pct)}%`;
}

/**
 * Largest-remainder tick allocation ported from AffectUI `agent-time-split-clean.tsx`,
 * extended with an optional budget ceiling from `usage-meter-clean.tsx`.
 * Every positive segment receives at least one tick, and ticks past the ceiling mark over-limit.
 */
export function computeTickAllocation(
  segments: readonly TickMeterSegment[],
  tickCount: number,
  limit: number | null | undefined,
  warnAt: number,
  live: boolean
): TickAllocationResult {
  const n = Math.max(12, Math.min(120, Math.round(Number.isFinite(tickCount) ? tickCount : 48)));
  const cleanValues = segments.map(seg => safeNonNegative(seg.value));
  const usedTotal = cleanValues.reduce((sum, v) => sum + v, 0);
  const cap = safeNonNegative(limit);
  const hasLimit = cap > 0;
  const ratio = hasLimit ? usedTotal / cap : null;
  const state: "ok" | "warn" | "limit" =
    ratio === null ? "ok" : ratio >= 1 ? "limit" : ratio >= warnAt ? "warn" : "ok";

  const scale = hasLimit ? Math.max(cap, usedTotal) : usedTotal;
  const counts = segments.map(() => 0);

  if (scale > 0) {
    const usedTicks = hasLimit
      ? Math.min(n, Math.max(usedTotal > 0 ? 1 : 0, Math.round((usedTotal / scale) * n)))
      : n;
    const raw = cleanValues.map(v => (usedTotal > 0 ? (v / usedTotal) * usedTicks : 0));
    for (let i = 0; i < raw.length; i += 1) {
      counts[i] = cleanValues[i]! > 0 ? Math.max(1, Math.floor(raw[i]!)) : 0;
    }
    let left = usedTicks - counts.reduce((sum, c) => sum + c, 0);
    const remainders = raw
      .map((r, i) => ({ rem: r - Math.floor(r), idx: i }))
      .sort((a, b) => b.rem - a.rem);
    for (let k = 0; left > 0 && k < remainders.length * 2; k += 1) {
      const idx = remainders[k % remainders.length]!.idx;
      if (cleanValues[idx]! > 0) {
        counts[idx] = (counts[idx] ?? 0) + 1;
        left -= 1;
      }
    }
    while (left < 0) {
      let maxIdx = 0;
      for (let i = 1; i < counts.length; i += 1) {
        if ((counts[i] ?? 0) > (counts[maxIdx] ?? 0)) maxIdx = i;
      }
      if ((counts[maxIdx] ?? 0) <= 0) break;
      counts[maxIdx] = (counts[maxIdx] ?? 0) - 1;
      left += 1;
    }
  }

  const limitTickIndex = hasLimit ? Math.min(n, Math.max(1, Math.round((cap / scale) * n))) : null;
  const slots: TickSlot[] = [];
  let cursor = 0;

  for (let i = 0; i < segments.length; i += 1) {
    const seg = segments[i]!;
    const tone = resolveSegmentTone(seg, i);
    const count = counts[i] ?? 0;
    for (let k = 0; k < count && cursor < n; k += 1) {
      slots.push({
        key: `tick-${cursor}`,
        segmentId: seg.id,
        tone,
        overLimit: limitTickIndex !== null && cursor >= limitTickIndex,
        isLiveEdge: false,
      });
      cursor += 1;
    }
  }

  if (live && cursor > 0) {
    slots[cursor - 1] = { ...slots[cursor - 1]!, isLiveEdge: true };
  }

  while (cursor < n) {
    slots.push({
      key: `tick-${cursor}`,
      segmentId: null,
      tone: "empty",
      overLimit: false,
      isLiveEdge: false,
    });
    cursor += 1;
  }

  return { slots, limitTickIndex, usedTotal, ratio, state };
}
