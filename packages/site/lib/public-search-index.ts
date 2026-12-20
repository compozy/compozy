import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import { sitePath } from "@/lib/site-locale";
import { getDocsShell } from "@/lib/docs-shell";
import type { AdvancedIndex } from "fumadocs-core/search/server";
import { allPosts, type Post } from "@/lib/blog";
import { loadChangelogReleases } from "@/lib/changelog/github-client";
import type { ChangelogRelease } from "@/lib/changelog/types";
import { docsGroupForUrl } from "@/lib/docs-navigation";
import { localizedEntry, localizedBundle } from "@/lib/marketplace-locales";
import { bundledExtensions } from "@/lib/marketplace-bundled";
import { bundledExtensionDescription, marketplaceDescription } from "@/lib/marketplace-copy";
import { extensionEntries, marketplaceEntryPath, installCommand } from "@/lib/marketplace-catalog";
import {
  marketplacePluginPath,
  marketplacePlugins,
  pluginDisplayName,
  pluginSearchCommand,
} from "@/lib/marketplace-plugins";
import { apiSearchData } from "@/lib/api-reference-markdown";
import { sdkSearchData } from "@/lib/sdk-reference-markdown";
import { docsFor } from "@/lib/localized-source";

type SearchPage = {
  url: string;
  data: {
    title: string;
    description?: string;
    _exports?: { rawSource?: unknown };
    structuredData: AdvancedIndex["structuredData"];
  };
};

type TocEntry = {
  title: string;
  url: string;
  items?: TocEntry[];
};

type TocHeading = {
  id: string;
  title: string;
};

const DOC_PATH_LABELS: Readonly<Record<string, string>> = {
  cli: "CLI reference",
  api: "API reference",
  sdk: "SDK reference",
  protocol: "Protocol spec",
  guide: "Implementation guide",
  mcp: "MCP",
  openai: "OpenAI",
};

function byURL(left: { url: string }, right: { url: string }): number {
  return left.url.localeCompare(right.url);
}

function sortedByURL<T extends { url: string }>(items: T[]): T[] {
  return items.toSorted(byURL);
}

function joinContent(...parts: Array<string | undefined>): string {
  return parts
    .map(part => part?.trim())
    .filter((part): part is string => Boolean(part))
    .join("\n\n");
}

function formatDocPathSegment(segment: string): string {
  const knownLabel = DOC_PATH_LABELS[segment];
  if (knownLabel) {
    return knownLabel;
  }

  const label = segment.replaceAll("-", " ");
  return label.charAt(0).toUpperCase() + label.slice(1);
}

