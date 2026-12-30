import type { Locale } from "@compozy/i18n";
import * as site from "@compozy/i18n/messages/site";
import * as siteChangelog from "@compozy/i18n/messages/site_changelog";
import * as siteCompare from "@compozy/i18n/messages/site_compare";
import * as siteGlossary from "@compozy/i18n/messages/site_glossary";
import * as siteIntegrations from "@compozy/i18n/messages/site_integrations";
import * as siteMarketplaceCatalog from "@compozy/i18n/messages/site_marketplace_catalog";
import * as siteMarketplaceDetail from "@compozy/i18n/messages/site_marketplace_detail";
import * as siteMeta from "@compozy/i18n/messages/site_meta";
import * as sitePricing from "@compozy/i18n/messages/site_pricing";

import { categoryLabel as blogCategoryLabel } from "@/components/blog/format";
import { providerGuide } from "@/components/integrations/integrations-data";
import { INTEGRATION_SLUGS, isIntegrationSlug } from "@/components/integrations/provider-specs";
import { abuseReport } from "@/components/legal/abuse-content";
import { LEGAL_DOC_IDS, legalDocuments, type LegalDocId } from "@/components/legal/legal-content";
import { allPosts, authorByHandle, BLOG_CATEGORIES, type BlogCategory } from "@/lib/blog";
import { loadChangelogReleaseByTag, loadChangelogReleases } from "@/lib/changelog/github-client";
import { releaseSummary } from "@/lib/changelog/release-markdown";
import { toReleaseView } from "@/lib/changelog/timeline";
import { searchSummary, searchTitle } from "@/lib/docs-metadata";
import { docsFor } from "@/lib/localized-source";
import {
  categoryLabel,
  isCategoryId,
  MARKETPLACE_CATEGORY_IDS,
  tierLabel,
  type MarketplaceCategoryId,
} from "@/lib/marketplace-cards";
import { extensionEntries } from "@/lib/marketplace-catalog";
import {
  bundledExtensionDescription,
  categoryPageDescription,
  categoryPageTitle,
  marketplaceDescription,
  pluginSearchDescription,
} from "@/lib/marketplace-copy";
import { localizedEntry } from "@/lib/marketplace-locales";
import { findPlugin, marketplacePlugins, pluginTitleName } from "@/lib/marketplace-plugins";
import { canonicalPath } from "@/lib/site-config";
import { docsSource } from "@/lib/source";

import forgeGithubManifest from "../../../../extensions/forge/github/extension.json";
import openDesignManifest from "../../../../extensions/open-design/extension.json";
import specCycleManifest from "../../../../extensions/spec-cycle/extension.json";
import swarmManifest from "../../../../extensions/swarm/extension.json";

import type { RenderBlogOGInput } from "./templates/blog";
import type { RenderDocsOGInput } from "./templates/docs";
import type { RenderPageOGInput } from "./templates/section";
import { formatBlogDate } from "./tokens";

export type ResolvedOGRoute =
  | ({ kind: "doc" } & RenderDocsOGInput)
  | ({ kind: "blog" } & RenderBlogOGInput)
  | ({ kind: "page" } & RenderPageOGInput)
  | { kind: "missing-release" };

const STATIC_HUB_SLUGS: ReadonlyArray<readonly string[]> = [
  ["download"],
  ["pricing"],
  ["blog"],
  ["changelog"],
  ["marketplace"],
  ["integrations"],
  ["glossary"],
  ["compare"],
  ["abuse"],
];

interface BundledOGMeta {
  readonly name: string;
  readonly displayName: string;
  readonly defaultDescription: string;
}

const BUNDLED_OG_LIST: readonly BundledOGMeta[] = [
  {
    name: specCycleManifest.extension.name,
    displayName: "Spec Cycle",
    defaultDescription: specCycleManifest.extension.description,
  },
  {
    name: openDesignManifest.extension.name,
    displayName: "Open Design",
    defaultDescription: openDesignManifest.extension.description,
  },
  {
    name: swarmManifest.extension.name,
    displayName: "Swarm",
    defaultDescription: swarmManifest.extension.description,
  },
  {
    name: forgeGithubManifest.extension.name,
    displayName: "GitHub",
    defaultDescription: forgeGithubManifest.extension.description,
  },
];

const BUNDLED_OG_MAP = new Map<string, BundledOGMeta>(
  BUNDLED_OG_LIST.map(item => [item.name, item])
);

