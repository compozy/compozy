import type { Metadata } from "next";

import { abuseReport } from "@/components/legal/abuse-content";
import { LegalPage } from "@/components/legal/legal-page";
import { LegalPageJsonLd } from "@/components/seo/structured-data";
import { createPageMetadata } from "@/lib/site-config";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const doc = abuseReport(locale);
  return {
    ...createPageMetadata({
      locale,
      title: doc.metaTitle,
      description: doc.metaDescription,
      path: doc.route,
    }),
    title: {
      absolute: doc.metaTitle,
    },
  };
}

export default async function AbusePage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const doc = abuseReport(locale);
  return (
    <>
      <LegalPageJsonLd
        locale={locale}
        path={doc.route}
        title={doc.title}
        description={doc.metaDescription}
      />
      <LegalPage docId="abuse" locale={locale} />
    </>
  );
}
