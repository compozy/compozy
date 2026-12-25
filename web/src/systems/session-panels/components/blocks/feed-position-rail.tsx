import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { cn, hasKeyModifier, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { useState, type KeyboardEvent } from "react";

import { feedKindTone, feedKindLabel, type FeedRow } from "../../lib/panel-feed";
import { PanelClockTime } from "./panel-clock-time";

const MAX_TICKS = 64;

function sampledRows(
  rows: readonly FeedRow[],
  activeKey: string | null,
  markedNumber: number | null
): FeedRow[] {
  if (rows.length <= MAX_TICKS) return [...rows];
  const step = (rows.length - 1) / (MAX_TICKS - 1);
  const picked = new Set(Array.from({ length: MAX_TICKS }, (_, index) => Math.round(index * step)));
  for (const [index, row] of rows.entries()) {
    if (row.unread || row.key === activeKey || row.number === markedNumber) picked.add(index);
  }
  return rows.filter((_, index) => picked.has(index));
}

function previewLine(row: FeedRow): string {
  const text =
    row.item.text ??
    row.item.spans
      ?.map(span => span.text ?? (span.type === "mention" && span.name ? `@${span.name}` : ""))
      .join("") ??
    "";
  const preview =
    text
      .split(/\r?\n/)
      .find(line => line.trim())
      ?.trim() ?? "";
  return preview.length > 96 ? `${preview.slice(0, 95)}…` : preview;
}

function focusAdjacentTick(event: KeyboardEvent<HTMLButtonElement>) {
  if (hasKeyModifier(event)) return;
  const button = event.currentTarget;
  const ticks = Array.from(
    button.closest("nav")?.querySelectorAll<HTMLButtonElement>("[data-feed-tick]") ?? []
  );
  const current = ticks.indexOf(button);
  let next: HTMLButtonElement | undefined;
  switch (event.key) {
    case "ArrowUp":
    case "ArrowLeft":
      next = ticks[current - 1];
      break;
    case "ArrowDown":
    case "ArrowRight":
      next = ticks[current + 1];
      break;
    case "Home":
      next = ticks[0];
      break;
    case "End":
      next = ticks.at(-1);
      break;
    default:
      return;
  }
  event.preventDefault();
  next?.focus();
}

interface FeedPositionRailProps {
  rows: readonly FeedRow[];
  activeKey: string | null;
  visibleKeys: readonly string[];
  markedNumber: number | null;
  onJump: (number: number) => void;
}

export function FeedPositionRail({
  rows,
  activeKey,
  visibleKeys,
  markedNumber,
  onJump,
}: FeedPositionRailProps) {
  const locale = useLocale();

  const [focused, setFocused] = useState<string | null>(null);
  const [hovered, setHovered] = useState<string | null>(null);
  const ticks = sampledRows(
    rows.filter(row => row.number !== null),
    activeKey,
    markedNumber
  );
  if (ticks.length < 2) return null;
  const tabStop = ticks.find(row => row.key === (focused ?? activeKey)) ?? ticks.at(-1);
  const hoverIndex = ticks.findIndex(row => row.key === hovered);
  const visible = new Set(visibleKeys);
  return (
    <nav
      aria-label={m.panels_message_position_rail({}, { locale })}
      className="relative hidden w-6 shrink-0 select-none sm:block"
      onMouseLeave={() => setHovered(null)}
    >
      <div
        className="absolute inset-x-0 top-1/2 flex max-h-[85%] -translate-y-1/2 flex-col"
        style={{ height: ticks.length * (ticks.length > 12 ? 11 : 17) }}
      >
        {ticks.map((row, index) => {
          const { number, item } = row;
          if (number === null) return null;
          const active = row.key === activeKey;
          const near = hoverIndex === -1 ? Infinity : Math.abs(hoverIndex - index);
          const tone = feedKindTone(item.kind);
          const kind = feedKindLabel(item.kind);
          const width = Math.max(active ? 14 : tone === "neutral" ? 6 : 10, 16 - near * 4);
          const label = item.author
            ? m.panels_message_number_from_author({ number, author: item.author }, { locale })
            : m.panels_message_number({ number }, { locale });
          const preview = previewLine(row);
          return (
            <Tooltip key={row.key}>
              <TooltipTrigger
                render={
                  <button
                    aria-current={active ? "location" : undefined}
                    aria-label={[label, kind, preview].filter(Boolean).join(", ")}
                    className="group/tick flex min-h-0 flex-1 items-center justify-end rounded-xs pr-1 outline-none focus-visible:shadow-focus-ring"
                    data-feed-tick=""
                    onClick={() => onJump(number)}
                    onFocus={() => setFocused(row.key)}
                    onKeyDown={focusAdjacentTick}
                    onMouseEnter={() => setHovered(row.key)}
                    tabIndex={row.key === tabStop?.key ? 0 : -1}
                    type="button"
                  />
                }
              >
                <span
                  aria-hidden="true"
                  className={cn(
                    "block h-0.5 rounded-pill bg-fg transition-[opacity,width] duration-fast group-hover/tick:opacity-100 group-focus-visible/tick:opacity-100 motion-reduce:transition-none",
                    tone === "destructive" && "bg-destructive",
                    tone === "success" && "bg-success",
                    tone === "attn" && "bg-attn",
                    active || tone !== "neutral"
                      ? "opacity-90"
                      : row.unread
                        ? "opacity-70"
                        : visible.has(row.key)
                          ? "opacity-45"
                          : "opacity-20"
                  )}
                  style={{ width }}
                />
              </TooltipTrigger>
              <TooltipContent className="w-60 max-w-60 whitespace-normal" side="left">
                <span className="flex flex-col gap-1 text-micro">
                  <span className="flex items-center gap-1.5">
                    <span className="font-mono text-subtle">#{number}</span>
                    <span className="truncate font-medium text-fg-strong">{item.author}</span>
                    {kind ? <span className="truncate">{kind}</span> : null}
                    <PanelClockTime
                      className="ml-auto shrink-0 text-subtle"
                      iso={item.time ?? ""}
                    />
                  </span>
                  {preview ? (
                    <span className="line-clamp-2 text-muted-foreground">{preview}</span>
                  ) : null}
                </span>
              </TooltipContent>
            </Tooltip>
          );
        })}
      </div>
    </nav>
  );
}