const BLOG_CATEGORY_SET = new Set<string>(BLOG_CATEGORIES);
const LEGAL_DOC_SET = new Set<string>(LEGAL_DOC_IDS);

function decodeSegment(segment: string): string | null {
  try {
    return decodeURIComponent(segment);
  } catch {
    return null;
  }
}

function isBlogCategory(value: string): value is BlogCategory {
  return BLOG_CATEGORY_SET.has(value);
}

function isLegalDocId(value: string): value is LegalDocId {
  return LEGAL_DOC_SET.has(value);
}

function localizedBundledDescription(name: string, fallback: string, locale: Locale): string {
  if (locale === "en") return fallback;
  switch (name) {
    case "spec-cycle":
      return siteMarketplaceCatalog.site_marketplace_catalog_spec_cycle({}, { locale });
    case "open-design":
      return siteMarketplaceCatalog.site_marketplace_catalog_open_design({}, { locale });
    case "forge-github":
      return siteMarketplaceCatalog.site_marketplace_catalog_forge_github({}, { locale });
    case "swarm":
      return siteMarketplaceCatalog.site_marketplace_catalog_swarm({}, { locale });
    default:
      return fallback;
  }
}

function countCategoryEntries(category: MarketplaceCategoryId): number {
  let count = 0;
  for (const entry of extensionEntries) {
    if ((entry["x-compozy"]?.category ?? "more") === category) count += 1;
  }
  for (const plugin of marketplacePlugins) {
    if (plugin.category === category) count += 1;
  }
  return count;
}

