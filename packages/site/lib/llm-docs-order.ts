import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import type { InferPageType } from "fumadocs-core/source";
import {
  DOCS_GROUP_BY_FOLDER,
  DOCS_ROOT_GROUP,
  docsGroupForUrl,
  normalizeDocsUrl,
} from "@/lib/docs-navigation";
import { getDocsShell, type DocsShell } from "@/lib/docs-shell";
import { docsFor } from "@/lib/localized-source";
import { sitePath } from "@/lib/site-locale";
import type { docsSource } from "@/lib/source";

export type DocsPage = InferPageType<typeof docsSource>;

export interface OrderedDocsCatalog {
  pages: DocsPage[];
  groups: string[];
  groupOf: (page: DocsPage) => string;
}

const FALLBACK_GROUPS = Array.from(new Set([DOCS_ROOT_GROUP, ...DOCS_GROUP_BY_FOLDER.values()]));

/** Deep CLI leaf subcommands (`cli/<group>/<subcommand...>`) belong under `## Optional`. */
export function isOptionalCliLeafPage(slugs: readonly string[]): boolean {
  return slugs[0] === "cli" && slugs.length > 2;
}

/**
 * Localizes any public route path for `locale`, including newly introduced routes (`/pricing.md`,
 * `/integrations/`, `/compare/`, `/glossary/`) before `PUBLIC_ROUTE` in `site-locale.ts` expands.
 */
export function localizedSitePath(path: string, locale: Locale): string {
  const resolved = sitePath(path, locale);
  if (locale === "en" || resolved.startsWith(`/${locale}/`) || resolved === `/${locale}`) {
    return resolved;
  }
  return path.startsWith("/") ? `/${locale}${path}` : resolved;
}

function shellIfAvailable(locale: Locale): DocsShell | undefined {
  const source = docsFor(locale) as { pageTree?: { children?: unknown[] } };
  if (!Array.isArray(source.pageTree?.children) || source.pageTree.children.length === 0) {
    return undefined;
  }
  return getDocsShell(locale);
}

/**
 * Returns every docs page in sidebar reading order across `en` and `pt-BR`, along with its
 * localized section label. Falls back cleanly when a test mocks `@/lib/source` without `pageTree`.
 */
export function orderedDocsCatalog(locale: Locale): OrderedDocsCatalog {
  const pages = docsFor(locale).getPages();
  const shell = shellIfAvailable(locale);
  const rootGroup = m.site_meta_docs({}, { locale });

  if (!shell) {
    return {
      pages,
      groups: FALLBACK_GROUPS,
      groupOf: page => docsGroupForUrl(page.url),
    };
  }

  const orderIndex = new Map<string, number>();
  for (const [index, place] of shell.pages.entries()) {
    orderIndex.set(normalizeDocsUrl(place.url), index);
  }

  const sorted = pages.toSorted((left, right) => {
    const leftIndex = orderIndex.get(normalizeDocsUrl(left.url));
    const rightIndex = orderIndex.get(normalizeDocsUrl(right.url));
    if (leftIndex !== undefined && rightIndex !== undefined) return leftIndex - rightIndex;
    if (leftIndex !== undefined) return -1;
    if (rightIndex !== undefined) return 1;
    return left.url.localeCompare(right.url);
  });

  const groups = [rootGroup, ...shell.tabs.map(tab => tab.label)];
  return {
    pages: sorted,
    groups,
    groupOf: page => shell.byUrl.get(normalizeDocsUrl(page.url))?.section?.label ?? rootGroup,
  };
}
