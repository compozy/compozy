import type { Locale } from "@compozy/i18n";
import * as market from "@compozy/i18n/messages/site_marketplace";
import * as m from "@compozy/i18n/messages/site_meta";
import { categoryLabel, type MarketplaceCategoryId } from "./marketplace-cards";
import { marketplacePlugins, pluginDisplayName, resolveCategory } from "./marketplace-plugins";
import type { SnapshotPlugin } from "./marketplace-plugins-schema";
import { SHORTEST_DESCRIPTION } from "./search-description";

const OPTIMAL_DESCRIPTION = 160;
const TRAILING_CONNECTORS = /(?:\s+(?:and|or|with|for|the|to|of|in|a|an|e|de|da|do|com|para))+$/i;

function normalizeText(value: string): string {
  return value.replace(/\s+/g, " ").trim();
}

function collectDuplicatedPluginDescriptions(): Set<string> {
  const counts = new Map<string, number>();
  for (const item of marketplacePlugins) {
    const text = normalizeText(item.plugin.description ?? "");
    if (!text) continue;
    counts.set(text, (counts.get(text) ?? 0) + 1);
  }
  const duplicates = new Set<string>();
  for (const [text, count] of counts) {
    if (count > 1) duplicates.add(text);
  }
  return duplicates;
}

const duplicatedPluginDescriptions = collectDuplicatedPluginDescriptions();

function hasBalancedParens(text: string): boolean {
  let depth = 0;
  for (const char of text) {
    if (char === "(") depth += 1;
    else if (char === ")") {
      if (depth === 0) return false;
      depth -= 1;
    }
  }
  return depth === 0;
}

/** Trims long copy at a sentence, clause, or clean word boundary so snippets avoid dangling words or unclosed parens. */
function trimDescription(text: string, limit = OPTIMAL_DESCRIPTION): string {
  const line = normalizeText(text);
  if (line.length <= limit) return line;
  const sentences = Array.from(
    line.matchAll(/[.!?](?=\s+\p{Lu}|\s*$)/gu),
    match => match.index + 1
  );
  const sentenceEnd = sentences.findLast(index => index <= limit) ?? 0;
  if (sentenceEnd >= SHORTEST_DESCRIPTION) return line.slice(0, sentenceEnd);
  const clauses = Array.from(line.matchAll(/[,;:](?=\s)/g), match => match.index);
  const clauseEnd =
    clauses.findLast(index => index <= limit - 1 && hasBalancedParens(line.slice(0, index))) ?? 0;
  if (clauseEnd >= 70) return `${line.slice(0, clauseEnd)}.`;
  let words = line
    .slice(0, limit - 1)
    .replace(/[\s,;:(–—-]+\S*$/, "")
    .replace(TRAILING_CONNECTORS, "")
    .replace(/[,;:\s–—-]+$/, "");
  if (!hasBalancedParens(words)) {
    const open = words.lastIndexOf("(");
    if (open >= SHORTEST_DESCRIPTION) {
      const beforeParen = words
        .slice(0, open)
        .replace(TRAILING_CONNECTORS, "")
        .replace(/[,;:\s–—-]+$/, "");
      if (beforeParen.length >= SHORTEST_DESCRIPTION) return `${beforeParen}.`;
    }
  }
  words = words.replace(/[,;:\s–—-]+$/, "");
  return `${words}…`;
}

export function marketplaceDescription(locale: Locale) {
  return m.site_meta_marketplace({}, { locale });
}

export function categoryPageTitle(category: MarketplaceCategoryId, locale: Locale): string {
  return market.site_marketplace_category_title(
    { category: categoryLabel(category, locale) },
    { locale }
  );
}

export function categoryPageDescription(
  category: MarketplaceCategoryId,
  count: number,
  locale: Locale
): string {
  return market.site_marketplace_category_description(
    {
      category: categoryLabel(category, locale),
      count: count.toLocaleString(locale),
    },
    { locale }
  );
}

/**
 * Produces a unique, well-sized meta description for a preset-marketplace plugin:
 * disambiguates duplicate upstream blurbs, enriches short blurbs with category and source context,
 * and trims long blurbs on clean boundaries.
 */
export function pluginSearchDescription(plugin: SnapshotPlugin, locale: Locale): string {
  const own = normalizeText(plugin.description ?? "");
  const name = pluginDisplayName(plugin);
  const category = resolveCategory(plugin.compozy_category, plugin.category);
  const categoryName = categoryLabel(category, locale);

  if (!own) return m.site_meta_marketplace_plugin({ name }, { locale });

  if (duplicatedPluginDescriptions.has(own)) {
    const prefix = `${name} (${plugin.source}): `;
    return trimDescription(`${prefix}${own}`, OPTIMAL_DESCRIPTION);
  }

  if (own.length < SHORTEST_DESCRIPTION) {
    const cleanOwn = own.replace(/[.!?]+$/, "");
    const note = market.site_marketplace_plugin_source_note(
      { source: plugin.source, category: categoryName },
      { locale }
    );
    const enriched = `${cleanOwn}. ${note}`;
    if (enriched.length >= SHORTEST_DESCRIPTION && enriched.length <= OPTIMAL_DESCRIPTION) {
      return enriched;
    }
    return trimDescription(
      `${cleanOwn}. ${m.site_meta_marketplace_plugin({ name }, { locale })}`,
      OPTIMAL_DESCRIPTION
    );
  }

  return trimDescription(own, OPTIMAL_DESCRIPTION);
}

export function bundledExtensionDescription(description: string, locale: Locale = "en"): string {
  const combined = m.site_meta_bundled({ description }, { locale });
  if (combined.length <= OPTIMAL_DESCRIPTION) return combined;
  return trimDescription(description, OPTIMAL_DESCRIPTION);
}
