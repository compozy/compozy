import { getLocale } from "@compozy/i18n";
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
export function marketplaceSourceOrigin(source: MarketplaceSource): MarketplaceSourceOrigin {
  const value = source.source.trim();
  if (source.kind === "feed") return { kind: "feed", label: m.settings_forms_feed(), value };
  if (value.startsWith("file://")) {
    return {
      kind: "folder",
      label: m.settings_forms_folder(),
      value: value.slice("file://".length),
    };
  }
  if (value.startsWith("/") || value.startsWith("~")) {
    return { kind: "folder", label: m.settings_forms_folder(), value };
  }
  return { kind: "repository", label: m.settings_forms_repository(), value };
}

export function marketplaceSourceNoun(origin: MarketplaceSourceOrigin) {
  if (origin.kind === "folder") return m.settings_forms_folder_noun();
  if (origin.kind === "repository") return m.settings_forms_repository_noun();
  return "feed";
}

export function marketplaceSourceTestId(name: string): string {
  return `settings-page-marketplace-source-${name}`;
}

/** "6 plugins" for a marketplace, "20 extensions" for the feed. */
export function marketplaceSourceCountLabel(source: MarketplaceSource): string {
  const count = source.plugins.toLocaleString(getLocale());
  if (source.kind === "feed")
    return source.plugins === 1
      ? m.settings_forms_extension_one()
      : m.settings_forms_extension_many({ count });
  return source.plugins === 1
    ? m.settings_forms_plugins_one()
    : m.settings_forms_plugins_many({ count });
}

/** "6 listed · 6 can be installed" — m < n only when the daemon dropped a plugin at decode. */
export function marketplaceSourcePluginsLine(source: MarketplaceSource): string {
  return m.settings_forms_plugins_listed_installable_can_be_installed({
    plugins: source.plugins,
    installable: source.installable,
  });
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
  origin: MarketplaceSourceOrigin
): string {
  const noun = marketplaceSourceNoun(origin);
  return source.error_class === "source_unreachable"
    ? m.settings_forms_the_noun_is_not_reachable_right_now({ noun })
    : m.settings_forms_compozyos_could_not_refresh_this_noun({ noun });
}

export function marketplaceSourceReason(source: MarketplaceSource): string | null {
  const parts = [source.error_class?.trim(), source.error?.trim()].filter((part): part is string =>
    Boolean(part)
  );
  return parts.length > 0 ? parts.join(" · ") : null;
}
