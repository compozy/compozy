import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `gallery` node, ported from the AffectUI `pricing-plans-clean.tsx` card anatomy: a 2- or
 * 3-column grid (never a carousel) that falls back to one column below a 420 px card, with an
 * optional badge, hairline meta facts, `https:` tile links, and an in-place "N more" disclosure.
 */
import { BlockImage } from "./image-node";
import { useState, type ReactNode } from "react";

import { ArrowUpRight, ChevronDown } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { Pill } from "../../pill";
import { BADGE_PILL_TONE, blockTone, isHttpsUrl, moreLabel, notShownLabel } from "../block-utils";
import type { GalleryItem, GalleryNode } from "../types";

const TILE_CLASS =
  "group/tile flex min-w-0 flex-col overflow-hidden rounded-md bg-surface-2/40 shadow-hairline-inset transition-colors duration-150 hover:bg-surface-2/70";

function GalleryMeta({ meta }: { meta: readonly string[] }) {
  const facts: { key: string; text: string; first: boolean }[] = [];
  for (const [index, text] of meta.entries())
    facts.push({ key: `${index}:${text}`, text, first: index === 0 });
  return (
    <div className="mt-auto flex flex-wrap items-center gap-x-1.5 gap-y-0.5 border-t border-line-soft pt-2 text-transcript-caption leading-4 text-subtle">
      {facts.map(fact => (
        <span className="inline-flex items-center gap-1.5" key={fact.key}>
          {fact.first ? null : (
            <span aria-hidden="true" className="text-faint">
              ·
            </span>
          )}
          <span>{fact.text}</span>
        </span>
      ))}
    </div>
  );
}

function GalleryTile({ item }: { item: GalleryItem }) {
  const href = isHttpsUrl(item.href) ? item.href : undefined;
  const content: ReactNode = (
    <>
      <div className="relative aspect-[4/3] w-full overflow-hidden bg-surface-2">
        {isHttpsUrl(item.image) ? (
          <BlockImage
            alt={item.title}
            className="size-full object-cover"
            decoding="async"
            loading="lazy"

            src={item.image}
          />
        ) : null}
        {item.badge ? (
          <div className="absolute top-2 right-2">
            <Pill
              className="rounded-xxs bg-popover/92 px-1.5 font-medium backdrop-blur-xs"
              form="tint"
              size="xs"
              tone={BADGE_PILL_TONE[blockTone(item.badge.tone)]}
            >
              {item.badge.label}
            </Pill>
          </div>
        ) : null}
      </div>
      <div className="flex min-w-0 flex-1 flex-col gap-1 p-3">
        <div className="flex items-start justify-between gap-1.5">
          <span className="min-w-0 flex-1 text-small-body leading-5 font-medium text-fg-strong [overflow-wrap:anywhere]">
            {item.title}
          </span>
          {href ? (
            <ArrowUpRight
              aria-hidden="true"
              className="mt-0.5 size-3.5 shrink-0 text-faint transition-colors group-hover/tile:text-fg"
            />
          ) : null}
        </div>
        {item.subtitle ? (
          <p className="m-0 line-clamp-2 text-meta leading-4 text-muted-foreground">
            {item.subtitle}
          </p>
        ) : null}
        {item.meta && item.meta.length > 0 ? <GalleryMeta meta={item.meta} /> : null}
      </div>
    </>
  );
  return href ? (
    <a
      className={cn(
        TILE_CLASS,
        "text-inherit no-underline focus-visible:shadow-focus-ring focus-visible:outline-none"
      )}
      href={href}
      rel="noreferrer noopener"
      target="_blank"
    >
      {content}
    </a>
  ) : (
    <article className={TILE_CLASS}>{content}</article>
  );
}

interface KeyedTile {
  key: string;
  item: GalleryItem;
}

function keyTiles(items: readonly GalleryItem[]): KeyedTile[] {
  const keyed: KeyedTile[] = [];
  for (const [index, item] of items.entries()) keyed.push({ key: `${index}:${item.title}`, item });
  return keyed;
}

export function GalleryNodeView({ columns = 3, items, max, overflow }: GalleryNode["props"]) {
  const locale = useLocale();
  const [expanded, setExpanded] = useState(false);
  if (items.length === 0) return null;

  const limit = max && max > 0 ? Math.min(max, items.length) : items.length;
  const hidden = items.length - limit;
  const tiles = keyTiles(expanded ? items : items.slice(0, limit));
  const extra = overflow && overflow > 0 ? overflow : 0;
  const gridClass =
    columns === 2
      ? "grid-cols-1 @[420px]/card:grid-cols-2"
      : "grid-cols-1 @[420px]/card:grid-cols-2 @[540px]/card:grid-cols-3";

  return (
    <div className="flex min-w-0 flex-col gap-3" data-slot="component-block-gallery">
      <div className={cn("grid gap-3", gridClass)}>
        {tiles.map(({ key, item }) => (
          <GalleryTile item={item} key={key} />
        ))}
      </div>
      {hidden > 0 ? (
        <button
          aria-expanded={expanded}
          className="flex h-8 w-full cursor-pointer items-center justify-center gap-1.5 rounded-md bg-surface-2/45 text-meta font-medium text-muted-foreground shadow-hairline-inset transition-colors duration-100 hover:bg-surface-2/80 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
          onClick={() => setExpanded(prev => !prev)}
          type="button"
        >
          <span className="tabular-nums">
            {expanded ? m.ui_content_show_less({}, { locale }) : moreLabel(hidden, locale)}
          </span>
          <ChevronDown
            aria-hidden="true"
            className={cn("size-3.5 text-faint", expanded && "rotate-180")}
          />
        </button>
      ) : null}
      {extra > 0 && (expanded || hidden === 0) ? (
        <p className="m-0 text-meta leading-4 text-subtle tabular-nums">
          {notShownLabel(extra, locale)}
        </p>
      ) : null}
    </div>
  );
}
