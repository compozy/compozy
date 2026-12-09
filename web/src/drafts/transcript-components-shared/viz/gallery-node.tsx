/**
 * Gallery grid node (`visualization-map-v2.md` §2 & §3, `pricing-plans-clean.tsx` card anatomy).
 *
 * Strictly a 2- or 3-column responsive grid (never a carousel), collapsing cleanly to 1 column
 * under narrow card widths (`< 420 px`). Bundles deterministic local photos with rating/status
 * badges, compact hairline meta facts, and an in-place `"N more"` disclosure button.
 */
import { ArrowUpRight, ChevronDown } from "@compozy/ui/icons";
import { useState } from "react";

import { Pill, cn } from "@compozy/ui";

import type { GalleryNode } from "../types";

const PILL_TONE_MAP = {
  neutral: "neutral",
  info: "info",
  success: "success",
  warning: "warning",
  danger: "destructive",
} as const;

export function GalleryNodeView({ columns = 3, items, max }: GalleryNode["props"]) {
  const [expanded, setExpanded] = useState(false);
  if (items.length === 0) return null;

  const limit = max && max > 0 ? max : items.length;
  const hasOverflow = items.length > limit;
  const visible = hasOverflow && !expanded ? items.slice(0, limit) : items;
  const remaining = items.length - limit;

  const gridClass =
    columns === 2
      ? "grid-cols-1 @[420px]/card:grid-cols-2"
      : "grid-cols-1 @[420px]/card:grid-cols-2 @[540px]/card:grid-cols-3";

  return (
    <div className="flex min-w-0 flex-col gap-3" data-slot="component-block-gallery">
      <div className={cn("grid gap-3", gridClass)}>
        {visible.map((item, index) => {
          const tileContent = (
            <>
              <div className="relative aspect-[4/3] w-full overflow-hidden bg-surface-2">
                <img
                  alt={item.alt ?? item.title}
                  className="size-full object-cover transition-transform duration-300 group-hover/tile:scale-[1.03]"
                  decoding="sync"
                  loading="eager"
                  referrerPolicy="no-referrer"
                  src={item.image}
                />
                {item.badge ? (
                  <div className="absolute top-2 right-2">
                    <Pill
                      className="rounded-xxs bg-popover/92 px-1.5 font-medium backdrop-blur-xs"
                      form="tint"
                      size="xs"
                      tone={PILL_TONE_MAP[item.badge.tone ?? "neutral"]}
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
                  {item.href ? (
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
                {item.meta && item.meta.length > 0 ? (
                  <div className="mt-auto flex flex-wrap items-center gap-x-1.5 gap-y-0.5 border-t border-line-soft pt-2 text-transcript-caption leading-4 text-subtle">
                    {item.meta.map((entry, mIdx) => (
                      <span className="inline-flex items-center gap-1.5" key={`${entry}-${mIdx}`}>
                        {mIdx > 0 ? (
                          <span aria-hidden="true" className="text-faint">
                            ·
                          </span>
                        ) : null}
                        <span>{entry}</span>
                      </span>
                    ))}
                  </div>
                ) : null}
              </div>
            </>
          );

          const tileClass =
            "group/tile flex min-w-0 flex-col overflow-hidden rounded-md bg-surface-2/40 shadow-hairline-inset transition-colors duration-150 hover:bg-surface-2/70";

          return item.href ? (
            <a
              className={cn(
                tileClass,
                "text-inherit no-underline focus-visible:shadow-focus-ring focus-visible:outline-none"
              )}
              href={item.href}
              key={item.id ?? `${item.title}-${index}`}
              rel="noreferrer noopener"
              target="_blank"
            >
              {tileContent}
            </a>
          ) : (
            <article className={tileClass} key={item.id ?? `${item.title}-${index}`}>
              {tileContent}
            </article>
          );
        })}
      </div>

      {hasOverflow ? (
        <button
          aria-expanded={expanded}
          className="flex h-8 w-full cursor-pointer items-center justify-center gap-1.5 rounded-md bg-surface-2/45 text-meta font-medium text-muted-foreground shadow-hairline-inset transition-colors duration-100 hover:bg-surface-2/80 hover:text-fg focus-visible:shadow-focus-ring focus-visible:outline-none"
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
