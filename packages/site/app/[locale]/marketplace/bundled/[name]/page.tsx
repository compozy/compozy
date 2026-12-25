import * as m from "@compozy/i18n/messages/site_meta";
import { siteLocale } from "@/lib/site-route";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { BundledDetail } from "@/components/marketplace/bundled-detail";
import { localizedBundle } from "@/lib/marketplace-locales";
import { bundledExtensions } from "@/lib/marketplace-bundled";
import { bundledExtensionDescription } from "@/lib/marketplace-copy";
import { createPageMetadata } from "@/lib/site-config";
import { docsFor } from "@/lib/localized-source";

interface PageProps {
  params: Promise<{ locale?: string; name: string }>;
}

export function generateStaticParams() {
  return bundledExtensions.map(extension => ({ name: extension.name }));
}

function findExtension(name: string) {
  const extension = bundledExtensions.find(candidate => candidate.name === name);
  if (!extension) notFound();
  return extension;
}

export async function generateMetadata({ params }: PageProps): Promise<Metadata> {
  const locale = siteLocale((await params).locale);
  const extension = localizedBundle(findExtension((await params).name), locale);
  return createPageMetadata({
    locale,
    title: m.site_meta_marketplace_bundled({ name: extension.displayName }, { locale }),
    description: bundledExtensionDescription(extension.description, locale),
    path: extension.path,
  });
}

export default async function BundledExtensionPage({ params }: PageProps) {
  const locale = siteLocale((await params).locale);
  const extension = localizedBundle(findExtension((await params).name), locale);
  const walkthroughs = new Map<string, string>();
  for (const loop of extension.loops) {
    const url = docsFor(locale).getPage(["examples", `${loop.name}-loop`])?.url;
    if (url) walkthroughs.set(loop.name, url);
  }
  return <BundledDetail locale={locale} extension={extension} walkthroughs={walkthroughs} />;
}
