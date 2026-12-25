import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { ExtensionsApiError } from "@/systems/extensions";
import { MarketplaceApiError } from "../adapters/marketplace-api-error";
import type { MarketplaceCatalogListing } from "../types";

export function marketplaceEntrySlug(entry: MarketplaceCatalogListing): string {
  return entry.install_slug?.trim() || entry.entry_id;
}

/** Public marketplace versions can arrive as exact release tags with a v/V prefix. */
export function formatMarketplaceVersion(version: string | null | undefined): string | null {
  const trimmed = version?.trim();
  if (!trimmed) return null;
  return `v${trimmed.replace(/^[vV]+/, "")}`;
}

export function marketplaceErrorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message.trim() !== "" ? error.message : fallback;
}

export function marketplaceErrorCode(error: unknown): string | undefined {
  if (error instanceof MarketplaceApiError) return error.diagnosticCode;
  if (error instanceof ExtensionsApiError) return error.code;
  return undefined;
}

/** The dependencies a failed install already completed; they stay installed. */
export function marketplaceDependenciesInstalled(error: unknown): readonly string[] {
  return error instanceof MarketplaceApiError ? (error.dependenciesInstalled ?? []) : [];
}

interface MarketplaceTrustSubject {
  tier?: string;
  trust?: { checksum_verified: boolean; decision?: string } | null;
}

/** Plain-language tier word: the catalog's own tier, never the registry enum. */
export function marketplaceTierLabel(
  tier: string | null | undefined,
  locale = getLocale()
): string {
  return tier === "official"
    ? m.marketplace_official({}, { locale })
    : m.marketplace_community({}, { locale });
}

/**
 * One-sentence trust summary shared by the detail rail and the install summary. A catalog read has
 * no archive to hash, so its `checksum_verified` stays false: the daemon's `verified` decision is
 * what says that CompozyOS checked the listing.
 */
export function marketplaceTrustSentence(
  entry: MarketplaceTrustSubject,
  locale = getLocale()
): string {
  const verified = entry.trust?.checksum_verified || entry.trust?.decision === "verified";
  const checked = verified
    ? m.marketplace_checked_by_compozyos({}, { locale })
    : m.marketplace_not_verified({}, { locale });
  return `${marketplaceTierLabel(entry.tier, locale)} · ${checked}`;
}
