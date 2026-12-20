import { getLocale } from "@compozy/i18n";
import * as native from "@compozy/i18n/messages/extension_native";
import * as m from "@compozy/i18n/messages/marketplace";
import type { ExtensionEntry, InstalledExtensionView } from "@/systems/extensions";

import type { MarketplaceCatalogListing } from "../types";

export const COMPOZY_CATALOG_SOURCE = "compozy-catalog";

/**
 * Plain names for the preset sources CompozyOS ships; any other source reads as its own name.
 * The daemon reports source ids only, so the preset wording lives here beside the catalog id.
 */
const sourceLabelsForLocale = (locale = getLocale()): Readonly<Record<string, string>> => ({
  [COMPOZY_CATALOG_SOURCE]: m.marketplace_compozyos_catalog({}, { locale }),
  "compozy-plugins": m.marketplace_compozyos_plugins({}, { locale }),
  "claude-plugins-official": m.marketplace_claude_plugins({}, { locale }),
});

/** "Claude plugins" for `claude-plugins-official`; a custom source keeps its registered name. */
export function marketplaceSourceLabel(source: string, locale = getLocale()): string {
  const name = source.trim();
  return Object.hasOwn(sourceLabelsForLocale(locale), name)
    ? sourceLabelsForLocale(locale)[name]!
    : name;
}

/** Stable origin key for a catalog row: `source_ref` when the daemon reports it, else the source name. */
export function marketplaceOriginKey(entry: {
  entry_id: string;
  source: string;
  source_ref?: string | null;
}): string {
  return `${entry.source_ref?.trim() || entry.source}:${entry.entry_id}`;
}

/** Pending/flash identity of an installed row: the local installed name plus its profile axis. */
export function installedExtensionKey(item: InstalledExtensionView): string {
  return `installed:${item.extension.profile}:${item.extension.name}`;
}

/** Logo identity for an installed row: the joined listing, else the origin entry id, else the name. */
export function installedLogoEntry(item: InstalledExtensionView): {
  entry_id: string;
  name: string;
  icon?: string | null;
  install_slug?: string | null;
} {
  if (item.listing) return item.listing;
  return {
    entry_id: item.extension.origin?.entry_id ?? item.extension.name,
    name: item.extension.name,
  };
}

/** The row title: the catalog display name when joined, else the local installed name. */
export function installedDisplayName(item: InstalledExtensionView): string {
  return item.listing?.name ?? item.extension.name;
}

/** Catalog listings and local installations can share a name with a bundled extension. */
export function installedDescription(
  { extension, listing }: InstalledExtensionView,
  locale = getLocale()
) {
  if (listing?.description != null) return listing.description;
  const { description } = extension;
  if (!description || extension.source !== "bundled" || extension.dev || extension.workspace_id) {
    return description;
  }
  switch (extension.name) {
    case "forge-github":
      return native.extension_native_forge_github_description({}, { locale });
    case "open-design":
      return native.extension_native_open_design_description({}, { locale });
    case "spec-cycle":
      return native.extension_native_spec_cycle_description({}, { locale });
    case "swarm":
      return native.extension_native_swarm_description({}, { locale });
    default:
      return description;
  }
}

/** Marketplace origin word for rows that came from a source other than the CompozyOS catalog. */
export function installedOriginWord(item: InstalledExtensionView): string | null {
  const source = item.extension.origin?.source?.trim();
  return source && source !== COMPOZY_CATALOG_SOURCE ? source : null;
}

/** Scope word only when the instance is not global. */
export function installedScopeWord(extension: ExtensionEntry, locale = getLocale()): string | null {
  if (extension.workspace_id?.trim()) return m.marketplace_this_project({}, { locale });
  const profile = extension.installation_profile?.trim();
  if (profile) return m.marketplace_profile_profile({ profile }, { locale });
  const hasProfileServer = extension.placements?.some(
    placement =>
      placement.kind === "mcp_server" &&
      !placement.dormant &&
      placement.profile === extension.profile
  );
  return hasProfileServer
    ? m.marketplace_profile_profile({ profile: extension.profile }, { locale })
    : null;
}

const contentNounsForLocale = (
  locale = getLocale()
): ReadonlyArray<[key: keyof ExtensionEntry["contents"], singular: string, plural: string]> => [
  [
    "mcp_servers",
    m.marketplace_mcp_server({}, { locale }),
    m.marketplace_mcp_servers({}, { locale }),
  ],
  ["skills", "skill", "skills"],
  ["agents", m.marketplace_agent({}, { locale }), m.marketplace_agents({}, { locale })],
  ["loops", m.marketplace_loop({}, { locale }), m.marketplace_loops({}, { locale })],
  ["hooks", "hook", "hooks"],
];

/** "1 MCP server · 2 skills" from the inventory summary; zero of a thing renders nothing. */
export function formatExtensionContents(
  contents: ExtensionEntry["contents"] | undefined,
  locale = getLocale()
): string {
  if (!contents) return "";
  return contentNounsForLocale(locale)
    .flatMap(([key, singular, plural]) => {
      const count = contents[key] ?? 0;
      return count > 0
        ? [`${count.toLocaleString(locale)} ${count === 1 ? singular : plural}`]
        : [];
    })
    .join(" · ");
}

/** Catalog detail search that keeps the installed identity of a row. */
export function installedDetailSearch(item: InstalledExtensionView): {
  installed_name: string;
  scope: "user" | "workspace";
  profile: string;
  workspace_id?: string;
  source?: string;
} {
  const source = item.listing?.source ?? item.extension.origin?.source;
  return {
    installed_name: item.extension.name,
    profile: item.extension.profile,
    scope: item.extension.workspace_id ? "workspace" : "user",
    ...(item.extension.workspace_id ? { workspace_id: item.extension.workspace_id } : {}),
    ...(source ? { source } : {}),
  };
}

/** Detail search for a catalog row: the source name, and the installed name once joined. */
export function catalogDetailSearch(entry: MarketplaceCatalogListing): {
  source: string;
  installed_name?: string;
} {
  return {
    source: entry.source,
    ...(entry.installed && entry.installed_name ? { installed_name: entry.installed_name } : {}),
  };
}

/** The entry id the detail route resolves for an installed row. */
export function installedEntryId(item: InstalledExtensionView): string {
  return item.listing?.entry_id ?? item.extension.origin?.entry_id ?? item.extension.name;
}

/** Translate the daemon taxonomy by ID. Keep labels for new IDs and custom sources. */
export function categoryLabel(
  id: string | null | undefined,
  fallback: string,
  locale = getLocale()
): string {
  if (locale === "en") return fallback;
  switch (id) {
    case "productivity":
      return m.marketplace_productivity({}, { locale });
    case "communication":
      return m.marketplace_communication({}, { locale });
    case "design":
      return m.marketplace_design({}, { locale });
    case "development":
      return m.marketplace_development({}, { locale });
    case "data":
      return m.marketplace_data_analytics({}, { locale });
    case "cloud":
      return m.marketplace_cloud_infrastructure({}, { locale });
    case "finance":
      return m.marketplace_finance_payments({}, { locale });
    case "sales-marketing":
      return m.marketplace_sales_marketing({}, { locale });
    case "research":
      return m.marketplace_research_learning({}, { locale });
    case "security":
      return m.marketplace_security({}, { locale });
    case "ai-agents":
      return m.marketplace_ai_agents({}, { locale });
    case "more":
      return m.marketplace_more({}, { locale });
    case "featured":
      return m.marketplace_featured({}, { locale });
    default:
      return fallback;
  }
}
