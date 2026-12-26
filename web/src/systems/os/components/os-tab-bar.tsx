import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@compozy/ui";
import { Check, ChevronDown, Plus } from "@compozy/ui/icons";
import { shallowEqual } from "@xstate/store";
import { useSelector } from "@xstate/store-react";
import { Fragment, memo, type PointerEvent } from "react";

import { observeEdgeFade } from "@/lib/edge-fade";
import { cn } from "@/lib/utils";
import type { SessionPayload } from "@/systems/session";

import { OsTabBarContext } from "../contexts/os-tab-bar-context";
import {
  sameTabModel,
  useOsTabBar,
  type OsTabBarModel,
  type OsTabModel,
} from "../hooks/use-os-tab-bar";
import { useOsTabDragStart } from "../hooks/use-os-tab-drag";
import { useTabBarRoving, type TabRovingHandlers } from "../hooks/use-tab-bar-roving";
import type { OsWindow } from "../lib/os-types";
import { tabControlId } from "../lib/tab-model";
import { windowSessionLookup } from "../lib/window-session";
import { osTabDragStore, type TabDragState } from "../stores/os-tab-drag-store";
import { useOsWindowTitle } from "../hooks/use-os-window-title";
import { OsDragGhost } from "./os-drag-ghost";
import { OsTab } from "./os-tab";
import { OsTabMenu } from "./os-tab-menu";

function OverflowEntry({
  model,
  sessionOf,
  onSelect,
}: {
  model: OsTabModel;
  sessionOf: (win: OsWindow) => SessionPayload | undefined;
  onSelect: () => void;
}) {
  const lead = model.members[0]!;
  const title = useOsWindowTitle(lead, sessionOf(lead));
  return (
    <DropdownMenuItem
      onClick={onSelect}
      aria-current={model.active ? "page" : undefined}
      data-active={model.active ? "" : undefined}
    >
      <Check aria-hidden="true" className={cn("size-3.5", !model.active && "invisible")} />
      <span className="min-w-0 flex-1 wrap-anywhere">{title}</span>
      {model.members.length > 1 ? (
        <span className="shrink-0 text-meta text-subtle tabular-nums">{model.members.length}</span>
      ) : null}
    </DropdownMenuItem>
  );
}

