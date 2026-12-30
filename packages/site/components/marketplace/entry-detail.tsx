import * as m from "@compozy/i18n/messages/site_marketplace_detail";
import type { Locale } from "@compozy/i18n";
/** One catalog entry, from feed and package manifest fields: the public site has no daemon, so no install state. */
import { Pill, cn } from "@compozy/ui";
import { Lock } from "@compozy/ui/icons";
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
  extensionManifest,
  installCommand,
  marketplaceSearchCommand,
  type ExtensionEntry,
  type ExtensionManifestMeta,
} from "@/lib/marketplace-catalog";
import {
  CATALOG_SOURCE,
  categoryLabel,
  marketplaceCategoryPath,
  relatedCards,
  tierLabel,
  toCard,
} from "@/lib/marketplace-view";

type EntryInput = NonNullable<ExtensionEntry["inputs"]>[number];

const inputTypes = (locale: Locale): Record<EntryInput["type"], string> => ({
  string: m.site_marketplace_detail_text({}, { locale }),
  identifier: m.site_marketplace_detail_id({}, { locale }),
  boolean: m.site_marketplace_detail_bool({}, { locale }),
  secret: m.site_marketplace_detail_secret({}, { locale }),
});

function defaultLabel(input: EntryInput): string | null {
  if (input.default === undefined) return null;
  return typeof input.default === "boolean" ? String(input.default) : input.default;
}

function transportLabel(transport: string, locale: Locale): string {
  if (transport === "http") return m.site_marketplace_detail_transport_http({}, { locale });
  if (transport === "stdio") return m.site_marketplace_detail_transport_stdio({}, { locale });
  return transport;
}

function PillList({ items }: { items: readonly string[] }) {
  return (
    <div className="flex flex-wrap gap-2">
      {items.map(item => (
        <Pill key={item} size="sm" form="hollow" mono>
          {item}
        </Pill>
      ))}
    </div>
  );
}

/** What the package asks for at install time; the aside carries the install command. */
function Inputs({ inputs, locale }: { inputs: readonly EntryInput[]; locale: Locale }) {
  const INPUT_TYPES = inputTypes(locale);
  return (
    <ContentsBlock title={m.site_marketplace_detail_inputs({}, { locale })}>
      <ul className="m-0 list-none p-0">
        {inputs.map(input => {
          const fallback = defaultLabel(input);
          return (
            <li
              key={input.id}
              className={cn("flex items-baseline justify-between gap-6 border-t py-3", HAIRLINE)}
            >
              <div className="min-w-0">
                <p className="m-0 text-[15px] text-fg">{input.prompt}</p>
                <code className="mt-0.5 block font-mono text-[12.5px] break-all text-subtle">
                  {input.id}
                  {input.binding.type === "env"
                    ? ` · env ${input.binding.name}`
                    : ` · ?${input.binding.name}=`}
                </code>
              </div>
              <div className="flex shrink-0 flex-wrap items-center justify-end gap-2 text-[14px] text-muted-foreground">
                {input.type === "secret" ? (
                  <Pill size="sm" form="hollow">
                    <Lock aria-hidden className="size-3" />
                    {m.site_marketplace_detail_secret({}, { locale })}
                  </Pill>
                ) : (
                  <span>{INPUT_TYPES[input.type]}</span>
                )}
                <span>
                  {input.required
                    ? m.site_marketplace_detail_required({}, { locale })
                    : m.site_marketplace_detail_optional({}, { locale })}
                </span>
                {fallback !== null ? (
                  <span>
                    {m.site_marketplace_detail_default({}, { locale })}{" "}
                    <code className="font-mono text-fg">{fallback}</code>
                  </span>
                ) : null}
              </div>
            </li>
          );
        })}
      </ul>
      <Muted className={cn("border-t pt-4", HAIRLINE)}>
        {m.site_marketplace_detail_pass({}, { locale })} <code>--input id=value</code>{" "}
        {m.site_marketplace_detail_or({}, { locale })} <code>--input-file inputs.json</code>{" "}
        {m.site_marketplace_detail_never({}, { locale })}{" "}
        <Link
          href="/docs/extensions/install#supply-package-inputs"
          className="text-fg underline-offset-4 hover:underline"
        >
          {m.site_marketplace_detail_docs({}, { locale })}
        </Link>
        .
      </Muted>
    </ContentsBlock>
  );
}

function McpServersSection({
  mcpServers,
  hasInputs,
  locale,
}: {
  mcpServers: ExtensionManifestMeta["mcpServers"];
  hasInputs: boolean;
  locale: Locale;
}) {
  if (mcpServers.length === 0) return null;
  return (
    <dl className="m-0">
      {mcpServers.map(server => (
        <div key={server.name}>
          <Row term={m.site_marketplace_detail_mcp_server({}, { locale })}>
            <code className="font-mono text-[13.5px] text-fg">{server.name}</code>
          </Row>
          <Row term={m.site_marketplace_detail_transport({}, { locale })}>
            {transportLabel(server.transport, locale)}
          </Row>
          {server.authMethod === "oauth" || hasInputs ? (
            <Row term={m.site_marketplace_detail_auth({}, { locale })}>
              {server.authMethod === "oauth"
                ? m.site_marketplace_detail_auth_oauth({}, { locale })
                : m.site_marketplace_detail_auth_inputs({}, { locale })}
            </Row>
          ) : null}
        </div>
      ))}
    </dl>
  );
}

