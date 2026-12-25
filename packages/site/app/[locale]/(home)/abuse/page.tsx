import type { Metadata } from "next";

import { abuseReport } from "@/components/legal/abuse-content";
import { LegalPage } from "@/components/legal/legal-page";
import { createPageMetadata } from "@/lib/site-config";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const doc = abuseReport(locale);
  return createPageMetadata({
    locale,
    title: doc.title,
    description: doc.summary,
    path: doc.route,
  });
}

export default async function AbusePage({ params }: SitePageProps) {
  return <LegalPage docId="abuse" locale={siteLocale((await params).locale)} />;
}
