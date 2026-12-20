import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { ChevronRight } from "@compozy/ui/icons";

import { StatusDot } from "@compozy/ui";

import type { InstalledExtensionView } from "@/systems/extensions";

import { installedExtensionKey, installedLogoEntry } from "../lib/marketplace-installed-view";
import { MarketplaceEntryLogo } from "./marketplace-entry-logo";

const SHELF_LOGO_LIMIT = 6;

interface MarketplaceInstalledShelfProps {
  items: readonly InstalledExtensionView[];
  updates: number;
  query?: string;
}

/**
 * A wrapping line at the top of Browse: up to six installed logos stacked, the count, and the
 * pending updates. The whole line is the one door to the Installed view; at zero it is absent.
 */
function MarketplaceInstalledShelf({ items, updates, query }: MarketplaceInstalledShelfProps) {
  const locale = useLocale();

  if (items.length === 0) return null;
  const visible = items.slice(0, SHELF_LOGO_LIMIT);
  const overflow = items.length - visible.length;
  const updatesLabel =
    updates === 1
      ? m.marketplace_updates_update_available({ updates }, { locale })
      : m.marketplace_updates_updates_available({ updates }, { locale });
  return (
    <Link
      aria-label={m.marketplace_count_installed_value_open_installed(
        {
          count: items.length.toLocaleString(locale),
          value: updates > 0 ? `, ${updatesLabel}` : "",
        },
        { locale }
      )}
      className="-mx-1 @container/shelf flex min-h-10 flex-wrap items-center gap-x-2.5 gap-y-1.5 py-1 rounded-md px-1 text-fg transition-colors duration-fast hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none"
      data-testid="marketplace-installed-shelf"
      search={{ q: query || undefined }}
      to="/marketplace/installed"
    >
      <span aria-hidden="true" className="flex shrink-0 items-center">
        {visible.map(item => (
          <MarketplaceEntryLogo
            className="ring-2 ring-canvas not-first:-ms-1.5"
            entry={installedLogoEntry(item)}
            key={installedExtensionKey(item)}
            size="sm"
          />
        ))}
        {overflow > 0 ? (
          <span className="-ms-1.5 grid size-(--size-catalog-logo) shrink-0 place-items-center rounded-sm bg-surface-2 font-mono text-mono-id font-semibold text-subtle ring-2 ring-canvas">
            +{overflow}
          </span>
        ) : null}
      </span>
      <span className="inline-flex items-center gap-1.5 text-small-body font-medium whitespace-nowrap">
        <span
          className="font-mono text-mono-id font-semibold text-fg tabular-nums"
          data-testid="marketplace-installed-shelf-count"
        >
          {items.length.toLocaleString(locale)}
        </span>
        {items.length === 1
          ? m.marketplace_installed_one({}, { locale })
          : m.marketplace_installed({}, { locale })}
        <ChevronRight aria-hidden="true" className="size-3.5 text-subtle rtl:rotate-180" />
      </span>
      {updates > 0 ? (
        <>
          <span
            aria-hidden="true"
            className="size-0.5 shrink-0 rounded-full bg-faint @max-md/shelf:hidden"
          />
          <span
            className="inline-flex items-center gap-1.5 text-eyebrow font-medium @max-md/shelf:basis-full text-fg"
            data-testid="marketplace-installed-shelf-updates"
          >
            <StatusDot aria-hidden="true" size="sm" tone="faint" />
            {updatesLabel}
          </span>
        </>
      ) : null}
    </Link>
  );
}

export { MarketplaceInstalledShelf };
export type { MarketplaceInstalledShelfProps };
