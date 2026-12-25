import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/panels";
import type { LaneChartSpanTone } from "@compozy/ui";

/**
 * Block tones are free strings on the wire. The host reads three signals and draws every other
 * tone as neutral, so a program never picks a color outside the token set.
 */
export type PanelSignalTone = "neutral" | "attention" | "danger";

export function panelSignalTone(tone: string | undefined): PanelSignalTone {
  switch (tone) {
    case "attention":
    case "attn":
    case "warning":
      return "attention";
    case "danger":
    case "destructive":
    case "error":
    case "failed":
      return "danger";
    default:
      return "neutral";
  }
}

export function panelToneTextClass(tone: string | undefined): string {
  const signal = panelSignalTone(tone);
  if (signal === "attention") return "text-attn";
  if (signal === "danger") return "text-destructive";
  return "text-fg-strong";
}

/** Metric values are any JSON value; numbers get grouping, other values read as text. */
export function panelMetricValue(value: unknown, locale = getLocale()): string {
  if (typeof value === "number") return Number.isFinite(value) ? value.toLocaleString(locale) : "";
  if (typeof value === "string") return value;
  if (typeof value === "boolean")
    return value ? m.panels_yes({}, { locale }) : m.panels_no({}, { locale });
  if (value === null || value === undefined) return "";
  return JSON.stringify(value);
}

/** A wire link the panel may follow: a same-origin app path or an external HTTPS URL. */
export interface PanelSafeHref {
  href: string;
  external: boolean;
}

// C0 controls, DEL and C1 controls. Browsers strip some of them while they parse a URL, so a
// link that carries one can parse to a different target than the text shows.
function hasControlCharacter(url: string): boolean {
  for (let index = 0; index < url.length; index += 1) {
    const code = url.charCodeAt(index);
    if (code < 0x20 || (code >= 0x7f && code <= 0x9f)) return true;
  }
  return false;
}

function appOrigin(): string {
  const origin = globalThis.location?.origin;
  return origin && origin !== "null" ? origin : "http://localhost";
}

/**
 * Parses a wire link with the URL parser and keeps it only when it is a same-origin path or an
 * `https:` URL without credentials. Control characters and backslashes reject the link.
 */
export function panelSafeHref(url: string | undefined): PanelSafeHref | undefined {
  if (typeof url !== "string" || url === "") return undefined;
  if (hasControlCharacter(url) || url.includes("\\")) return undefined;
  const origin = appOrigin();
  let parsed: URL;
  try {
    parsed = new URL(url, origin);
  } catch {
    return undefined;
  }
  if (parsed.username || parsed.password) return undefined;
  if (url.startsWith("/") && !url.startsWith("//") && parsed.origin === origin) {
    return { href: `${parsed.pathname}${parsed.search}${parsed.hash}`, external: false };
  }
  if (parsed.protocol === "https:" && /^https:\/\//i.test(url)) {
    return { href: parsed.href, external: true };
  }
  return undefined;
}

/** Same-origin paths only (the daemon refuses any other link, ADR-006). */
export function isSameOriginPath(url: string | undefined): url is string {
  return panelSafeHref(url)?.external === false;
}

/** A `ref` reads as a number when it is one (`#12`), else as given. */
export function panelRefLabel(ref: string): string {
  return /^\d+$/.test(ref) ? `#${ref}` : ref;
}

/** A node or lane as the wire sends it: `title` is the full name, `short_label` the face name. */
export interface PanelNamedItem {
  title: string;
  short_label?: string | null;
}

/** The name a node or lane shows on its face: `short_label` when present, else the full title. */
export function panelShortName(item: PanelNamedItem): string {
  return item.short_label?.trim() || item.title;
}

/** A graph weight as a short count: integers plain, fractions to one decimal. */
export function formatGraphWeight(weight: number, locale: Locale): string {
  return weight.toLocaleString(locale, {
    useGrouping: false,
    maximumFractionDigits: 1,
    minimumFractionDigits: Number.isInteger(weight) ? 0 : 1,
  });
}

/** Wire tones are free strings; the chart draws five. Anything unknown reads as finished work. */
export function laneSpanTone(tone: string | undefined): LaneChartSpanTone {
  switch (tone) {
    case "running":
    case "working":
    case "active":
      return "running";
    case "waiting":
    case "delegated":
    case "queued":
    case "blocked":
      return "waiting";
    default: {
      const signal = panelSignalTone(tone);
      if (signal === "attention") return "attention";
      if (signal === "danger") return "failed";
      return "done";
    }
  }
}
