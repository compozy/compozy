import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import { localizedEntry } from "@/lib/marketplace-locales";
import { siteLocale } from "@/lib/site-route";
import type { Metadata } from "next";
import { notFound } from "next/navigation";

import { EntryDetail } from "@/components/marketplace/entry-detail";
import { PluginDetail } from "@/components/marketplace/plugin-detail";
import { extensionEntries, findEntry, marketplaceEntryPath } from "@/lib/marketplace-catalog";
import {
  findPlugin,
  marketplacePluginPath,
  marketplacePlugins,
  pluginTitleName,
} from "@/lib/marketplace-plugins";
import { pluginSearchDescription } from "@/lib/marketplace-copy";
import { createPageMetadata } from "@/lib/site-config";

interface PageProps {
  params: Promise<{ locale?: string; entryId: string }>;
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
  const locale = siteLocale((await props.params).locale);
  const found = lookup((await props.params).entryId, locale);
  return found.kind === "extension"
    ? createPageMetadata({
        locale,
        title: m.site_meta_marketplace_entry({ name: found.entry.name }, { locale }),
        description: found.entry.description,
        path: marketplaceEntryPath(found.entry),
      })
    : createPageMetadata({
        locale,
        title: m.site_meta_marketplace_entry(
          { name: pluginTitleName(found.entry.plugin) },
          { locale }
        ),
        description: pluginSearchDescription(found.entry.plugin, locale),
        path: marketplacePluginPath(found.entry),
      });
}

export default async function MarketplaceEntryPage(props: PageProps) {
  const locale = siteLocale((await props.params).locale);
  const found = lookup((await props.params).entryId, locale);
  return found.kind === "extension" ? (
    <EntryDetail locale={locale} entry={found.entry} />
  ) : (
    <PluginDetail locale={locale} entry={found.entry} />
  );
}
