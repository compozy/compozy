import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { Link, type LinkProps } from "@tanstack/react-router";
import { useId, type ReactNode } from "react";

import { CatalogCard, cn, Pill } from "@compozy/ui";

import { MarketplaceEntryLogo, type MarketplaceEntryLogoEntry } from "./marketplace-entry-logo";
import {
  MARKETPLACE_ENTRY_CARD_CLASS,
  MARKETPLACE_ENTRY_IDENTITY_CLASS,
  MARKETPLACE_ENTRY_TRAIL_CLASS,
} from "./marketplace-classes";

interface MarketplaceEntryCardProps {
  /** Identity the logo ladder and the name resolve from. */
  entry: MarketplaceEntryLogoEntry;
  /** Row title; defaults to the entry name. */
  title?: string;
  description?: string | null;
  query?: string;
  /** Secondary metadata beside the name: "community · author", a marketplace name, a scope. */
  words?: readonly string[];
  /** Quiet 12px summary after the name ("1 MCP server · 2 skills"). */
  contents?: string | null;
  /** Hollow warning word for an unverified registry tier. */
  unverified?: boolean;
  /** Detail link for the name and the logo; the trail is never inside it. */
  link: Pick<LinkProps, "to" | "params" | "search">;
  pending?: boolean;
  flashing?: boolean;
  onFlashEnd?: () => void;
  trail: ReactNode;
  /** Section row: logo, name and the action only; the description stays for search and lists. */
  compact?: boolean;
  className?: string;
  "data-testid"?: string;
}

type MarketplaceEntryLinkProps = Omit<
  MarketplaceEntryCardProps,
  "flashing" | "onFlashEnd" | "trail" | "className" | "data-testid"
>;

function MarketplaceEntryMeta({
  id,
  contents,
  words,
  unverified,
}: { id: string } & Required<Pick<MarketplaceEntryCardProps, "words" | "unverified">> &
  Pick<MarketplaceEntryCardProps, "contents">) {
  const locale = useLocale();
  return (
    <CatalogCard.Meta className="gap-y-0.5 font-normal" id={id}>
      {contents ? <span>{contents}</span> : null}
      {words.map(word => (
        <span key={word}>{word}</span>
      ))}
      {unverified ? (
        <Pill form="hollow" size="xs" tone="warning">
          {m.marketplace_unverified({}, { locale })}
        </Pill>
      ) : null}
    </CatalogCard.Meta>
  );
}

/** The same link owns the name, logo and descriptions so the whole target disables together. */
function MarketplaceEntryLink({
  entry,
  title,
  description,
  query = "",
  words = [],
  contents,
  unverified = false,
  link,
  pending,
  compact,
}: MarketplaceEntryLinkProps) {
  const locale = useLocale();

  const metadataId = useId();
  const descriptionId = useId();
  const hasMetadata = Boolean(contents || words.length || unverified);
  const name = title ?? entry.name;
  const text = compact ? "" : (description?.trim() ?? "");
  const describedBy = [hasMetadata && metadataId, text && descriptionId].filter(Boolean).join(" ");
  return (
    <Link
      {...link}
      aria-label={m.marketplace_view_name_details({ name }, { locale })}
      aria-describedby={describedBy || undefined}
      disabled={pending}
      tabIndex={pending ? -1 : undefined}
      className={cn(
        MARKETPLACE_ENTRY_IDENTITY_CLASS,
        "group/entry-link rounded-md outline-none focus-visible:shadow-focus-ring",
        pending && "opacity-55"
      )}
    >
      <MarketplaceEntryLogo entry={entry} size="md" />
      <div className="flex min-w-0 flex-col gap-0.5">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
          <CatalogCard.Title
            className={cn(
              "max-w-full whitespace-normal wrap-anywhere underline-offset-2",
              !pending && "group-hover/entry-link:underline"
            )}
            title={name}
          >
            {highlightQuery(name, query)}
          </CatalogCard.Title>
          {hasMetadata ? (
            <MarketplaceEntryMeta
              id={metadataId}
              contents={contents}
              words={words}
              unverified={unverified}
            />
          ) : null}
        </div>
        {text ? (
          <CatalogCard.Description
            className="line-clamp-2 text-eyebrow leading-snug @min-[960px]:line-clamp-1"
            id={descriptionId}
            title={text}
          >
            {highlightQuery(text, query)}
          </CatalogCard.Description>
        ) : null}
      </div>
    </Link>
  );
}

function MarketplaceEntryCard({
  pending = false,
  flashing = false,
  onFlashEnd,
  trail,
  compact = false,
  className,
  "data-testid": testId,
  ...details
}: MarketplaceEntryCardProps) {
  return (
    <CatalogCard
      actionable={!pending}
      aria-busy={pending || undefined}
      className={cn(MARKETPLACE_ENTRY_CARD_CLASS, flashing && "marketplace-card-flash", className)}
      data-compact={compact || undefined}
      data-testid={testId}
      onAnimationEnd={event => {
        if (event.currentTarget === event.target) onFlashEnd?.();
      }}
    >
      <MarketplaceEntryLink {...details} pending={pending} compact={compact} />
      <div className={MARKETPLACE_ENTRY_TRAIL_CLASS} data-slot="marketplace-trail">
        {trail}
      </div>
    </CatalogCard>
  );
}

function highlightQuery(text: string, query: string): ReactNode {
  const term = query.trim();
  if (!term) return text;
  const pattern = new RegExp(`(${term.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")})`, "gi");
  const result: ReactNode[] = [];
  let offset = 0;
  for (const match of text.matchAll(pattern)) {
    result.push(text.slice(offset, match.index));
    result.push(
      <mark className="rounded-xxs bg-selected text-fg" key={match.index}>
        {match[0]}
      </mark>
    );
    offset = match.index + match[0].length;
  }
  result.push(text.slice(offset));
  return result;
}

export { MarketplaceEntryCard };
export type { MarketplaceEntryCardProps };
