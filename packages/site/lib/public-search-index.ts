import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import { sitePath } from "@/lib/site-locale";
import { getDocsShell } from "@/lib/docs-shell";
import type { AdvancedIndex } from "fumadocs-core/search/server";
import { docsGroupForUrl } from "@/lib/docs-navigation";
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

/** The documentation pages: the search palette of the docs is the only reader of this index. */
export function buildPublicSearchIndexes(locale: Locale = "en"): AdvancedIndex[] {
  return buildDocIndexes(docsFor(locale).getPages(), locale).map(item => ({
    ...item,
    id: sitePath(item.id, locale),
    url: sitePath(item.url, locale),
  }));
}
