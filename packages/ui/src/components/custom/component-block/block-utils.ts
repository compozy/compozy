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

/** `true` only for absolute `https:` URLs. Every other scheme renders as plain text or nothing. */
/**
 * Request attributes of every block image (Business Rule 14): no referrer. The image itself is
 * served same-origin by the daemon image proxy, which fetches the remote host without
 * credentials and never needs CORS headers.
 */
export const BLOCK_IMAGE_REQUEST = {
  referrerPolicy: "no-referrer",
} as const;

/**
 * Routes a remote block image through the same-origin daemon proxy. The proxy is what enforces
 * the no-credentials fetch, so hosts that send no CORS headers still render the image.
 */
export function blockImageSrc(url: string): string {
  return `/api/image-proxy?url=${encodeURIComponent(url)}`;
}

/** True when the string contains an unpaired UTF-16 surrogate; encodeURIComponent throws on these. */
function hasUnpairedSurrogate(value: string): boolean {
  for (let index = 0; index < value.length; index += 1) {
    const codeUnit = value.charCodeAt(index);
    if (codeUnit >= 0xd800 && codeUnit <= 0xdbff) {
      const next = value.charCodeAt(index + 1);
      // A high surrogate at the end reads NaN, which fails both range comparisons.
      if (index + 1 >= value.length || next < 0xdc00 || next > 0xdfff) return true;
      index += 1;
    } else if (codeUnit >= 0xdc00 && codeUnit <= 0xdfff) {
      return true;
    }
  }
  return false;
}

export function isHttpsUrl(value: unknown): value is string {
  if (typeof value !== "string" || value.length === 0 || hasUnpairedSurrogate(value)) return false;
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
  format?: string
): string {
  if (value === null || value === undefined) return "—";
  if (typeof value === "string") return value;
  if (!isFiniteNumber(value)) return "—";
  return formatNumber(value, format ?? "number");
}

/** Text for an "N more" disclosure. */
export function moreLabel(count: number): string {
  return `${count.toLocaleString("en-US")} more`;
}
