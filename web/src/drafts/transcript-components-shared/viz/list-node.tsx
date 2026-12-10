/**
 * AffectUI `change-summary-clean.tsx` + `away-summary-clean.tsx` + `progress-tracker-clean.tsx`
 * + `metrics-dashboard-clean.tsx` ranked-bar-row port.
 *
 * Renders scannable hairline-divided rows (`min-h-9` / ≥ 36 px) with optional ranked background
 * bar fills, rich lead slots (`icon | avatar | image | rank | check | dot`), typed numeric/delta/
 * badge trailing slots, interactive `"check"` toggles, and in-place `"N more"` disclosure.
 */
import { ArrowUpRight, Check, ChevronDown } from "@compozy/ui/icons";
import { useState } from "react";

import { Avatar, AvatarFallback, Pill, cn } from "@compozy/ui";

import { TranscriptTokenIcon } from "../extension-mark";
import type {
  ListItemData,
  ListItemLead,
  ListItemTrailing,
  ListNode,
  TextTone,
  TranscriptTone,
} from "../types";
import {
  computeDeltaFromPrevious,
  formatMetricValue,
  isFiniteNumber,
  safeFormat,
  type ComputedDelta,
} from "./format";

const TEXT_TONE_CLASS: Record<TextTone, string> = {
  default: "text-fg",
  muted: "text-muted-foreground",
  success: "text-success",
  warning: "text-warning",
  danger: "text-destructive",
};

const ICON_WELL_TONE: Record<TranscriptTone, string> = {
  neutral: "bg-surface-2/80 text-muted-foreground",
  info: "bg-info-tint text-info",
  success: "bg-success-tint text-success",
  warning: "bg-warning-tint text-warning",
  danger: "bg-destructive-tint text-destructive",
};