function buildDocBreadcrumbs(url: string): string[] {
  const pathname = url.split(/[?#]/, 1)[0] ?? "";
  const segments = pathname.split("/").filter(Boolean);
  const ancestorCount = Math.max(1, segments.length - 1);

  // The leading `docs` segment renders as the page's D14 sidebar group so results mirror the IA.
  return segments
    .slice(0, ancestorCount)
    .map(segment => (segment === "docs" ? docsGroupForUrl(url) : formatDocPathSegment(segment)));
}

function slugFromHash(hashURL: string, fallback: string): string {
  const hash = hashURL.startsWith("#") ? hashURL.slice(1) : hashURL.split("#")[1];
  if (hash && hash.length > 0) {
    return hash;
  }

  return fallback
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

function flattenToc(entries: TocEntry[]): TocHeading[] {
  const flat: TocHeading[] = [];
  for (const entry of entries) {
    const id = slugFromHash(entry.url, entry.title);
    flat.push({ id, title: entry.title });

    if (entry.items?.length) {
      flat.push(...flattenToc(entry.items));
    }
  }
  return flat;
}

function buildDocIndexes(pages: SearchPage[], locale: Locale): AdvancedIndex[] {
  // Tag = the D14 sidebar group of the page, so search results mirror the sidebar IA.
  const shell = locale === "pt-BR" ? getDocsShell(locale) : undefined;
  return sortedByURL(pages).map(page => {
    const place = shell?.byUrl.get(page.url);
    const rawSource = page.data._exports?.rawSource;
    const tag = shell
      ? (place?.section?.label ?? m.site_meta_docs({}, { locale }))
      : docsGroupForUrl(page.url);
    return {
      title: page.data.title,
      description: page.data.description,
      structuredData:
        page.url.startsWith("/docs/api/") && typeof rawSource === "string"
          ? apiSearchData(rawSource, page.data.structuredData, locale)
          : sdkSearchData(page.url, page.data.structuredData, locale),
      id: page.url,
      url: page.url,
      breadcrumbs: shell
        ? [tag, ...(place?.trail.map(node => node.name) ?? [])]
        : buildDocBreadcrumbs(page.url),
      tag,
    };
  });
}

function buildPostStructuredData(post: Post): AdvancedIndex["structuredData"] {
  const headings = flattenToc(post.toc);

  return {
    headings: headings.map(heading => ({
      id: heading.id,
      content: heading.title,
    })),
    contents: [
      {
        heading: undefined,
        content: joinContent(post.description, post.excerpt),
      },
      ...headings.map(heading => ({
        heading: heading.id,
        content: heading.title,
      })),
    ],
  };
}

function buildPostIndexes(posts: Post[]): AdvancedIndex[] {
  return sortedByURL(posts.map(post => ({ ...post, url: post.permalink }))).map(post => ({
    id: post.permalink,
    title: post.title,
    description: post.description,
    breadcrumbs: ["Blog"],
    tag: "Blog",
    structuredData: buildPostStructuredData(post),
    url: post.permalink,
  }));
}

function buildReleaseStructuredData(release: ChangelogRelease): AdvancedIndex["structuredData"] {
  return {
    headings: release.headings.map(heading => ({
      id: heading.id,
      content: heading.label,
    })),
    contents: [{ heading: undefined, content: joinContent(release.summary, release.body) }],
  };
}

function buildReleaseIndexes(releases: ChangelogRelease[], locale: Locale): AdvancedIndex[] {
  return sortedByURL(
    releases.map(release => ({
      ...release,
      url: `/changelog/${encodeURIComponent(release.version)}`,
    }))
  ).map(release => ({
    id: release.url,
    title: release.version,
    description: release.summary,
    breadcrumbs: [m.site_meta_changelog({}, { locale })],
    tag: m.site_meta_changelog({}, { locale }),
    structuredData: buildReleaseStructuredData(release),
    url: release.url,
  }));
}

function buildMarketplaceIndexes(locale: Locale): AdvancedIndex[] {
  const overview: AdvancedIndex = {
    id: "/marketplace",
    url: "/marketplace",
    title: "Marketplace",
    description: marketplaceDescription(locale),
    breadcrumbs: ["Marketplace"],
    tag: "Marketplace",
    structuredData: { headings: [], contents: [] },
  };

  const entries = extensionEntries.map<AdvancedIndex>(source => {
    const entry = localizedEntry(source, locale);
    const url = marketplaceEntryPath(entry);
    return {
      id: url,
      url,
      title: entry.name,
      description: entry.description,
      breadcrumbs: ["Marketplace"],
      tag: "Marketplace",
      structuredData: {
        headings: [],
        contents: [
          { heading: undefined, content: joinContent(entry.description, installCommand(entry)) },
        ],
      },
    };
  });

  const plugins = marketplacePlugins.map<AdvancedIndex>(entry => ({
    id: marketplacePluginPath(entry),
    url: marketplacePluginPath(entry),
    title: pluginDisplayName(entry.plugin),
    description: entry.plugin.description ?? "",
    breadcrumbs: ["Marketplace"],
    tag: "Marketplace",
    structuredData: {
      headings: [],
      contents: [
        {
          heading: undefined,
          content: joinContent(entry.plugin.description ?? "", pluginSearchCommand(entry)),
        },
      ],
    },
  }));

  const bundled = bundledExtensions.map<AdvancedIndex>(source => {
    const extension = localizedBundle(source, locale);
    return {
      id: extension.path,
      url: extension.path,
      title: `${extension.displayName} — Marketplace`,
      description: bundledExtensionDescription(extension.description, locale),
      breadcrumbs: ["Marketplace"],
      tag: "Marketplace",
      structuredData: {
        headings: [],
        contents: [
          {
            heading: undefined,
            content: joinContent(
              extension.description,
              extension.statusCommand,
              extension.loops.map(loop => loop.name).join(", "),
              extension.skills.join(", "),
              extension.agents.join(", "),
              extension.tools.map(tool => `${tool.name}: ${tool.description}`).join("\n")
            ),
          },
        ],
      },
    };
  });

  return [overview, ...entries, ...plugins, ...bundled];
}

export async function buildPublicSearchIndexes(locale: Locale = "en"): Promise<AdvancedIndex[]> {
  const changelog = await loadChangelogReleases();
  const releases = changelog.status === "ready" ? changelog.releases : [];
  return [
    ...buildDocIndexes(docsFor(locale).getPages(), locale),
    ...buildMarketplaceIndexes(locale),
    ...buildPostIndexes(allPosts(locale)),
    ...buildReleaseIndexes(releases, locale),
  ]
    .map(item => ({ ...item, id: sitePath(item.id, locale), url: sitePath(item.url, locale) }))
    .toSorted(byURL);
}
