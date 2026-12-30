/** Categorized SSR grid of every generated API reference resource page for `/docs/api/`. */
import type { Locale } from "@compozy/i18n";
import * as docsUi from "@compozy/i18n/messages/docs_ui";
import * as siteMeta from "@compozy/i18n/messages/site_meta";
import { cn } from "@compozy/ui";
import Link from "@/components/site/site-link";

import { FOCUS } from "@/components/docs/docs-classes";
import { apiOperationCount } from "@/lib/api-reference";
import { API_SECTIONS } from "@/lib/docs-navigation";
import { getDocsPageSource } from "@/lib/get-llm-text";
import { docsFor } from "@/lib/localized-source";
import { referenceLabel } from "@/lib/reference-locales";

interface ApiResourceCard {
  slug: string;
  url: string;
  title: string;
  endpoints: number;
}

interface ApiResourceGroup {
  id: string;
  heading: string;
  items: ApiResourceCard[];
}

function apiResourceGroups(locale: Locale): ApiResourceGroup[] {
  const bySlug = new Map<string, ApiResourceCard>();
  for (const page of docsFor(locale).getPages()) {
    const [section, slug, nested] = page.slugs;
    if (section !== "api" || !slug || nested) continue;
    const endpoints = apiOperationCount(getDocsPageSource(page));
    if (endpoints > 0) bySlug.set(slug, { slug, url: page.url, title: page.data.title, endpoints });
  }
  const placed = new Set<string>();
  const groups: ApiResourceGroup[] = [];
  for (const section of API_SECTIONS) {
    const items = section.ids.flatMap(id => {
      const card = bySlug.get(id);
      if (!card) return [];
      placed.add(id);
      return [card];
    });
    if (items.length === 0) continue;
    const heading = locale === "pt-BR" ? referenceLabel(section.label) : section.label;
    groups.push({ id: section.label, heading, items });
  }
  const trailing = [...bySlug.values()]
    .filter(card => !placed.has(card.slug))
    .toSorted((left, right) => left.slug.localeCompare(right.slug));
  if (trailing.length > 0) {
    groups.push({ id: "More", heading: docsUi.docs_ui_api_more({}, { locale }), items: trailing });
  }
  return groups;
}

export function ApiResourceGrid({ locale = "en" }: { locale?: Locale } = {}) {
  const groups = apiResourceGroups(locale);
  if (groups.length === 0) return null;
  return (
    <div className="not-prose mt-8 flex flex-col gap-10">
      {groups.map(group => (
        <section key={group.id} aria-label={group.heading}>
          <h3 className="m-0 mb-3 font-display text-[20px]/[1.25] font-normal tracking-[-0.02em] text-fg">
            {group.heading}
          </h3>
          <ul className="m-0 grid list-none gap-3 p-0 sm:grid-cols-2 lg:grid-cols-3">
            {group.items.map(item => {
              const count = item.endpoints.toLocaleString(locale);
              const summary =
                item.endpoints === 1
                  ? siteMeta.site_meta_endpoints_one({}, { locale })
                  : siteMeta.site_meta_endpoints({ count }, { locale });
              return (
                <li key={item.slug}>
                  <Link
                    href={item.url}
                    className={cn(
                      "group flex w-full flex-col gap-2 rounded-[14px] border border-site-light-090 bg-site-light-025 p-4 text-left transition-colors hover:border-site-light-200 hover:bg-site-light-040",
                      FOCUS
                    )}
                  >
                    <span className="flex items-baseline justify-between gap-3 text-[15.5px] text-fg">
                      {item.title}
                      <span className="font-mono text-[12px] text-subtle tabular-nums">
                        {count}
                      </span>
                    </span>
                    <span className="font-mono text-[12px] text-muted-foreground">{summary}</span>
                  </Link>
                </li>
              );
            })}
          </ul>
        </section>
      ))}
    </div>
  );
}
