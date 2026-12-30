import type { Locale } from "@compozy/i18n";
import * as siteMessages from "@compozy/i18n/messages/site";
import * as metaMessages from "@compozy/i18n/messages/site_meta";
import * as seoMessages from "@compozy/i18n/messages/site_seo";
import { SITE_IMAGE_PATH, absoluteUrl, canonicalPath, siteConfig } from "@/lib/site-config";
import { basePath, sitePath } from "@/lib/site-locale";

export const COMPOZY_ORIGIN = absoluteUrl("/");
export const ORGANIZATION_ID = `${COMPOZY_ORIGIN}#organization`;
export const ORGANIZATION_LOGO_ID = `${COMPOZY_ORIGIN}#logo`;
export const SOFTWARE_ID = `${COMPOZY_ORIGIN}#software`;

export const ORGANIZATION_LEGAL_NAME = "Compozy, LLC";
export const ORGANIZATION_LOGO_PATH = "/icon-512.png";
export const ORGANIZATION_LOGO_SIZE = 512;
export const ORGANIZATION_SUPPORT_EMAIL = "support@compozy.com";
export const ORGANIZATION_SAME_AS: readonly string[] = [siteConfig.githubUrl, siteConfig.repoUrl];

export const OG_IMAGE_WIDTH = 1200;
export const OG_IMAGE_HEIGHT = 630;

export const COMPOZY_LICENSE_URL = `${siteConfig.repoUrl}/blob/${siteConfig.repoBranch}/LICENSE`;
export const COMPOZY_OPERATING_SYSTEMS = "macOS, Linux, Windows";
export const COMPOZY_APPLICATION_CATEGORY = "DeveloperApplication";

export const PRO_MONTHLY_PRICE_USD = "9.99";
export const PRO_ANNUAL_PRICE_USD = "79.99";
export const PRO_UPGRADE_MONTHLY_URL = "https://cloud.compozy.com/billing/upgrade?interval=month";
export const PRO_UPGRADE_ANNUAL_URL = "https://cloud.compozy.com/billing/upgrade?interval=year";

export const DEFAULT_COLLECTION_ITEM_LIMIT = 24;
export const DEFAULT_CHANGELOG_ITEM_LIMIT = 12;

const DOTTED_TRAILING_SLASH_PATTERN = /\.[^/]+\/$/;
const ISO_DATE_PATTERN =
  /^\d{4}-\d{2}-\d{2}(?:T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2}))?$/;
const NON_ID_SEGMENT_PATTERN = /[^a-z0-9-]+/g;
const EDGE_HYPHEN_PATTERN = /^-+|-+$/g;

/** Normalizes leading slash, trailing slash for directories, and no trailing slash for dotted segments. */
export function normalizeCanonicalPath(path = "/"): string {
  if (!path || path === "/") return "/";
  const withLeadingSlash = path.startsWith("/") ? path : `/${path}`;
  const withoutDottedSlash = DOTTED_TRAILING_SLASH_PATTERN.test(withLeadingSlash)
    ? withLeadingSlash.slice(0, -1)
    : withLeadingSlash;
  return canonicalPath(withoutDottedSlash);
}

/**
 * Resolves a public page path into its canonical localized HTTPS URL.
 * Always strips any existing locale segment before applying `locale` so paths are idempotent and
 * work for new localized hubs (`/integrations/`, `/glossary/`, `/compare/`) regardless of route table order.
 */
export function canonicalSiteUrl(path = "/", locale: Locale = "en"): string {
  const unprefixed = normalizeCanonicalPath(basePath(path));
  const localized = locale === "en" ? unprefixed : `/${locale}${unprefixed}`;
  return absoluteUrl(localized);
}

/** Resolves a static asset, OG route, or external URL without altering file extensions. */
export function resolveSchemaUrl(urlOrPath: string): string {
  if (urlOrPath.startsWith("http://") || urlOrPath.startsWith("https://")) return urlOrPath;
  return absoluteUrl(urlOrPath);
}

/** Resolves the localized default OpenGraph image URL for the site. */
export function defaultSiteImageUrl(locale: Locale): string {
  return absoluteUrl(sitePath(SITE_IMAGE_PATH, locale));
}

export function websiteId(locale: Locale = "en"): string {
  return `${canonicalSiteUrl("/", locale)}#website`;
}

export function webpageId(url: string): string {
  return `${url}#webpage`;
}

export function breadcrumbId(url: string): string {
  return `${url}#breadcrumb`;
}

export function entityId(url: string, fragment: string): string {
  return `${url}#${fragment}`;
}

export function personId(handleOrName: string): string {
  const slug = handleOrName
    .trim()
    .toLowerCase()
    .replace(NON_ID_SEGMENT_PATTERN, "-")
    .replace(EDGE_HYPHEN_PATTERN, "");
  return `${COMPOZY_ORIGIN}#person-${slug || "author"}`;
}

export function idRef(id: string): { "@id": string } {
  return { "@id": id };
}

/** Validates an ISO 8601 date or timestamp string; returns `undefined` instead of invalid markup. */
export function toIsoDate(value: string | undefined): string | undefined {
  if (!value) return undefined;
  const trimmed = value.trim();
  if (!ISO_DATE_PATTERN.test(trimmed)) return undefined;
  return Number.isNaN(Date.parse(trimmed)) ? undefined : trimmed;
}

export interface LocalizedSectionLabels {
  readonly home: string;
  readonly docs: string;
  readonly blog: string;
  readonly changelog: string;
  readonly marketplace: string;
  readonly download: string;
  readonly pricing: string;
  readonly integrations: string;
  readonly glossary: string;
  readonly compare: string;
}

export function sectionLabels(locale: Locale): LocalizedSectionLabels {
  return {
    home: metaMessages.site_meta_home_crumb({}, { locale }),
    docs: metaMessages.site_meta_docs({}, { locale }),
    blog: seoMessages.site_seo_blog_crumb({}, { locale }),
    changelog: metaMessages.site_meta_changelog({}, { locale }),
    marketplace: seoMessages.site_seo_marketplace_crumb({}, { locale }),
    download: siteMessages.site_download({}, { locale }),
    pricing: metaMessages.site_meta_pricing({}, { locale }),
    integrations: seoMessages.site_seo_integrations_crumb({}, { locale }),
    glossary: seoMessages.site_seo_glossary_crumb({}, { locale }),
    compare: seoMessages.site_seo_compare_crumb({}, { locale }),
  };
}
