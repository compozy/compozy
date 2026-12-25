import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import { type SitePageProps } from "@/lib/site-locale";
import {
  AlwaysOn,
  Automations,
  BuiltIn,
  Community,
  Comparison,
  Computers,
  Extensibility,
  FinalCta,
  Hero,
  Install,
  Loops,
  Orchestrate,
  Problem,
  Providers,
  SessionLabels,
  Supervise,
  UseCases,
} from "@/components/landing";
import { WebSiteJsonLd } from "@/components/seo/structured-data";
import { countPublishedReleases } from "@/lib/release/release-count";
import * as site from "@compozy/i18n/messages/site";
import { createPageMetadata } from "@/lib/site-config";
import type { Metadata } from "next";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const homeTitle = m.site_meta_home({}, { locale });

  return {
    ...createPageMetadata({
      title: homeTitle,
      description: site.site_description({}, { locale }),
      locale,
      path: "/",
    }),
    title: {
      absolute: homeTitle,
    },
  };
}

export default async function HomePage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const published = await countPublishedReleases();
  const releaseCount = published === 0 ? null : published;
  return (
    // The draft inherits the app's 13.5px/1.5 body; the marketing shell's base is larger.
    <div className="text-[13.5px] leading-normal tracking-[-0.01em]">
      <WebSiteJsonLd locale={locale} />
      <Hero locale={locale} />
      <Providers locale={locale} />
      <Problem locale={locale} />
      <AlwaysOn locale={locale} />
      <UseCases locale={locale} />
      <Community locale={locale} releases={releaseCount} />
      <Supervise locale={locale} />
      <SessionLabels />
      <Orchestrate locale={locale} />
      <BuiltIn locale={locale} />
      <Loops locale={locale} />
      <Automations locale={locale} />
      <Extensibility locale={locale} />
      <Computers />
      <Comparison locale={locale} />
      <Install locale={locale} />
      <FinalCta locale={locale} />
    </div>
  );
}
