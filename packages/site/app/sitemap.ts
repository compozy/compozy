import type { Locale } from "@compozy/i18n";
import type { MetadataRoute } from "next";
import { INTEGRATION_SLUGS } from "@/components/integrations/provider-specs";
import { BLOG_CATEGORIES, allPosts, postsByCategory } from "@/lib/blog";
import { loadReleasesForStoredCopy } from "@/lib/changelog/stored-releases";
import { bundledExtensions } from "@/lib/marketplace-bundled";
import { MARKETPLACE_CATEGORY_IDS, marketplaceCategoryPath } from "@/lib/marketplace-cards";
import { extensionEntries, marketplaceEntryPath } from "@/lib/marketplace-catalog";
import { marketplacePluginPath, marketplacePlugins } from "@/lib/marketplace-plugins";
import { hreflangLanguages } from "@/lib/seo-alternates";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";
import { siteLocales, sitePath } from "@/lib/site-locale";
import { docsSource } from "@/lib/source";

export const revalidate = 300;

type SitemapEntry = MetadataRoute.Sitemap[number];
type ChangeFrequency = NonNullable<SitemapEntry["changeFrequency"]>;

const HUB_PATHS = new Set([
  "/docs",
  "/pricing",
  "/download",
  "/marketplace",
  "/blog",
  "/changelog",
  "/integrations",
  "/compare",
  "/glossary",
]);

/** Verifiable last-updated dates matching `packages/i18n/messages/site_legal/*.json`. */
const LEGAL_LAST_MODIFIED: ReadonlyArray<readonly [string, string]> = [
  ["/legal/terms", "2026-12-25"],
  ["/legal/privacy", "2026-12-25"],
  ["/legal/refunds", "2026-12-22"],
  ["/abuse", "2026-11-27"],
];

const ENGLISH_ONLY: readonly Locale[] = ["en"];

function newestIsoDate(dates: readonly string[]): string | undefined {
  let latest: string | undefined;
  let latestMs = Number.NEGATIVE_INFINITY;
  for (const value of dates) {
    const ms = Date.parse(value);
    if (!Number.isNaN(ms) && ms > latestMs) {
      latestMs = ms;
      latest = value;
    }
  }
  return latest;
}

function routeSignals(
  path: string,
  isPlugin: boolean
): { priority: number; changeFrequency: ChangeFrequency } {
  if (path === "/") return { priority: 1, changeFrequency: "weekly" };
  if (HUB_PATHS.has(path)) return { priority: 0.9, changeFrequency: "weekly" };
  if (path === "/abuse" || path.startsWith("/legal/")) {
    return { priority: 0.3, changeFrequency: "yearly" };
  }
  if (isPlugin) return { priority: 0.5, changeFrequency: "monthly" };
  if (
    path.startsWith("/docs/cli/") ||
    path.startsWith("/docs/api/") ||
    path.startsWith("/docs/sdk/") ||
    path.startsWith("/docs/tools/reference/") ||
    path.startsWith("/changelog/")
  ) {
    return { priority: 0.6, changeFrequency: "monthly" };
  }
  return { priority: 0.7, changeFrequency: "monthly" };
}

function buildBlogModifiedByLocale(): Record<Locale, Map<string, string>> {
  const byLocale: Record<Locale, Map<string, string>> = {
    en: new Map(),
    "pt-BR": new Map(),
  };
  for (const locale of siteLocales) {
    const map = byLocale[locale];
    const posts = allPosts(locale);
    const allDates: string[] = [];
    for (const post of posts) {
      const updated = post.updated ?? post.date;
      map.set(post.permalink, updated);
      allDates.push(updated);
    }
    const latestBlog = newestIsoDate(allDates);
    if (latestBlog) map.set("/blog", latestBlog);
    for (const category of BLOG_CATEGORIES) {
      const latestCategory = newestIsoDate(
        postsByCategory(category, locale).map(post => post.updated ?? post.date)
      );
      if (latestCategory) map.set(`/blog/categories/${category}`, latestCategory);
    }
  }
  return byLocale;
}

export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const docsPaths = docsSource.getPages().map(page => page.url);
  const blogPosts = allPosts();
  const blogPaths = blogPosts.map(post => post.permalink);
  const categoryPaths = BLOG_CATEGORIES.flatMap(category =>
    postsByCategory(category).length > 0 ? [`/blog/categories/${category}`] : []
  );
  const releases = (await loadReleasesForStoredCopy()) ?? [];
  const sharedModified = new Map<string, string>(LEGAL_LAST_MODIFIED);
  const releasePaths: string[] = [];
  const releaseDates: string[] = [];
  for (const release of releases) {
    const path = `/changelog/${encodeURIComponent(release.version)}`;
    releasePaths.push(path);
    sharedModified.set(path, release.publishedAt);
    releaseDates.push(release.publishedAt);
  }
  const latestRelease = newestIsoDate(releaseDates);
  if (latestRelease) sharedModified.set("/changelog", latestRelease);

  const extensionPaths: string[] = [];
  for (const entry of extensionEntries) {
    const path = marketplaceEntryPath(entry);
    extensionPaths.push(path);
    if (entry.published_at) {
      sharedModified.set(path, entry.published_at);
    }
  }

  const blogModifiedByLocale = buildBlogModifiedByLocale();
  const integrationPaths = [
    "/integrations",
    ...INTEGRATION_SLUGS.map(slug => `/integrations/${slug}`),
  ];
  const bilingualMarketplacePaths = [
    "/marketplace",
    ...MARKETPLACE_CATEGORY_IDS.map(marketplaceCategoryPath),
    ...bundledExtensions.map(extension => extension.path),
    ...extensionPaths,
  ];
  const bilingualPaths = Array.from(
    new Set([
      "/",
      "/abuse",
      "/blog",
      "/changelog",
      "/compare",
      "/download",
      "/glossary",
      "/pricing",
      "/legal/terms",
      "/legal/privacy",
      "/legal/refunds",
      ...integrationPaths,
      ...releasePaths,
      ...docsPaths,
      ...bilingualMarketplacePaths,
      ...blogPaths,
      ...categoryPaths,
    ])
  ).sort();

  const bilingualSet = new Set(bilingualPaths);
  const englishOnlyPluginPaths = Array.from(
    new Set(
      marketplacePlugins.flatMap(plugin => {
        const path = marketplacePluginPath(plugin);
        return bilingualSet.has(path) ? [] : [path];
      })
    )
  ).sort();

  const bilingualEntries: MetadataRoute.Sitemap = siteLocales.flatMap(locale => {
    const blogModified = blogModifiedByLocale[locale];
    return bilingualPaths.map(path => {
      const lastModified = blogModified.get(path) ?? sharedModified.get(path);
      return {
        url: absoluteUrl(sitePath(canonicalPath(path), locale)),
        ...routeSignals(path, false),
        alternates: {
          languages: hreflangLanguages(path, { absolute: true }),
        },
        ...(lastModified ? { lastModified } : {}),
      };
    });
  });

  // Third-party preset plugins publish English upstream prose; omit untranslated `/pt-BR/` clones
  // in lockstep with `app/[locale]/marketplace/[entryId]/page.tsx` (`locales: ["en"]`).
  const englishOnlyEntries: MetadataRoute.Sitemap = englishOnlyPluginPaths.map(path => ({
    url: absoluteUrl(canonicalPath(path)),
    ...routeSignals(path, true),
    alternates: {
      languages: hreflangLanguages(path, { locales: ENGLISH_ONLY, absolute: true }),
    },
  }));

  return [...bilingualEntries, ...englishOnlyEntries];
}
