"use client";

import * as React from "react";

import { XIcon } from "../../icons";
import { cn } from "../../lib/utils";
import { Tooltip, TooltipContent, TooltipTrigger } from "../tooltip";
import {
  TabStripContext,
  useHiddenEdges,
  useTabStrip,
  type TabStripStop,
} from "./hooks/use-tab-strip";

/** A tab names itself when the pointer rests on it, not while it passes. */
const TOOLTIP_DELAY = 600;

export type TabStripColor = 1 | 2 | 3 | 4 | 5 | 6 | 7 | 8;

const GROUP_COLORS: Record<TabStripColor, string> = {
  1: "var(--color-group-1)",
  2: "var(--color-group-2)",
  3: "var(--color-group-3)",
  4: "var(--color-group-4)",
  5: "var(--color-group-5)",
  6: "var(--color-group-6)",
  7: "var(--color-group-7)",
  8: "var(--color-group-8)",
};

function groupStyle(color: TabStripColor, style?: React.CSSProperties): React.CSSProperties {
  return { "--tab-group": GROUP_COLORS[color], ...style } as React.CSSProperties;
}

const GROUP_TINT = "bg-[color-mix(in_oklab,var(--tab-group)_12%,transparent)]";
const GROUP_INK = "text-[color-mix(in_oklab,var(--tab-group)_80%,var(--color-fg))]";

export interface TabStripProps extends Omit<React.ComponentProps<"div">, "children"> {
  /** The accessible name of the tab list. */
  label: string;
  /** Every tab and group name that shows, in strip order. */
  stops: readonly TabStripStop[];
  /** The active tab, or the folded group that holds it. */
  activeStop?: string;
  /** The focused tab closed and no tab is left. Move focus to the next useful control. */
  onEmptied?: () => void;
  /** A control right after the last tab, such as New tab. */
  action?: React.ReactNode;
  /** Controls at the end of the strip, such as a list of all tabs. */
  trail?: React.ReactNode;
  /** `TabStripTab` and `TabStripGroup` elements. */
  children?: React.ReactNode;
}

/**
 * Flat tabs in one row for the pages of one window. Use `Tabs` to change panels in a page. The tabs
 * share the free width. At their minimum width the strip scrolls, and it fades at each edge that
 * hides tabs. Tabs can stand in tinted groups.
 */
function TabStrip({
  label,
  stops,
  activeStop,
  onEmptied,
  action,
  trail,
  className,
  children,
  ...props
}: TabStripProps) {
  const { list, context, tabIds, listProps } = useTabStrip({ stops, activeStop, onEmptied });
  useHiddenEdges(list);
  return (
    <TabStripContext value={context}>
      <div
        data-slot="tab-strip"
        className={cn(
          "@container/tab-strip flex h-full min-w-0 flex-1 items-center gap-1.5",
          className
        )}
        {...props}
      >
        {/* A tab list can own only tabs, and the row also holds group names and buttons. */}
        {tabIds ? (
          <div role="tablist" aria-label={label} aria-owns={tabIds} className="sr-only" />
        ) : null}
        <div
          ref={list}
          data-slot="tab-strip-list"
          className={cn(
            "no-scrollbar flex h-full min-w-0 scroll-px-8 items-center gap-1 overflow-x-auto",
            "data-hidden-left:mask-l-from-[calc(100%-28px)] data-hidden-right:mask-r-from-[calc(100%-28px)]"
          )}
          {...listProps}
        >
          {children}
        </div>
        {action}
        {trail ? (
          <>
            <span className="min-w-0 flex-1" />
            {trail}
          </>
        ) : null}
      </div>
    </TabStripContext>
  );
}

/** Opens the item's context menu from the keyboard. macOS has no native event for the shortcut. */
function openMenuFromKeyboard(event: React.KeyboardEvent<HTMLElement>): boolean {
  if (event.key !== "F10" || !event.shiftKey) return false;
  event.preventDefault();
  const { left, bottom } = event.currentTarget.getBoundingClientRect();
  event.currentTarget.dispatchEvent(
    new MouseEvent("contextmenu", {
      bubbles: true,
      cancelable: true,
      clientX: left,
      clientY: bottom,
    })
  );
  return true;
}

