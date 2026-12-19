import type { Metadata } from "next";

import { legalDocuments } from "@/components/legal/legal-content";
import { LegalPage } from "@/components/legal/legal-page";
import { createPageMetadata } from "@/lib/site-config";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const doc = legalDocuments(locale).privacy;
  return createPageMetadata({
    locale,
    title: doc.title,
    description: doc.summary,
    path: doc.route,
  });
}

export default async function PrivacyPage({ params }: SitePageProps) {
  return <LegalPage docId="privacy" locale={siteLocale((await params).locale)} />;
}
