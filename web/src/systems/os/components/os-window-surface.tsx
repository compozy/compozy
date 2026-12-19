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
import { ArrowUpRight, X } from "@compozy/ui/icons";
import * as React from "react";

import { cn } from "@/lib/utils";

export function OsWindowToolbar({
  controls,
  onPointerDown,
}: {
  controls?: React.ReactNode;
  onPointerDown?: React.PointerEventHandler<HTMLElement>;
}) {
  const slot = useTopbarSlotValue();
  if (!slot?.toolbar && !controls) return null;
  return (
    <div
      data-slot="os-window-toolbar"
      onPointerDown={onPointerDown}
      className={cn(
        "no-scrollbar flex h-window-toolbar shrink-0 items-center gap-2.5 overflow-x-auto border-b border-line bg-canvas px-3",
        "[&_[data-slot=listing-toolbar]]:w-full [&_[data-slot=listing-toolbar]:not([data-wrap=true])]:flex-nowrap",
        // Reserve space for the body in short splits. Start alignment keeps the first row reachable.
        "has-[>[data-wrap=true]]:h-auto has-[>[data-wrap=true]]:min-h-window-toolbar has-[>[data-wrap=true]]:max-h-[50%] has-[>[data-wrap=true]]:items-start has-[>[data-wrap=true]]:overflow-y-auto has-[>[data-wrap=true]]:py-2"
      )}
    >
      {slot?.toolbar}
      {controls}
    </div>
  );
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
    const scrollTarget = event.target;
    if (!(scrollTarget instanceof HTMLElement)) return;
    onScrolled(scrollTarget.scrollTop > 2);
  };

  return (
    <div
      data-slot="os-window-body"
      className="flex min-h-0 flex-1 flex-col overflow-auto bg-canvas"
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

/**
 * One window's head, toolbar and body. The head carries the window's identity and its controls:
 * Close, and inside a split "Move to new tab" (US-018.AC-2). There is no minimize or zoom.
 */
export interface OsWindowSurfaceProps extends Omit<React.ComponentProps<"section">, "title"> {
  title: React.ReactNode;
  glyph?: React.ReactNode;
  /** Host context before the identity: the item's project in the All projects desktop. */
  leading?: React.ReactNode;
  focused?: boolean;
  /** Closes this window; omitted renders a head without controls. */
  onClose?: () => void;
  /** Inside a split: "Move to new tab" gives the window its own tab. Omitted outside a split. */
  onUnsplit?: () => void;
  /** Starts a drag by the head: the window moves inside its split, or its tab moves. */
  onHeadPointerDown?: (event: React.PointerEvent<HTMLElement>) => void;
  /** A page with its identity in the tab strip can host window controls in its toolbar. */
  controlsInToolbar?: boolean;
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
  onUnsplit,
  onHeadPointerDown,
  controlsInToolbar = false,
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
    onClose || onUnsplit ? (
      <span
        className={cn("flex items-center gap-0.5", controlsInToolbar && "shrink-0")}
        data-slot="os-window-controls"
      >
        {onUnsplit ? (
          <OsWindowHeadControl label={m.shell_move_to_new_tab({}, { locale })} onClick={onUnsplit}>
            <ArrowUpRight aria-hidden="true" className="size-3.75" />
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
        {!controlsInToolbar && (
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
        )}
        <OsWindowToolbar
          controls={controlsInToolbar ? controls : undefined}
          onPointerDown={controlsInToolbar ? onHeadPointerDown : undefined}
        />
        <OsWindowBody onScrolled={setScrolled} transitionName={bodyTransitionName}>
          {children}
        </OsWindowBody>
      </TopbarSlotProvider>
    </section>
  );
}
