import type { Metadata } from "next";

import { legalDocuments } from "@/components/legal/legal-content";
import { LegalPage } from "@/components/legal/legal-page";
import { LegalPageJsonLd } from "@/components/seo/structured-data";
import { createPageMetadata } from "@/lib/site-config";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const doc = legalDocuments(locale).privacy;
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

export default async function PrivacyPage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const doc = legalDocuments(locale).privacy;
  return (
    <>
      <LegalPageJsonLd
        locale={locale}
        path={doc.route}
        title={doc.title}
        description={doc.metaDescription}
      />
      <LegalPage docId="privacy" locale={locale} />
    </>
  );
}
