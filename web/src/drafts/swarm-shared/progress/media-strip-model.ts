/**
 * Media helpers for the Progress drafts around the `@compozy/ui` `MediaStrip` and
 * `ImageCompare` primitives: the index clamp, the hatched state plate and time formats.
 */
import type { CSSProperties } from "react";

export type { MediaStripItem, MediaStripItemState } from "@compozy/ui";

/** Neutral token-backed 135 deg diagonal hatch for loading, unavailable, and failed frames. */
export const MEDIA_HATCH_STYLE: CSSProperties = {
  backgroundImage:
    "repeating-linear-gradient(135deg, var(--color-line) 0 1px, transparent 1px 8px)",
};

/** Clamps a strip selection index safely into `0..length - 1`. */
export function clampMediaStripIndex(index: number, length: number): number {
  if (length <= 0) return 0;
  return Math.max(0, Math.min(index, length - 1));
}

/** Formats pixel dimensions cleanly with a multiplication sign (`1440 × 900`). */
export function formatMediaDimensions(width?: number, height?: number): string | null {
  if (!width || !height || width <= 0 || height <= 0) return null;
  return `${width} × ${height}`;
}

/** Formats byte lengths concisely (`168 KB`, `1.4 MB`). */
export function formatByteSize(bytes?: number): string | null {
  if (!bytes || !Number.isFinite(bytes) || bytes <= 0) return null;
  if (bytes >= 1_048_576) return `${(bytes / 1_048_576).toFixed(1)} MB`;
  if (bytes >= 1024) return `${Math.round(bytes / 1024)} KB`;
  return `${bytes} B`;
}

const MEDIA_CLOCK_FORMATTER = new Intl.DateTimeFormat(undefined, {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

const MEDIA_MONTH_DAY_FORMATTER = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
});

/** Formats an ISO timestamp as compact 24-hour clock time (`12:44`) for dense strips and headers. */
export function formatMediaClockTime(iso: string): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  return MEDIA_CLOCK_FORMATTER.format(new Date(ms));
}

/** Formats an ISO timestamp as short date + clock (`Dec 8, 17:40`) when a range spans days. */
export function formatMediaMonthDayClock(iso: string): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  const date = new Date(ms);
  return `${MEDIA_MONTH_DAY_FORMATTER.format(date)}, ${MEDIA_CLOCK_FORMATTER.format(date)}`;
}
