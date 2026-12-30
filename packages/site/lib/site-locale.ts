import { baseLocale, isLocale, locales, type Locale } from "@compozy/i18n";

export const defaultLocale: Locale = baseLocale;
export const siteLocales = locales;

export function basePath(href: string): string {
  const segment = href.split(/[/?#]/, 2)[1];
  if (!isLocale(segment)) return href;
  const path = href.slice(segment.length + 1);
  return !path || /^[?#]/.test(path) ? "/" + path : path;
}

// Only public routes have translations. Leave API calls, assets, commands and external URLs intact.
const PUBLIC_ROUTE =
  /^\/(?:docs|blog|changelog|legal|marketplace|download|pricing(?:\.md)?|abuse|integrations|glossary|compare|llms(?:-full)?\.txt|llms\.mdx|og|opengraph-image)?(?=\/|[?#]|$)/;

export function isPublicRoute(href: string): boolean {
  if (!href.startsWith("/") || href.startsWith("//")) return false;
  return PUBLIC_ROUTE.test(basePath(href));
}

export function sitePath(href: string, locale: Locale): string {
  if (!href.startsWith("/") || href.startsWith("//")) return href;
  const path = basePath(href);
  if (!PUBLIC_ROUTE.test(path)) return href;
  return locale === defaultLocale ? path : `/${locale}${path}`;
}

export type SitePageProps = { params: Promise<{ locale: string }> };
