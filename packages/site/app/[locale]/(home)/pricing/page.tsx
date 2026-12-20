import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";
import type { Metadata } from "next";

import { PricingPageContent } from "@/components/pricing/pricing-page";
import { createPageMetadata } from "@/lib/site-config";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  return createPageMetadata({
    locale,
    title: m.site_meta_pricing({}, { locale }),
    description: m.site_meta_pricing_summary({}, { locale }),
    path: "/pricing",
    keywords:
      locale === "pt-BR"
        ? ["preços do CompozyOS", "Compozy Pro", "computadores remotos", "rota hospedada"]
        : ["CompozyOS pricing", "Compozy Pro", "remote computers", "hosted route"],
  });
}

export default function PricingPage() {
  return <PricingPageContent />;
}
