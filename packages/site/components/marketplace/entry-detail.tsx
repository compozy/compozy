import * as m from "@compozy/i18n/messages/site_marketplace_detail";
import type { Locale } from "@compozy/i18n";
/** One catalog entry, from feed fields only: the public site has no daemon, so no install state. */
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
  installCommand,
  marketplaceSearchCommand,
  type ExtensionEntry,
} from "@/lib/marketplace-catalog";
import {
  CATALOG_SOURCE,
  categoryLabel,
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

export function EntryDetail({ entry, locale = "en" }: { entry: ExtensionEntry; locale?: Locale }) {
  const card = toCard(entry);
  const inputs = entry.inputs ?? [];
  return (
    <DetailFrame
      logo={<EntryLogo entry={card} size="xl" />}
      name={entry.name}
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
      relatedTitle={m.site_marketplace_detail_related(
        { category: categoryLabel(card.category, locale) },
        { locale }
      )}
      related={relatedCards(card, 6, locale)}
    >
      {inputs.length > 0 ? <Inputs locale={locale} inputs={inputs} /> : null}
    </DetailFrame>
  );
}
