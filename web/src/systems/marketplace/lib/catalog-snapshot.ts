import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { browseMarketplace } from "../adapters/marketplace-api";
import { isMarketplaceCursorStale, MarketplaceApiError } from "../adapters/marketplace-api-error";
import type { MarketplaceCatalogOptions, MarketplaceCatalogResponse } from "../types";

/** Publish a complete revision atomically so counts and sections never include partial pages. */
export async function readMarketplaceSnapshot(
  options: MarketplaceCatalogOptions,
  signal: AbortSignal
) {
  for (let restarts = 0; ; restarts++) {
    const pages: MarketplaceCatalogResponse[] = [];
    const cursors = new Set<string>();
    let cursor: string | undefined;
    try {
      do {
        signal.throwIfAborted();
        const page = await browseMarketplace({ ...options, cursor }, signal);
        if (pages.length > 0 && page.revision !== pages[0]?.revision) {
          throw new MarketplaceApiError(
            m.marketplace_the_catalog_changed_while_loading({}, { locale: getLocale() }),
            409,
            "marketplace_cursor_stale",
            true
          );
        }
        pages.push(page);
        cursor = page.next_cursor || undefined;
        if (cursor && cursors.has(cursor)) {
          throw new MarketplaceApiError(
            m.marketplace_the_catalog_returned_a_repeated_page_cursor({}, { locale: getLocale() }),
            400
          );
        }
        if (cursor) cursors.add(cursor);
      } while (cursor);
      return { pages };
    } catch (error) {
      if (!isMarketplaceCursorStale(error) || restarts >= 3 || signal.aborted) throw error;
    }
  }
}
