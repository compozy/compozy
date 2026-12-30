import * as m from "@compozy/i18n/messages/site_glossary";
import type { Metadata } from "next";

import { GlossaryPageContent } from "@/components/glossary/glossary-page";
import { createPageMetadata } from "@/lib/site-config";
import { type SitePageProps } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

export async function generateMetadata({ params }: SitePageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const title = m.site_glossary_meta_title({}, { locale });
  return {
    ...createPageMetadata({
      locale,
      title,
      description: m.site_glossary_meta_description({}, { locale }),
      path: "/glossary",
      keywords:
        locale === "pt-BR"
          ? [
              "glossário CompozyOS",
              "Agent Client Protocol",
              "ACP vs MCP",
              "AGENT.md",
              "sistema operacional para agentes de IA",
              "agentes sempre ativos",
            ]
          : [
              "CompozyOS glossary",
              "Agent Client Protocol",
              "ACP vs MCP",
              "AGENT.md vs AGENTS.md",
              "agent operating system",
              "always-on AI agents",
            ],
    }),
    title: { absolute: title },
  };
}

export default async function GlossaryPage({ params }: SitePageProps) {
  const locale = siteLocale((await params).locale);
  return <GlossaryPageContent locale={locale} />;
}
