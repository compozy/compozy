import type { Locale } from "@compozy/i18n";
import { siteLocales, sitePath } from "@/lib/site-locale";
import type { MetadataRoute } from "next";
import { BLOG_CATEGORIES, allPosts, postsByCategory } from "@/lib/blog";
import { extensionEntries, marketplaceEntryPath } from "@/lib/marketplace-catalog";
import { bundledExtensions } from "@/lib/marketplace-bundled";
import { marketplacePluginPath, marketplacePlugins } from "@/lib/marketplace-plugins";
import { docsSource } from "@/lib/source";
import { absoluteUrl, canonicalPath } from "@/lib/site-config";
import { loadChangelogReleases } from "@/lib/changelog/github-client";

export const revalidate = 300;

const LLM_DISCOVERY_PATHS = ["/llms.txt", "/llms-full.txt"] as const;

function pageEntry(path: string, locale: Locale): MetadataRoute.Sitemap[number] {
  const isFile = LLM_DISCOVERY_PATHS.includes(path as (typeof LLM_DISCOVERY_PATHS)[number]);
  return {
    url: absoluteUrl(sitePath(isFile ? path : canonicalPath(path), locale)),
    changeFrequency: "weekly",
    priority: path === "/" ? 1 : isFile ? 0.5 : 0.7,
  };
}

export default async function sitemap(): Promise<MetadataRoute.Sitemap> {
  const docsPaths = docsSource.getPages().map(page => page.url);
  const posts = allPosts();
  const blogPaths = posts.map(post => post.permalink);
  const blogModified = new Map(posts.map(post => [post.permalink, post.updated ?? post.date]));
  const categoryPaths = BLOG_CATEGORIES.flatMap(category =>
    postsByCategory(category).length > 0 ? [`/blog/categories/${category}`] : []
  );
  const changelog = await loadChangelogReleases();
  const releasePaths =
    changelog.status === "ready"
      ? changelog.releases.map(release => `/changelog/${encodeURIComponent(release.version)}`)
      : [];
  const marketplacePaths = [
    "/marketplace",
    ...bundledExtensions.map(extension => extension.path),
    ...extensionEntries.map(marketplaceEntryPath),
    ...marketplacePlugins.map(marketplacePluginPath),
  ];
  const paths = Array.from(
    new Set([
      "/",
      "/abuse",
      "/blog",
      "/changelog",
      "/changelog/feed.xml",
      "/download",
      "/pricing",
      "/legal/terms",
      "/legal/privacy",
      "/legal/refunds",
      ...releasePaths,
      ...docsPaths,
      ...marketplacePaths,
      ...blogPaths,
      ...categoryPaths,
      ...LLM_DISCOVERY_PATHS,
    ])
  ).sort();

  return siteLocales.flatMap(locale =>
    paths.map(path => ({
      ...pageEntry(path, locale),
      alternates: {
        languages: {
          en: absoluteUrl(canonicalPath(path)),
          "pt-BR": absoluteUrl(sitePath(canonicalPath(path), "pt-BR")),
          "x-default": absoluteUrl(canonicalPath(path)),
        },
      },
      ...(blogModified.has(path) ? { lastModified: blogModified.get(path) } : {}),
    }))
  );
}
