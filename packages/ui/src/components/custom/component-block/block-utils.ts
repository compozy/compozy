import * as m from "@compozy/i18n/messages/ui_content";
import { getLocale } from "@compozy/i18n";
/**
 * Shared helpers for `ComponentBlock` node renderers: tone maps, safe URLs, initials, and value
 * formatting. Number formats come from the chart engine so blocks and charts agree.
 */
import { formatNumber, isFiniteNumber } from "../chart/chart-format";
import type { PillTone } from "../pill-types";
import type { BlockTone, TextTone } from "./types";

export const BADGE_PILL_TONE: Record<BlockTone, PillTone> = {
  neutral: "neutral",
  info: "info",
  success: "success",
  warning: "warning",
  danger: "destructive",
};

/** Ink for a signal tone. `neutral` stays in body ink. */
export const TONE_TEXT_CLASS: Record<BlockTone, string> = {
  neutral: "text-fg",
  info: "text-info",
  success: "text-success",
  warning: "text-warning",
  danger: "text-destructive",
};

/** Solid fill for a signal tone (dots, bars, meters). `neutral` uses the viz bar ink. */
export const TONE_FILL_CLASS: Record<BlockTone, string> = {
  neutral: "bg-viz-bar",
  info: "bg-info",
  success: "bg-success",
  warning: "bg-warning",
  danger: "bg-destructive",
};

export const TEXT_TONE_CLASS: Record<TextTone, string> = {
  default: "text-fg",
  muted: "text-muted-foreground",
  success: "text-success",
  warning: "text-warning",
  danger: "text-destructive",
};

export const CALLOUT_TONE_CLASS: Record<TextTone, string> = {
  default: "bg-surface-2/60 text-fg",
  muted: "bg-surface-2/45 text-muted-foreground",
  success: "bg-success-tint text-success",
  warning: "bg-warning-tint text-warning",
  danger: "bg-destructive-tint text-destructive",
};

export function blockTone(tone: string | undefined): BlockTone {
  return tone === "info" || tone === "success" || tone === "warning" || tone === "danger"
    ? tone
    : "neutral";
}

/** Keep anonymous requests for standalone hosts without an image loader. */
export const BLOCK_IMAGE_REQUEST = {
  crossOrigin: "anonymous",
  referrerPolicy: "no-referrer",
} as const;

export function isHttpsUrl(value: unknown): value is string {
  if (typeof value !== "string" || value.length === 0) return false;
  try {
    return new URL(value).protocol === "https:";
  } catch {
    return false;
  }
}

/** One or two initials for an avatar fallback. */
export function initials(name: string): string {
  const parts = name.trim().split(/\s+/u).filter(Boolean);
  const first = parts[0]?.[0] ?? "";
  const last = parts.length > 1 ? (parts[parts.length - 1]?.[0] ?? "") : "";
  return `${first}${last}`.toUpperCase() || "?";
}

/** Formats a block value: strings pass through, numbers use the named `format`. */
export function formatBlockValue(
  value: string | number | null | undefined,
  format?: string,
  locale = getLocale()
): string {
  if (value === null || value === undefined) return "—";
  if (typeof value === "string") return value;
  if (!isFiniteNumber(value)) return "—";
  return formatNumber(value, format ?? "number", false, locale);
}

/** Text for an "N more" disclosure. */
export function moreLabel(count: number, locale = getLocale()): string {
  return m.ui_content_more({ count: count.toLocaleString(locale) }, { locale });
}

export function notShownLabel(count: number, locale = getLocale()) {
  return count === 1
    ? m.ui_content_1_more_not_shown({}, { locale })
    : m.ui_content_more_not_shown({ count: count.toLocaleString(locale) }, { locale });
}
