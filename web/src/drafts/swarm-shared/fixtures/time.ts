/**
 * Single pinned time base for every Swarm fixture.
 * Never call `Date.now()` in a fixture so gallery renders stay deterministic.
 */
export const SWARM_NOW_ISO = "2026-12-09T16:30:00Z";
export const SWARM_NOW_MS = Date.parse(SWARM_NOW_ISO);

/** Returns a deterministic ISO timestamp `minutes` and `seconds` before `SWARM_NOW_ISO`. */
export function isoAgo(minutes: number, seconds = 0): string {
  return new Date(SWARM_NOW_MS - (minutes * 60 + seconds) * 1000).toISOString();
}

/** Formats an ISO timestamp as `HH:MM` UTC for deterministic message & pulse labels. */
export function formatUtcClock(iso: string): string {
  const date = new Date(iso);
  const hh = String(date.getUTCHours()).padStart(2, "0");
  const mm = String(date.getUTCMinutes()).padStart(2, "0");
  return `${hh}:${mm}`;
}

/** Formats compact relative age against the pinned `SWARM_NOW_MS` clock. */
export function formatPinnedAgo(iso: string): string {
  const diffSec = Math.max(0, Math.round((SWARM_NOW_MS - Date.parse(iso)) / 1000));
  if (diffSec < 60) return `${diffSec}s ago`;
  const mins = Math.floor(diffSec / 60);
  if (mins < 60) return `${mins}m ago`;
  const hours = Math.floor(mins / 60);
  if (hours < 24) return `${hours}h ago`;
  return `${Math.floor(hours / 24)}d ago`;
}

/** Formats token counts cleanly (e.g. `412k`, `1.2M`). */
export function formatTokens(tokens: number): string {
  if (tokens >= 1_000_000) return `${(tokens / 1_000_000).toFixed(1)}M`;
  if (tokens >= 1_000) return `${Math.round(tokens / 1_000)}k`;
  return String(tokens);
}