/**
 * One item's part of its group's tray. Each part also covers the gap to the item before it, so the
 * tray reads as one shape while the strip stays one flex row and every tab gets the same width.
 */
function GroupTray({ first }: { first?: boolean }) {
  return (
    <span
      aria-hidden="true"
      data-slot="tab-strip-tray"
      className={cn(
        "pointer-events-none absolute inset-y-[calc(50%-17px)] end-0",
        "group-last/strip-item:rounded-e-[calc(var(--radius-sm)+3px)]",
        GROUP_TINT,
        first
          ? "start-0 rounded-s-[calc(var(--radius-sm)+3px)]"
          : "-start-1 group-last/strip-item:-end-[3px]"
      )}
    />
  );
}

const InGroupContext = React.createContext(false);

export interface TabStripGroupProps extends Omit<React.ComponentProps<"div">, "color"> {
  /** The accessible name, with the number of tabs. */
  label: string;
  /** The identity of the group. It never tells a state. */
  color: TabStripColor;
}

/**
 * Tabs that belong together, on one tray in the group's color: a `TabStripGroupName`, then its tabs.
 * The group has no box of its own, so its tabs share the width of the strip with all others.
 */
function TabStripGroup({ label, color, className, style, ...props }: TabStripGroupProps) {
  return (
    <InGroupContext value>
      <div
        role="group"
        aria-label={label}
        data-slot="tab-strip-group"
        className={cn("group/strip-group contents", className)}
        style={groupStyle(color, style)}
        {...props}
      />
    </InGroupContext>
  );
}

export interface TabStripGroupNameProps extends Omit<
  React.ComponentProps<"span">,
  "onToggle" | "children"
> {
  value: string;
  name: string;
  /** The accessible name: the group's name, count and mark. */
  label: string;
  folded?: boolean;
  /** Shows while the group is folded. */
  count?: React.ReactNode;
  /** The strongest state of the hidden tabs. Shows while the group is folded. */
  mark?: React.ReactNode;
  tooltip?: React.ReactNode;
  onToggle: () => void;
}

/** The name of a group. It folds and unfolds the group. A long name is cut before a page title is. */
function TabStripGroupName({
  value,
  name,
  label,
  folded = false,
  count,
  mark,
  tooltip,
  onToggle,
  className,
  ...props
}: TabStripGroupNameProps) {
  const { tabStop } = React.use(TabStripContext);
  return (
    <span
      {...props}
      data-slot="tab-strip-group-name"
      data-tab-strip-item=""
      className={cn(
        "group/strip-item relative flex h-full shrink-0 items-center ps-[3px]",
        "group-[:not(:first-child)]/strip-group:ms-2",
        folded && "pe-[3px]",
        className
      )}
    >
      <GroupTray first />
      <Tooltip>
        <TooltipTrigger
          delay={TOOLTIP_DELAY}
          render={
            <button
              type="button"
              data-tab-strip-stop={value}
              tabIndex={tabStop === value ? 0 : -1}
              aria-expanded={!folded}
              aria-label={label}
              className={cn(
                "relative flex h-7 items-center gap-1.5 rounded-sm px-2 text-meta font-medium whitespace-nowrap outline-none",
                "transition-[background-color] duration-fast focus-visible:shadow-focus-inset",
                "hover:bg-[color-mix(in_oklab,var(--tab-group)_16%,transparent)]",
                GROUP_INK
              )}
              onClick={onToggle}
              onKeyDown={openMenuFromKeyboard}
            />
          }
        >
          <span className="max-w-22 truncate @max-[1400px]/tab-strip:max-w-16">{name}</span>
          {folded && count !== undefined ? <span className="tabular-nums"> {count}</span> : null}
          {folded ? mark : null}
        </TooltipTrigger>
        {tooltip ? (
          <TooltipContent side="bottom" className="block max-w-72 space-y-0.5">
            {tooltip}
          </TooltipContent>
        ) : null}
      </Tooltip>
    </span>
  );
}

