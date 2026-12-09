/**
 * Pure model helpers and visual tokens for the generic `MediaStrip` primitive.
 * Ports the index clamp and hatched lifecycle states from Worqio `ui/media-frame-model.ts`
 * onto Compozy design tokens (no raw hex or rgba literals).
 */
import type { CSSProperties } from "react";

export type MediaStripItemState = "ready" | "loading" | "unavailable" | "error";

export interface MediaStripItem {
  readonly id: string;
  readonly src?: string;
  readonly alt: string;
  readonly caption?: string;
  /** ISO 8601 timestamp rendered through `@compozy/ui` `<Time>`. */
  readonly timestamp?: string;
  /** Lifecycle state (`"ready"` default, `"loading"`, `"unavailable"`, or `"error"`). */
  readonly state?: MediaStripItemState;
  /** Optional short overlay tag rendered in the top-left corner (e.g. `"Before"`, `"After"`). */
  readonly tag?: string;
  readonly width?: number;
  readonly height?: number;
}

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

/** Resolves effective tile state, flipping `"ready"` to `"error"` when the image failed at runtime. */
export function resolveMediaStripTileState(
  item: MediaStripItem,
  runtimeFailed: boolean
): MediaStripItemState {
  const declared = item.state ?? "ready";
  if (declared === "ready" && runtimeFailed) return "error";
  if (declared === "ready" && !item.src) return "unavailable";
  return declared;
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
