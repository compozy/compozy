import { baseLocale, isLocale, locales, type Locale } from "@compozy/i18n";

export const siteLocales = locales;

export function siteLocale(segment?: string): Locale {
  return isLocale(segment) ? segment : baseLocale;
}

export function basePath(href: string): string {
  const segment = href.split(/[/?#]/, 2)[1];
  if (!isLocale(segment)) return href;
  const path = href.slice(segment.length + 1);
  return !path || /^[?#]/.test(path) ? "/" + path : path;
}

// Only public routes have translations. Leave API calls, assets, commands and external URLs intact.
const PUBLIC_ROUTE =
  /^\/(?:docs|blog|changelog|legal|marketplace|download|pricing|abuse|llms(?:-full)?\.txt|llms\.mdx|og|opengraph-image)?(?=\/|[?#]|$)/;

export function sitePath(href: string, locale: Locale): string {
  if (!href.startsWith("/") || href.startsWith("//")) return href;
  const path = basePath(href);
  if (!PUBLIC_ROUTE.test(path)) return href;
  return locale === baseLocale ? path : `/${locale}${path}`;
}

export type SitePageProps = { params: Promise<{ locale: string }> };
