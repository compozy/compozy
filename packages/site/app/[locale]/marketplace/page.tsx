import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";
import type { Metadata } from "next";
import { Suspense } from "react";

import { FromTheApp, Publish, SourcesAndIncluded } from "@/components/marketplace/closing";
import {
  MarketplaceBrowse,
  MarketplaceBrowseFromUrl,
} from "@/components/marketplace/marketplace-browse";
import { marketplaceDescription } from "@/lib/marketplace-copy";
import { marketplaceCardsFor } from "@/lib/marketplace-view";
import { createPageMetadata } from "@/lib/site-config";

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
  return (
    <>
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
