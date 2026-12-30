import * as m from "@compozy/i18n/messages/site_meta";
import type { Metadata } from "next";
import { Suspense } from "react";

import { FromTheApp, Publish, SourcesAndIncluded } from "@/components/marketplace/closing";
import {
  MarketplaceBrowse,
  MarketplaceBrowseFromUrl,
} from "@/components/marketplace/marketplace-browse";
import { MarketplaceIndexJsonLd, type SchemaListItemInput } from "@/components/seo/structured-data";
import { bundledExtensions } from "@/lib/marketplace-bundled";
import { firstSentence } from "@/lib/marketplace-cards";
import { marketplaceDescription } from "@/lib/marketplace-copy";
import { localizedBundle } from "@/lib/marketplace-locales";
import { marketplaceCardsFor } from "@/lib/marketplace-view";
import { createPageMetadata } from "@/lib/site-config";
import { type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  return createPageMetadata({
    locale,
    title: m.site_meta_marketplace_title({}, { locale }),
    description: marketplaceDescription(locale),
    path: "/marketplace",
  });
}

export default async function MarketplacePage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const marketplaceCards = marketplaceCardsFor(locale);
  const title = m.site_meta_marketplace_title({}, { locale });
  const description = marketplaceDescription(locale);
  const bundledItems: SchemaListItemInput[] = bundledExtensions.map(extension => {
    const localized = localizedBundle(extension, locale);
    return {
      name: localized.displayName,
      path: localized.path,
      description: firstSentence(localized.description),
    };
  });
  const featuredItems: SchemaListItemInput[] = [];
  const curatedItems: SchemaListItemInput[] = [];
  for (const card of marketplaceCards) {
    if (!card.featured && card.kind !== "extension") continue;
    const item: SchemaListItemInput = {
      name: card.name,
      path: card.href,
      description: firstSentence(card.description),
    };
    if (card.featured) featuredItems.push(item);
    else curatedItems.push(item);
  }
  const featuredAndCuratedItems = [...featuredItems, ...bundledItems, ...curatedItems];

  return (
    <>
      <MarketplaceIndexJsonLd
        locale={locale}
        title={title}
        description={description}
        items={featuredAndCuratedItems}
        totalCount={marketplaceCards.length + bundledExtensions.length}
      />
      {/* The prerendered page starts on All; the URL's `?category=` applies once it hydrates. */}
      <Suspense fallback={<MarketplaceBrowse entries={marketplaceCards} category={null} />}>
        <MarketplaceBrowseFromUrl entries={marketplaceCards} />
      </Suspense>
      <FromTheApp locale={locale} />
      <SourcesAndIncluded locale={locale} />
      <Publish locale={locale} />
    </>
  );
}
