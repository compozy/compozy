import * as m from "@compozy/i18n/messages/site_marketplace";
import type { Locale } from "@compozy/i18n";
/**
 * The marketplace card shape and the pure helpers over it. This module holds no catalog data, so
 * client components can import it without pulling the plugin snapshot into their bundle.
 */
export const MARKETPLACE_CATEGORY_IDS = [
  "productivity",
  "communication",
  "design",
  "development",
  "data",
  "cloud",
  "finance",
  "sales-marketing",
  "research",
  "security",
  "ai-agents",
  "more",
] as const;

export type MarketplaceCategoryId = (typeof MARKETPLACE_CATEGORY_IDS)[number];

export function isCategoryId(value: string | null | undefined): value is MarketplaceCategoryId {
  return MARKETPLACE_CATEGORY_IDS.some(id => id === value);
}

const categoryLabels = (locale: Locale): Record<MarketplaceCategoryId, string> => ({
  productivity: m.site_marketplace_productivity({}, { locale }),
  communication: m.site_marketplace_communication({}, { locale }),
  design: "Design",
  development: m.site_marketplace_development({}, { locale }),
  data: m.site_marketplace_data({}, { locale }),
  cloud: m.site_marketplace_cloud({}, { locale }),
  finance: m.site_marketplace_finance({}, { locale }),
  "sales-marketing": m.site_marketplace_sales({}, { locale }),
  research: m.site_marketplace_research({}, { locale }),
  security: m.site_marketplace_security({}, { locale }),
  "ai-agents": m.site_marketplace_ai({}, { locale }),
  more: m.site_marketplace_more({}, { locale }),
});
const labels = { en: categoryLabels("en"), "pt-BR": categoryLabels("pt-BR") };

/** One step in a Marketplace breadcrumb trail; omit `href` on the current page. */
export interface MarketplaceBreadcrumbItem {
  label: string;
  href?: string;
}

export function marketplaceCategoryPath(id: MarketplaceCategoryId): string {
  return `/marketplace/categories/${id}`;
}

/** Plain data, safe to pass from the server pages into the client browser. */
export interface MarketplaceCard {
  id: string;
  kind: "extension" | "plugin";
  name: string;
  author: string | null;
  category: MarketplaceCategoryId;
  description: string;
  icon: string | null;
  /** Logo tile hints: the logo fills the tile, or needs the light tile. */
  bleed: boolean;
  light: boolean;
  featured: boolean;
  href: string;
}

const NAME_COLLATOR = new Intl.Collator("en", { sensitivity: "base" });

/**
 * Featured first, then entries with an icon, so monograms never push logos out of a section's
 * visible cards; inside each group the daemon's `sortCategoryCandidates` order (shown name, then id).
 */
export function sortCards(cards: readonly MarketplaceCard[]): MarketplaceCard[] {
  return cards.toSorted(
    (a, b) =>
      Number(b.featured) - Number(a.featured) ||
      Number(Boolean(b.icon)) - Number(Boolean(a.icon)) ||
      NAME_COLLATOR.compare(a.name, b.name) ||
      (a.id < b.id ? -1 : a.id > b.id ? 1 : 0)
  );
}

export function categoryLabel(id: string, locale: Locale = "en"): string {
  return labels[locale][isCategoryId(id) ? id : "more"];
}

export function inCategory(cards: readonly MarketplaceCard[], id: string): MarketplaceCard[] {
  return cards.filter(card => card.category === id);
}

/** Categories in the daemon's order, with their counts; empty ones are left out. */
export function categoriesWithEntries(
  cards: readonly MarketplaceCard[],
  locale: Locale = "en"
): Array<{ id: MarketplaceCategoryId; label: string; count: number }> {
  const categories: Array<{ id: MarketplaceCategoryId; label: string; count: number }> = [];
  for (const id of MARKETPLACE_CATEGORY_IDS) {
    const count = inCategory(cards, id).length;
    if (count > 0) categories.push({ id, label: categoryLabel(id, locale), count });
  }
  return categories;
}

/** Feed descriptions run long; a card only needs the first sentence. */
export function firstSentence(text: string): string {
  const match = /^.+?[.!?](?=\s|$)/.exec(text);
  return match ? match[0] : text;
}

export function matchesCard(card: MarketplaceCard, needle: string): boolean {
  return `${card.name} ${card.author ?? ""} ${card.description} ${card.id}`
    .toLowerCase()
    .includes(needle);
}

export function tierLabel(tier: string, locale: Locale = "en"): string {
  if (tier === "official") return m.site_marketplace_official({}, { locale });
  if (tier === "community") return m.site_marketplace_community({}, { locale });
  if (tier === "unverified") return m.site_marketplace_verified({}, { locale });
  return tier.slice(0, 1).toUpperCase() + tier.slice(1);
}

export function hostnameOf(url: string): string {
  try {
    return new URL(url).hostname.replace(/^www\./, "");
  } catch {
    return url;
  }
}
