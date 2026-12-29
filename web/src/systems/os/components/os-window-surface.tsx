import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  Topbar,
  TopbarSlotProvider,
  useTopbarSlotValue,
  type TopbarSlotStore,
} from "@compozy/ui";
import { ArrowUpRight, Minus, X } from "@compozy/ui/icons";
import * as React from "react";

import { observeEdgeFade } from "@/lib/edge-fade";
import { isInNestedScroller, scrollsVertically } from "@/lib/scroll-owner";
import { cn } from "@/lib/utils";

export function OsWindowToolbar() {
  const slot = useTopbarSlotValue();
  if (!slot?.toolbar) return null;
  return (
    <div
      data-slot="os-window-toolbar"
      // A strip wider than the window scrolls to the side, and the fade shows that more follows.
      ref={observeEdgeFade}
      className={cn(
        "no-scrollbar flex h-window-toolbar shrink-0 items-center gap-2.5 overflow-x-auto border-b border-line bg-canvas px-3",
        "[&_[data-slot=listing-toolbar]]:w-full [&_[data-slot=listing-toolbar]:not([data-wrap=true])]:flex-nowrap",
        // Reserve space for the body in short splits. Start alignment keeps the first row reachable.
        "has-[>[data-wrap=true]]:h-auto has-[>[data-wrap=true]]:min-h-window-toolbar has-[>[data-wrap=true]]:max-h-[50%] has-[>[data-wrap=true]]:items-start has-[>[data-wrap=true]]:overflow-y-auto has-[>[data-wrap=true]]:py-2"
      )}
    >
      {slot.toolbar}
    </div>
  );
}

/** Where each scroller in a window body was at its last scroll event. */
const observedScrollTops = new WeakMap<Element, number>();

/** Whether a scroll event moved its scroller up or down: a sideways scroll leaves the offset. */
function movedVertically(scroller: HTMLElement): boolean {
  const moved = scroller.scrollTop !== (observedScrollTops.get(scroller) ?? 0);
  observedScrollTops.set(scroller, scroller.scrollTop);
  return moved;
}

function OsWindowBody({
  children,
  onScrolled,
  transitionName,
}: {
  children: React.ReactNode;
  onScrolled: (scrolled: boolean) => void;
  transitionName?: string;
}) {
  const handleScroll = (event: React.UIEvent<HTMLDivElement>) => {
    const body = event.currentTarget;
    const scroller = event.target;
    // React also reports the scroll of a menu that the content portals out of the window.
    if (!(scroller instanceof HTMLElement) || !body.contains(scroller)) return;
    if (!movedVertically(scroller)) return;
    // A box inside the content that scrolls (a tool output) says nothing about the content's edge.
    const nested =
      scroller !== body &&
      (scrollsVertically(body) || isInNestedScroller(scroller.parentElement, body));
    if (!nested) onScrolled(scroller.scrollTop > 2);
  };

  return (
    <div
      data-slot="os-window-body"
      // `window` is the width that a page answers to, for example its gutter (PAGE_CONTENT_GUTTER).
      className="@container/window flex min-h-0 flex-1 flex-col overflow-auto bg-canvas"
      // Named only while a window-manager drill runs (tokens-runtime.css): a permanent name made
      // every in-window <ViewTransition> also capture and cross-fade the whole body.
      data-view-transition-body={transitionName}
      onScrollCapture={handleScroll}
    >
      {children}
    </div>
  );
}

/** One quiet icon control in the window head, labelled by its tooltip. */
function OsWindowHeadControl({
  label,
  onClick,
  children,
}: {
  label: string;
  onClick?: () => void;
  children: React.ReactNode;
}) {
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <Button
            type="button"
            variant="quiet"
            size="icon-sm"
            aria-label={label}
            data-slot="os-window-control"
            onClick={onClick}
            onPointerDown={event => event.stopPropagation()}
          />
        }
      >
        {children}
      </TooltipTrigger>
      <TooltipContent side="bottom">{label}</TooltipContent>
    </Tooltip>
  );
}

/** One window's head, toolbar and body. */
export interface OsWindowSurfaceProps extends Omit<React.ComponentProps<"section">, "title"> {
  title: React.ReactNode;
  glyph?: React.ReactNode;
  /** Host context before the identity: the item's project in the All projects desktop. */
  leading?: React.ReactNode;
  focused?: boolean;
  /** Closes this window through the app's close guard. */
  onClose?: () => void;
  /** Removes the window from the layout and leaves the terminal running. */
  onHideTerminal?: () => void;
  /** Inside a split: "Move to new tab" gives the window its own tab. Omitted outside a split. */
  onUnsplit?: () => void;
  /** Starts a drag by the head: the window moves inside its split, or its tab moves. */
  onHeadPointerDown?: (event: React.PointerEvent<HTMLElement>) => void;
  headClassName?: string;
  slotStore?: TopbarSlotStore;
  /**
   * `view-transition-name` the body takes during a window-manager drill (`drill-in` /
   * `drill-out` transition types) and only then. Only the focused, visible window may
   * carry one — names must be unique per document or the transition aborts.
   */
  bodyTransitionName?: string;
}

export function OsWindowSurface({
  title,
  glyph,
  leading,
  focused = true,
  onClose,
  onHideTerminal,
  onUnsplit,
  onHeadPointerDown,
  headClassName,
  slotStore,
  bodyTransitionName,
  className,
  children,
  ...props
}: OsWindowSurfaceProps) {
  const locale = useLocale();
  const [scrolled, setScrolled] = React.useState(false);
  const controls =
    onClose || onUnsplit || onHideTerminal ? (
      <span className="flex items-center gap-0.5" data-slot="os-window-controls">
        {onUnsplit ? (
          <OsWindowHeadControl label={m.shell_move_to_new_tab({}, { locale })} onClick={onUnsplit}>
            <ArrowUpRight aria-hidden="true" className="size-3.75" />
          </OsWindowHeadControl>
        ) : null}
        {onHideTerminal ? (
          <OsWindowHeadControl
            label={m.shell_hide_terminal({}, { locale })}
            onClick={onHideTerminal}
          >
            <Minus aria-hidden="true" className="size-3.75" />
          </OsWindowHeadControl>
        ) : null}
        {onClose ? (
          <OsWindowHeadControl label={m.shell_close_window({}, { locale })} onClick={onClose}>
            <X aria-hidden="true" className="size-3.75" />
          </OsWindowHeadControl>
        ) : null}
      </span>
    ) : undefined;

  return (
    <section
      data-slot="os-window-surface"
      className={cn("flex min-h-0 flex-1 flex-col overflow-hidden bg-canvas", className)}
      {...props}
    >
      <TopbarSlotProvider store={slotStore}>
        <Topbar
          data-slot="os-window-head"
          data-scrolled={scrolled ? "" : undefined}
          onPointerDown={onHeadPointerDown}
          controls={controls}
          title={title}
          glyph={glyph}
          leading={leading}
          className={cn(
            scrolled && "border-line-strong",
            onHeadPointerDown && "cursor-grab active:cursor-grabbing",
            !focused &&
              "[&_[data-slot=topbar-identity]]:opacity-55 [&_[data-slot=topbar-trailing]]:opacity-55",
            headClassName
          )}
        />
        <OsWindowToolbar />
        <OsWindowBody onScrolled={setScrolled} transitionName={bodyTransitionName}>
          {children}
        </OsWindowBody>
      </TopbarSlotProvider>
    </section>
  );
}
