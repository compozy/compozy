/**
 * Single pinned time base for every Spec Cycle fixture.
 * Never call `Date.now()` in a fixture so gallery captures stay deterministic.
 */
export const SPEC_CYCLE_NOW_ISO = "2026-12-10T13:30:00Z";
export const SPEC_CYCLE_NOW_MS = Date.parse(SPEC_CYCLE_NOW_ISO);

const USD_FORMATTER = new Intl.NumberFormat("en-US", {
  style: "currency",
  currency: "USD",
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
});

/** Returns a deterministic ISO timestamp `minutes` and `seconds` before `SPEC_CYCLE_NOW_ISO`. */
export function isoAgo(minutes: number, seconds = 0): string {
  return new Date(SPEC_CYCLE_NOW_MS - (minutes * 60 + seconds) * 1000).toISOString();
}

/** Compact pinned elapsed duration ("42s", "48m", "2h 18m") against `nowMs`. */
export function formatPinnedElapsed(iso: string, nowMs = SPEC_CYCLE_NOW_MS): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  const diffSec = Math.max(0, Math.round((nowMs - ms) / 1000));
  if (diffSec < 60) return `${diffSec}s`;
  const totalMins = Math.floor(diffSec / 60);
  if (totalMins < 60) return `${totalMins}m`;
  const totalHours = Math.floor(totalMins / 60);
  const mins = totalMins % 60;
  if (totalHours < 24) return mins > 0 ? `${totalHours}h ${mins}m` : `${totalHours}h`;
  const days = Math.floor(totalHours / 24);
  const hours = totalHours % 24;
  return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
}

/** Pinned relative age ("just now", "6 min ago", "2 hr ago") against `nowMs`. */
export function formatPinnedRelative(iso: string, nowMs = SPEC_CYCLE_NOW_MS): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  const diffSec = Math.max(0, Math.round((nowMs - ms) / 1000));
  if (diffSec < 60) return "just now";
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins} min ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours} hr ago`;
  const days = Math.floor(hours / 24);
  return days === 1 ? "1 day ago" : `${days} days ago`;
}

/** Compact token format ("840k", "1.14M"). */
export function formatTokens(tokens: number): string {
  if (!Number.isFinite(tokens) || tokens < 0) return "0";
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(2).replace(/0$/, "")}M`;
  if (tokens >= 1_000) return `${Math.round(tokens / 1_000)}k`;
  return String(Math.round(tokens));
}

export function formatUsd(amount: number): string {
  if (!Number.isFinite(amount) || amount <= 0) return "$0.00";
  return USD_FORMATTER.format(amount);
}
