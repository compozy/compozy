import * as m from "@compozy/i18n/messages/site_meta";
import * as site from "@compozy/i18n/messages/site";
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
  LandingFaq,
  Loops,
  Orchestrate,
  Problem,
  Providers,
  SessionLabels,
  Supervise,
  UseCases,
} from "@/components/landing";
import { landingFaq } from "@/components/landing/landing-faq-data";
import { HomePageJsonLd } from "@/components/seo/structured-data";
import { loadChangelogReleases } from "@/lib/changelog/github-client";
import { selectCurrentReleaseTag } from "@/lib/release/current-release";
import { countPublishedReleases } from "@/lib/release/release-count";
import { FALLBACK_RELEASE_TAG } from "@/lib/release/release-fallback";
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
      keywords:
        locale === "pt-BR"
          ? [
              "CompozyOS",
              "sistema operacional para agentes de IA",
              "centro de controle de agentes",
              "Claude Code",
              "Codex",
              "Cursor",
              "agentes sempre ativos",
            ]
          : [
              "CompozyOS",
              "operating system for AI agents",
              "AI agent control plane",
              "Claude Code",
              "Codex",
              "Cursor",
              "always-on agents",
            ],
    }),
    title: {
      absolute: homeTitle,
    },
  };
}

export default async function HomePage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const [published, changelog] = await Promise.all([
    countPublishedReleases(),
    loadChangelogReleases(),
  ]);
  const releaseCount = published === 0 ? null : published;
  const softwareVersion =
    (changelog.status === "ready" ? selectCurrentReleaseTag(changelog.releases) : null) ??
    FALLBACK_RELEASE_TAG;
  const faqItems = landingFaq(locale);
  return (
    // The draft inherits the app's 13.5px/1.5 body; the marketing shell's base is larger.
    <div className="text-[13.5px] leading-normal tracking-[-0.01em]">
      <HomePageJsonLd locale={locale} softwareVersion={softwareVersion} faqItems={faqItems} />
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
      <LandingFaq locale={locale} />
      <FinalCta locale={locale} />
    </div>
  );
}
