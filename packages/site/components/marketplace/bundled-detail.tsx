import * as m from "@compozy/i18n/messages/site_marketplace_detail";
import { localizedBundle } from "@/lib/marketplace-locales";
import type { Locale } from "@compozy/i18n";
/** A bundled extension on the entry detail layout: what it contains instead of what it asks for. */
import { Pill, cn } from "@compozy/ui";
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
import { bundledExtensions, type BundledExtension } from "@/lib/marketplace-bundled";
import type { MarketplaceCard } from "@/lib/marketplace-cards";

const BUNDLED_AUTHOR = "CompozyOS";

const risk = {
  read: m.site_marketplace_detail_risk_read,
  mutating: m.site_marketplace_detail_risk_mutating,
  destructive: m.site_marketplace_detail_risk_destructive,
};
const visibility = {
  model: m.site_marketplace_detail_model,
  operator: m.site_marketplace_detail_operator,
  hidden: m.site_marketplace_detail_hidden,
};
function plural(count: number, noun: string, locale: Locale) {
  return `${count.toLocaleString(locale)} ${count === 1 ? noun : `${noun}s`}`;
}

function bundledCard(extension: BundledExtension): MarketplaceCard {
  return {
    id: extension.name,
    kind: "extension",
    name: extension.displayName,
    author: BUNDLED_AUTHOR,
    category: "more",
    description: extension.description,
    icon: null,
    bleed: false,
    light: false,
    featured: false,
    href: extension.path,
  };
}

function Names({ names }: { names: readonly string[] }) {
  return (
    <div className="flex flex-wrap gap-2">
      {names.map(name => (
        <Pill key={name} size="sm" form="hollow" mono>
          {name}
        </Pill>
      ))}
    </div>
  );
}

export function BundledDetail({
  extension,
  locale = "en",
  walkthroughs,
}: {
  extension: BundledExtension;
  locale?: Locale;
  /** Loop name → docs walkthrough URL, when the docs have one. */
  walkthroughs: ReadonlyMap<string, string>;
}) {
  const { loops, skills, agents, tools } = extension;
  const related: MarketplaceCard[] = [];
  for (const item of bundledExtensions) {
    if (item.name !== extension.name) related.push(bundledCard(localizedBundle(item, locale)));
  }
  return (
    <DetailFrame
      logo={<EntryLogo entry={{ name: extension.displayName, icon: null }} size="xl" />}
      name={extension.displayName}
      byline={
        <>
          <span>
            {m.site_marketplace_detail_by({}, { locale })} {BUNDLED_AUTHOR}
          </span>
          <Pill size="sm" form="hollow">
            {m.site_marketplace_detail_included({}, { locale })}
          </Pill>
        </>
      }
      description={extension.description}
      aside={
        <InstallAside
          locale={locale}
          title={m.site_marketplace_detail_included({}, { locale })}
          lead={<Muted className="mt-2">{m.site_marketplace_detail_nothing({}, { locale })}</Muted>}
          command={<DetailCommand command={extension.statusCommand} />}
          facts={
            <>
              <Row term={m.site_marketplace_detail_type({}, { locale })}>
                {m.site_marketplace_detail_extension({}, { locale })}
              </Row>
              <Row term={m.site_marketplace_detail_trust({}, { locale })}>
                {m.site_marketplace_detail_official({}, { locale })}
              </Row>
              <Row term={m.site_marketplace_detail_from({}, { locale })}>
                {m.site_marketplace_detail_bundled({}, { locale })}
              </Row>
              <Row term={m.site_marketplace_detail_version({}, { locale })}>
                {extension.version}
              </Row>
              <Row term={m.site_marketplace_detail_requires({}, { locale })}>
                CompozyOS ≥ {extension.minCompozyVersion}
              </Row>
              <Row term={m.site_marketplace_detail_homepage({}, { locale })}>
                <HomepageLink href={extension.repositoryUrl} />
              </Row>
            </>
          }
          note={m.site_marketplace_detail_compiled({}, { locale })}
        />
      }
      relatedTitle={m.site_marketplace_detail_more({}, { locale })}
      related={related}
    >
      {loops.length > 0 ? (
        <ContentsBlock title={plural(loops.length, "loop", locale)}>
          <ul className="m-0 list-none p-0">
            {loops.map(loop => {
              const walkthrough = walkthroughs.get(loop.name);
              return (
                <li key={loop.name} className={cn("border-t py-4", HAIRLINE)}>
                  <p className="m-0 flex flex-wrap items-center gap-2 font-mono text-[14.5px] text-fg">
                    {loop.name}
                    {loop.category ? (
                      <Pill size="xs" form="hollow" mono>
                        {loop.category}
                      </Pill>
                    ) : null}
                  </p>
                  <Muted className="mt-1">{loop.description}</Muted>
                  {loop.useWhen ? (
                    <p className="m-0 mt-1.5 text-[14px]/[1.55] text-subtle">
                      <span className="text-muted-foreground">
                        {m.site_marketplace_detail_when({}, { locale })}
                      </span>{" "}
                      {loop.useWhen}
                    </p>
                  ) : null}
                  {walkthrough ? (
                    <Link
                      href={walkthrough}
                      className="mt-2 inline-flex text-[14px] text-fg underline-offset-4 hover:underline"
                    >
                      {m.site_marketplace_detail_walk({}, { locale })}
                    </Link>
                  ) : null}
                </li>
              );
            })}
          </ul>
        </ContentsBlock>
      ) : null}
      {skills.length > 0 ? (
        <ContentsBlock title={plural(skills.length, "skill", locale)}>
          <Names names={skills} />
        </ContentsBlock>
      ) : null}
      {agents.length > 0 ? (
        <ContentsBlock
          title={(agents.length === 1
            ? m.site_marketplace_detail_agent
            : m.site_marketplace_detail_agents)(
            { count: agents.length.toLocaleString(locale) },
            { locale }
          )}
        >
          <Names names={agents} />
        </ContentsBlock>
      ) : null}
      {tools.length > 0 ? (
        <ContentsBlock
          title={(tools.length === 1
            ? m.site_marketplace_detail_tool
            : m.site_marketplace_detail_tools)(
            { count: tools.length.toLocaleString(locale) },
            { locale }
          )}
        >
          <ul className="m-0 list-none p-0">
            {tools.map(tool => (
              <li key={tool.name} className={cn("border-t py-4", HAIRLINE)}>
                <p className="m-0 font-mono text-[14.5px] break-all text-fg">{tool.name}</p>
                <Muted className="mt-1">{tool.description}</Muted>
                <span className="mt-2 flex flex-wrap gap-1.5">
                  <Pill size="xs" form="hollow" tone={tool.readOnly ? "neutral" : "warning"}>
                    {tool.readOnly
                      ? m.site_marketplace_detail_readonly({}, { locale })
                      : risk[tool.risk]({}, { locale })}
                  </Pill>
                  <Pill size="xs" form="hollow">
                    {visibility[tool.visibility]({}, { locale })}
                  </Pill>
                  {tool.concurrencySafe ? (
                    <Pill size="xs" form="hollow">
                      {m.site_marketplace_detail_concurrent({}, { locale })}
                    </Pill>
                  ) : null}
                </span>
              </li>
            ))}
          </ul>
        </ContentsBlock>
      ) : null}
    </DetailFrame>
  );
}
