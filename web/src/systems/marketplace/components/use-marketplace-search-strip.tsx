import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";

import { isImeKey, ListingToolbar, PillGroup } from "@compozy/ui";

import { useDebouncedInput } from "@/hooks/use-debounced-input";
import { useListingSearchShortcut } from "@/hooks/use-listing-search-shortcut";

import type { MarketplaceKind } from "../lib/marketplace-search";

const kindItemsForLocale = (locale = getLocale()) =>
  [
    {
      value: "plugins",
      label: m.marketplace_plugins({}, { locale }),
      testId: "marketplace-kind-plugins",
    },
    { value: "mcps", label: m.marketplace_mcps({}, { locale }), testId: "marketplace-kind-mcps" },
  ] as const;

interface MarketplaceSearchStripOptions {
  query: string;
  to: "/marketplace" | "/marketplace/installed";
  placeholder: string;
  label: string;
  testId: string;
  /** Browse only: the Plugins | MCPs toggle after the search; `?q=` survives a switch. */
  kind?: MarketplaceKind;
  /** Category page: the search commits to `/marketplace/categories/$category` instead of `to`. */
  category?: string;
}

/**
 * The strip is search, then the optional kind toggle: `/` focuses, `Esc` clears, and the committed
 * draft lands in `?q=` on the owning route so the API (Browse plugins), the MCP server list
 * (Browse MCPs), or the complete inventory (Installed) does the filtering.
 */
function useMarketplaceSearchStrip({
  query,
  to,
  placeholder,
  label,
  testId,
  kind,
  category,
}: MarketplaceSearchStripOptions) {
  const locale = useLocale();

  const navigate = useNavigate();
  const searchInputRef = useListingSearchShortcut();
  const draft = useDebouncedInput({
    externalValue: query,
    onCommit: value => {
      const q = value.trim() || undefined;
      if (category !== undefined) {
        void navigate({
          params: { category },
          replace: true,
          search: { q },
          to: "/marketplace/categories/$category",
        });
        return;
      }
      void navigate({ replace: true, search: { kind: kindParam(kind), q }, to });
    },
  });
  /** Carries the typed draft into the next kind and cancels its pending commit for the old one. */
  const switchKind = (next: MarketplaceKind) => {
    const q = draft.draftValue.trim();
    draft.reset(q);
    void navigate({ search: { kind: kindParam(next), q: q || undefined }, to });
  };
  const toolbar = (
    <ListingToolbar>
      <ListingToolbar.Leading>
        <ListingToolbar.Search
          aria-label={label}
          containerClassName="w-full max-w-md"
          data-testid={testId}
          onChange={draft.setDraftValue}
          onKeyDown={event => {
            if (event.key === "Escape" && draft.draftValue !== "" && !isImeKey(event)) {
              event.preventDefault();
              draft.clear();
            }
          }}
          placeholder={placeholder}
          ref={searchInputRef}
          value={draft.draftValue}
        />
        {kind ? (
          <PillGroup<MarketplaceKind>
            aria-label={m.marketplace_show({}, { locale })}
            data-testid="marketplace-kind"
            items={kindItemsForLocale(locale)}
            onChange={switchKind}
            size="sm"
            value={kind}
          />
        ) : null}
      </ListingToolbar.Leading>
    </ListingToolbar>
  );
  return { clear: draft.clear, navigate, switchKind, toolbar };
}

/** The URL value of a kind: Plugins is the default and is never written. */
function kindParam(kind: MarketplaceKind | undefined) {
  return kind === "mcps" ? ("mcps" as const) : undefined;
}

export { useMarketplaceSearchStrip };
export type { MarketplaceSearchStripOptions };
