import { cn } from "../../../../lib/utils";
import { Avatar, AvatarFallback } from "../../../avatar";
import { MetadataList } from "../../metadata-list";
import { BlockIcon } from "../block-icon";
import { BlockAvatarImage } from "../block-image";
import { BLOCK_IMAGE_REQUEST, initials, isHttpsUrl, moreLabel } from "../block-utils";
import type { MetadataItem, MetadataNode } from "../types";

function MetadataValue({ item, prominent = false }: { item: MetadataItem; prominent?: boolean }) {
  return (
    <span
      className={cn(
        "inline-flex min-w-0 items-center gap-1.5 [overflow-wrap:anywhere]",
        prominent
          ? "text-card-title font-medium text-fg-strong tabular-nums"
          : "text-small-body font-normal text-fg"
      )}
    >
      {item.image !== undefined ? (
        <Avatar className="size-5 shrink-0 data-[size=sm]:size-5" size="sm">
          {isHttpsUrl(item.image) ? (
            <BlockAvatarImage alt="" {...BLOCK_IMAGE_REQUEST} src={item.image} />
          ) : null}
          <AvatarFallback className="text-count">{initials(item.value)}</AvatarFallback>
        </Avatar>
      ) : item.icon ? (
        <BlockIcon className="size-3.5 text-subtle" token={item.icon} />
      ) : null}
      <span className="min-w-0">{item.value}</span>
    </span>
  );
}

function fitsFactStrip(items: readonly MetadataItem[]): boolean {
  if (items.length === 0 || items.length > 3) return false;
  return items.every(
    item => item.label.length <= 20 && item.value.length <= 28 && !item.value.includes("\n")
  );
}

function factStripColumns(count: number): string {
  if (count === 1) return "grid-cols-1";
  if (count === 2) {
    return "grid-cols-1 divide-y divide-line-soft @[320px]/card:grid-cols-2 @[320px]/card:divide-x @[320px]/card:divide-y-0";
  }
  return "grid-cols-1 divide-y divide-line-soft @[360px]/card:grid-cols-3 @[360px]/card:divide-x @[360px]/card:divide-y-0";
}

function MetadataOverflow({ count }: { count: number | undefined }) {
  if (!count || count <= 0) return null;
  return (
    <p className="m-0 pt-1.5 text-meta text-subtle" data-slot="component-block-overflow">
      {moreLabel(count)}
    </p>
  );
}

/**
 * `metadata`: up to three short facts render as a fact strip; longer sets render as a
 * label/value list. `image` draws a small avatar before the value; `icon` draws a token glyph.
 */
export function MetadataNodeView({ items, overflow }: MetadataNode["props"]) {
  if (items.length === 0) return null;

  if (fitsFactStrip(items) && !overflow) {
    return (
      <dl
        className={cn("m-0 grid border-y border-line-soft", factStripColumns(items.length))}
        data-slot="component-block-fact-strip"
      >
        {items.map(item => (
          <div
            className="flex min-w-0 flex-col gap-1 px-3 py-2.5 first:pl-0 last:pr-0"
            key={`${item.label}:${item.value}`}
          >
            <dt className="truncate text-eyebrow font-normal text-subtle">{item.label}</dt>
            <dd className="m-0 min-w-0">
              <MetadataValue item={item} prominent />
            </dd>
          </div>
        ))}
      </dl>
    );
  }

  return (
    <div className="flex min-w-0 flex-col" data-slot="component-block-metadata">
      <MetadataList
        className="gap-y-0 divide-y divide-line-soft border-y border-line-soft"
        data-slot="component-block-metadata-list"
      >
        {items.map(item => (
          <MetadataList.Row
            className="min-h-9 grid-cols-1 gap-x-4 gap-y-0.5 py-2 @[340px]/card:grid-cols-[minmax(96px,min(40%,164px))_minmax(0,1fr)] @[340px]/card:items-center"
            key={`${item.label}:${item.value}`}
            label={item.label}
            termProps={{ className: "truncate text-meta font-normal tracking-normal text-subtle" }}
            valueProps={{ className: "min-w-0 text-small-body text-fg [overflow-wrap:anywhere]" }}
          >
            <MetadataValue item={item} />
          </MetadataList.Row>
        ))}
      </MetadataList>
      <MetadataOverflow count={overflow} />
    </div>
  );
}
