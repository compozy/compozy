import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { EntryDetail } from "@/components/marketplace/entry-detail";
import { PluginDetail } from "@/components/marketplace/plugin-detail";
import { MarketplaceEntryJsonLd } from "@/components/seo/structured-data";
import { categoryLabel } from "@/lib/marketplace-cards";
import { extensionEntries, findEntry, marketplaceEntryPath } from "@/lib/marketplace-catalog";
import { pluginSearchDescription } from "@/lib/marketplace-copy";
import { localizedEntry } from "@/lib/marketplace-locales";
import {
  findPlugin,
  marketplacePluginPath,
  marketplacePlugins,
  pluginDisplayName,
  pluginTitleName,
} from "@/lib/marketplace-plugins";
import { createPageMetadata } from "@/lib/site-config";
import { sitePath } from "@/lib/site-locale";
import { siteLocale } from "@/lib/site-route";

interface PageProps {
  params: Promise<{ locale?: string; entryId: string }>;
}

const HTTP_URL_PATTERN = /^https?:\/\//;

function optionalHttpUrl(value: string | undefined): string | undefined {
  return value && HTTP_URL_PATTERN.test(value) ? value : undefined;
}

export function generateStaticParams(
  { params }: { params: { locale: string } } = { params: { locale: "en" } }
) {
  // Cache long-tail catalog pages on demand instead of duplicating their full prerender cost.
  if (siteLocale(params.locale) !== "en")
    return extensionEntries.map(entry => ({ entryId: entry.entry_id }));
  return [
    ...extensionEntries.map(entry => ({ entryId: entry.entry_id })),
    ...marketplacePlugins.map(entry => ({ entryId: entry.id })),
  ];
}

/** Next hands the segment back percent-encoded when it holds a reserved character. */
function lookup(entryId: string, locale: Locale) {
  let id: string;
  try {
    id = decodeURIComponent(entryId);
  } catch {
    // A malformed escape (`/marketplace/100%`) names no entry.
    notFound();
  }
  const entry = findEntry(id);
  if (entry) return { kind: "extension" as const, entry: localizedEntry(entry, locale) };
  const plugin = findPlugin(id);
  if (plugin) return { kind: "plugin" as const, entry: plugin };
  notFound();
}

export async function generateMetadata(props: PageProps): Promise<Metadata> {
  const { locale: localeSegment, entryId } = await props.params;
  const locale = siteLocale(localeSegment);
  const found = lookup(entryId, locale);
  if (found.kind === "extension") {
    return createPageMetadata({
      locale,
      title: m.site_meta_marketplace_entry({ name: found.entry.name }, { locale }),
      description: found.entry.description,
      path: marketplaceEntryPath(found.entry),
    });
  }
  return createPageMetadata({
    locale,
    title: m.site_meta_marketplace_entry({ name: pluginTitleName(found.entry.plugin) }, { locale }),
    description: pluginSearchDescription(found.entry.plugin, locale),
    path: marketplacePluginPath(found.entry),
    locales: ["en"],
    robots: locale === "en" ? undefined : { index: false, follow: true },
  });
}

export default async function MarketplaceEntryPage(props: PageProps) {
  const { locale: localeSegment, entryId } = await props.params;
  const locale = siteLocale(localeSegment);
  const found = lookup(entryId, locale);

  if (found.kind === "extension") {
    const path = marketplaceEntryPath(found.entry);
    const categorySlug = found.entry["x-compozy"]?.category ?? "more";
    const imageUrl = found.entry.icon?.startsWith("https://")
      ? found.entry.icon
      : sitePath(`/og${path}/image.png`, locale);
    return (
      <>
        <MarketplaceEntryJsonLd
          locale={locale}
          kind="extension"
          path={path}
          name={found.entry.name}
          description={found.entry.description}
          version={found.entry.version}
          author={found.entry.author}
          category={{ slug: categorySlug, label: categoryLabel(categorySlug, locale) }}
          repositoryUrl={optionalHttpUrl(found.entry.repository)}
          imageUrl={imageUrl}
          datePublished={found.entry.published_at}
          dateModified={found.entry.updated_at}
        />
        <EntryDetail locale={locale} entry={found.entry} />
      </>
    );
  }

  const path = marketplacePluginPath(found.entry);
  const imageUrl = found.entry.plugin.icon ?? sitePath(`/og${path}/image.png`, locale);
  return (
    <>
      <MarketplaceEntryJsonLd
        locale={locale}
        kind="plugin"
        path={path}
        name={pluginDisplayName(found.entry.plugin)}
        description={pluginSearchDescription(found.entry.plugin, locale)}
        version={found.entry.plugin.version}
        author={found.entry.plugin.author}
        category={{
          slug: found.entry.category,
          label: categoryLabel(found.entry.category, locale),
        }}
        repositoryUrl={optionalHttpUrl(found.entry.plugin.repository)}
        homepageUrl={optionalHttpUrl(found.entry.plugin.homepage)}
        license={found.entry.plugin.license}
        imageUrl={imageUrl}
      />
      <PluginDetail locale={locale} entry={found.entry} />
    </>
  );
}
