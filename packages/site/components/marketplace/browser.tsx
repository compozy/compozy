"use client";
import * as m from "@compozy/i18n/messages/site_marketplace";
import { useSiteLocale } from "@/components/site/hooks/use-site-locale";

/** The same model as the app: sections of six, category hubs via crawlable links, search into one flat list. */
import { Button, Empty, SearchInput, cn } from "@compozy/ui";
import { ArrowRight, SearchX } from "@compozy/ui/icons";
import { useState, type MouseEvent } from "react";

import { ALL_ICON, CATEGORY_ICONS } from "@/components/marketplace/categories";
import { EntryCard } from "@/components/marketplace/entry-card";
import { CONTAINER } from "@/components/site/layout";
import { H2 } from "@/components/site/primitives";
import Link from "@/components/site/site-link";
import {
  categoriesWithEntries,
  categoryLabel,
  inCategory,
  marketplaceCategoryPath,
  matchesCard,
  type MarketplaceCard,
  type MarketplaceCategoryId,
} from "@/lib/marketplace-cards";

const PAGE = 48;
const GRID = "grid gap-3 sm:grid-cols-2 xl:grid-cols-3";

function isPlainClick(event: MouseEvent<HTMLAnchorElement>): boolean {
  return event.button === 0 && !event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey;
}

function RailItem({
  href,
  label,
  count,
  icon: Glyph,
  active,
  onSelect,
}: {
  href: string;
  label: string;
  count: number;
  icon: typeof ALL_ICON;
  active: boolean;
  onSelect: () => void;
}) {
  const locale = useSiteLocale();
  return (
    <Link
      href={href}
      aria-current={active ? "true" : undefined}
      onClick={event => {
        if (!isPlainClick(event)) return;
        event.preventDefault();
        onSelect();
      }}
      className={cn(
        "flex h-10 w-auto shrink-0 cursor-pointer items-center gap-2.5 rounded-[10px] px-3 text-left text-[14.5px] whitespace-nowrap outline-none transition-colors focus-visible:ring-2 focus-visible:ring-brand lg:w-full lg:shrink",
        active
          ? "bg-site-light-080 text-fg"
          : "text-muted-foreground hover:bg-site-light-040 hover:text-fg"
      )}
    >
      <Glyph aria-hidden className="size-4 shrink-0" />
      <span className="min-w-0 truncate lg:flex-1">{label}</span>
      <span className="font-mono text-[12px] text-subtle tabular-nums">
        {count.toLocaleString(locale)}
      </span>
    </Link>
  );
}

function Results({
  entries,
  showCategory,
}: {
  entries: readonly MarketplaceCard[];
  showCategory: boolean;
}) {
  const locale = useSiteLocale();
  const [shown, setShown] = useState(PAGE);
  return (
    <>
      <div className={GRID}>
        {entries.slice(0, shown).map(entry => (
          <EntryCard key={entry.id} entry={entry} showCategory={showCategory} />
        ))}
      </div>
      {entries.length > shown ? (
        <div className="mt-8 flex justify-center">
          <Button variant="outline" onClick={() => setShown(value => value + PAGE)}>
            {m.site_marketplace_load({}, { locale })}
          </Button>
        </div>
      ) : null}
    </>
  );
}

