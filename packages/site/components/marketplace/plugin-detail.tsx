import * as m from "@compozy/i18n/messages/site_marketplace_detail";
import type { Locale } from "@compozy/i18n";
/** One preset-marketplace plugin on the entry detail layout, from snapshot fields only. */
import { Pill } from "@compozy/ui";
import Link from "@/components/site/site-link";

import {
  DetailCommand,
  DetailFrame,
  HomepageLink,
  InstallAside,
  Row,
} from "@/components/marketplace/detail-layout";
import { EntryLogo } from "@/components/marketplace/entry-card";
import { Muted } from "@/components/site/primitives";
import { pluginSearchCommand, type MarketplacePlugin } from "@/lib/marketplace-plugins";
import { categoryLabel, pluginCard, relatedCards } from "@/lib/marketplace-view";

/** Every plugin from a preset marketplace is unverified: the daemon reviews only its own catalog. */
export function PluginDetail({
  entry,
  locale = "en",
}: {
  entry: MarketplacePlugin;
  locale?: Locale;
}) {
  const card = pluginCard(entry);
  const homepage = entry.plugin.homepage ?? entry.plugin.repository;
  return (
    <DetailFrame
      logo={<EntryLogo entry={card} size="xl" />}
      name={card.name}
      byline={
        <>
          {card.author ? (
            <span>
              {m.site_marketplace_detail_by({}, { locale })} {card.author}
            </span>
          ) : null}
          <Link href={`/marketplace?category=${card.category}#catalog`}>
            <Pill size="sm" form="hollow">
              {categoryLabel(card.category, locale)}
            </Pill>
          </Link>
        </>
      }
      description={card.description}
      aside={
        <InstallAside
          locale={locale}
          title={m.site_marketplace_detail_add({}, { locale })}
          lead={
            <Muted className="mt-2">
              {m.site_marketplace_detail_open({}, { locale })} {card.name}{" "}
              {m.site_marketplace_detail_find({}, { locale })}
            </Muted>
          }
          command={<DetailCommand command={pluginSearchCommand(entry)} />}
          facts={
            <>
              <Row term={m.site_marketplace_detail_type({}, { locale })}>Plugin</Row>
              <Row term={m.site_marketplace_detail_trust({}, { locale })}>
                {m.site_marketplace_detail_unverified({}, { locale })}
              </Row>
              <Row term={m.site_marketplace_detail_from({}, { locale })}>{entry.plugin.source}</Row>
              {entry.plugin.version ? (
                <Row term={m.site_marketplace_detail_version({}, { locale })}>
                  {entry.plugin.version}
                </Row>
              ) : null}
              {homepage && /^https?:\/\//.test(homepage) ? (
                <Row term={m.site_marketplace_detail_homepage({}, { locale })}>
                  <HomepageLink href={homepage} />
                </Row>
              ) : null}
            </>
          }
          note={m.site_marketplace_detail_confirm({}, { locale })}
        />
      }
      relatedTitle={m.site_marketplace_detail_related(
        { category: categoryLabel(card.category, locale) },
        { locale }
      )}
      related={relatedCards(card, 6, locale)}
    />
  );
}
