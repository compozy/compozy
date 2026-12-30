import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import { canonicalPath, siteConfig } from "./site-config";
import { basePath, sitePath } from "./site-locale";

export interface SiteNavLink {
  readonly label: string;
  readonly href: string;
}

export interface SiteFooterSection {
  readonly id: string;
  readonly label: string;
  readonly links: readonly SiteNavLink[];
}

export function marketingNav(locale: Locale): SiteNavLink[] {
  return [
    { label: m.site_docs({}, { locale }), href: "/docs" },
    { label: m.site_marketplace({}, { locale }), href: "/marketplace" },
    { label: m.site_pricing({}, { locale }), href: "/pricing" },
    { label: m.site_blog({}, { locale }), href: "/blog" },
    { label: m.site_changelog({}, { locale }), href: "/changelog" },
    { label: m.site_download({}, { locale }), href: "/download" },
  ];
}

export function legalNav(locale: Locale): SiteNavLink[] {
  return [
    { label: m.site_terms({}, { locale }), href: "/legal/terms" },
    { label: m.site_privacy({}, { locale }), href: "/legal/privacy" },
    { label: m.site_refunds({}, { locale }), href: "/legal/refunds" },
    { label: m.site_abuse({}, { locale }), href: "/abuse" },
  ];
}

export function footerSections(locale: Locale): SiteFooterSection[] {
  return [
    {
      id: "product",
      label: m.site_footer_product({}, { locale }),
      links: [
        { label: m.site_download({}, { locale }), href: "/download" },
        { label: m.site_pricing({}, { locale }), href: "/pricing" },
        { label: m.site_integrations({}, { locale }), href: "/integrations" },
        { label: m.site_compare({}, { locale }), href: "/compare" },
        { label: m.site_marketplace({}, { locale }), href: "/marketplace" },
        { label: m.site_changelog({}, { locale }), href: "/changelog" },
      ],
    },
    {
      id: "docs",
      label: m.site_docs({}, { locale }),
      links: [
        { label: m.site_docs_overview({}, { locale }), href: "/docs" },
        { label: m.site_use_cases({}, { locale }), href: "/docs/use-cases" },
        { label: m.site_cli_reference({}, { locale }), href: "/docs/cli" },
        { label: m.site_api_reference({}, { locale }), href: "/docs/api" },
        { label: m.site_sdk_reference({}, { locale }), href: "/docs/sdk" },
        { label: m.site_glossary({}, { locale }), href: "/glossary" },
      ],
    },
    {
      id: "resources",
      label: m.site_footer_resources({}, { locale }),
      links: [
        { label: m.site_blog({}, { locale }), href: "/blog" },
        { label: m.site_footer_blog_rss({}, { locale }), href: "/blog/feed.xml" },
        { label: m.site_footer_changelog_rss({}, { locale }), href: "/changelog/feed.xml" },
        { label: "llms.txt", href: "/llms.txt" },
        { label: "GitHub", href: siteConfig.githubUrl },
      ],
    },
    {
      id: "legal",
      label: m.site_footer_legal({}, { locale }),
      links: legalNav(locale),
    },
  ];
}

export function isCurrentSection(pathname: string, href: string): boolean {
  const path = basePath(pathname);
  return path === href || path.startsWith(`${href}/`);
}

/**
 * Canonical equivalent route in `targetLocale` for a native `<a href>` locale switcher.
 * Unknown or non-public paths (such as 404 boundaries) fall back to the target locale's home.
 * Optional query/fragment `suffix` is preserved only on public routes, appended after canonicalization.
 */
export function localizedRouteHref(
  pathname: string | null,
  targetLocale: Locale,
  suffix = ""
): string {
  if (!pathname) return sitePath("/", targetLocale);
  const canonical = canonicalPath(basePath(pathname));
  if (sitePath(canonical, "pt-BR") === canonical) {
    return sitePath("/", targetLocale);
  }
  const safeSuffix = suffix.startsWith("?") || suffix.startsWith("#") ? suffix : "";
  return `${sitePath(canonical, targetLocale)}${safeSuffix}`;
}
