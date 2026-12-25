/** The Browser's tab strip, in the window head: pinned, the operator's tabs, then the groups. */
import { Plus } from "@compozy/ui/icons";
import { useEffect, useRef, useState, type KeyboardEvent } from "react";
import { Button, Tooltip, TooltipContent, TooltipTrigger } from "@compozy/ui";

import "./browser-ux.css";
import type { Browser } from "./hooks/use-browser";
import { useHiddenEdges } from "./hooks/use-hidden-edges";
import { isDivided } from "./model";
import { StripGroup } from "./strip-group";
import { StripTab } from "./strip-tab";
import { TabList } from "./tab-list";

export interface TabStripProps {
  browser: Browser;
  readOnly?: boolean;
  /** Opens the menu of this tab or group for a static state. */
  menuOpen?: string;
  listOpen?: boolean;
  dragId?: string;
}

function focusSibling(event: KeyboardEvent<HTMLElement>) {
  const step = { ArrowRight: 1, ArrowLeft: -1 }[event.key];
  if (!step) return;
  const items = [...event.currentTarget.querySelectorAll<HTMLElement>("[data-strip-item]")];
  const at = items.indexOf(document.activeElement as HTMLElement);
  const next = items[at + step];
  if (!next) return;
  event.preventDefault();
  next.focus();
  next.scrollIntoView({ block: "nearest", inline: "nearest" });
}

export function BrowserUxTabStrip({
  browser,
  readOnly,
  menuOpen,
  listOpen,
  dragId,
}: TabStripProps) {
  const strip = useRef<HTMLDivElement>(null);
  const [dragging, setDragging] = useState<string | null>(dragId ?? null);
  const { groups, order, activeId } = browser;
  const own = order.filter(page => !page.groupId);
  const shown = groups.flatMap(group => {
    const pages = order.filter(page => page.groupId === group.id);
    return pages.length > 0 ? [{ group, pages }] : [];
  });
  const activeGroup = groups.find(group =>
    order.some(page => page.id === activeId && page.groupId === group.id)
  );
  const tabStopId = activeGroup?.collapsed ? activeGroup.id : activeId;

  useEffect(() => {
    strip.current
      ?.querySelector('[role="tab"][aria-selected="true"]')
      ?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [activeId]);
  useHiddenEdges(strip, browser);

  const tabProps = {
    onDrag: setDragging,
    onDragOverPage: (id: string) => dragging && browser.move(dragging, id),
  };

  return (
    <div
      className="@container/strip flex h-full min-w-0 flex-1 items-center gap-1.5"
      data-slot="browser-tab-strip"
    >
      <div
        ref={strip}
        role="tablist"
        aria-label="Browser tabs"
        className="bux-strip no-scrollbar flex scroll-px-8 h-full min-w-0 items-center gap-1 overflow-x-auto"
        onKeyDown={focusSibling}
      >
        {own.map((page, index) => (
          <StripTab
            key={page.id}
            page={page}
            browser={browser}
            readOnly={readOnly}
            menuOpen={menuOpen === page.id}
            dragging={dragging === page.id}
            divided={isDivided(own, index, activeId)}
            tabStop={tabStopId === page.id}
            {...tabProps}
          />
        ))}
        {shown.map(({ group, pages }, index) => (
          <StripGroup
            key={group.id}
            first={index === 0 && own.length === 0}
            group={group}
            pages={pages}
            browser={browser}
            readOnly={readOnly}
            menuOpen={menuOpen}
            tabStopId={tabStopId}
            dragId={dragging}
            tabProps={tabProps}
          />
        ))}
      </div>
      {readOnly ? null : (
        <Tooltip>
          <TooltipTrigger
            render={
              <Button
                type="button"
                variant="quiet"
                size="icon-sm"
                aria-label="New tab"
                onClick={() => browser.open()}
              />
            }
          >
            <Plus aria-hidden="true" className="size-4" />
          </TooltipTrigger>
          <TooltipContent side="bottom">New tab · ⌘T</TooltipContent>
        </Tooltip>
      )}
      <span className="min-w-0 flex-1" />
      <TabList browser={browser} readOnly={readOnly} defaultOpen={listOpen} />
    </div>
  );
}
