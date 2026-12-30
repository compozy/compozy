import type { Locale } from "@compozy/i18n";

export const SIZE = { width: 1200, height: 630 } as const;

export const OG_CACHE_CONTROL =
  "public, max-age=86400, s-maxage=604800, stale-while-revalidate=86400";

export const OG_RESPONSE_HEADERS: Record<string, string> = {
  "Cache-Control": OG_CACHE_CONTROL,
};

// v1.2 redesign values (Satori takes literal colours): the #0a0a0a site surface, the shared
// neutral text ramp, translucent white hairlines, and the brand beam as the one accent.
export const COLORS = {
  canvas: "#0a0a0a",
  surface: "#131313",
  hairline: "rgba(255, 255, 255, 0.08)",
  edge: "rgba(255, 255, 255, 0.12)",
  beamFrom: "#1df0d7",
  beamTo: "#1f87fc",
  brandText: "#4a9dff",
  textPrimary: "#ececec",
  textSecondary: "#989898",
  textTertiary: "#8e8e8e",
} as const;

/** The brand beam, as a horizontal accent rule. */
export const BEAM = `linear-gradient(90deg, ${COLORS.beamFrom}, ${COLORS.beamTo})`;
/** The blue glow the product window casts on the landing, in the top-right corner. */
export const GLOW =
  "radial-gradient(circle at 100% 0%, rgba(31, 135, 252, 0.28), rgba(31, 135, 252, 0) 55%)";

export const FONTS = {
  sans: "Figtree",
  display: "Instrument Sans",
  mono: "Geist Mono",
} as const;

export interface TitleSizeScale {
  readonly base: number;
  readonly medium: number;
  readonly compact: number;
  readonly mediumAt: number;
  readonly compactAt: number;
}

export const BLOG_TITLE_SIZES: TitleSizeScale = {
  base: 76,
  medium: 56,
  compact: 46,
  mediumAt: 44,
  compactAt: 68,
};

export const DOCS_TITLE_SIZES: TitleSizeScale = {
  base: 72,
  medium: 56,
  compact: 46,
  mediumAt: 38,
  compactAt: 64,
};

export const PAGE_TITLE_SIZES: TitleSizeScale = {
  base: 72,
  medium: 56,
  compact: 46,
  mediumAt: 38,
  compactAt: 64,
};

export function titleFontSize(title: string, scale: TitleSizeScale): string {
  if (title.length > scale.compactAt) return `${scale.compact}px`;
  if (title.length > scale.mediumAt) return `${scale.medium}px`;
  return `${scale.base}px`;
}

export function truncate(value: string | undefined, max: number): string {
  if (!value) return "";
  if (max <= 0) return "";
  if (value.length <= max) return value;
  if (max <= 3) return ".".repeat(max);
  return `${value.slice(0, max - 3).trimEnd()}...`;
}

/** Shortens a slash-delimited technical path while keeping the leaf segment readable. */
export function truncatePath(value: string | undefined, max: number): string {
  if (!value || max <= 0) return "";
  if (value.length <= max) return value;
  if (max <= 3) return ".".repeat(max);

  const segments = value.split("/").filter(Boolean);
  if (segments.length >= 3) {
    const head = segments[0];
    const tail = [segments[segments.length - 1]];
    let candidate = `${head}/.../${tail.join("/")}`;
    if (candidate.length <= max) {
      for (let i = segments.length - 2; i >= 1; i -= 1) {
        const next = `${head}/.../${[segments[i], ...tail].join("/")}`;
        if (next.length > max) break;
        tail.unshift(segments[i]);
        candidate = next;
      }
      return candidate;
    }
  }
  if (segments.length >= 2) {
    const leafCandidate = `.../${segments[segments.length - 1]}`;
    if (leafCandidate.length <= max) return leafCandidate;
  }
  return truncate(value, max);
}

/** Formats a public site route for an OG footer rail with its locale prefix and host. */
export function formatOGFooterUrl(path: string, locale: Locale = "en", max = 56): string {
  const normalized = path.startsWith("/") ? path : `/${path}`;
  let localized = normalized;
  if (locale === "pt-BR") {
    if (normalized !== "/pt-BR" && !normalized.startsWith("/pt-BR/")) {
      localized = normalized === "/" ? "/pt-BR/" : `/pt-BR${normalized}`;
    }
  } else if (normalized === "/en" || normalized === "/en/") {
    localized = "/";
  } else if (normalized.startsWith("/en/")) {
    localized = normalized.slice(3);
  }
  const display = localized === "/" ? "compozy.com" : `compozy.com${localized}`;
  return truncatePath(display, max);
}

export function formatBlogDate(iso: string | undefined, locale: Locale = "en"): string {
  if (!iso) return "";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "";
  return date
    .toLocaleDateString(locale, {
      month: "short",
      day: "2-digit",
      year: "numeric",
      timeZone: "UTC",
    })
    .toUpperCase();
}
