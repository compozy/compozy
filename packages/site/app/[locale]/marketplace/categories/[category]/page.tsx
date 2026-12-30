import * as m from "@compozy/i18n/messages/site_marketplace";
import * as detail from "@compozy/i18n/messages/site_marketplace_detail";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { CATEGORY_ICONS } from "@/components/marketplace/categories";
import { MarketplaceBreadcrumb } from "@/components/marketplace/detail-layout";
import { EntryCard } from "@/components/marketplace/entry-card";
import { MarketplaceCategoryJsonLd } from "@/components/seo/structured-data";
import { CONTAINER, HAIRLINE } from "@/components/site/layout";
import { H1, H2, Lead, TextLink } from "@/components/site/primitives";
import Link from "@/components/site/site-link";
import { cn } from "@compozy/ui";
import {
  MARKETPLACE_CATEGORY_IDS,
  categoriesWithEntries,
  categoryLabel,
  firstSentence,
  inCategory,
  isCategoryId,
  marketplaceCategoryPath,
  type MarketplaceCategoryId,
} from "@/lib/marketplace-cards";
import { categoryPageDescription, categoryPageTitle } from "@/lib/marketplace-copy";
import { marketplaceCardsFor } from "@/lib/marketplace-view";
import { createPageMetadata } from "@/lib/site-config";
import { siteLocale } from "@/lib/site-route";

interface PageProps {
  params: Promise<{ locale?: string; category: string }>;
}

export function generateStaticParams() {
  return MARKETPLACE_CATEGORY_IDS.map(category => ({ category }));
}

function resolveCategoryParam(segment: string): MarketplaceCategoryId {
  if (!isCategoryId(segment)) notFound();
  return segment;
}

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const { locale: localeSegment, category: categorySegment } = await params;
  const locale = siteLocale(localeSegment);
  const category = resolveCategoryParam(categorySegment);
  const entries = inCategory(marketplaceCardsFor(locale), category);
  return createPageMetadata({
    locale,
    title: categoryPageTitle(category, locale),
    description: categoryPageDescription(category, entries.length, locale),
    path: marketplaceCategoryPath(category),
  });
}

export default async function MarketplaceCategoryPage({ params }: PageProps) {
  const { locale: localeSegment, category: categorySegment } = await params;
  const locale = siteLocale(localeSegment);
  const category = resolveCategoryParam(categorySegment);
  const allCards = marketplaceCardsFor(locale);
  const entries = inCategory(allCards, category);
  const label = categoryLabel(category, locale);
  const title = categoryPageTitle(category, locale);
  const description = categoryPageDescription(category, entries.length, locale);
  const CategoryIcon = CATEGORY_ICONS[category];
  const otherCategories = categoriesWithEntries(allCards, locale).filter(
    item => item.id !== category
  );

  return (
    <div className={cn(CONTAINER, "pt-[120px] pb-28 md:pt-[136px]")}>
      <MarketplaceCategoryJsonLd
        locale={locale}
        categorySlug={category}
        categoryLabel={label}
        title={title}
        description={description}
        items={entries.map(entry => ({
          name: entry.name,
          path: entry.href,
          description: firstSentence(entry.description),
        }))}
        totalCount={entries.length}
      />
      <MarketplaceBreadcrumb
        locale={locale}
        items={[
          {
            label: detail.site_marketplace_detail_marketplace_label({}, { locale }),
            href: "/marketplace",
          },
          { label },
        ]}
      />
      <header className="mt-10 max-w-[780px]">
        <div className="mb-6 inline-flex size-12 items-center justify-center rounded-[13px] border border-site-light-100 bg-site-light-040 text-fg">
          <CategoryIcon aria-hidden className="size-5" />
        </div>
        <div className="[&_h1]:md:text-[64px] [&_h1]:md:leading-[1.03]">
          <H1>{label}</H1>
        </div>
        <Lead className="max-w-[640px]">
          {m.site_marketplace_category_lead(
            { count: entries.length.toLocaleString(locale), category: label },
            { locale }
          )}
        </Lead>
      </header>
      <section className="mt-14">
        <div className="mb-7 flex flex-wrap items-baseline justify-between gap-4">
          <H2 className="text-[24px]/[1.15] md:text-[30px]/[1.12]">
            {m.site_marketplace_category_entries({ category: label }, { locale })}{" "}
            <span className="site-heading-count ml-1 font-mono text-[15px] text-subtle tabular-nums">
              {entries.length.toLocaleString(locale)}
            </span>
          </H2>
          <TextLink href="/marketplace">
            {m.site_marketplace_category_back({}, { locale })}
          </TextLink>
        </div>
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {entries.map(entry => (
            <EntryCard key={entry.id} entry={entry} />
          ))}
        </div>
      </section>
      <section className={cn("mt-24 border-t pt-14", HAIRLINE)}>
        <H2 className="text-[24px]/[1.15] md:text-[30px]/[1.12]">
          {m.site_marketplace_category_other({}, { locale })}
        </H2>
        <nav
          aria-label={m.site_marketplace_categories({}, { locale })}
          className="mt-8 grid gap-3 sm:grid-cols-2 lg:grid-cols-3"
        >
          {otherCategories.map(item => {
            const Glyph = CATEGORY_ICONS[item.id];
            return (
              <Link
                key={item.id}
                href={marketplaceCategoryPath(item.id)}
                className="flex h-12 items-center gap-3 rounded-[12px] border border-site-light-070 bg-site-light-025 px-4 text-[14.5px] text-muted-foreground outline-none transition-colors hover:border-site-light-150 hover:bg-site-light-050 hover:text-fg focus-visible:ring-2 focus-visible:ring-brand"
              >
                <Glyph aria-hidden className="size-4 shrink-0" />
                <span className="min-w-0 flex-1 truncate">{item.label}</span>
                <span className="font-mono text-[12px] text-subtle tabular-nums">
                  {item.count.toLocaleString(locale)}
                </span>
              </Link>
            );
          })}
        </nav>
      </section>
    </div>
  );
}
