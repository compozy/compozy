import type { Locale } from "@compozy/i18n";

export const siteLocales = ["en", "pt-BR"] as const satisfies readonly Locale[];

export function siteLocale(segment?: string): Locale {
  return segment === "pt-BR" ? segment : "en";
}

export function basePath(href: string): string {
  const path = href.replace(/^\/pt-BR(?=\/|[?#]|$)/, "");
  return !path || /^[?#]/.test(path) ? "/" + path : path;
}

// Only public routes have translations. Leave API calls, assets, commands and external URLs intact.
const PUBLIC_ROUTE =
  /^\/(?:docs|blog|changelog|legal|marketplace|download|pricing|abuse|llms(?:-full)?\.txt|llms\.mdx|og|opengraph-image)?(?=\/|[?#]|$)/;

export function sitePath(href: string, locale: Locale): string {
  if (!href.startsWith("/") || href.startsWith("//")) return href;
  const path = basePath(href);
  if (!PUBLIC_ROUTE.test(path)) return href;
  return locale === "en" ? path : `/${locale}${path}`;
}

export type SitePageProps = { params: Promise<{ locale: string }> };