function ExtensionKitSection({
  agents,
  skills,
  locale,
}: {
  agents: readonly string[];
  skills: readonly string[];
  locale: Locale;
}) {
  if (agents.length === 0 && skills.length === 0) return null;
  return (
    <div className={cn("border-t py-4", HAIRLINE)}>
      <p className="m-0 mb-3 text-[15px] font-medium text-fg">
        {m.site_marketplace_detail_kit({}, { locale })}
      </p>
      {agents.length > 0 ? (
        <div className="mb-3">
          <p className="m-0 mb-2 text-[14px] text-subtle">
            {(agents.length === 1
              ? m.site_marketplace_detail_agent
              : m.site_marketplace_detail_agents)(
              { count: agents.length.toLocaleString(locale) },
              { locale }
            )}
          </p>
          <PillList items={agents} />
        </div>
      ) : null}
      {skills.length > 0 ? (
        <div>
          <p className="m-0 mb-2 text-[14px] text-subtle">
            {(skills.length === 1
              ? m.site_marketplace_detail_skill
              : m.site_marketplace_detail_skills)(
              { count: skills.length.toLocaleString(locale) },
              { locale }
            )}
          </p>
          <PillList items={skills} />
        </div>
      ) : null}
    </div>
  );
}

/** Verified manifest details from `extension.toml`: MCP transport/auth, Provides, hooks, and Extension Kit resources. */
function IntegrationDetails({
  manifest,
  hasInputs,
  locale,
}: {
  manifest: ExtensionManifestMeta | null;
  hasInputs: boolean;
  locale: Locale;
}) {
  const mcpServers = manifest?.mcpServers ?? [];
  const provides = manifest?.provides ?? [];
  const hookEvents = manifest?.hookEvents ?? [];
  const agents = manifest?.agents ?? [];
  const skills = manifest?.skills ?? [];

  return (
    <ContentsBlock title={m.site_marketplace_detail_integration({}, { locale })}>
      <McpServersSection mcpServers={mcpServers} hasInputs={hasInputs} locale={locale} />
      {provides.length > 0 ? (
        <div className={cn("border-t py-4", HAIRLINE)}>
          <p className="m-0 text-[15px] font-medium text-fg">
            {m.site_marketplace_detail_provides({}, { locale })}
          </p>
          <Muted className="mt-1 mb-3">
            {m.site_marketplace_detail_provides_note({}, { locale })}
          </Muted>
          <PillList items={provides} />
        </div>
      ) : null}
      {hookEvents.length > 0 ? (
        <div className={cn("border-t py-4", HAIRLINE)}>
          <p className="m-0 mb-3 text-[15px] font-medium text-fg">
            {(hookEvents.length === 1
              ? m.site_marketplace_detail_hooks_one
              : m.site_marketplace_detail_hooks)(
              { count: hookEvents.length.toLocaleString(locale) },
              { locale }
            )}
          </p>
          <PillList items={hookEvents} />
        </div>
      ) : null}
      <ExtensionKitSection agents={agents} skills={skills} locale={locale} />
      <div className={cn("flex flex-wrap gap-x-6 gap-y-2 border-t pt-4 text-[14px]", HAIRLINE)}>
        <Link
          href="/docs/extensions/install"
          className="text-fg underline-offset-4 hover:underline"
        >
          {m.site_marketplace_detail_docs_install({}, { locale })}
        </Link>
        <Link
          href="/docs/extensions/permissions"
          className="text-fg underline-offset-4 hover:underline"
        >
          {m.site_marketplace_detail_docs_permissions({}, { locale })}
        </Link>
      </div>
    </ContentsBlock>
  );
}

export function EntryDetail({ entry, locale = "en" }: { entry: ExtensionEntry; locale?: Locale }) {
  const card = toCard(entry);
  const inputs = entry.inputs ?? [];
  const manifest = extensionManifest(entry.entry_id);
  const categoryName = categoryLabel(card.category, locale);
  const categoryHref = marketplaceCategoryPath(card.category);
  return (
    <DetailFrame
      locale={locale}
      breadcrumbs={[
        {
          label: m.site_marketplace_detail_marketplace_label({}, { locale }),
          href: "/marketplace",
        },
        { label: categoryName, href: categoryHref },
        { label: entry.name },
      ]}
      logo={<EntryLogo entry={card} size="xl" priority />}
      name={entry.name}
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
      description={entry.description}
      aside={
        <InstallAside
          locale={locale}
          title={m.site_marketplace_detail_add({}, { locale })}
          lead={
            <Muted className="mt-2">
              {m.site_marketplace_detail_open({}, { locale })} {entry.name}{" "}
              {m.site_marketplace_detail_find({}, { locale })}
            </Muted>
          }
          command={
            <>
              <DetailCommand command={marketplaceSearchCommand(entry)} />
              {/* Every catalog extension installs from the terminal, with or without inputs. */}
              <DetailCommand command={installCommand(entry)} />
            </>
          }
          facts={
            <>
              <Row term={m.site_marketplace_detail_type({}, { locale })}>
                {m.site_marketplace_detail_extension({}, { locale })}
              </Row>
              <Row term={m.site_marketplace_detail_trust({}, { locale })}>
                {tierLabel(entry.tier, locale)}
              </Row>
              <Row term={m.site_marketplace_detail_from({}, { locale })}>{CATALOG_SOURCE}</Row>
              <Row term={m.site_marketplace_detail_version({}, { locale })}>{entry.version}</Row>
              {manifest?.minCompozyVersion ? (
                <Row term={m.site_marketplace_detail_requires({}, { locale })}>
                  <span>CompozyOS</span>
                  {" ≥ "}
                  {manifest.minCompozyVersion}
                </Row>
              ) : null}
              {entry.repository ? (
                <Row term={m.site_marketplace_detail_homepage({}, { locale })}>
                  <HomepageLink href={entry.repository} />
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
      <IntegrationDetails manifest={manifest} hasInputs={inputs.length > 0} locale={locale} />
      {inputs.length > 0 ? <Inputs locale={locale} inputs={inputs} /> : null}
    </DetailFrame>
  );
}