/** Tabs sit at the floor and still do not fit: the list names every tab. */
function OsTabOverflow({
  bar,
  sessionOf,
}: {
  bar: OsTabBarModel;
  sessionOf: (win: OsWindow) => SessionPayload | undefined;
}) {
  const locale = useLocale();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        aria-label={m.shell_all_tabs({ count: bar.tabs.length.toLocaleString(locale) }, { locale })}
        data-slot="os-tab-overflow"
        render={
          <Button
            type="button"
            variant="quiet"
            size="sm"
            className="h-6.75 shrink-0 gap-1 rounded-sm px-2 text-fg-2"
          />
        }
      >
        <span className="text-meta tabular-nums">{bar.tabs.length}</span>
        <ChevronDown aria-hidden="true" className="size-3.5" />
      </DropdownMenuTrigger>
      <DropdownMenuContent
        align="end"
        className="max-h-[min(24rem,var(--available-height))] max-w-[min(24rem,calc(100vw-2rem))] min-w-56 overflow-y-auto"
      >
        {bar.tabs.map(model => (
          <OverflowEntry
            key={model.tab.id}
            model={model}
            sessionOf={sessionOf}
            onSelect={() => bar.activate(model.tab.id)}
          />
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** The 2px marker where a dragged tab would land. */
function OsTabInsertion() {
  return (
    <span
      aria-hidden="true"
      className="h-6.75 w-0.5 shrink-0 rounded-pill bg-brand"
      data-slot="os-tab-insertion"
    />
  );
}

/** What a drag in progress shows on the bar; the idle bar shows none of it. */
export interface OsTabBarDragView {
  insertionIndex: number | null;
  draggingTabId: string | null;
  dwellingTabId: string | null;
}

const IDLE_DRAG: OsTabBarDragView = {
  insertionIndex: null,
  draggingTabId: null,
  dwellingTabId: null,
};

function barDragView(drag: TabDragState): OsTabBarDragView {
  if (drag.phase !== "dragging" || drag.session === null) return IDLE_DRAG;
  const { source } = drag.session;
  return {
    insertionIndex: drag.insertionIndex,
    draggingTabId: source.kind === "tab" ? source.tabId : null,
    dwellingTabId: drag.dwell?.tabId ?? null,
  };
}

interface OsTabBarEntryProps {
  model: OsTabModel;
  sessionOf: (win: OsWindow) => SessionPayload | undefined;
  width: number | undefined;
  dragging: boolean;
  dwelling: boolean;
  /** This tab is the bar's one roving tab stop. */
  tabStop: boolean;
  roving: TabRovingHandlers;
  activate: (tabId: string) => void;
  close: (tabId: string) => void;
  onTabPointerDown?: (tabId: string, event: PointerEvent<HTMLElement>) => void;
}

/** Same tab facts and the same handlers: the tab shows nothing new. */
function sameEntry(previous: OsTabBarEntryProps, next: OsTabBarEntryProps): boolean {
  return (
    sameTabModel(previous.model, next.model) &&
    previous.sessionOf === next.sessionOf &&
    previous.width === next.width &&
    previous.dragging === next.dragging &&
    previous.dwelling === next.dwelling &&
    previous.tabStop === next.tabStop &&
    previous.roving === next.roving &&
    previous.activate === next.activate &&
    previous.close === next.close &&
    previous.onTabPointerDown === next.onTabPointerDown
  );
}

/**
 * One tab with its menu. The bar rebuilds every tab model when any tab changes; a tab whose own
 * facts did not change (a switch changes two) keeps its render, and its tooltip and menu roots.
 */
const OsTabBarEntry = memo(function OsTabBarEntry({
  model,
  sessionOf,
  width,
  dragging,
  dwelling,
  tabStop,
  roving,
  activate,
  close,
  onTabPointerDown,
}: OsTabBarEntryProps) {
  const tabId = model.tab.id;
  return (
    <OsTabMenu model={model} sessionOf={sessionOf}>
      <OsTab
        tabId={tabId}
        members={model.members}
        pinned={model.tab.pinned}
        active={model.active}
        sessionOf={sessionOf}
        width={width}
        dragging={dragging}
        dwelling={dwelling}
        onActivate={() => activate(tabId)}
        onClose={() => close(tabId)}
        onPointerDown={event => onTabPointerDown?.(tabId, event)}
        roving={{
          ref: node => roving.register(tabId, node),
          tabIndex: tabStop ? 0 : -1,
          onFocus: () => roving.focus(tabId),
          onKeyDown: event => roving.keyDown(event, tabId),
        }}
      />
    </OsTabMenu>
  );
}, sameEntry);

/**
 * The active desktop's one bar, on the chrome above the content. Pinned tabs lead, regular tabs
 * shrink to fit, then the new-tab button; when tabs hit the floor the strip scrolls and the
 * overflow list names every tab.
 */
export function OsTabBarView({
  bar,
  stripRef,
  drag = IDLE_DRAG,
  onTabPointerDown,
  className,
}: {
  bar: OsTabBarModel;
  /** Measures the strip; its own prop so the bar model holds no ref. */
  stripRef?: (element: HTMLDivElement | null) => void;
  drag?: OsTabBarDragView;
  onTabPointerDown?: (tabId: string, event: PointerEvent<HTMLElement>) => void;
  className?: string;
}) {
  const locale = useLocale();
  const sessionOf = windowSessionLookup(bar.sessionById);
  const pinnedCount = bar.tabs.filter(model => model.tab.pinned).length;
  const { tabStopId, handlers, tablistProps, newTabRef } = useTabBarRoving(
    bar.tabs.map(model => model.tab.id),
    bar.tabs.find(model => model.active)?.tab.id ?? null
  );
  return (
    <OsTabBarContext value={bar}>
      <div
        className={cn("flex h-10 min-w-0 items-center gap-1 bg-rail pr-2 pl-1.5", className)}
        data-slot="os-tab-bar"
        data-testid="os-tab-bar"
      >
        <div ref={stripRef} className="flex min-w-0 flex-1 items-center gap-1">
          {bar.tabs.length > 0 ? (
            <div
              aria-label={m.shell_tabs_2({}, { locale })}
              aria-owns={bar.tabs.map(model => tabControlId(model.tab.id)).join(" ")}
              className="sr-only"
              role="tablist"
            />
          ) : null}
          <div
            ref={observeEdgeFade}
            data-slot="os-tab-strip"
            className="no-scrollbar flex min-w-0 scroll-px-6 items-center gap-1 overflow-x-auto py-1"
            {...tablistProps}
          >
            {bar.tabs.map((model, index) => (
              <Fragment key={model.tab.id}>
                {drag.insertionIndex === index ? <OsTabInsertion /> : null}
                {index === pinnedCount && pinnedCount > 0 ? (
                  <span aria-hidden="true" className="mx-0.5 h-4 w-px shrink-0 bg-line-strong" />
                ) : null}
                <OsTabBarEntry
                  model={model}
                  sessionOf={sessionOf}
                  width={bar.widthByTabId.get(model.tab.id)}
                  dragging={drag.draggingTabId === model.tab.id}
                  dwelling={drag.dwellingTabId === model.tab.id}
                  tabStop={tabStopId === model.tab.id}
                  roving={handlers}
                  activate={bar.activate}
                  close={bar.close}
                  onTabPointerDown={onTabPointerDown}
                />
              </Fragment>
            ))}
            {drag.insertionIndex === bar.tabs.length ? <OsTabInsertion /> : null}
          </div>
          <Button
            ref={newTabRef}
            type="button"
            variant="quiet"
            size="icon-sm"
            aria-label={m.shell_new_tab(
              { value: bar.shortcutLabels.newTab ? ` (${bar.shortcutLabels.newTab})` : "" },
              { locale }
            )}
            data-slot="os-tab-new"
            className="size-6.75 shrink-0 rounded-sm text-fg-2"
            onClick={bar.openNewTab}
          >
            <Plus aria-hidden="true" className="size-3.75" />
          </Button>
        </div>
        {bar.overflow ? <OsTabOverflow bar={bar} sessionOf={sessionOf} /> : null}
      </div>
    </OsTabBarContext>
  );
}

export type OsTabBarProps = { className?: string };

/** The live tab bar bound to the shell's window manager, with its drags and their ghost. */
export function OsTabBar({ className }: OsTabBarProps) {
  const { stripRef, ...bar } = useOsTabBar();
  // Only what the bar shows of a drag: a press that never becomes a drag changes none of it.
  const drag = useSelector(osTabDragStore, snapshot => barDragView(snapshot.context), shallowEqual);
  const { startTabDrag } = useOsTabDragStart();
  return (
    <>
      <OsTabBarView
        bar={bar}
        stripRef={stripRef}
        drag={drag}
        onTabPointerDown={startTabDrag}
        className={className}
      />
      <OsDragGhost />
    </>
  );
}