export interface TabStripTabProps extends Omit<
  React.ComponentProps<"span">,
  "title" | "onSelect" | "children"
> {
  value: string;
  title: string;
  /** The accessible name: the title, the group and every state that the tab shows. */
  label: string;
  icon: React.ReactNode;
  active?: boolean;
  /** Shows the icon alone, with the mark in its corner. */
  pinned?: boolean;
  /** `quiet` for a page that is not loaded, `strong` for one that waits for a look. */
  tone?: "default" | "quiet" | "strong";
  mark?: React.ReactNode;
  /** `TabStripAction` buttons before Close. */
  actions?: React.ReactNode;
  tooltip?: React.ReactNode;
  dragging?: boolean;
  onSelect: () => void;
  /** Adds the close button, Delete and middle-click. A pinned tab closes only with Delete. */
  onClose?: () => void;
  closeLabel?: string;
}

const TAB_INK = {
  default: "text-fg-2",
  quiet: "text-[color-mix(in_oklab,var(--color-subtle)_90%,var(--color-fg))]",
  strong: "text-fg",
} as const;

/** A hairline between two inactive tabs. A plate is already an edge, so it draws none beside it. */
const HAIRLINE = cn(
  "before:absolute before:-start-[2.5px] before:hidden before:h-3.5 before:w-px before:bg-fg/18",
  "not-data-active:[[data-slot=tab-strip-tab]:not([data-active]):not([data-pinned])+&]:before:block"
);

/** What a tab shows: its icon, title and mark. A pinned tab keeps the icon, with the mark on it. */
function TabFace({
  title,
  icon,
  mark,
  pinned,
}: Pick<TabStripTabProps, "title" | "icon" | "mark" | "pinned">) {
  if (pinned) {
    return (
      <span className="relative grid size-4 shrink-0 place-items-center">
        {icon}
        {mark ? (
          <span className="absolute -end-1 -top-1 grid place-items-center rounded-pill bg-canvas p-px">
            {mark}
          </span>
        ) : null}
      </span>
    );
  }
  return (
    <>
      <span className="grid size-4 shrink-0 place-items-center">{icon}</span>
      <span className="min-w-0 flex-1 truncate">{title}</span>
      {mark ? <span className="grid shrink-0">{mark}</span> : null}
    </>
  );
}

/** The buttons at the end of a tab. Only the active tab shows its close button at rest. */
function TabActions({
  actions,
  active,
  onClose,
  closeLabel,
}: Pick<TabStripTabProps, "actions" | "active" | "onClose" | "closeLabel">) {
  if (!actions && !onClose) return null;
  return (
    <span className="flex shrink-0 items-center pe-1 empty:hidden">
      {actions}
      {onClose ? (
        <TabStripAction
          aria-label={closeLabel}
          className={cn(
            "text-subtle",
            !active && "hidden group-hover/strip-item:grid group-data-dragging/strip-item:hidden"
          )}
          onClick={onClose}
        >
          <XIcon aria-hidden="true" className="size-3" />
        </TabStripAction>
      ) : null}
    </span>
  );
}

