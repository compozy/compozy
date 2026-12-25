import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";
import { pluginDisplayName } from "./marketplace-plugins";
import type { SnapshotPlugin } from "./marketplace-plugins-schema";
import { SHORTEST_DESCRIPTION } from "./search-description";

export function marketplaceDescription(locale: Locale) {
  return m.site_meta_marketplace({}, { locale });
}

/** Some publishers write two words. A second sentence tells a searcher what the page shows. */
export function pluginSearchDescription(plugin: SnapshotPlugin, locale: Locale): string {
  const own = plugin.description?.trim() ?? "";
  if (own.length >= SHORTEST_DESCRIPTION) return own;
  const about = m.site_meta_marketplace_plugin({ name: pluginDisplayName(plugin) }, { locale });
  return own ? `${own.replace(/[.!?]$/, "")}. ${about}` : about;
}

export function bundledExtensionDescription(description: string, locale: Locale = "en"): string {
  return m.site_meta_bundled({ description }, { locale });
}
