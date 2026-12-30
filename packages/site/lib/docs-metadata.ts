/**
 * Documentation SEO metadata helpers: disambiguated titles, budget-aware reference summaries, and
 * localized breadcrumb trails shared across docs routes and OG image rendering.
 */
import type { Locale } from "@compozy/i18n";
import * as docsUi from "@compozy/i18n/messages/docs_ui";
import * as siteMeta from "@compozy/i18n/messages/site_meta";

import type { BreadcrumbItem } from "@/components/seo/structured-data";
import { apiOperationCount } from "@/lib/api-reference";
import { readCliDoc } from "@/lib/cli-doc";
import { normalizeDocsUrl } from "@/lib/docs-navigation";
import { getDocsShell } from "@/lib/docs-shell";
import { getDocsPageSource } from "@/lib/get-llm-text";
import { docsFor } from "@/lib/localized-source";
import { sdkResourceForUrl } from "@/lib/sdk-reference";
import { LONGEST_DESCRIPTION, searchDescription } from "@/lib/search-description";
import { sitePath } from "@/lib/site-locale";

export type DocsPage = NonNullable<ReturnType<ReturnType<typeof docsFor>["getPage"]>>;

const NATIVE_TOOL_HEADING = /^## `compozy__[^\n`]+`/gm;

function nativeToolCount(source: string): number {
  return source.match(NATIVE_TOOL_HEADING)?.length ?? 0;
}

function humanizeSegment(segment: string): string {
  const words: string[] = [];
  for (const part of segment.split("-")) {
    if (part.length > 0) {
      words.push(part[0].toUpperCase() + part.slice(1));
    }
  }
  return words.join(" ");
}

/**
 * Disambiguates generated reference titles that repeat a guide name: API, SDK, and native tool
 * reference pages append their section title so every `<title>` stays unique.
 */
export function searchTitle(page: DocsPage, locale: Locale): string {
  const { title } = page.data;
  const [section = "", second, third] = page.slugs;
  if (section === "tools" && second === "reference" && third) {
    const reference = docsFor(locale).getPage(["tools", "reference"])?.data.title;
    return reference ? `${title} — ${reference}` : title;
  }
  if (!second || (section !== "api" && section !== "sdk")) return title;
  const reference = docsFor(locale).getPage([section])?.data.title;
  return reference ? `${title} — ${reference}` : title;
}

/**
 * Enriches terse or repeated generated reference descriptions with endpoint counts, native tool
 * counts, and command context while keeping long CLI summaries inside the meta description budget.
 */
export function searchSummary(page: DocsPage, locale: Locale): string | undefined {
  const { title, description } = page.data;
  if (!description) return undefined;
  const summary = description.replace(/\.$/, "");
  const [section, resource, leaf] = page.slugs;

  if (section === "tools" && resource === "reference" && leaf) {
    const tools = nativeToolCount(getDocsPageSource(page));
    if (tools === 1) {
      return docsUi.docs_ui_native_tools_summary_one({ title }, { locale });
    }
    if (tools > 1) {
      return docsUi.docs_ui_native_tools_summary(
        { title, count: tools.toLocaleString(locale) },
        { locale }
      );
    }
  }

  if (section === "api" && resource) {
    const endpoints = apiOperationCount(getDocsPageSource(page));
    if (endpoints === 1) {
      return docsUi.docs_ui_api_endpoints_summary_one({ title }, { locale });
    }
    if (endpoints > 1) {
      return docsUi.docs_ui_api_endpoints_summary(
        { count: endpoints.toLocaleString(locale), title },
        { locale }
      );
    }
    return siteMeta.site_meta_api_resource({ summary }, { locale });
  }

  if (sdkResourceForUrl(normalizeDocsUrl(page.url))) {
    return siteMeta.site_meta_sdk_resource({ summary }, { locale });
  }

  const cli =
    section === "cli"
      ? readCliDoc(page.slugs.join("/"), getDocsPageSource(page), description)
      : null;
  if (!cli) return description;

  const full =
    cli.subcommands.length > 0
      ? siteMeta.site_meta_cli_group({ summary, command: title }, { locale })
      : siteMeta.site_meta_cli_command({ summary, command: title }, { locale });
  if (full.length <= LONGEST_DESCRIPTION) return full;

  return searchDescription(
    docsUi.docs_ui_cli_compact({ command: title, summary }, { locale })
  );
}

/**
 * Builds canonical breadcrumb trails for both English and localized docs routes using real page
 * titles from the docs shell rather than humanized URL slugs.
 */
export function buildBreadcrumbs(
  slug: string[],
  pageTitle: string,
  locale: Locale
): BreadcrumbItem[] {
  const items: BreadcrumbItem[] = [
    { name: siteMeta.site_meta_home_crumb({}, { locale }), path: sitePath("/", locale) },
    { name: siteMeta.site_meta_docs({}, { locale }), path: sitePath("/docs/", locale) },
  ];
  const shell = getDocsShell(locale);
  let cumulative = "/docs";
  for (let i = 0; i < slug.length; i += 1) {
    cumulative += `/${slug[i]}`;
    const isLast = i === slug.length - 1;
    items.push({
      name: isLast ? pageTitle : (shell.byUrl.get(cumulative)?.title ?? humanizeSegment(slug[i])),
      path: sitePath(`${cumulative}/`, locale),
    });
  }
  return items;
}
