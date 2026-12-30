/**
 * The marketplace page's view model, derived from the catalog loaders (server only: it reads the
 * plugin snapshot; client components import the plain helpers from `lib/marketplace-cards`): one card shape for curated
 * extensions and preset-marketplace plugins, the daemon's fixed category order, featured, and the
 * flat search the page runs on the client.
 */
import type { Locale } from "@compozy/i18n";
import { localizedEntry } from "./marketplace-locales";
import {
  extensionEntries,
  marketplaceEntryPath,
  type ExtensionEntry,
} from "@/lib/marketplace-catalog";
import { inCategory, sortCards, type MarketplaceCard } from "@/lib/marketplace-cards";
import {
  CATALOG_SOURCE,
  marketplacePluginPath,
  marketplacePlugins,
  pluginDisplayName,
  pluginSnapshot,
  type MarketplacePlugin,
} from "@/lib/marketplace-plugins";

export { CATALOG_SOURCE };
export * from "@/lib/marketplace-cards";

export function toCard(entry: ExtensionEntry): MarketplaceCard {
  return {
    id: entry.entry_id,
    kind: "extension",
    name: entry.name,
    author: entry.author?.trim() || null,
    category: entry["x-compozy"]?.category ?? "more",
    description: entry.description,
    icon: entry.icon?.trim() || null,
    bleed: pluginSnapshot.extension_icons[entry.entry_id]?.bleed === true,
    light: pluginSnapshot.extension_icons[entry.entry_id]?.light === true,
    featured: entry["x-compozy"]?.featured === true,
    href: marketplaceEntryPath(entry),
  };
}

export function pluginCard({ id, category, plugin }: MarketplacePlugin): MarketplaceCard {
  return {
    id,
    kind: "plugin",
    name: pluginDisplayName(plugin),
    author: plugin.author?.trim() || null,
    category,
    description: plugin.description?.trim() ?? "",
    icon: plugin.icon ?? null,
    bleed: plugin.bleed === true,
    light: plugin.light === true,
    featured: plugin.featured === true,
    href: marketplacePluginPath({ id }),
  };
}

export const marketplaceCards: MarketplaceCard[] = sortCards([
  ...extensionEntries.map(toCard),
  ...marketplacePlugins.map(pluginCard),
]);

// Reuse every third-party plugin card across locales.
const localizedCards = new Map<Locale, MarketplaceCard[]>([["en", marketplaceCards]]);

export function marketplaceCardsFor(locale: Locale) {
  const cached = localizedCards.get(locale);
  if (cached) return cached;
  const translated = new Map(
    extensionEntries.map(entry => [entry.entry_id, toCard(localizedEntry(entry, locale))])
  );
  const cards = marketplaceCards.map(card =>
    card.kind === "extension" ? (translated.get(card.id) ?? card) : card
  );
  localizedCards.set(locale, cards);
  return cards;
}

/**
 * Deterministic circular neighbors in the entry's category so every detail page links to distinct
 * peers and no catalog entry becomes an internal-link orphan.
 */
export function relatedCards(
  card: Pick<MarketplaceCard, "id" | "category">,
  limit = 6,
  locale: Locale = "en"
): MarketplaceCard[] {
  const peers = inCategory(marketplaceCardsFor(locale), card.category);
  if (peers.length <= 1 || limit <= 0) return [];
  const index = peers.findIndex(item => item.id === card.id);
  if (index === -1) return peers.slice(0, limit);
  const count = Math.min(limit, peers.length - 1);
  const related: MarketplaceCard[] = [];
  for (let offset = 1; offset <= count; offset += 1) {
    const neighbor = peers[(index + offset) % peers.length];
    if (neighbor) related.push(neighbor);
  }
  return related;
}