/** Static English route trees prerendered at build time; CLI leaves, plugins, releases, and pt-BR cache on demand. */
export function collectStaticOGSlugs(): string[][] {
  const docs: string[][] = [];
  for (const param of docsSource.generateParams()) {
    const slug = param.slug ?? [];
    if (slug[0] === "cli" && slug.length > 1) continue;
    docs.push(["docs", ...slug]);
  }
  return [
    ...docs,
    ...STATIC_HUB_SLUGS.map(slug => [...slug]),
    ...allPosts().map(post => ["blog", post.slug.replace(/^posts\//, "")]),
    ...BLOG_CATEGORIES.map(category => ["blog", "categories", category]),
    ...INTEGRATION_SLUGS.map(provider => ["integrations", provider]),
    ...LEGAL_DOC_IDS.map(doc => ["legal", doc]),
    ...MARKETPLACE_CATEGORY_IDS.map(category => ["marketplace", "categories", category]),
    ...extensionEntries.map(entry => ["marketplace", entry.entry_id]),
    ...BUNDLED_OG_LIST.map(item => ["marketplace", "bundled", item.name]),
  ];
}

function resolveDoc(rest: string[], locale: Locale): ResolvedOGRoute | null {
  const page = docsFor(locale).getPage(rest);
  if (!page) return null;
  return {
    kind: "doc",
    locale,
    variant: "docs",
    title: searchTitle(page, locale),
    description: searchSummary(page, locale) ?? page.data.description,
    path: [...(locale === "en" ? [] : [locale]), "docs", ...rest].join("/"),
  };
}

function resolveBlog(rest: string[], locale: Locale): ResolvedOGRoute | null {
  if (rest.length === 0) {
    return {
      kind: "page",
      locale,
      eyebrow: siteMeta.site_meta_og_blog({}, { locale }),
      title: siteMeta.site_meta_blog({}, { locale }),
      description: siteMeta.site_meta_blog_summary({}, { locale }),
      path: "/blog/",
    };
  }
  if (rest.length === 2 && rest[0] === "categories") {
    const category = rest[1];
    if (!category || !isBlogCategory(category)) return null;
    const name = blogCategoryLabel(category, locale);
    return {
      kind: "page",
      locale,
      eyebrow: siteMeta.site_meta_og_blog({}, { locale }),
      meta: name,
      title: siteMeta.site_meta_category({ name }, { locale }),
      description: siteMeta.site_meta_category_summary({ name }, { locale }),
      path: `/blog/categories/${category}/`,
      chips: [name],
    };
  }
  const slug = rest.join("/");
  const post = allPosts(locale).find(p => p.slug === `posts/${slug}` || p.slug === slug);
  if (!post) return null;
  const author = authorByHandle(post.author, locale)?.name ?? post.author;
  return {
    kind: "blog",
    locale,
    title: post.title,
    description: post.description,
    slug,
    date: post.date,
    author,
  };
}

async function resolveChangelog(rest: string[], locale: Locale): Promise<ResolvedOGRoute | null> {
  if (rest.length === 0) {
    return {
      kind: "page",
      locale,
      eyebrow: siteChangelog.site_changelog_title({}, { locale }),
      title: siteMeta.site_meta_changelog({}, { locale }),
      description: siteMeta.site_meta_changelog_summary({}, { locale }),
      path: "/changelog/",
    };
  }
  if (rest.length !== 1) return null;
  const version = decodeSegment(rest[0]);
  if (!version) return null;

  const result = await loadChangelogReleases();
  if (result.status === "unavailable") {
    throw new Error(`GitHub changelog is unavailable: ${result.error.message}`);
  }
  let release = result.releases.find(candidate => candidate.version === version);
  if (!release) {
    const lookup = await loadChangelogReleaseByTag(version);
    if (lookup.status === "unavailable") {
      throw new Error(`GitHub changelog is unavailable: ${lookup.error.message}`);
    }
    if (lookup.status === "missing") return { kind: "missing-release" };
    release = lookup.release;
  }

  const view = toReleaseView(release);
  const title =
    view.headline ?? siteMeta.site_meta_release({ version: release.version }, { locale });
  return {
    kind: "page",
    locale,
    eyebrow: siteChangelog.site_changelog_title({}, { locale }),
    meta: formatBlogDate(release.publishedAt, locale) || undefined,
    title,
    description: releaseSummary(release.body, release.name, release.version, locale),
    path: `/changelog/${encodeURIComponent(release.version)}`,
    chips: [release.version],
  };
}

function resolveMarketplace(rest: string[], locale: Locale): ResolvedOGRoute | null {
  const eyebrow = site.site_marketplace({}, { locale });
  if (rest.length === 0) {
    return {
      kind: "page",
      locale,
      eyebrow,
      title: siteMeta.site_meta_marketplace_title({}, { locale }),
      description: marketplaceDescription(locale),
      path: "/marketplace/",
    };
  }
  if (rest.length === 2 && rest[0] === "categories") {
    const category = rest[1];
    if (!category || !isCategoryId(category)) return null;
    const label = categoryLabel(category, locale);
    return {
      kind: "page",
      locale,
      eyebrow,
      meta: label,
      title: categoryPageTitle(category, locale),
      description: categoryPageDescription(category, countCategoryEntries(category), locale),
      path: `/marketplace/categories/${category}/`,
      chips: [label],
    };
  }
  if (rest.length === 2 && rest[0] === "bundled") {
    const bundled = BUNDLED_OG_MAP.get(rest[1] ?? "");
    if (!bundled) return null;
    const description = localizedBundledDescription(
      bundled.name,
      bundled.defaultDescription,
      locale
    );
    return {
      kind: "page",
      locale,
      eyebrow,
      meta: siteMarketplaceDetail.site_marketplace_detail_included({}, { locale }),
      title: bundled.displayName,
      description: bundledExtensionDescription(description, locale),
      path: `/marketplace/bundled/${bundled.name}/`,
      chips: [siteMarketplaceDetail.site_marketplace_detail_extension({}, { locale })],
    };
  }
  if (rest.length !== 1) return null;
  const id = decodeSegment(rest[0]);
  if (!id) return null;

  const rawEntry = extensionEntries.find(candidate => candidate.entry_id === id);
  if (rawEntry) {
    const entry = localizedEntry(rawEntry, locale);
    const category = categoryLabel(entry["x-compozy"]?.category ?? "more", locale);
    const tier = entry.tier ? tierLabel(entry.tier, locale) : undefined;
    return {
      kind: "page",
      locale,
      eyebrow,
      meta: category,
      title: entry.name ?? entry.entry_id,
      description: entry.description,
      path: canonicalPath(`/marketplace/${encodeURIComponent(entry.entry_id)}`),
      chips: tier
        ? [tier, siteMarketplaceDetail.site_marketplace_detail_extension({}, { locale })]
        : [siteMarketplaceDetail.site_marketplace_detail_extension({}, { locale })],
    };
  }

  const plugin = findPlugin(id);
  if (!plugin) return null;
  const category = categoryLabel(plugin.category, locale);
  return {
    kind: "page",
    locale,
    eyebrow,
    meta: category,
    title: pluginTitleName(plugin.plugin),
    description: pluginSearchDescription(plugin.plugin, locale),
    path: canonicalPath(`/marketplace/${encodeURIComponent(plugin.id)}`),
    chips: [category],
  };
}

function resolveIntegrations(rest: string[], locale: Locale): ResolvedOGRoute | null {
  if (rest.length === 0) {
    return {
      kind: "page",
      locale,
      eyebrow: siteIntegrations.site_integrations_eyebrow({}, { locale }),
      title: siteIntegrations.site_integrations_title({}, { locale }),
      description: siteIntegrations.site_integrations_meta_description({}, { locale }),
      path: "/integrations/",
      chips: [siteIntegrations.site_integrations_breadcrumb_hub({}, { locale })],
    };
  }
  if (rest.length !== 1) return null;
  const provider = rest[0];
  if (!provider || !isIntegrationSlug(provider)) return null;
  const guide = providerGuide(provider, locale);
  return {
    kind: "page",
    locale,
    eyebrow: siteIntegrations.site_integrations_detail_eyebrow({}, { locale }),
    meta: guide.command,
    title: guide.metaTitle,
    description: guide.metaDescription,
    path: `/integrations/${guide.slug}/`,
    chips: [guide.name],
  };
}

function resolveLegal(rest: string[], locale: Locale): ResolvedOGRoute | null {
  if (rest.length !== 1) return null;
  const docId = rest[0];
  if (!docId || !isLegalDocId(docId)) return null;
  const doc = legalDocuments(locale)[docId];
  return {
    kind: "page",
    locale,
    eyebrow: site.site_footer_legal({}, { locale }),
    meta: doc.lastUpdated,
    title: doc.title,
    description: doc.metaDescription,
    path: `${doc.route}/`,
    chips: [doc.navLabel],
  };
}

function resolveStaticPage(tree: string, rest: string[], locale: Locale): ResolvedOGRoute | null {
  if (rest.length !== 0) return null;
  switch (tree) {
    case "download":
      return {
        kind: "page",
        locale,
        eyebrow: site.site_download({}, { locale }),
        title: siteMeta.site_meta_download({}, { locale }),
        description: siteMeta.site_meta_download_summary({}, { locale }),
        path: "/download/",
      };
    case "pricing":
      return {
        kind: "page",
        locale,
        eyebrow: site.site_pricing({}, { locale }),
        meta: sitePricing.site_pricing_plans({}, { locale }),
        title: sitePricing.site_pricing_title({}, { locale }),
        description: siteMeta.site_meta_pricing_summary({}, { locale }),
        path: "/pricing/",
      };
    case "glossary":
      return {
        kind: "page",
        locale,
        eyebrow: siteGlossary.site_glossary_eyebrow({}, { locale }),
        title: siteGlossary.site_glossary_title({}, { locale }),
        description: siteGlossary.site_glossary_meta_description({}, { locale }),
        path: "/glossary/",
        chips: [siteGlossary.site_glossary_breadcrumb_page({}, { locale })],
      };
    case "compare":
      return {
        kind: "page",
        locale,
        eyebrow: siteCompare.site_compare_eyebrow({}, { locale }),
        title: siteCompare.site_compare_title({}, { locale }),
        description: siteCompare.site_compare_meta_description({}, { locale }),
        path: "/compare/",
        chips: [siteCompare.site_compare_breadcrumb_page({}, { locale })],
      };
    case "abuse": {
      const doc = abuseReport(locale);
      return {
        kind: "page",
        locale,
        eyebrow: site.site_footer_legal({}, { locale }),
        meta: doc.lastUpdated,
        title: doc.title,
        description: doc.metaDescription,
        path: "/abuse/",
        chips: [doc.navLabel],
      };
    }
    default:
      return null;
  }
}

export async function resolveOGRoute(
  tree: string,
  rest: string[],
  locale: Locale
): Promise<ResolvedOGRoute | null> {
  switch (tree) {
    case "docs":
      return resolveDoc(rest, locale);
    case "blog":
      return resolveBlog(rest, locale);
    case "changelog":
      return resolveChangelog(rest, locale);
    case "marketplace":
      return resolveMarketplace(rest, locale);
    case "integrations":
      return resolveIntegrations(rest, locale);
    case "legal":
      return resolveLegal(rest, locale);
    default:
      return resolveStaticPage(tree, rest, locale);
  }
}
