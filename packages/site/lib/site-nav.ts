import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site";
import { basePath } from "./site-locale";

export function marketingNav(locale: Locale) {
  return [
    { label: m.site_docs({}, { locale }), href: "/docs" },
    { label: "Marketplace", href: "/marketplace" },
    { label: m.site_pricing({}, { locale }), href: "/pricing" },
    { label: "Blog", href: "/blog" },
    { label: m.site_changelog({}, { locale }), href: "/changelog" },
    { label: m.site_download({}, { locale }), href: "/download" },
  ];
}

export function legalNav(locale: Locale) {
  return [
    { label: m.site_terms({}, { locale }), href: "/legal/terms" },
    { label: m.site_privacy({}, { locale }), href: "/legal/privacy" },
    { label: m.site_refunds({}, { locale }), href: "/legal/refunds" },
  ];
}

export function isCurrentSection(pathname: string, href: string): boolean {
  const path = basePath(pathname);
  return path === href || path.startsWith(`${href}/`);
}
