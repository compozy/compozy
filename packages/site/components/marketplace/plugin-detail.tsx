import * as m from "@compozy/i18n/messages/site_marketplace_detail";
import type { Locale } from "@compozy/i18n";
/** One preset-marketplace plugin on the entry detail layout, from snapshot fields only. */
import { Pill, cn } from "@compozy/ui";
import { ArrowUpRight } from "@compozy/ui/icons";
import Link from "@/components/site/site-link";

import {
  ContentsBlock,
  DetailCommand,
  DetailFrame,
  HomepageLink,
  InstallAside,
  Row,
} from "@/components/marketplace/detail-layout";
import { EntryLogo } from "@/components/marketplace/entry-card";
import { HAIRLINE } from "@/components/site/layout";
import { Muted } from "@/components/site/primitives";
import {
  pluginSearchCommand,
  pluginSnapshot,
  type MarketplacePlugin,
} from "@/lib/marketplace-plugins";
import {
  categoryLabel,
  marketplaceCategoryPath,
  pluginCard,
  relatedCards,
} from "@/lib/marketplace-view";

const sourceByName = new Map(pluginSnapshot.sources.map(source => [source.name, source]));

/** Every plugin from a preset marketplace is unverified: CompozyOS reviews only its own catalog. */
export function PluginDetail({
  entry,
  locale = "en",
}: {
  entry: MarketplacePlugin;
  locale?: Locale;
}) {
  const card = pluginCard(entry);
  const homepage = entry.plugin.homepage ?? entry.plugin.repository;
  const categoryName = categoryLabel(card.category, locale);
  const categoryHref = marketplaceCategoryPath(card.category);
  const sourceInfo = sourceByName.get(entry.plugin.source);
  const sourceRepoUrl = sourceInfo ? `https://github.com/${sourceInfo.repository}` : null;

  return (
    <DetailFrame
      locale={locale}
      breadcrumbs={[
        {
          label: m.site_marketplace_detail_marketplace_label({}, { locale }),
          href: "/marketplace",
        },
        { label: categoryName, href: categoryHref },
        { label: card.name },
      ]}
      logo={<EntryLogo entry={card} size="xl" priority />}
      name={card.name}
      byline={
        <>
          {card.author ? (
            <span>
              {m.site_marketplace_detail_by({}, { locale })} {card.author}
            </span>
          ) : null}
          <Link href={categoryHref}>
            <Pill size="sm" form="hollow">
              {categoryName}
            </Pill>
          </Link>
        </>
      }
      description={card.description}
      descriptionLang={locale !== "en" ? "en" : undefined}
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
              <Row term={m.site_marketplace_detail_type({}, { locale })}>
                {m.site_marketplace_detail_plugin({}, { locale })}
              </Row>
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
      relatedTitle={m.site_marketplace_detail_related({ category: categoryName }, { locale })}
      related={relatedCards(card, 6, locale)}
    >
      <ContentsBlock title={m.site_marketplace_detail_source_review({}, { locale })}>
        <Muted>
          {m.site_marketplace_detail_source_body(
            {
              source: entry.plugin.source,
              repository: sourceInfo?.repository ?? entry.plugin.source,
            },
            { locale }
          )}
        </Muted>
        <div
          className={cn("mt-4 flex flex-wrap gap-x-6 gap-y-2 border-t pt-4 text-[14px]", HAIRLINE)}
        >
          {sourceRepoUrl ? (
            <a
              href={sourceRepoUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1 text-fg underline-offset-4 hover:underline"
            >
              {m.site_marketplace_detail_source_repo({ source: entry.plugin.source }, { locale })}{" "}
              <ArrowUpRight aria-hidden className="size-3.5" />
            </a>
          ) : null}
          <Link
            href="/docs/extensions/agent-plugins"
            className="text-fg underline-offset-4 hover:underline"
          >
            {m.site_marketplace_detail_docs_plugins({}, { locale })}
          </Link>
          <Link
            href="/docs/extensions/permissions"
            className="text-fg underline-offset-4 hover:underline"
          >
            {m.site_marketplace_detail_docs_permissions({}, { locale })}
          </Link>
        </div>
      </ContentsBlock>
    </DetailFrame>
  );
}
