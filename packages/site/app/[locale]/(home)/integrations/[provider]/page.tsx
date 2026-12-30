import * as m from "@compozy/i18n/messages/site_integrations";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { providerGuide } from "@/components/integrations/integrations-data";
import { ProviderDetail } from "@/components/integrations/provider-detail";
import { INTEGRATION_SLUGS, isIntegrationSlug } from "@/components/integrations/provider-specs";
import { IntegrationDetailJsonLd } from "@/components/seo/structured-data";
import { createPageMetadata } from "@/lib/site-config";
import { siteLocale } from "@/lib/site-route";

interface PageProps {
  params: Promise<{ locale?: string; provider: string }>;
}

export function generateStaticParams() {
  return INTEGRATION_SLUGS.map(provider => ({ provider }));
}

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const { locale: segment, provider } = await params;
  const locale = siteLocale(segment);
  if (!isIntegrationSlug(provider)) notFound();
  const guide = providerGuide(provider, locale);
  return {
    ...createPageMetadata({
      locale,
      title: guide.metaTitle,
      description: guide.metaDescription,
      path: `/integrations/${guide.slug}`,
      keywords: [guide.name, "CompozyOS", "ACP", guide.providerId],
    }),
    title: { absolute: guide.metaTitle },
  };
}

export default async function IntegrationDetailPage({ params }: PageProps) {
  const { locale: segment, provider } = await params;
  const locale = siteLocale(segment);
  if (!isIntegrationSlug(provider)) notFound();
  const guide = providerGuide(provider, locale);
  const setupSteps = [
    { name: m.site_integrations_detail_setup_agent({}, { locale }), text: guide.agentMd },
    { name: m.site_integrations_detail_setup_config({}, { locale }), text: guide.configToml },
    { name: m.site_integrations_detail_setup_cli({}, { locale }), text: guide.cliCommands },
  ];

  return (
    <>
      <IntegrationDetailJsonLd
        locale={locale}
        path={`/integrations/${guide.slug}/`}
        providerName={guide.name}
        title={guide.metaTitle}
        description={guide.metaDescription}
        setupSteps={setupSteps}
      />
      <ProviderDetail slug={provider} locale={locale} />
    </>
  );
}