/** One page of the strip. The rest props go to its box, so it can be the trigger of a context menu. */
function TabStripTab({
  value,
  title,
  label,
  icon,
  active = false,
  pinned = false,
  tone = "default",
  mark,
  actions,
  tooltip,
  dragging = false,
  onSelect,
  onClose,
  closeLabel,
  className,
  ...props
}: TabStripTabProps) {
  const { tabStop, tabId } = React.use(TabStripContext);
  const inGroup = React.use(InGroupContext);

  const handleKeyDown = (event: React.KeyboardEvent<HTMLElement>) => {
    if (openMenuFromKeyboard(event)) return;
    if (!onClose || (event.key !== "Delete" && event.key !== "Backspace")) return;
    event.preventDefault();
    onClose();
  };
  const handleAuxClick = (event: React.MouseEvent) => {
    if (event.button !== 1 || pinned || !onClose) return;
    event.preventDefault();
    onClose();
  };

  return (
    <span
      {...props}
      data-slot="tab-strip-tab"
      data-tab-strip-item=""
      data-active={active ? "" : undefined}
      data-pinned={pinned ? "" : undefined}
      data-dragging={dragging ? "" : undefined}
      className={cn(
        "group/strip-item relative flex h-full items-center",
        pinned ? "w-8 shrink-0" : "w-52 shrink",
        !pinned && (active ? "min-w-36" : "min-w-28"),
        inGroup && "last:me-[3px]",
        HAIRLINE,
        className
      )}
    >
      {inGroup ? <GroupTray /> : null}
      <span
        className={cn(
          "relative flex h-7 w-full min-w-0 items-center rounded-sm text-small-body select-none",
          "transition-[background-color,color] duration-fast has-[[role=tab]:focus-visible]:shadow-focus-inset",
          active
            ? "bg-selected font-medium text-fg"
            : cn("hover:bg-fg/8 hover:text-fg", TAB_INK[tone]),
          dragging && "opacity-40"
        )}
      >
        <Tooltip>
          <TooltipTrigger
            id={tabId(value)}
            delay={TOOLTIP_DELAY}
            render={
              <button
                type="button"
                role="tab"
                aria-label={label}
                aria-selected={active}
                data-tab-strip-stop={value}
                tabIndex={tabStop === value ? 0 : -1}
                className={cn(
                  "flex h-full min-w-0 flex-1 items-center gap-2 rounded-[inherit] text-start outline-none",
                  pinned ? "justify-center" : "px-2"
                )}
                onClick={onSelect}
                onKeyDown={handleKeyDown}
                onAuxClick={handleAuxClick}
              />
            }
          >
            <TabFace title={title} icon={icon} mark={mark} pinned={pinned} />
          </TooltipTrigger>
          {tooltip ? (
            <TooltipContent side="bottom" className="block max-w-72 space-y-0.5">
              {tooltip}
            </TooltipContent>
          ) : null}
        </Tooltip>
        {pinned ? null : (
          <TabActions actions={actions} active={active} onClose={onClose} closeLabel={closeLabel} />
        )}
      </span>
    </span>
  );
}

/**
 * A small button in a tab. It is outside the keyboard order, because the strip has one tab stop:
 * give each action a second way, such as a key or a menu item.
 */
function TabStripAction({ className, onPointerDown, ...props }: React.ComponentProps<"button">) {
  return (
    <button
      type="button"
      tabIndex={-1}
      data-slot="tab-strip-action"
      className={cn(
        "grid size-5 shrink-0 place-items-center rounded-xs text-fg-2 hover:bg-fg/10 hover:text-fg",
        className
      )}
      onPointerDown={event => {
        // A press on an action never starts a drag of its tab.
        event.stopPropagation();
        onPointerDown?.(event);
      }}
      {...props}
    />
  );
}

export interface TabStripGroupLabelProps extends Omit<React.ComponentProps<"span">, "color"> {
  color: TabStripColor;
}

/** A group's name in a list, on the tint of its tray: one look for one group. */
function TabStripGroupLabel({ color, className, style, ...props }: TabStripGroupLabelProps) {
  return (
    <span
      data-slot="tab-strip-group-label"
      className={cn(
        "block min-w-0 truncate rounded-xs px-1.5 py-0.5",
        GROUP_TINT,
        GROUP_INK,
        className
      )}
      style={groupStyle(color, style)}
      {...props}
    />
  );
}

export {
  TabStrip,
  TabStripAction,
  TabStripGroup,
  TabStripGroupLabel,
  TabStripGroupName,
  TabStripTab,
};
export type { TabStripStop };
