import type { Locale } from "@compozy/i18n";
import { basePath, defaultLocale, siteLocales, sitePath } from "./site-locale";

const DEFAULT_SITE_ORIGIN = "https://compozy.com";

/** Next.js serves a path without the trailing slash when its last segment has a dot, as in v1.2.3. */
const DOTTED_SEGMENT_PATTERN = /\.[^/]+$/;

const OG_LOCALE_BY_LOCALE: Readonly<Record<Locale, string>> = {
  en: "en_US",
  "pt-BR": "pt_BR",
};

export interface AlternatesOptions {
  /** Locales that publish genuine translated versions of this route. Defaults to all site locales. */
  locales?: readonly Locale[];
  /** Emit absolute `https://...` URL strings (required by `app/sitemap.ts`). Defaults to `false`. */
  absolute?: boolean;
  /** Origin prepended when `absolute` is `true`. Defaults to `"https://compozy.com"`. */
  origin?: string;
  /** Fallback locale for `x-default`. Defaults to `defaultLocale` when present in `locales`. */
  xDefaultLocale?: Locale;
}

export interface PageAlternates {
  /** Always a plain string URL (never a `URL` object, per Next.js `resolveAlternateUrl`). */
  canonical: string;
  /** Reciprocal hreflang map (`en`, `pt-BR`, `x-default`) using plain string URLs. */
  languages?: Record<string, string>;
}

function stripQueryAndHash(path: string): string {
  const queryIndex = path.indexOf("?");
  const hashIndex = path.indexOf("#");
  let end = path.length;
  if (queryIndex !== -1 && queryIndex < end) end = queryIndex;
  if (hashIndex !== -1 && hashIndex < end) end = hashIndex;
  return path.slice(0, end);
}

function toUrlString(path: string, absolute: boolean, origin: string): string {
  if (!absolute) return path;
  return `${origin.replace(/\/+$/, "")}${path}`;
}

function ensureLeadingSlash(path: string): string {
  return path.startsWith("/") ? path.replace(/^\/+/, "/") : `/${path}`;
}

/**
 * Normalizes a route path to its canonical form: leading slash, no query/hash, trailing slash on
 * directory routes, and no trailing slash when the last segment contains a dot.
 */
export function canonicalizePath(path = "/"): string {
  const stripped = stripQueryAndHash(path).trim();
  if (!stripped || stripped === "/") return "/";
  const withoutTrailingSlash = ensureLeadingSlash(stripped).replace(/\/+$/, "");
  if (!withoutTrailingSlash) return "/";
  if (DOTTED_SEGMENT_PATTERN.test(withoutTrailingSlash)) return withoutTrailingSlash;
  return `${withoutTrailingSlash}/`;
}

function canonicalLogicalPath(path: string): string {
  const stripped = stripQueryAndHash(path).trim();
  if (!stripped || stripped === "/") return "/";
  return canonicalizePath(basePath(ensureLeadingSlash(stripped)));
}

export function ogLocaleFor(locale: Locale): string {
  return OG_LOCALE_BY_LOCALE[locale];
}

export function ogAlternateLocalesFor(
  locale: Locale,
  availableLocales: readonly Locale[] = siteLocales
): string[] {
  const seen = new Set<string>();
  const alternates: string[] = [];
  for (const candidate of availableLocales) {
    if (candidate === locale) continue;
    const ogLocale = OG_LOCALE_BY_LOCALE[candidate];
    if (!seen.has(ogLocale)) {
      seen.add(ogLocale);
      alternates.push(ogLocale);
    }
  }
  return alternates;
}

/**
 * Builds the `alternates.languages` map shared by Next.js HTML metadata and `app/sitemap.ts`.
 * Includes every locale in `locales` (self-referencing + reciprocal) plus `x-default`, using plain
 * string URLs so HTML `<link rel="alternate">` and XML `<xhtml:link>` never diverge.
 */
export function hreflangLanguages(
  path: string,
  options: AlternatesOptions = {}
): Record<string, string> {
  const available = new Set<Locale>(options.locales ?? siteLocales);
  const firstLocale = available.values().next().value;
  if (!firstLocale) return {};

  const logical = canonicalLogicalPath(path);
  const absolute = options.absolute ?? false;
  const origin = options.origin ?? DEFAULT_SITE_ORIGIN;

  const languages: Record<string, string> = {};
  for (const loc of available) {
    languages[loc] = toUrlString(sitePath(logical, loc), absolute, origin);
  }

  const fallbackLocale =
    options.xDefaultLocale && available.has(options.xDefaultLocale)
      ? options.xDefaultLocale
      : available.has(defaultLocale)
        ? defaultLocale
        : firstLocale;
  languages["x-default"] = toUrlString(sitePath(logical, fallbackLocale), absolute, origin);

  return languages;
}

/**
 * Builds `Metadata["alternates"]` with a guaranteed self-referencing canonical URL (never
 * cross-locale canonicalized). Emits `languages` only when `locale` belongs to the indexed hreflang
 * cluster so Google never receives a non-self-referencing or one-directional hreflang annotation.
 */
export function buildPageAlternates(
  path: string,
  locale: Locale,
  options: AlternatesOptions = {}
): PageAlternates {
  const logical = canonicalLogicalPath(path);
  const absolute = options.absolute ?? false;
  const origin = options.origin ?? DEFAULT_SITE_ORIGIN;
  const canonical = toUrlString(sitePath(logical, locale), absolute, origin);

  const available = new Set<Locale>(options.locales ?? siteLocales);
  if (!available.has(locale)) {
    return { canonical };
  }

  return {
    canonical,
    languages: hreflangLanguages(logical, {
      locales: Array.from(available),
      absolute,
      origin,
      xDefaultLocale: options.xDefaultLocale,
    }),
  };
}
