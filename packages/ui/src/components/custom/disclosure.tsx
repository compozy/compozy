"use client";

import * as React from "react";

import { ChevronRight } from "../../icons";
import { cn } from "../../lib/utils";
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "../collapsible";

type DataAttributes = { [key: `data-${string}`]: string | undefined };

export interface DisclosureProps extends Omit<
  React.ComponentProps<typeof Collapsible>,
  "children" | "className"
> {
  /** Toggle text, e.g. "More options", "Technical details", "Advanced". */
  label: React.ReactNode;
  children: React.ReactNode;
  /**
   * `inline` — a quiet text toggle for secondary facts inside a card or dialog.
   * `framed` — a bordered panel whose header row is the toggle (settings
   * "Advanced" layer).
   */
  variant?: "inline" | "framed";
  /** `sm` = 12.5 px meta toggles (dialogs, rails, framed panels); `md` = 13 px row-size toggles. */
  size?: "sm" | "md";
  /** Keep the panel in the DOM while closed (preserves form state and anchors). */
  keepMounted?: boolean;
  /**
   * Keep the closed panel in the DOM as `hidden="until-found"`: find-in-page and a link to an id
   * inside it open it, as a closed `<details>` does. Implies `keepMounted`.
   */
  hiddenUntilFound?: boolean;
  className?: string;
  triggerProps?: Omit<React.ComponentProps<typeof CollapsibleTrigger>, "children"> & DataAttributes;
  contentProps?: Omit<
    React.ComponentProps<typeof CollapsibleContent>,
    "children" | "keepMounted" | "hiddenUntilFound"
  > &
    DataAttributes;
}

/**
 * Closed-by-default progressive disclosure: a chevron toggle that rotates open
 * and a panel for the secondary layer (calm defaults). One composition for
 * every "More options" / "Technical details" / "Advanced" fold.
 */
function Disclosure({
  label,
  children,
  variant = "inline",
  size = "sm",
  keepMounted = false,
  hiddenUntilFound = false,
  className,
  triggerProps,
  contentProps,
  ...rootProps
}: DisclosureProps) {
  const framed = variant === "framed";
  const { className: triggerClassName, ...restTrigger } = triggerProps ?? {};
  const { className: contentClassName, ...restContent } = contentProps ?? {};
  return (
    <Collapsible
      data-slot="disclosure"
      data-variant={variant}
      className={cn(
        "flex min-w-0 flex-col",
        // `overflow-hidden` drops a flex item's min height to 0, so a framed panel in a scrolling
        // flex column would be squashed to nothing; it keeps its own height instead.
        framed && "shrink-0 overflow-hidden rounded-lg bg-sunken",
        className
      )}
      {...rootProps}
    >
      <CollapsibleTrigger
        data-slot="disclosure-trigger"
        type="button"
        className={cn(
          "group/disclosure flex items-center text-left font-medium text-muted-foreground",
          "transition-colors duration-fast hover:text-fg data-panel-open:text-fg",
          "focus-visible:outline-none",
          framed ? "focus-visible:shadow-focus-inset" : "focus-visible:shadow-focus-ring",
          size === "sm" ? "gap-1 text-meta" : "gap-2 text-small-body",
          // The panel clips its corners, so the row takes the same corners for its inset focus ring.
          framed
            ? "w-full rounded-lg px-4 py-3 hover:bg-surface-2 data-panel-open:rounded-b-none"
            : "w-fit rounded-sm py-1",
          triggerClassName
        )}
        {...restTrigger}
      >
        <ChevronRight
          aria-hidden="true"
          className={cn(
            "shrink-0 text-faint transition-transform duration-base ease-out group-data-panel-open/disclosure:text-muted-foreground motion-reduce:transition-none",
            "group-data-panel-open/disclosure:rotate-90",
            size === "sm" ? "size-3" : "size-3.5"
          )}
        />
        {label}
      </CollapsibleTrigger>
      <CollapsibleContent
        data-slot="disclosure-content"
        // Base UI ignores (and warns about) an explicit `keepMounted` beside `hiddenUntilFound`.
        {...(hiddenUntilFound ? { hiddenUntilFound } : { keepMounted })}
        className={cn(framed ? "border-t border-line-soft" : "pt-2", contentClassName)}
        {...restContent}
      >
        {children}
      </CollapsibleContent>
    </Collapsible>
  );
}

export { Disclosure };
