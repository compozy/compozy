import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `list` node, ported from AffectUI `change-summary-clean.tsx` and `away-summary-clean.tsx`:
 * hairline rows (at least 40 px) with a lead slot (`icon | avatar | image | rank | check | dot`),
 * a typed trailing slot (`text | value | delta | badge`), `https:` row links, and an in-place
 * "N more" disclosure. The `check` variant shows done state from the data; it is read-only.
 */
import { BlockImage } from "./image-node";
import { useState, type ReactNode } from "react";

import { ArrowUpRight, Check, ChevronDown } from "../../../../icons";
import { cn } from "../../../../lib/utils";
import { Avatar, AvatarFallback } from "../../../avatar";
import { signedDelta } from "../../chart/chart-format";
import { PillDot } from "../../pill";
import { BlockIcon } from "../block-icon";
import {
  BADGE_PILL_TONE,
  TONE_TEXT_CLASS,
  blockTone,
  formatBlockValue,
  initials,
  isHttpsUrl,
  moreLabel,
  notShownLabel,
} from "../block-utils";
import type { BlockTone, ListItem, ListLead, ListNode, ListTrailing } from "../types";
import { BadgeNodeView } from "./badge-node";

const ICON_WELL_TONE: Record<BlockTone, string> = {
  neutral: "bg-surface-2/80 text-muted-foreground",
  info: "bg-info-tint text-info",
  success: "bg-success-tint text-success",
  warning: "bg-warning-tint text-warning",
  danger: "bg-destructive-tint text-destructive",
};

function CheckMark({ done }: { done: boolean }) {
  const locale = useLocale();
  return (
    <span
      aria-label={done ? m.ui_content_done({}, { locale }) : m.ui_content_not_done({}, { locale })}
      className={cn(
        "flex size-[18px] shrink-0 items-center justify-center rounded-full border",
        done ? "border-fg bg-fg text-canvas" : "border-line-strong bg-transparent text-transparent"
      )}
      role="img"
    >
      <Check aria-hidden="true" className="size-3" strokeWidth={2.2} />
    </span>
  );
}

function LeadSlot({ lead, check }: { lead?: ListLead; check: boolean }) {
  if (check || lead?.kind === "check") return <CheckMark done={lead?.value === true} />;
  if (!lead) return null;
  const tone = blockTone(lead.tone);
  const text =
    lead.value === undefined || typeof lead.value === "boolean" ? "" : String(lead.value);
  switch (lead.kind) {
    case "icon":
      return (
        <span
          aria-hidden="true"
          className={cn(
            "flex size-7 shrink-0 items-center justify-center rounded-sm",
            ICON_WELL_TONE[tone]
          )}
        >
          <BlockIcon className="size-3.5" token={text} />
        </span>
      );
    case "avatar":
      return (
        <Avatar className="size-7 shrink-0" size="sm">
          <AvatarFallback className="text-count">{initials(text)}</AvatarFallback>
        </Avatar>
      );
    case "image":
      return isHttpsUrl(text) ? (
        <BlockImage
          alt=""
          className="size-10 shrink-0 rounded-sm bg-surface-2 object-cover shadow-hairline"
          decoding="async"
          loading="lazy"

          src={text}
        />
      ) : (
        <span aria-hidden="true" className="size-10 shrink-0 rounded-sm bg-surface-2" />
      );
    case "rank":
      return (
        <span className="flex size-5 shrink-0 items-center justify-center rounded-xxs bg-surface-2/80 text-count font-medium text-subtle tabular-nums">
          {text}
        </span>
      );
    case "dot":
      return (
        <span className="flex size-4 shrink-0 items-center justify-center">
          <PillDot size="sm" tone={BADGE_PILL_TONE[tone]} />
        </span>
      );
    default:
      return null;
  }
}

function deltaToneClass(tone: ListTrailing["tone"], good: boolean | null | undefined): string {
  if (tone) return TONE_TEXT_CLASS[blockTone(tone)];
  if (good === true) return "text-success";
  if (good === false) return "text-destructive";
  return "text-subtle";
}

function trailingToneClass(tone: ListTrailing["tone"], strong: boolean): string {
  if (tone) return TONE_TEXT_CLASS[blockTone(tone)];
  return strong ? "text-fg-strong" : "text-muted-foreground";
}

