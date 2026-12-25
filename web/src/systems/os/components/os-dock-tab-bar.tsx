import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { useCallback, useLayoutEffect, useRef, useState } from "react";

import { PillCount, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";
import { Volume2 } from "@compozy/ui/icons";

import { observeEdgeFade } from "@/lib/edge-fade";
import { cn } from "@/lib/utils";
import { useIntentPreload } from "@/hooks/use-intent-preload";

import { dockTabStopId, moveDockRovingFocus } from "../lib/dock-roving-focus";
import { dockItemAccessibleName, type OsDockItemData } from "../lib/os-dock-model";
import { DockIcon } from "./os-dock-icons";

/** Counts cap at "9+" without collapsing the zero/non-zero distinction. */
function TabBarItem({
  item,
  tabStop,
  onFocusItem,
  onSelect,
  onPreload,
  disabled,
}: {
  item: OsDockItemData;
  tabStop: boolean;
  onFocusItem: (id: string) => void;
  onSelect: (id: string) => void;
  onPreload?: (id: string) => void | Promise<unknown>;
  disabled?: boolean;
}) {
  const locale = useLocale();

  const preload = useCallback(() => onPreload?.(item.id), [item.id, onPreload]);
  const intent = useIntentPreload(preload, !!onPreload && !disabled);
  const buttonRef = useRef<HTMLButtonElement>(null);
  useLayoutEffect(() => {
    if (item.active) buttonRef.current?.scrollIntoView?.({ inline: "nearest", block: "nearest" });
  }, [item.active]);
  const badge = item.pendingLogins ?? item.badge;
  const state = item.running ? "running" : "closed";
  const button = (
    <button
      {...intent}
      ref={buttonRef}
      type="button"
      data-slot="os-dock-item"
      data-app={item.id}
      data-state={state}
      aria-label={dockItemAccessibleName(item, locale)}
      aria-current={item.active ? "true" : undefined}
      tabIndex={tabStop ? 0 : -1}
      disabled={disabled}
      className={cn(
        "relative grid size-rail-item shrink-0 place-items-center rounded-lg text-muted-foreground",
        "transition-[background-color,color,box-shadow] duration-base ease-spring",
        "enabled:hover:bg-rail-hover enabled:hover:text-fg focus-visible:shadow-focus-inset focus-visible:outline-none disabled:cursor-not-allowed disabled:text-disabled",
        item.active && "bg-rail-selected text-fg hover:bg-rail-selected"
      )}
      onFocus={() => {
        onFocusItem(item.id);
        intent.onFocus();
      }}
      onClick={() => onSelect(item.id)}
    >
      <DockIcon name={item.icon} className="size-4.5" />
      {badge ? (
        <PillCount
          data-slot="os-dock-badge"
          count={badge}
          tone="attn"
          solid
          className="absolute top-0.75 end-0.75 ring-2 ring-rail"
        />
      ) : null}
      {item.audible && !badge ? (
        <Volume2
          data-slot="os-dock-sound"
          aria-hidden="true"
          className="absolute end-0.75 top-0.75 size-3.5 rounded-full bg-rail p-0.5 text-fg"
        />
      ) : null}
      <span
        data-slot="os-dock-indicator"
        aria-hidden="true"
        className={cn(
          "absolute -bottom-1.5 left-1/2 -translate-x-1/2 rounded-full transition-opacity duration-base",
          state === "closed" ? "opacity-0" : "opacity-100",
          "size-1",
          item.active ? "bg-fg" : "bg-muted-foreground"
        )}
      />
    </button>
  );
  if (item.pendingLogins === undefined) return button;
  return (
    <Tooltip>
      <TooltipTrigger render={button} />
      <TooltipContent side="top">{dockItemAccessibleName(item, locale)}</TooltipContent>
    </Tooltip>
  );
}

export interface OsDockTabBarProps extends Omit<React.ComponentProps<"div">, "onSelect"> {
  items: OsDockItemData[];
  onSelect: (id: string) => void;
  onPreload?: (id: string) => void | Promise<unknown>;
  disabled?: boolean;
  /** Shell controls after the launchers (the rail foot, which compact hides). */
  trailing?: React.ReactNode;
}

/**
 * Compact (<960px) dock: a full-width bottom tab bar in its own shell-grid row
 * below the desktop, in the rail's item grammar laid out horizontally — a
 * scrollable launcher strip with full parity, then the rail-foot controls
 * behind a hairline. Safe-area aware.
 */
export function OsDockTabBar({
  items,
  onSelect,
  onPreload,
  disabled,
  trailing,
  className,
  ...props
}: OsDockTabBarProps) {
  const locale = useLocale();
  const [focusedId, setFocusedId] = useState<string | null>(null);
  const tabStopId = dockTabStopId(items, focusedId);
  return (
    <div
      data-slot="os-dock-tabbar"
      className={cn(
        "flex items-stretch border-t border-line bg-rail pb-[env(safe-area-inset-bottom,0px)]",
        className
      )}
      {...props}
    >
      <nav
        ref={observeEdgeFade}
        aria-label={m.shell_dock({}, { locale })}
        className="no-scrollbar flex min-w-0 flex-1 scroll-px-6 items-center gap-1.5 overflow-x-auto overscroll-x-contain px-2 py-2"
        style={{ paddingInlineStart: "calc(var(--spacing) * 2 + env(safe-area-inset-left, 0px))" }}
        onKeyDown={event => moveDockRovingFocus(event, "horizontal")}
      >
        {items.map(item => (
          <TabBarItem
            key={item.id}
            item={item}
            tabStop={item.id === tabStopId}
            onFocusItem={setFocusedId}
            onSelect={onSelect}
            onPreload={onPreload}
            disabled={disabled}
          />
        ))}
      </nav>
      {trailing ? (
        <div
          data-slot="os-dock-tabbar-trailing"
          className="flex shrink-0 items-center gap-1.5 border-s border-line py-2 ps-2"
          style={{
            paddingInlineEnd: "calc(var(--spacing) * 2 + env(safe-area-inset-right, 0px))",
          }}
        >
          {trailing}
        </div>
      ) : null}
    </div>
  );
}
