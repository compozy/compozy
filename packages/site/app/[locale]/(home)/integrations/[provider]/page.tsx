import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { providerGuide } from "@/components/integrations/integrations-data";
import { INTEGRATION_SLUGS, isIntegrationSlug } from "@/components/integrations/provider-specs";
import { ProviderDetail } from "@/components/integrations/provider-detail";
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
  return <ProviderDetail slug={provider} locale={locale} />;
}
