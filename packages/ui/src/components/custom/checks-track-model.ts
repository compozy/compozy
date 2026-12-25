import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/ui_controls";
export type CheckTrackStatus = "passed" | "running" | "pending" | "failed" | "skipped";

export interface CheckTrackItem {
  id: string;
  label: string;
  status: CheckTrackStatus;
  /** Offset from the run start in ms (places the bar on the time axis). */
  startMs?: number;
  /** Elapsed or completed duration in ms. */
  durationMs?: number;
  /** Preformatted duration text. Wins over `durationMs` in the time column. */
  duration?: string;
  /** Plain-language explanation shown first when the row expands. */
  detail?: string;
  /** Optional read-only line about automatic repair progress. */
  repairNote?: string;
  /** Raw log excerpt, collapsed under `Technical details`. */
  excerpt?: string;
}

export const CHECK_STATUS_WORD = {
  passed: m.ui_controls_passed,
  running: m.ui_controls_running,
  pending: m.ui_controls_queued,
  failed: m.ui_controls_failed,
  skipped: m.ui_controls_skipped,
} satisfies Record<CheckTrackStatus, () => string>;

/** Shared column template of the header and every row: label, waterfall bar, time. */
export const CHECKS_GRID_CLASS = "grid-cols-[minmax(122px,44%)_minmax(0,1fr)_58px]";
/** Rows without a time axis: the label wraps and the status sits at the end. */
export const CHECKS_UNTIMED_GRID_CLASS = "grid-cols-[minmax(0,1fr)_auto]";

/** True when any check reports a start or a duration, so the time axis has data to show. */
export function hasCheckTiming(items: readonly CheckTrackItem[]): boolean {
  return items.some(item => item.startMs !== undefined || item.durationMs !== undefined);
}

const AXIS_STEP_MS = 30_000;
const MIN_AXIS_MS = 60_000;
const PENDING_GUESS_MS = 20_000;
const ACTIVE_GUESS_MS = 30_000;

/** Formats an axis or duration value as `45s`, `2m` or `2m 5s`. */
export function formatCheckTime(ms: number, locale = getLocale()): string {
  const sec = Math.max(0, Math.round(ms / 1000));
  if (sec < 60) return `${sec}s`;
  const mins = Math.floor(sec / 60);
  const rem = sec % 60;
  return rem > 0
    ? m.ui_controls_minutes_seconds({ mins, rem }, { locale })
    : m.ui_controls_minutes_short({ mins }, { locale });
}

/**
 * Axis length in ms: the explicit value when positive, else the latest item end rounded up to the
 * next 30 s step, never below 60 s. Items without a duration count as a short guess.
 */
export function resolveCheckScaleMs(items: readonly CheckTrackItem[], explicit?: number): number {
  if (explicit && explicit > 0) return explicit;
  let maxEnd = 0;
  for (const item of items) {
    const guess = item.status === "pending" ? PENDING_GUESS_MS : ACTIVE_GUESS_MS;
    const end = (item.startMs ?? 0) + (item.durationMs ?? guess);
    if (end > maxEnd) maxEnd = end;
  }
  return Math.max(MIN_AXIS_MS, Math.ceil(maxEnd / AXIS_STEP_MS) * AXIS_STEP_MS);
}

/** Id of the slowest passed check, so the track can mark the long pole. */
export function findSlowestPassedId(items: readonly CheckTrackItem[]): string | null {
  let slowestId: string | null = null;
  let slowestMs = 0;
  for (const item of items) {
    if (item.status === "passed" && (item.durationMs ?? 0) > slowestMs) {
      slowestMs = item.durationMs ?? 0;
      slowestId = item.id;
    }
  }
  return slowestId;
}

/** Bar position in percent of the axis. The bar stays visible (min 6%) and inside the rail. */
export function checkBarGeometry(
  item: CheckTrackItem,
  scaleMs: number
): { leftPct: number; widthPct: number } {
  const startMs = item.startMs ?? 0;
  const rawDuration =
    item.durationMs ?? (item.status === "pending" ? scaleMs * 0.14 : scaleMs * 0.2);
  const leftPct = Math.max(0, Math.min(92, (startMs / scaleMs) * 100));
  const widthPct = Math.max(6, Math.min(100 - leftPct, (rawDuration / scaleMs) * 100));
  return { leftPct, widthPct };
}

/** Time column text: preformatted duration, else formatted `durationMs`, else the status word. */
export function checkTimeLabel(item: CheckTrackItem, locale = getLocale()): string {
  if (item.duration) return item.duration;
  if (item.durationMs !== undefined) return formatCheckTime(item.durationMs, locale);
  return CHECK_STATUS_WORD[item.status]({}, { locale });
}

/** A row expands only when it has something to reveal. */
export function hasCheckDetail(item: CheckTrackItem): boolean {
  return Boolean(item.detail || item.repairNote || item.excerpt);
}
