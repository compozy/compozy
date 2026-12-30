import * as m from "@compozy/i18n/messages/site_compare";
import type { Metadata } from "next";

import { ComparePageContent } from "@/components/compare/compare-page";
import { ComparePageJsonLd } from "@/components/seo/structured-data";
import { createPageMetadata } from "@/lib/site-config";
import { type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const title = m.site_compare_meta_title({}, { locale });
  return {
    ...createPageMetadata({
      locale,
      title,
      description: m.site_compare_meta_description({}, { locale }),
      path: "/compare",
      keywords:
        locale === "pt-BR"
          ? [
              "comparação CompozyOS",
              "stack de agentes",
              "sistema operacional para agentes de IA",
              "alternativas ao CompozyOS",
            ]
          : [
              "CompozyOS comparison",
              "DIY agent stack",
              "agent operating system vs agent framework",
              "CompozyOS alternatives",
            ],
    }),
    title: { absolute: title },
  };
}

export default async function ComparePage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  return (
    <>
      <ComparePageJsonLd
        locale={locale}
        path="/compare/"
        title={m.site_compare_meta_title({}, { locale })}
        description={m.site_compare_meta_description({}, { locale })}
      />
      <ComparePageContent locale={locale} />
    </>
  );
}
