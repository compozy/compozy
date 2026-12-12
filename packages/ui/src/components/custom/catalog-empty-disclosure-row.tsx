"use client";

import * as React from "react";

import { ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "../collapsible";

export type CatalogEmptyTone = "brand" | "info" | "warning" | "neutral";

const TONE_CLASS: Record<CatalogEmptyTone, string> = {
  brand: "bg-brand-tint text-brand-strong",
  info: "bg-info-tint text-info",
  warning: "bg-warning-tint text-warning",
  neutral: "bg-surface-2 text-muted-foreground",
};

export interface CatalogEmptyDisclosureRowProps extends Omit<
  React.ComponentProps<"li">,
  "children" | "title"
> {
  actions: React.ReactNode;
  busy?: boolean;
  description: string;
  detail: React.ReactNode;
  error?: React.ReactNode;
  icon: React.ReactNode;
  pill?: React.ReactNode;
  title: string;
  tone?: CatalogEmptyTone;
}

/**
 * Generic disclosure row for compact catalog choices. The opener owns review,
 * while action controls remain outside it. The row sits in window panes of any
 * width, so its two-column layout follows the row's own width (container
 * query), not the viewport.
 */
export function CatalogEmptyDisclosureRow({
  actions,
  busy = false,
  className,
  description,
  detail,
  error,
  icon,
  pill,
  ref,
  title,
  tone = "neutral",
  ...props
}: CatalogEmptyDisclosureRowProps) {
  return (
    <li
      aria-busy={busy || undefined}
      className={cn("@container/catalog-row border-t border-line-soft first:border-t-0", className)}
      data-slot="catalog-empty-disclosure-row"
      data-tone={tone}
      ref={ref}
      {...props}
    >
      <Collapsible>
        <div
          className={cn(
            "grid grid-cols-1 items-center gap-x-3.5 gap-y-0 px-4",
            "hover:bg-surface-2",
            "@lg/catalog-row:grid-cols-[minmax(0,1fr)_auto]"
          )}
        >
          <CollapsibleTrigger
            className={cn(
              "group/collapsible-trigger grid w-full min-w-0",
              "grid-cols-[12px_28px_minmax(0,1fr)] items-start gap-2.5 py-3 text-start",
              "rounded-sm focus-visible:outline-none focus-visible:shadow-focus-inset"
            )}
          >
            <ChevronRight
              aria-hidden="true"
              className={cn(
                "mt-1 size-3 text-muted-foreground app-motion-safe:transition-transform duration-base ease-out",
                "motion-reduce:transition-none",
                "group-data-panel-open/collapsible-trigger:rotate-90"
              )}
            />
            <span
              aria-hidden="true"
              className={cn(
                "mt-px inline-flex size-7 items-center justify-center rounded-md",
                TONE_CLASS[tone]
              )}
            >
              {icon}
            </span>
            <span className="min-w-0">
              <span className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
                <b className="wrap-anywhere text-card-title font-medium tracking-row-title text-fg-strong">
                  {title}
                </b>
                {pill ? (
                  <span className="flex min-w-0 max-w-full overflow-hidden">{pill}</span>
                ) : null}
              </span>
              <span className="mt-0.5 block wrap-anywhere text-small-body text-muted-foreground">
                {description}
              </span>
            </span>
          </CollapsibleTrigger>
          <div className="flex shrink-0 flex-wrap items-center gap-1.5 pb-3 @xs/catalog-row:ps-13 @lg/catalog-row:pb-0 @lg/catalog-row:ps-0">
            {actions}
          </div>
        </div>
        <CollapsibleContent
          className={cn(
            "h-(--collapsible-panel-height) overflow-hidden",
            "app-motion-safe:transition-[height] duration-slow ease-out",
            "data-ending-style:h-0 data-starting-style:h-0"
          )}
        >
          <div className="flex flex-col gap-2 px-4 pt-0.5 pb-4 @lg/catalog-row:ps-20">{detail}</div>
        </CollapsibleContent>
      </Collapsible>
      {error ? <div className="px-4 pb-3 @lg/catalog-row:ps-20">{error}</div> : null}
    </li>
  );
}
