"use client";

import { Tabs as TabsPrimitive } from "@base-ui/react/tabs";
import { useReducedMotionConfig } from "motion/react";
import * as React from "react";

import { cn } from "../lib/utils";
import { SkeletonText } from "./skeleton";

function Tabs({ className, orientation = "horizontal", ...props }: TabsPrimitive.Root.Props) {
  return (
    <TabsPrimitive.Root
      data-slot="tabs"
      data-orientation={orientation}
      orientation={orientation}
      className={cn(
        "group/tabs flex min-w-0 gap-2 data-[orientation=horizontal]:flex-col",
        className
      )}
      {...props}
    />
  );
}

function TabsList({ activateOnFocus = true, className, ...props }: TabsPrimitive.List.Props) {
  return (
    <TabsPrimitive.List
      data-slot="tabs-list"
      activateOnFocus={activateOnFocus}
      className={cn(
        "group/tabs-list inline-flex min-w-0 items-center gap-1 border-b border-line data-[orientation=horizontal]:min-h-tabs-list data-[orientation=horizontal]:shrink-0 data-[orientation=horizontal]:overflow-x-auto data-[orientation=vertical]:h-fit data-[orientation=vertical]:flex-col data-[orientation=vertical]:border-b-0 data-[orientation=vertical]:border-e",
        className
      )}
      {...props}
    />
  );
}

/** A tab's count: the number once it is known, or `"pending"` while it is still being read. */
export type TabsTriggerCount = number | "pending";

export interface TabsTriggerProps extends TabsPrimitive.Tab.Props {
  /**
   * The count after the label. `"pending"` holds the slot with a placeholder, so the tab and the
   * tabs after it do not move when the number arrives; absent shows no count at all. Use
   * `"pending"` only for a count that has not been read yet, never for a refetch.
   */
  count?: TabsTriggerCount;
  /**
   * How many digits the placeholder of a pending count holds, two by default. Set it to the
   * count's usual size: the tab keeps its width when the number has that many digits, and moves by
   * the difference when it does not.
   */
  pendingCountDigits?: number;
  liveLabel?: React.ReactNode;
}

function TabsTrigger({
  className,
  children,
  count,
  pendingCountDigits = 2,
  liveLabel,
  ...props
}: TabsTriggerProps) {
  const reduced = useReducedMotionConfig();
  return (
    <TabsPrimitive.Tab
      data-slot="tabs-trigger"
      className={cn(
        "group/tab relative inline-flex min-h-8 shrink-0 items-center gap-1.5 px-2 text-body font-medium tracking-body whitespace-nowrap text-muted-foreground hover:text-fg focus-visible:outline-none focus-visible:shadow-focus-inset data-[orientation=horizontal]:self-stretch data-[orientation=vertical]:h-full disabled:pointer-events-none disabled:opacity-50 aria-disabled:pointer-events-none aria-disabled:opacity-50 data-[orientation=vertical]:w-full data-[orientation=vertical]:justify-start has-data-[icon=inline-end]:pe-1 has-data-[icon=inline-start]:ps-1 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
        "data-active:bg-transparent data-active:text-fg-strong",
        "after:absolute after:bg-fg-strong after:opacity-0 data-[orientation=horizontal]:after:inset-x-0 data-[orientation=horizontal]:after:bottom-0 data-[orientation=horizontal]:after:h-tab-underline data-[orientation=vertical]:after:inset-y-0 data-[orientation=vertical]:after:-end-px data-[orientation=vertical]:after:w-(--height-tab-underline) data-active:after:opacity-100",
        reduced
          ? "transition-none after:transition-none"
          : "transition-colors duration-base ease-out after:transition-[opacity,scale] after:duration-base after:ease-out motion-reduce:after:transition-none app-motion-safe:data-[orientation=horizontal]:not-data-active:after:scale-x-75 app-motion-safe:data-[orientation=vertical]:not-data-active:after:scale-y-75",
        className
      )}
      {...props}
    >
      <span data-slot="tabs-trigger-label" className="inline-flex min-w-0 items-center">
        {children}
      </span>
      {count !== undefined ? (
        <span
          data-slot="tabs-trigger-count"
          data-pending={count === "pending" || undefined}
          className="inline-flex items-center text-meta font-normal tabular-nums text-subtle group-data-active/tab:text-fg-2"
        >
          {count === "pending" ? (
            <SkeletonText style={{ width: `${Math.max(1, pendingCountDigits)}ch` }} />
          ) : (
            count
          )}
        </span>
      ) : null}
      {liveLabel ? (
        <span
          aria-live="polite"
          data-slot="tabs-trigger-live"
          className="eyebrow inline-flex h-4 items-center gap-1 rounded-pill bg-success-tint px-1.5 text-success"
        >
          <span aria-hidden="true" className="size-1.5 rounded-full bg-success" />
          {liveLabel}
        </span>
      ) : null}
    </TabsPrimitive.Tab>
  );
}

function TabsContent({ className, ...props }: TabsPrimitive.Panel.Props) {
  return (
    <TabsPrimitive.Panel
      data-slot="tabs-content"
      className={cn(
        "flex-1 text-small-body outline-none focus-visible:shadow-focus-inset",
        className
      )}
      {...props}
    />
  );
}

export { Tabs, TabsContent, TabsList, TabsTrigger };