export function Browser({
  entries,
  category,
  query,
  onCategory,
  onQuery,
}: {
  entries: readonly MarketplaceCard[];
  category: MarketplaceCategoryId | null;
  query: string;
  onCategory: (id: MarketplaceCategoryId | null) => void;
  onQuery: (value: string) => void;
}) {
  const locale = useSiteLocale();
  const needle = query.trim().toLowerCase();
  const categories = categoriesWithEntries(entries, locale);
  const scope = category ? inCategory(entries, category) : entries;
  const found = needle ? scope.filter(entry => matchesCard(entry, needle)) : scope;
  /** Browse follows Featured, which already leaves room; the filtered views follow the hero directly. */
  const browsing = !category && !needle;
  const title = needle
    ? m.site_marketplace_results({ query: query.trim() }, { locale })
    : category
      ? categoryLabel(category, locale)
      : m.site_marketplace_all({}, { locale });
  return (
    <section
      id="catalog"
      className={cn(
        CONTAINER,
        "pb-28",
        // The page's `scroll-padding-top` (88px, `site-shell.css`) already clears the header; these
        // margins add only the draft's remaining offset, so a jump lands where the draft puts it.
        browsing ? "scroll-mt-2" : "-scroll-mt-16 pt-16 md:-scroll-mt-22 md:pt-24"
      )}
    >
      <div className="grid gap-8 lg:grid-cols-[248px_minmax(0,1fr)] lg:gap-12">
        <nav
          aria-label={m.site_marketplace_categories({}, { locale })}
          className="-mx-1 flex gap-1 overflow-x-auto px-1 lg:sticky lg:top-24 lg:mx-0 lg:flex-col lg:self-start lg:overflow-visible lg:px-0"
        >
          <RailItem
            href="/marketplace"
            label={m.site_marketplace_all({}, { locale })}
            count={entries.length}
            icon={ALL_ICON}
            active={category === null}
            onSelect={() => onCategory(null)}
          />
          {categories.map(item => (
            <RailItem
              key={item.id}
              href={marketplaceCategoryPath(item.id)}
              label={item.label}
              count={item.count}
              icon={CATEGORY_ICONS[item.id]}
              active={category === item.id}
              onSelect={() => onCategory(item.id)}
            />
          ))}
        </nav>
        <div className="min-w-0">
          <div className="mb-7 flex flex-wrap items-center justify-between gap-4">
            <H2 className="text-[24px]/[1.15] md:text-[30px]/[1.12]">
              {title}{" "}
              <span className="site-heading-count ml-1 font-mono text-[15px] text-subtle tabular-nums">
                {found.length.toLocaleString(locale)}
              </span>
            </H2>
            <SearchInput
              value={query}
              onChange={onQuery}
              placeholder={
                category
                  ? m.site_marketplace_search_category(
                      { category: categoryLabel(category, locale) },
                      { locale }
                    )
                  : m.site_marketplace_search({}, { locale })
              }
              aria-label={m.site_marketplace_search({}, { locale })}
              containerClassName="h-10 w-full sm:w-[280px] [&_input]:text-[14px]"
            />
          </div>
          {found.length === 0 ? (
            <Empty
              framed
              icon={SearchX}
              title={m.site_marketplace_empty({ query: query.trim() }, { locale })}
              description={m.site_marketplace_suggestion({}, { locale })}
            />
          ) : needle || category ? (
            <Results key={`${category}-${needle}`} entries={found} showCategory={Boolean(needle)} />
          ) : (
            <div className="flex flex-col gap-14">
              {categories.map(item => {
                /** Featured entries already sit above; a section with nothing else to show stays out. */
                const rest = inCategory(entries, item.id)
                  .filter(entry => !entry.featured)
                  .slice(0, 6);
                if (rest.length === 0) return null;
                return (
                  <div key={item.id}>
                    <div className="mb-4 flex items-baseline justify-between gap-4">
                      <h3 className="m-0 text-[18px] font-medium text-fg">{item.label}</h3>
                      <Link
                        href={marketplaceCategoryPath(item.id)}
                        className="group/all inline-flex cursor-pointer items-center gap-1.5 bg-transparent p-0 text-[14px] text-muted-foreground outline-none transition-colors hover:text-fg focus-visible:text-fg"
                      >
                        {m.site_marketplace_view({ category: item.label }, { locale })} ·{" "}
                        {item.count.toLocaleString(locale)}
                        <ArrowRight
                          aria-hidden
                          className="size-3.5 transition-transform duration-300 group-hover/all:translate-x-0.5"
                        />
                      </Link>
                    </div>
                    <div className={cn(GRID, "max-sm:[&>*:nth-child(n+4)]:hidden")}>
                      {rest.map(entry => (
                        <EntryCard key={entry.id} entry={entry} headingLevel="h4" />
                      ))}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
