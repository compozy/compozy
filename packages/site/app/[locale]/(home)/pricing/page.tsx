import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { sitePath, type SitePageProps } from "@/lib/site-locale";
import type { Metadata } from "next";

import { pricingFaq } from "@/components/pricing/pricing-data";
import { PricingPageContent } from "@/components/pricing/pricing-page";
import { PricingPageJsonLd } from "@/components/seo/structured-data";
import { createPageMetadata } from "@/lib/site-config";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const metadata = createPageMetadata({
    locale,
    title: m.site_meta_pricing({}, { locale }),
    description: m.site_meta_pricing_summary({}, { locale }),
    path: "/pricing",
    keywords:
      locale === "pt-BR"
        ? [
            "preços do CompozyOS",
            "Compozy Pro",
            "computadores remotos",
            "rota hospedada",
            "código aberto MIT",
          ]
        : [
            "CompozyOS pricing",
            "Compozy Pro",
            "remote computers",
            "hosted route",
            "open source MIT",
          ],
  });
  return {
    ...metadata,
    alternates: {
      ...metadata.alternates,
      types: {
        "text/markdown": sitePath("/pricing.md", locale),
      },
    },
  };
}

export default async function PricingPage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  return (
    <>
      <PricingPageJsonLd locale={locale} faqItems={pricingFaq(locale)} />
      <PricingPageContent />
    </>
  );
}
