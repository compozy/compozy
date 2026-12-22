/**
 * One page in the Browser's tab strip. It is flat and lighter than an OS tab: no tile and no plate
 * at rest, the site icon and the page title only. The title stays readable at every width: the tab
 * stops at 112px, then the strip scrolls. A pinned tab is its icon, with the mark on the corner.
 */
import { Pin, Volume2, VolumeOff, X } from "@compozy/ui/icons";
import type { ComponentProps, KeyboardEvent, MouseEvent } from "react";
import {
  ContextMenu,
  ContextMenuTrigger,
  Spinner,
  StateGlyph,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  cn,
} from "@compozy/ui";

import type { Browser } from "./hooks/use-browser";
import { hostOf, pageSummary, type Page, type PageGroup } from "./model";
import { SiteIcon } from "./site-icon";
import { TabMenuContent } from "./tab-menu";

function PageMark({ page }: { page: Page }) {
  if (page.needsYou) return <StateGlyph aria-hidden="true" size="sm" state="attention" />;
  if (page.acting) return <StateGlyph aria-hidden="true" size="sm" state="running" />;
  if (page.unseen) return <span aria-hidden="true" className="size-1.5 rounded-pill bg-fg" />;
  return null;
}

function hasMark(page: Page): boolean {
  return Boolean(page.needsYou || page.acting || page.unseen);
}

function TabIcon({ page }: { page: Page }) {
  return (
    <span className="relative grid size-4 shrink-0 place-items-center">
      {page.loading ? (
        <Spinner className="size-3.5" />
      ) : (
        <span className={cn("grid", page.asleep && "opacity-45 grayscale")}>
          <SiteIcon site={page.site} />
        </span>
      )}
      {page.pinned && hasMark(page) ? (
        <span className="absolute -top-1 -right-1 grid place-items-center rounded-pill bg-canvas p-px">
          <PageMark page={page} />
        </span>
      ) : null}
    </span>
  );
}

function SoundButton({ page, onToggle }: { page: Page; onToggle: () => void }) {
  if (!page.sound) return null;
  const Icon = page.sound === "muted" ? VolumeOff : Volume2;
  return (
    <button
      type="button"
      tabIndex={-1}
      aria-label={page.sound === "muted" ? "Unmute tab" : "Mute tab"}
      className="grid size-5 shrink-0 place-items-center rounded-xs text-fg-2 hover:bg-fg/10 hover:text-fg"
      onClick={onToggle}
    >
      <Icon aria-hidden="true" className="size-3.25" />
    </button>
  );
}

function CloseButton({ active, onClose }: { active: boolean; onClose: () => void }) {
  return (
    <button
      type="button"
      tabIndex={-1}
      aria-label="Close tab"
      className={cn(
        "size-5 shrink-0 place-items-center rounded-xs text-subtle hover:bg-fg/10 hover:text-fg",
        active ? "grid" : "hidden group-hover/page:grid"
      )}
      onClick={onClose}
      onPointerDown={event => event.stopPropagation()}
    >
      <X aria-hidden="true" className="size-3" />
    </button>
  );
}

export interface StripTabProps {
  page: Page;
  group?: PageGroup;
  browser: Browser;
  readOnly?: boolean;
  menuOpen?: boolean;
  dragging?: boolean;
  /** Draws a hairline between this tab and the one before it. */
  divided?: boolean;
  /** The last tab of its group closes the tray. */
  last?: boolean;
  /** The roving tab stop of the strip. */
  tabStop: boolean;
  onDrag?: (id: string | null) => void;
  onDragOverPage?: (id: string) => void;
}

/**
 * One item's part of the group's tray: a soft tint behind the label and its tabs. Each part also
 * covers the gap to the item before it, so the tray reads as one shape while the strip stays one
 * flex row and every tab gets the same width.
 */
export function GroupTray({ start, end }: { start?: boolean; end?: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "pointer-events-none absolute inset-y-[calc(50%-17px)] bg-[color-mix(in_oklab,var(--group)_12%,transparent)]",
        start ? "left-0 rounded-l-[9px]" : "-left-1",
        end && "rounded-r-[9px]",
        end && !start ? "-right-[3px]" : "right-0"
      )}
    />
  );
}

