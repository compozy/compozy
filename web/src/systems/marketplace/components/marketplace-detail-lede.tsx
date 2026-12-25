import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { Fragment, type ReactNode } from "react";

import { Pill, Time } from "@compozy/ui";

import { ExtensionFormatBadge } from "@/systems/extensions";

import { COMPOZY_CATALOG_SOURCE, marketplaceSourceLabel } from "../lib/marketplace-installed-view";
import type { MarketplaceCatalogEntryResponse } from "../types";
import { MarketplaceEntryLogo } from "./marketplace-entry-logo";
import { marketplaceTierLabel } from "./marketplace-ui";

interface MarketplaceDetailLedeProps {
  data: MarketplaceCatalogEntryResponse;
}

/**
 * Page lede: the entry logo at its large rung, the name with the unverified and format tags, one
 * metadata line (author · source · tier · updated), and the one-sentence description. The version lives in
 * the About card. Window identity and the primary action stay
 * in the OS head.
 */
function MarketplaceDetailLede({ data }: MarketplaceDetailLedeProps) {
  const locale = useLocale();

  const entry = data.entry;
  const blocked = entry.trust?.decision === "blocked";
  const description = entry.description?.trim();
  const meta = ledeMeta(data, locale);

  return (
    <header
      className="mb-6 flex min-w-0 items-start gap-3.5 @max-sm/market-detail:flex-col border-b border-line pb-5"
      data-testid="marketplace-detail-lede"
    >
      <MarketplaceEntryLogo entry={entry} size="lg" />
      <div className="min-w-0 flex-1 @max-sm/market-detail:w-full">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <h1 className="wrap-anywhere text-detail-h1 font-medium tracking-detail-h1 text-fg">
            {entry.name}
          </h1>
          {entry.trust?.registry_tier === "unverified" ? (
            <Pill form="hollow" size="xs" tone="warning">
              {m.marketplace_unverified({}, { locale })}
            </Pill>
          ) : null}
          <ExtensionFormatBadge format={entry.format} />
        </div>
        {meta.length > 0 ? (
          <div className="mt-1.5 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 wrap-anywhere text-form-label text-subtle">
            {meta.map((item, index) => (
              <Fragment key={item.key}>
                {index > 0 ? (
                  <span aria-hidden="true" className="size-0.5 rounded-full bg-faint" />
                ) : null}
                {item.node}
              </Fragment>
            ))}
          </div>
        ) : null}
        {description ? (
          <p className="mt-2.5 max-w-prose wrap-anywhere text-small-body leading-relaxed text-muted-foreground">
            {description}
          </p>
        ) : null}
        {blocked ? (
          <p className="mt-2 text-form-hint text-destructive">
            {m.marketplace_blocked_by_extensions_policy({}, { locale })}
            <Link className="ms-1 underline underline-offset-3" to="/settings/extensions">
              {m.marketplace_settings_extensions({}, { locale })}
            </Link>
          </p>
        ) : null}
      </div>
    </header>
  );
}

interface LedeMetaItem {
  key: string;
  node: ReactNode;
}

function ledeMeta(data: MarketplaceCatalogEntryResponse, locale = getLocale()): LedeMetaItem[] {
  const entry = data.entry;
  const items: LedeMetaItem[] = [];
  if (entry.author) items.push({ key: "author", node: <span>{entry.author}</span> });
  // Source attribution stays visible now that Browse groups by category (US-013.AC-2).
  items.push({
    key: "source",
    node: (
      <span data-testid="marketplace-detail-source" title={entry.source}>
        {entry.source === COMPOZY_CATALOG_SOURCE
          ? m.marketplace_from_compozyos_catalog({}, { locale })
          : m.marketplace_from_source(
              { source: marketplaceSourceLabel(entry.source, locale) },
              { locale }
            )}
      </span>
    ),
  });
  items.push({ key: "tier", node: <span>{marketplaceTierLabel(entry.tier, locale)}</span> });
  if (entry.updated_at) {
    items.push({
      key: "updated",
      node: (
        <span>
          {m.marketplace_updated({}, { locale })} <Time iso={entry.updated_at} />
        </span>
      ),
    });
  }
  return items;
}

export { MarketplaceDetailLede };
export type { MarketplaceDetailLedeProps };