function DeltaTrailing({ trailing, value }: { trailing: ListTrailing; value: number }) {
  const locale = useLocale();
  const delta = signedDelta(value, 0, trailing.format ?? "number", "up", locale);
  return (
    <span
      className={cn(
        "text-small-body leading-5 font-medium whitespace-nowrap",
        deltaToneClass(trailing.tone, delta?.good)
      )}
    >
      {delta?.text ?? "0"}
    </span>
  );
}

function TrailingValue({ trailing }: { trailing: ListTrailing }) {
  const locale = useLocale();
  if (trailing.kind === "badge") {
    return <BadgeNodeView label={String(trailing.value)} tone={blockTone(trailing.tone)} />;
  }
  if (trailing.kind === "delta" && typeof trailing.value === "number") {
    return <DeltaTrailing trailing={trailing} value={trailing.value} />;
  }
  const strong = trailing.kind === "value" || trailing.kind === "delta";
  return (
    <span
      className={cn(
        "text-small-body leading-5 whitespace-nowrap",
        strong ? "font-medium" : "",
        trailingToneClass(trailing.tone, strong)
      )}
    >
      {formatBlockValue(trailing.value, trailing.format, locale)}
    </span>
  );
}

function ListRow({ item, check }: { item: ListItem; check: boolean }) {
  const href = isHttpsUrl(item.href) ? item.href : undefined;
  const done = check && item.lead?.value === true;
  const inner: ReactNode = (
    <>
      <div className="relative flex min-w-0 flex-1 items-center gap-3">
        <LeadSlot check={check} lead={item.lead} />
        <div className="min-w-0 flex-1">
          <div
            className={cn(
              "truncate text-small-body leading-5 font-medium text-fg",
              done && "text-subtle line-through"
            )}
            title={item.title}
          >
            {item.title}
          </div>
          {item.subtitle ? (
            <div
              className="truncate text-meta leading-4 text-muted-foreground"
              title={item.subtitle}
            >
              {item.subtitle}
            </div>
          ) : null}
        </div>
      </div>
      {item.trailing || href ? (
        <div className="relative flex shrink-0 items-center gap-2 text-right tabular-nums">
          {item.trailing ? <TrailingValue trailing={item.trailing} /> : null}
          {href ? (
            <ArrowUpRight aria-hidden="true" className="size-3.5 shrink-0 text-faint" />
          ) : null}
        </div>
      ) : null}
    </>
  );
  return href ? (
    <a
      className="relative flex min-h-10 items-center justify-between gap-3 py-2 text-inherit no-underline transition-colors duration-100 hover:bg-surface-2/50 focus-visible:shadow-focus-inset focus-visible:outline-none"
      href={href}
      rel="noreferrer noopener"
      target="_blank"
    >
      {inner}
    </a>
  ) : (
    <div className="relative flex min-h-10 items-center justify-between gap-3 py-2">{inner}</div>
  );
}

interface KeyedItem {
  key: string;
  item: ListItem;
}

function keyItems(items: readonly ListItem[]): KeyedItem[] {
  const keyed: KeyedItem[] = [];
  for (const [index, item] of items.entries()) keyed.push({ key: `${index}:${item.title}`, item });
  return keyed;
}

export function ListNodeView({ variant = "rows", items, max, overflow }: ListNode["props"]) {
  const locale = useLocale();
  const [expanded, setExpanded] = useState(false);
  if (items.length === 0) return null;

  const limit = max && max > 0 ? Math.min(max, items.length) : items.length;
  const hidden = items.length - limit;
  const keyed = keyItems(expanded ? items : items.slice(0, limit));
  const extra = overflow && overflow > 0 ? overflow : 0;

  return (
    <div className="flex min-w-0 flex-col" data-slot="component-block-list">
      <ul className="m-0 grid list-none divide-y divide-line-soft border-y border-line-soft p-0">
        {keyed.map(({ key, item }) => (
          <li className="relative min-w-0" key={key}>
            <ListRow check={variant === "check"} item={item} />
          </li>
        ))}
      </ul>
      {hidden > 0 ? (
        <button
          aria-expanded={expanded}
          className="flex h-8 w-full cursor-pointer items-center justify-center gap-1.5 border-b border-line-soft bg-transparent text-meta font-medium text-muted-foreground transition-colors duration-100 hover:bg-surface-2/60 hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none"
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
        <p className="m-0 pt-2 text-meta leading-4 text-subtle tabular-nums">
          {notShownLabel(extra, locale)}
        </p>
      ) : null}
    </div>
  );
}