function itemClass(page: Page, active: boolean) {
  if (page.pinned) return "w-8 shrink-0";
  return active ? "w-52 min-w-36 shrink" : "w-52 min-w-28 shrink";
}

function plateClass(page: Page, active: boolean, dragging: boolean | undefined) {
  return cn(
    "group/page relative flex h-7 w-full items-center rounded-sm text-small-body select-none",
    "transition-[background-color,color] duration-fast has-[[role=tab]:focus-visible]:shadow-focus-ring",
    active
      ? "bg-selected font-medium text-fg"
      : cn("hover:bg-fg/8 hover:text-fg", page.asleep ? "text-subtle" : "text-fg-2"),
    !active && page.unseen && "text-fg",
    dragging && "opacity-40"
  );
}

export function StripTab({
  page,
  group,
  browser,
  readOnly,
  menuOpen,
  dragging,
  divided,
  last,
  tabStop,
  onDrag,
  onDragOverPage,
}: StripTabProps) {
  const active = page.id === browser.activeId;
  const close = () => browser.close([page.id]);
  const onKeyDown = (event: KeyboardEvent) => {
    if ((event.key === "Delete" || event.key === "Backspace") && !readOnly) {
      event.preventDefault();
      close();
    }
  };
  const onAuxClick = (event: MouseEvent) => {
    if (event.button === 1 && !readOnly && !page.pinned) close();
  };
  const trigger: ComponentProps<"div"> = {
    className: plateClass(page, active, dragging),
    draggable: !readOnly,
    onDragStart: () => onDrag?.(page.id),
    onDragEnd: () => onDrag?.(null),
    onDragOver: event => {
      event.preventDefault();
      onDragOverPage?.(page.id);
    },
  };
  return (
    <span
      className={cn(
        "relative flex h-full items-center",
        itemClass(page, active),
        group && last && "mr-[3px]"
      )}
    >
      {group ? <GroupTray end={last} /> : null}
      {divided ? (
        <span aria-hidden="true" className="absolute -left-[2.5px] h-3.5 w-px bg-fg/18" />
      ) : null}
      <ContextMenu defaultOpen={menuOpen}>
        <ContextMenuTrigger render={<div {...trigger} data-slot="browser-strip-tab" />}>
          <Tooltip>
            <TooltipTrigger
              delay={600}
              render={
                <button
                  type="button"
                  role="tab"
                  aria-label={pageSummary(page, group)}
                  aria-selected={active}
                  data-strip-item=""
                  tabIndex={tabStop ? 0 : -1}
                  className={cn(
                    "flex h-full min-w-0 flex-1 items-center gap-2 rounded-[inherit] text-left outline-none",
                    page.pinned ? "justify-center" : "px-2"
                  )}
                  onClick={() => browser.select(page.id)}
                  onKeyDown={onKeyDown}
                  onAuxClick={onAuxClick}
                />
              }
            >
              <TabIcon page={page} />
              {page.pinned ? null : (
                <>
                  <span className="min-w-0 flex-1 truncate">{page.title}</span>
                  <span className={cn("grid shrink-0", !hasMark(page) && "hidden")}>
                    <PageMark page={page} />
                  </span>
                </>
              )}
            </TooltipTrigger>
            <TooltipContent side="bottom" className="block max-w-72 space-y-0.5">
              <p className="flex items-center gap-1.5 font-medium">
                {page.pinned ? <Pin className="size-3" /> : null}
                <span className="truncate">{page.title}</span>
              </p>
              <p className="truncate text-micro text-muted-foreground">
                {[hostOf(page.url), group?.name, page.asleep && "Asleep"]
                  .filter(Boolean)
                  .join(" · ")}
              </p>
            </TooltipContent>
          </Tooltip>
          {page.pinned ? null : (
            <span className="flex shrink-0 items-center pr-1 empty:hidden">
              <SoundButton
                page={page}
                onToggle={() =>
                  browser.patch(page.id, { sound: page.sound === "muted" ? "playing" : "muted" })
                }
              />
              {readOnly ? null : <CloseButton active={active} onClose={close} />}
            </span>
          )}
        </ContextMenuTrigger>
        <TabMenuContent page={page} browser={browser} readOnly={readOnly} />
      </ContextMenu>
    </span>
  );
}