const PILL_TONE_MAP = {
  neutral: "neutral",
  info: "info",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;

function initialsOf(name: string): string {
  const parts = name.trim().split(/\s+/u).filter(Boolean);
  if (parts.length === 0) return "?";
  if (parts.length === 1) return parts[0]!.slice(0, 2).toUpperCase();
  return `${parts[0]![0] ?? ""}${parts[parts.length - 1]![0] ?? ""}`.toUpperCase();
}

function ListAvatar({ name, image }: { name: string; image?: string }) {
  const [failed, setFailed] = useState(false);
  return (
    <Avatar className="size-7 shrink-0" size="sm">
      {image && !failed ? (
        <img
          alt={name}
          className="aspect-square size-full rounded-full object-cover"
          decoding="sync"
          loading="eager"
          onError={() => setFailed(true)}
          referrerPolicy="no-referrer"
          src={image}
        />
      ) : (
        <AvatarFallback className="text-count">{initialsOf(name)}</AvatarFallback>
      )}
    </Avatar>
  );
}

function LeadSlot({
  lead,
  variant,
  checked,
  onToggleCheck,
}: {
  lead?: ListItemLead;
  variant: "rows" | "check";
  checked: boolean;
  onToggleCheck: () => void;
}) {
  if (variant === "check" || lead?.kind === "check") {
    return (
      <button
        aria-checked={checked}
        className={cn(
          "flex size-[18px] shrink-0 cursor-pointer items-center justify-center rounded-full border transition-colors duration-150 focus-visible:shadow-focus-ring focus-visible:outline-none",
          checked
            ? "border-fg bg-fg text-canvas"
            : "border-line-strong bg-transparent text-transparent hover:border-fg/60"
        )}
        onClick={onToggleCheck}
        role="checkbox"
        type="button"
      >
        <Check aria-hidden="true" className="size-3" strokeWidth={2.2} />
      </button>
    );
  }
  if (!lead) return null;

  switch (lead.kind) {
    case "icon":
      return (
        <span
          aria-hidden="true"
          className={cn(
            "flex size-7 shrink-0 items-center justify-center rounded-sm",
            ICON_WELL_TONE[lead.tone ?? "neutral"]
          )}
        >
          <TranscriptTokenIcon className="size-3.5" token={lead.icon} />
        </span>
      );
    case "avatar":
      return <ListAvatar image={lead.image} name={lead.name} />;
    case "image":
      return (
        <img
          alt={lead.alt}
          className="size-10 shrink-0 rounded-sm bg-surface-2 object-cover shadow-hairline"
          decoding="sync"
          loading="eager"
          referrerPolicy="no-referrer"
          src={lead.url}
        />
      );
    case "rank":
      return (
        <span className="flex size-5 shrink-0 items-center justify-center rounded-xxs bg-surface-2/80 text-count font-medium text-subtle tabular-nums">
          {lead.rank}
        </span>
      );
    case "dot":
      return (
        <span className="flex size-4 shrink-0 items-center justify-center">
          <Pill.Dot size="sm" tone={PILL_TONE_MAP[lead.tone ?? "neutral"]} />
        </span>
      );
  }
}

function trailingValue(trailing: ListItemTrailing): string | null {
  if (!isFiniteNumber(trailing.value)) return trailing.text ?? null;
  return safeFormat(
    v => formatMetricValue(v, trailing.format ?? "number", { unit: trailing.unit }),
    trailing.value
  );
}

function trailingDelta(trailing: ListItemTrailing): ComputedDelta | null {
  if (!isFiniteNumber(trailing.value) || !isFiniteNumber(trailing.previous)) return null;
  return computeDeltaFromPrevious(
    trailing.value,
    trailing.previous,
    trailing.format ?? "number",
    trailing.goodWhen ?? "up"
  );
}

function deltaTextClass(good: boolean | null): string {
  if (good === true) return "text-success";
  if (good === false) return "text-destructive";
  return "text-subtle";
}

function deltaSign(direction: ComputedDelta["direction"]): string {
  if (direction === "up") return "+";
  if (direction === "down") return "\u2212";
  return "";
}

function TrailingBadge({ badge }: { badge: NonNullable<ListItemTrailing["badge"]> }) {
  return (
    <Pill
      className="rounded-xxs px-1.5 font-medium"
      form="tint"
      size="xs"
      tone={PILL_TONE_MAP[badge.tone ?? "neutral"]}
    >
      {badge.tone && badge.tone !== "neutral" ? (
        <Pill.Dot size="sm" tone={PILL_TONE_MAP[badge.tone]} />
      ) : null}
      <span>{badge.label}</span>
    </Pill>
  );
}

/** Second trailing line: explicit delta text, else a computed delta, else the subtext. */
function TrailingDetail({
  trailing,
  delta,
}: {
  trailing: ListItemTrailing;
  delta: ComputedDelta | null;
}) {
  if (trailing.delta) {
    return (
      <span className="text-transcript-caption leading-4 whitespace-nowrap text-subtle">
        {trailing.delta}
      </span>
    );
  }
  if (delta) {
    return (
      <span
        className={cn(
          "text-transcript-caption leading-4 font-medium whitespace-nowrap",
          deltaTextClass(delta.good)
        )}
      >
        {deltaSign(delta.direction)}
        {delta.text}
      </span>
    );
  }
  if (!trailing.subtext) return null;
  return (
    <span className="text-transcript-caption leading-4 whitespace-nowrap text-subtle">
      {trailing.subtext}
    </span>
  );
}

function TrailingFigures({ trailing }: { trailing: ListItemTrailing }) {
  const value = trailingValue(trailing);
  const delta = trailingDelta(trailing);
  if (!value && !trailing.subtext && !trailing.delta && !delta) return null;
  return (
    <div className="flex flex-col items-end gap-0.5">
      {value ? (
        <span
          className={cn(
            "text-small-body leading-5 font-medium whitespace-nowrap",
            trailing.tone ? TEXT_TONE_CLASS[trailing.tone] : "text-fg-strong"
          )}
        >
          {value}
        </span>
      ) : null}
      <TrailingDetail delta={delta} trailing={trailing} />
    </div>
  );
}

function TrailingSlot({ trailing, href }: { trailing?: ListItemTrailing; href?: string }) {
  if (!trailing && !href) return null;
  return (
    <div className="flex shrink-0 items-center gap-2 text-right tabular-nums">
      {trailing?.badge ? <TrailingBadge badge={trailing.badge} /> : null}
      {trailing ? <TrailingFigures trailing={trailing} /> : null}
      {href ? <ArrowUpRight aria-hidden="true" className="size-3.5 shrink-0 text-faint" /> : null}
    </div>
  );
}

/** Items without an id keep a key from their position in the full `items` list. */
function keyItems(items: readonly ListItemData[]): { key: string; item: ListItemData }[] {
  return items.map((item, position) => ({ key: item.id ?? `item-${position}`, item }));
}

export function ListNodeView({ variant = "rows", items, max }: ListNode["props"]) {
  const [expanded, setExpanded] = useState(false);
  const [checkedMap, setCheckedMap] = useState<Readonly<Record<string, boolean>>>(() => {
    const initial: Record<string, boolean> = {};
    for (const { key, item } of keyItems(items)) {
      initial[key] = Boolean(
        item.checked ?? (item.lead?.kind === "check" ? item.lead.checked : false)
      );
    }
    return initial;
  });

  if (items.length === 0) return null;

  const limit = max && max > 0 ? max : items.length;
  const hasOverflow = items.length > limit;
  const keyedItems = keyItems(items);
  const visibleItems = hasOverflow && !expanded ? keyedItems.slice(0, limit) : keyedItems;
  const remaining = items.length - limit;

  const toggleItem = (key: string) => {
    setCheckedMap(prev => ({ ...prev, [key]: !prev[key] }));
  };

  return (
    <div className="flex min-w-0 flex-col" data-slot="component-block-list">
      <ul className="m-0 grid list-none divide-y divide-line-soft border-y border-line-soft p-0">
        {visibleItems.map(({ key, item }) => {
          const isChecked = Boolean(checkedMap[key]);
          const barWidth =
            isFiniteNumber(item.barShare) && item.barShare > 0
              ? Math.min(100, Math.max(2, item.barShare * 100))
              : 0;

          const rowInner = (
            <>
              {barWidth > 0 ? (
                <span
                  aria-hidden="true"
                  className="pointer-events-none absolute inset-y-1 left-0 rounded-xs bg-surface-2/75"
                  style={{ width: `${barWidth}%` }}
                />
              ) : null}
              <div className="relative flex min-w-0 flex-1 items-center gap-3">
                <LeadSlot
                  checked={isChecked}
                  lead={item.lead}
                  onToggleCheck={() => toggleItem(key)}
                  variant={variant}
                />
                <div className="min-w-0 flex-1">
                  <div
                    className={cn(
                      "truncate text-small-body leading-5 font-medium text-fg",
                      variant === "check" && isChecked && "text-subtle line-through"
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
              <div className="relative">
                <TrailingSlot href={item.href} trailing={item.trailing} />
              </div>
            </>
          );

          return (
            <li className="relative min-w-0" key={key}>
              {item.href ? (
                <a
                  className="relative flex min-h-10 items-center justify-between gap-3 py-2 text-inherit no-underline transition-colors duration-100 hover:bg-surface-2/50 focus-visible:shadow-focus-inset focus-visible:outline-none"
                  href={item.href}
                  rel="noreferrer noopener"
                  target="_blank"
                >
                  {rowInner}
                </a>
              ) : (
                <div className="relative flex min-h-10 items-center justify-between gap-3 py-2 transition-colors duration-100 hover:bg-surface-2/40">
                  {rowInner}
                </div>
              )}
            </li>
          );
        })}
      </ul>

      {hasOverflow ? (
        <button
          aria-expanded={expanded}
          className="flex h-8 w-full cursor-pointer items-center justify-center gap-1.5 border-b border-line-soft bg-transparent text-meta font-medium text-muted-foreground transition-colors duration-100 hover:bg-surface-2/60 hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none"
          onClick={() => setExpanded(prev => !prev)}
          type="button"
        >
          <span className="tabular-nums">
            {expanded ? "Show less" : `${remaining.toLocaleString("en-US")} more`}
          </span>
          <ChevronDown
            aria-hidden="true"
            className={cn(
              "size-3.5 text-faint transition-transform duration-200",
              expanded && "rotate-180"
            )}
          />
        </button>
      ) : null}
    </div>
  );
}
