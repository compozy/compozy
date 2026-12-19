import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { Button, cn, LaneTabs, type LaneTabsItem } from "@compozy/ui";
import { X } from "@compozy/ui/icons";
import { useRef, type ReactNode } from "react";

import { usePanelTabScroll } from "../hooks/use-panel-tab-scroll";
import { WorkViewsContext, workViews, withViewIcon } from "./overview/work-views";
import { PanelIcon } from "./panel-icon";

function tabEdgeFadeClass(canScrollLeft: boolean, canScrollRight: boolean): string {
  if (canScrollLeft && canScrollRight) {
    return "[mask-image:linear-gradient(to_right,transparent,black_20px,black_calc(100%_-_20px),transparent)]";
  }
  if (canScrollRight) {
    return "[mask-image:linear-gradient(to_right,black_0,black_calc(100%_-_20px),transparent)]";
  }
  if (canScrollLeft) {
    return "[mask-image:linear-gradient(to_right,transparent,black_20px,black_100%)]";
  }
  return "";
}

export interface SessionPanelFrameProps {
  title: string;
  /** An icon token from the command palette icon registry. */
  icon: string;
  /** Quiet state beside the title, such as the reconnecting cue. */
  titleAccessory?: ReactNode;
  header?: ReactNode;
  tabs?: readonly LaneTabsItem<string>[];
  activeTab?: string;
  onTabChange?: (tab: string) => void;
  onClose: () => void;
  children: ReactNode;
  /** Pinned below the scrolling body, such as the panel's primary actions. */
  footer?: ReactNode;
  className?: string;
}

/**
 * The host chrome of every extension panel (`_uiux.md` S2): a 44 px title row with the close
 * button, the program's header, the panel's root tabs and one scrolling body. Escape belongs to
 * the right-region slot that holds the frame.
 */
export function SessionPanelFrame({
  title,
  icon,
  titleAccessory,
  header,
  tabs,
  activeTab,
  onTabChange,
  onClose,
  children,
  footer,
  className,
}: SessionPanelFrameProps) {
  const locale = useLocale();

  const views = workViews(tabs);
  const tabRowRef = useRef<HTMLDivElement>(null);
  const tabLayoutKey = (tabs ?? [])
    .map(item => `${item.value}:${item.count === undefined ? "" : String(item.count)}`)
    .join("|");
  const { canScrollLeft, canScrollRight } = usePanelTabScroll(tabRowRef, activeTab, tabLayoutKey);

  return (
    <section
      aria-label={m.panels_title_panel({ title }, { locale })}
      className={cn(
        "flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-canvas text-fg",
        views && "@container/work-panel",
        className
      )}
      data-slot="session-panel-frame"
      data-testid="session-panel-frame"
    >
      <div className="flex h-11 shrink-0 items-center gap-2 border-b border-line px-4">
        <PanelIcon
          aria-hidden="true"
          className="size-4 shrink-0 text-muted-foreground"
          token={icon}
        />
        <span className="min-w-0 truncate text-item-title font-medium text-fg-strong" title={title}>
          {title}
        </span>
        {titleAccessory ? (
          <span className="flex shrink-0 items-center gap-1.5">{titleAccessory}</span>
        ) : null}
        <Button
          aria-label={m.panels_close_title_panel({ title }, { locale })}
          className="ml-auto shrink-0"
          data-testid="session-panel-close"
          onClick={onClose}
          size="icon-sm"
          type="button"
          variant="quiet"
        >
          <X aria-hidden="true" className="size-4" />
        </Button>
      </div>
      <WorkViewsContext value={views}>
        {header ? (
          <div
            className={cn(
              "shrink-0 border-b border-line",
              views && "max-h-[45%] overflow-y-auto border-line-soft"
            )}
          >
            {header}
          </div>
        ) : null}
        {tabs && tabs.length > 0 && activeTab !== undefined ? (
          <div
            className="min-w-0 shrink-0 border-b border-line px-2.5"
            data-slot="session-panel-tabs"
            ref={tabRowRef}
          >
            <div className={cn("min-w-0", tabEdgeFadeClass(canScrollLeft, canScrollRight))}>
              <LaneTabs
                ariaLabel={m.panels_title_views({ title }, { locale })}
                className="w-full min-w-0"
                items={views ? views.map(withViewIcon) : tabs}
                listClassName={cn(
                  "flex w-full min-w-0 flex-nowrap items-center justify-start gap-0 border-b-0",
                  "overflow-x-auto overflow-y-hidden [scrollbar-width:none] [&::-webkit-scrollbar]:hidden",
                  "[&_[data-slot=tabs-trigger]]:shrink-0 [&_[data-slot=tabs-trigger]]:gap-1 [&_[data-slot=tabs-trigger]]:after:bottom-0",
                  views
                    ? "[&_[data-slot=tabs-trigger]]:px-1"
                    : "[&_[data-slot=tabs-trigger]]:px-1.5",
                  "[&_[data-slot=tabs-trigger-label]]:shrink-0",
                  views && [
                    "[&_[data-slot=tabs-trigger]]:grow [&_[data-slot=tabs-trigger]]:justify-center [&_[data-slot=tabs-trigger]]:text-meta",
                    "[&_[data-slot=tabs-trigger]]:data-active:after:bg-brand-strong [&_[data-slot=tabs-trigger]]:data-active:[&_svg]:text-brand-strong",
                    "[&_[data-slot=tabs-trigger-count]]:rounded-sm [&_[data-slot=tabs-trigger-count]]:bg-surface-2 [&_[data-slot=tabs-trigger-count]]:px-1 [&_[data-slot=tabs-trigger-count]]:text-micro [&_[data-slot=tabs-trigger-count]]:text-fg-2",
                    "[&_[data-slot=tabs-trigger]:has([data-work-view=overview])_[data-slot=tabs-trigger-count]]:bg-warning-tint [&_[data-slot=tabs-trigger]:has([data-work-view=overview])_[data-slot=tabs-trigger-count]]:text-warning",
                  ]
                )}
                onChange={tab => onTabChange?.(tab)}
                value={activeTab}
              />
            </div>
          </div>
        ) : null}
        <div
          className="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto focus-visible:shadow-focus-inset focus-visible:outline-none"
          data-slot="session-panel-body"
        >
          {children}
        </div>
        {footer ? (
          <div className="shrink-0 border-t border-line" data-slot="session-panel-footer">
            {footer}
          </div>
        ) : null}
      </WorkViewsContext>
    </section>
  );
}
