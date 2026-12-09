/**
 * Generic extension session panel frame (S2/S3 host chrome).
 * Carries title row with close button, header slot, `LaneTabs`, scrolling body, and optional sticky footer.
 * Escape closes the panel only when focus is inside the panel.
 */
import { X } from "@compozy/ui/icons";
import { useRef, type KeyboardEvent, type ReactNode } from "react";

import { Button, LaneTabs, cn, type LaneTabsItem } from "@compozy/ui";

import { useHorizontalTabScroll } from "./hooks/use-horizontal-tab-scroll";

export interface PanelFrameTab<T extends string = string> extends LaneTabsItem<T> {
  /** Destination URL when clicking this tab navigates to another screen in the gallery. */
  href?: string;
}

export interface PanelFrameProps<T extends string = string> {
  title: ReactNode;
  icon?: ReactNode;
  titleAccessory?: ReactNode;
  header?: ReactNode;
  tabs?: readonly PanelFrameTab<T>[];
  activeTab?: T;
  onTabChange?: (next: T) => void;
  onClose?: () => void;
  /** When false, children manage their own scroll container (e.g. a virtualized list). */
  scrollBody?: boolean;
  footer?: ReactNode;
  children: ReactNode;
  className?: string;
}

export function PanelFrame<T extends string = string>({
  title,
  icon,
  titleAccessory,
  header,
  tabs,
  activeTab,
  onTabChange,
  onClose,
  scrollBody = true,
  footer,
  children,
  className,
}: PanelFrameProps<T>) {
  const tabRowRef = useRef<HTMLDivElement>(null);
  const tabLayoutKey = tabs
    ?.map(item => `${item.value}:${item.count === undefined ? "" : String(item.count)}`)
    .join("|");
  const { canScrollLeft, canScrollRight } = useHorizontalTabScroll(
    tabRowRef,
    activeTab,
    tabLayoutKey
  );

  const tabEdgeFadeClass =
    canScrollLeft && canScrollRight
      ? "[mask-image:linear-gradient(to_right,transparent,black_20px,black_calc(100%_-_20px),transparent)]"
      : canScrollRight
        ? "[mask-image:linear-gradient(to_right,black_0,black_calc(100%_-_20px),transparent)]"
        : canScrollLeft
          ? "[mask-image:linear-gradient(to_right,transparent,black_20px,black_100%)]"
          : "";

  const handleTabChange = (next: T) => {
    if (onTabChange) {
      onTabChange(next);
      return;
    }
    const target = tabs?.find(item => item.value === next);
    if (target?.href) window.location.assign(target.href);
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key !== "Escape" || !onClose) return;
    if (event.defaultPrevented) return;
    const target = event.target as HTMLElement | null;
    if (target?.closest("input, textarea, [contenteditable='true'], [role='menu'], [role='dialog']")) {
      return;
    }
    event.stopPropagation();
    onClose();
  };

  return (
    <section
      aria-label={typeof title === "string" ? `${title} panel` : "Extension panel"}
      className={cn(
        "flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-canvas text-fg",
        className
      )}
      data-slot="session-panel-frame"
      onKeyDown={handleKeyDown}
    >
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-line px-4">
        {icon ? <span className="shrink-0 text-muted-foreground">{icon}</span> : null}
        <span className="min-w-0 truncate text-item-title font-medium text-fg-strong">{title}</span>
        {titleAccessory ? <div className="flex shrink-0 items-center gap-1.5">{titleAccessory}</div> : null}
        {onClose ? (
          <Button
            aria-label={typeof title === "string" ? `Close ${title} panel` : "Close panel"}
            className="ml-auto shrink-0"
            data-testid="session-panel-close"
            onClick={onClose}
            size="icon-sm"
            type="button"
            variant="quiet"
          >
            <X aria-hidden="true" className="size-4" />
          </Button>
        ) : null}
      </div>

      {header ? <div className="shrink-0 border-b border-line">{header}</div> : null}

      {tabs && tabs.length > 0 && activeTab !== undefined ? (
        <div className="min-w-0 shrink-0 border-b border-line px-2.5" ref={tabRowRef}>
          <div className={cn("min-w-0", tabEdgeFadeClass)}>
            <LaneTabs
              ariaLabel={typeof title === "string" ? `${title} views` : "Panel views"}
              className="w-full min-w-0"
              items={tabs}
              listClassName={cn(
                "flex w-full min-w-0 flex-nowrap items-center justify-start gap-0 border-b-0",
                "overflow-x-auto overflow-y-hidden [scrollbar-width:none] [&::-webkit-scrollbar]:hidden",
                "[&_[data-slot=tabs-trigger]]:shrink-0 [&_[data-slot=tabs-trigger]]:gap-1 [&_[data-slot=tabs-trigger]]:px-1.5 [&_[data-slot=tabs-trigger]]:after:bottom-0",
                "[&_[data-slot=tabs-trigger-label]]:shrink-0"
              )}
              onChange={handleTabChange}
              value={activeTab}
            />
          </div>
        </div>
      ) : null}

      <div
        className={cn(
          "flex min-h-0 flex-1 flex-col",
          scrollBody ? "overflow-y-auto" : "overflow-hidden"
        )}
        data-slot="session-panel-body"
      >
        {children}
      </div>

      {footer ? <div className="shrink-0 border-t border-line bg-canvas">{footer}</div> : null}
    </section>
  );
}
