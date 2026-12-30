import * as m from "@compozy/i18n/messages/site_meta";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { BundledDetail } from "@/components/marketplace/bundled-detail";
import { MarketplaceEntryJsonLd } from "@/components/seo/structured-data";
import { docsFor } from "@/lib/localized-source";
import { bundledExtensions } from "@/lib/marketplace-bundled";
import { bundledExtensionDescription } from "@/lib/marketplace-copy";
import { localizedBundle } from "@/lib/marketplace-locales";
import { createPageMetadata } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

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
  const { locale: localeSegment, name } = await params;
  const locale = siteLocale(localeSegment);
  const extension = localizedBundle(findExtension(name), locale);
  return createPageMetadata({
    locale,
    title: m.site_meta_marketplace_bundled({ name: extension.displayName }, { locale }),
    description: bundledExtensionDescription(extension.description, locale),
    path: extension.path,
  });
}

export default async function BundledExtensionPage({ params }: PageProps) {
  const { locale: localeSegment, name } = await params;
  const locale = siteLocale(localeSegment);
  const extension = localizedBundle(findExtension(name), locale);
  const walkthroughs = new Map<string, string>();
  for (const loop of extension.loops) {
    const url = docsFor(locale).getPage(["examples", `${loop.name}-loop`])?.url;
    if (url) walkthroughs.set(loop.name, url);
  }
  return (
    <>
      <MarketplaceEntryJsonLd
        locale={locale}
        kind="bundled"
        path={extension.path}
        name={extension.displayName}
        description={bundledExtensionDescription(extension.description, locale)}
        version={extension.version}
        repositoryUrl={extension.repositoryUrl}
        license="MIT"
        imageUrl={sitePath(`/og${extension.path}/image.png`, locale)}
      />
      <BundledDetail locale={locale} extension={extension} walkthroughs={walkthroughs} />
    </>
  );
}
