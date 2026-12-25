import { getLocale, type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import type { MarketplaceSource } from "@/systems/marketplace";

export type MarketplaceSourceOriginKind = "feed" | "folder" | "repository";

export interface MarketplaceSourceOrigin {
  kind: MarketplaceSourceOriginKind;
  /** Row label: Feed · Folder · Repository. */
  label: string;
  /** The normalized origin, shown as the daemon stores it minus a `file://` scheme. */
  value: string;
}

/**
 * Every string here restates a field the daemon reported. The origin is the immutable normalized
 * `source`; only its scheme decides whether the row calls it a feed, a folder, or a repository.
 */
export function marketplaceSourceOrigin(
  source: MarketplaceSource,
  locale: Locale = getLocale()
): MarketplaceSourceOrigin {
  const value = source.source.trim();
  if (source.kind === "feed")
    return { kind: "feed", label: m.settings_forms_feed({}, { locale }), value };
  if (value.startsWith("file://")) {
    return {
      kind: "folder",
      label: m.settings_forms_folder({}, { locale }),
      value: value.slice("file://".length),
    };
  }
  if (value.startsWith("/") || value.startsWith("~")) {
    return { kind: "folder", label: m.settings_forms_folder({}, { locale }), value };
  }
  return { kind: "repository", label: m.settings_forms_repository({}, { locale }), value };
}

export function marketplaceSourceNoun(
  origin: MarketplaceSourceOrigin,
  locale: Locale = getLocale()
) {
  if (origin.kind === "folder") return m.settings_forms_folder_noun({}, { locale });
  if (origin.kind === "repository") return m.settings_forms_repository_noun({}, { locale });
  return "feed";
}

export function marketplaceSourceTestId(name: string): string {
  return `settings-page-marketplace-source-${name}`;
}

/** "6 plugins" for a marketplace, "20 extensions" for the feed. */
export function marketplaceSourceCountLabel(
  source: MarketplaceSource,
  locale: Locale = getLocale()
): string {
  const count = source.plugins.toLocaleString(getLocale());
  if (source.kind === "feed")
    return source.plugins === 1
      ? m.settings_forms_extension_one({}, { locale })
      : m.settings_forms_extension_many({ count }, { locale });
  return source.plugins === 1
    ? m.settings_forms_plugins_one({}, { locale })
    : m.settings_forms_plugins_many({ count }, { locale });
}

/** "6 listed · 6 can be installed" — m < n only when the daemon dropped a plugin at decode. */
export function marketplaceSourcePluginsLine(
  source: MarketplaceSource,
  locale: Locale = getLocale()
): string {
  return m.settings_forms_plugins_listed_installable_can_be_installed(
    {
      plugins: source.plugins,
      installable: source.installable,
    },
    { locale }
  );
}

/** The daemon has read this source at least once; counts are a measurement, not a zero. */
export function marketplaceSourceWasRead(source: MarketplaceSource): boolean {
  return typeof source.last_read_at === "string" && source.last_read_at !== "";
}

export function marketplaceSourceDegraded(source: MarketplaceSource): boolean {
  return source.state === "degraded";
}

/** Plain sentence first; the reason (error class · error) renders separately in micro mono. */
export function marketplaceSourceDegradedSentence(
  source: MarketplaceSource,
  origin: MarketplaceSourceOrigin,
  locale: Locale = getLocale()
): string {
  const noun = marketplaceSourceNoun(origin, locale);
  switch (source.error_class) {
    case "source_unreachable":
    case "host_unreachable":
      return m.settings_forms_the_noun_is_not_reachable_right_now({ noun }, { locale });
    case "repository_not_found":
      return m.settings_forms_source_repository_not_found({}, { locale });
    case "authentication_required":
      return m.settings_forms_source_authentication_required({}, { locale });
    case "ref_not_found":
      return m.settings_forms_source_ref_not_found({}, { locale });
    default:
      return m.settings_forms_compozyos_could_not_refresh_this_noun({ noun }, { locale });
  }
}

export function marketplaceSourceReason(source: MarketplaceSource): string | null {
  const parts = [source.error_class?.trim(), source.error?.trim()].filter((part): part is string =>
    Boolean(part)
  );
  return parts.length > 0 ? parts.join(" · ") : null;
}
