import { localeFormatter } from "../../lib/locale-formatter";
import { getLocale } from "@compozy/i18n";
import type { CSSProperties } from "react";

/** Lifecycle of one image in `MediaStrip` or `ImageCompare`. `ready` is the default. */
export type MediaItemState = "ready" | "loading" | "unavailable" | "error";

/** Neutral 135° token hatch for loading, unavailable and failed frames. */
export const MEDIA_HATCH_STYLE: CSSProperties = {
  backgroundImage:
    "repeating-linear-gradient(135deg, var(--color-line) 0 1px, transparent 1px 8px)",
};

/** Clamps an index into `0..length - 1`; an empty list resolves to 0. */
export function clampMediaIndex(index: number, length: number): number {
  if (length <= 0) return 0;
  return Math.max(0, Math.min(index, length - 1));
}

/** Pixel dimensions with a multiplication sign (`1440 × 900`), or null when unknown. */
export function formatMediaDimensions(width?: number, height?: number): string | null {
  if (!width || !height || width <= 0 || height <= 0) return null;
  return `${width} × ${height}`;
}

const MEDIA_CLOCK_FORMATTER = localeFormatter(
  locale =>
    new Intl.DateTimeFormat(locale, {
      hour: "2-digit",
      minute: "2-digit",
      hour12: false,
    })
);

/** An ISO timestamp as a compact 24-hour clock (`12:44`) for dense strips and headers. */
export function formatMediaClockTime(iso: string, locale = getLocale()): string {
  const ms = Date.parse(iso);
  if (!Number.isFinite(ms)) return "";
  return MEDIA_CLOCK_FORMATTER(locale).format(new Date(ms));
}
