import * as m from "@compozy/i18n/messages/site_integrations";
import type { Metadata } from "next";

import { featuredProviderSummaries } from "@/components/integrations/integrations-data";
import { IntegrationsHub } from "@/components/integrations/integrations-hub";
import { IntegrationsHubJsonLd } from "@/components/seo/structured-data";
import { createPageMetadata } from "@/lib/site-config";
import { type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const title = m.site_integrations_meta_title({}, { locale });
  return {
    ...createPageMetadata({
      locale,
      title,
      description: m.site_integrations_meta_description({}, { locale }),
      path: "/integrations",
      keywords:
        locale === "pt-BR"
          ? [
              "integrações CompozyOS",
              "Claude Code",
              "Codex",
              "Cursor Agent",
              "Agent Client Protocol",
              "provedores ACP",
            ]
          : [
              "CompozyOS integrations",
              "Claude Code control plane",
              "Codex CLI",
              "Cursor Agent ACP",
              "Agent Client Protocol",
              "ACP providers",
            ],
    }),
    title: { absolute: title },
  };
}

export default async function IntegrationsPage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  const integrations = featuredProviderSummaries(locale).map(item => ({
    name: item.name,
    path: `/integrations/${item.slug}/`,
    description: item.lead,
  }));

  return (
    <>
      <IntegrationsHubJsonLd
        locale={locale}
        path="/integrations/"
        title={m.site_integrations_meta_title({}, { locale })}
        description={m.site_integrations_meta_description({}, { locale })}
        integrations={integrations}
      />
      <IntegrationsHub locale={locale} />
    </>
  );
}
