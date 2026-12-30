/** Shared categorized inventory of generated API reference pages for HTML and Markdown exports. */
import type { Locale } from "@compozy/i18n";
import * as docsUi from "@compozy/i18n/messages/docs_ui";
import * as siteMeta from "@compozy/i18n/messages/site_meta";

import { apiOperationCount } from "@/lib/api-reference";
import { API_SECTIONS } from "@/lib/docs-navigation";
import { docsFor } from "@/lib/localized-source";
import { referenceLabel } from "@/lib/reference-locales";

export interface ApiResourceCard {
  slug: string;
  url: string;
  title: string;
  endpoints: number;
}

export interface ApiResourceGroup {
  id: string;
  heading: string;
  items: ApiResourceCard[];
}

export function formatApiEndpointCount(endpoints: number, locale: Locale): string {
  const count = endpoints.toLocaleString(locale);
  return endpoints === 1
    ? siteMeta.site_meta_endpoints_one({}, { locale })
    : siteMeta.site_meta_endpoints({ count }, { locale });
}

export function apiResourceGroups(locale: Locale): ApiResourceGroup[] {
  const bySlug = new Map<string, ApiResourceCard>();
  for (const page of docsFor(locale).getPages()) {
    const [section, slug, nested] = page.slugs;
    if (section !== "api" || !slug || nested) continue;
    const raw = page.data._exports.rawSource;
    if (typeof raw !== "string") {
      throw new Error(
        `${page.path} has no compiled rawSource: check postprocess in docs-collection.ts`
      );
    }
    const endpoints = apiOperationCount(raw);
    if (endpoints > 0) bySlug.set(slug, { slug, url: page.url, title: page.data.title, endpoints });
  }

  const placed = new Set<string>();
  const groups: ApiResourceGroup[] = [];
  for (const section of API_SECTIONS) {
    const items: ApiResourceCard[] = [];
    for (const id of section.ids) {
      const card = bySlug.get(id);
      if (!card) continue;
      placed.add(id);
      items.push(card);
    }
    if (items.length === 0) continue;
    const heading = locale === "pt-BR" ? referenceLabel(section.label) : section.label;
    groups.push({ id: section.label, heading, items });
  }

  const trailing: ApiResourceCard[] = [];
  for (const card of bySlug.values()) {
    if (!placed.has(card.slug)) trailing.push(card);
  }
  trailing.sort((left, right) => left.slug.localeCompare(right.slug));
  if (trailing.length > 0) {
    groups.push({ id: "More", heading: docsUi.docs_ui_api_more({}, { locale }), items: trailing });
  }
  return groups;
}
