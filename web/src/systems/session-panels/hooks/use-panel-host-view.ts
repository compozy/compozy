import { useEffect, useEffectEvent, useRef, useState } from "react";

import type { StreamEventSource } from "@/lib/ticketed-event-source";

import { extensionAssetUrl, type PanelScope } from "../adapters/session-panels-api";
import type { PanelBlockHost } from "../contexts/panel-block-context";
import { swarmBlockArgs } from "../lib/panel-events";
import { FEED_RANGE_PAGE } from "../lib/panel-feed";
import { panelReconnectDelay, PANEL_TAB_SELECT_HANDLER } from "../lib/panel-session";
import type { PanelDescriptor, PanelTab, PanelTree } from "../types";
import type { PanelAttachmentSource } from "./use-panel-connection";
import { usePanelFocusTab } from "./use-panel-focus-tab";
import { usePanelHostSession } from "./use-panel-host-session";

export interface PanelHostViewInput {
  scope: PanelScope;
  descriptor: PanelDescriptor;
  attachment: PanelAttachmentSource;
  activeTab?: string;
  onSelectTab: (tab: string) => void;
  eventSourceFactory?: (url: string) => StreamEventSource;
  blocks: readonly string[];
  renderBlocks: PanelBlockHost["renderBlocks"];
  onOpenSession?: (sessionId: string) => void;
}

/** The stored tab when the tree still has it, else the first root tab. */
function currentTabOf(tabs: readonly PanelTab[], activeTab: string | undefined) {
  return tabs.find(tab => tab.id === activeTab) ?? tabs[0];
}

/** Off the first tab, the header block condenses to one row. */
function headerCondensedFor(tabs: readonly PanelTab[], currentTab: PanelTab | undefined): boolean {
  return tabs.length > 0 && currentTab !== undefined && currentTab.id !== tabs[0]?.id;
}

function feedBlockOf(tab: PanelTab | undefined): string | undefined {
  return tab?.blocks.find(block => block.type === "feed")?.id;
}

/** The feed of the program's focus tab, when that tab is the one on screen. */
function focusFeedOf(tree: PanelTree | undefined, currentTab: PanelTab | undefined) {
  if (currentTab === undefined || currentTab.id !== tree?.focus?.tab) return undefined;
  return feedBlockOf(currentTab);
}

type BlockEvents = Required<Pick<PanelBlockHost, "sendEvent" | "trySendEvent">>;

// The connection reads the latest revision at send time. A delayed search or replay
// still belongs to the Swarm that rendered the control, even under the same view session.
function blockEvents({ sendEvent, trySendEvent }: BlockEvents, swarmId?: string): BlockEvents {
  if (!swarmId) return { sendEvent, trySendEvent };
  return {
    sendEvent: (handler, args = []) => sendEvent(handler, swarmBlockArgs(swarmId, handler, args)),
    trySendEvent: (handler, args = []) =>
      trySendEvent(handler, swarmBlockArgs(swarmId, handler, args)),
  };
}

/**
 * The view state of one open extension panel: its view session, the tab on screen, the feed
 * citation and the block host that the block renderers read.
 */
export function usePanelHostView({
  scope,
  descriptor,
  attachment,
  activeTab,
  onSelectTab,
  eventSourceFactory,
  blocks,
  renderBlocks,
  onOpenSession,
}: PanelHostViewInput) {
  const [citation, setCitation] = useState<{
    swarmId?: string;
    target: NonNullable<PanelBlockHost["feedCitation"]>;
  }>();
  const { connection, actions } = usePanelHostSession({
    scope,
    panelId: descriptor.id,
    attachment,
    blocks,
    eventSourceFactory,
    healthy: descriptor.healthy,
  });
  usePanelFocusTab(connection.store, onSelectTab);

  const tree = connection.state.snapshot?.tree;
  const isSwarm = descriptor.id === "ext.swarm.swarm";
  const swarmId = isSwarm ? tree?.header?.id : undefined;
  const events = blockEvents(connection, swarmId);
  const feedCitation = citation?.swarmId === swarmId ? citation?.target : undefined;
  const tabs = tree?.tabs ?? [];
  const currentTab = currentTabOf(tabs, activeTab);
  const focusFeed = focusFeedOf(tree, currentTab);
  const focusRef = tree?.focus?.ref;

  const requestedTab = useRef<{ viewSession: string; tab?: string } | undefined>(undefined);
  const syncRestoredTab = useEffectEvent((tab: string) =>
    connection.trySendEvent(PANEL_TAB_SELECT_HANDLER, [tab])
  );
  const viewSession = connection.viewSession;
  const tabToSync = currentTab?.id;
  const firstTab = tabs[0]?.id;
  const canSelectTab = connection.state.handlers.includes(PANEL_TAB_SELECT_HANDLER);
  useEffect(() => {
    if (!viewSession || !canSelectTab || !tabToSync) return;
    const previous = requestedTab.current;
    if (previous?.viewSession === viewSession && previous.tab === tabToSync) return;
    const request = { viewSession, tab: tabToSync };
    // A change back to the old tab must supersede any pending selection.
    requestedTab.current = request;
    if (previous?.viewSession !== viewSession && tabToSync === firstTab) {
      return;
    }
    let disposed = false;
    let retry: number | undefined;
    const send = async (canRetry: boolean) => {
      if (disposed || requestedTab.current !== request) return;
      const accepted = await syncRestoredTab(tabToSync);
      if (accepted || disposed || requestedTab.current !== request) return;
      if (canRetry) {
        retry = window.setTimeout(() => void send(false), panelReconnectDelay(0));
      } else {
        requestedTab.current = { viewSession };
      }
    };
    void send(true);
    return () => {
      disposed = true;
      window.clearTimeout(retry);
    };
  }, [canSelectTab, firstTab, tabToSync, viewSession]);

  // The program opens the tab and the page of the item in one event. The daemon runs two events at
  // the same time, so a `range` after `tab.select` has no safe order.
  const selectTab = (tab: string, item?: number) => {
    if (viewSession) requestedTab.current = { viewSession, tab };
    setCitation(undefined);
    onSelectTab(tab);
    const target = item === undefined ? undefined : { ref: String(item), swarm_id: swarmId };
    connection.sendEvent(PANEL_TAB_SELECT_HANDLER, target ? [tab, target] : [tab]);
  };

  // A citation link opens the tab and asks the program for the page that holds the item.
  const onTabLink = (id: string, ref?: string) => {
    const tab = tabs.find(entry => entry.id === id);
    if (!tab) return undefined;
    const block = feedBlockOf(tab);
    const number = Number(ref);
    if (!Number.isSafeInteger(number) || number <= 0) return () => selectTab(id);
    // A deferred tab has no feed yet. The program knows which page has the item.
    if (!block) return () => (tab.deferred ? selectTab(id, number) : selectTab(id));
    return () => {
      if (viewSession) requestedTab.current = { viewSession, tab: id };
      setCitation({ swarmId, target: { block, number } });
      onSelectTab(id);
      events.sendEvent("range", [
        {
          block,
          first: number,
          last: Math.min(number + FEED_RANGE_PAGE - 1, Number.MAX_SAFE_INTEGER),
          citation: true,
        },
      ]);
    };
  };

  const host: PanelBlockHost = {
    extensionName: descriptor.extension,
    workspaceId: scope.workspaceId,
    actions: actions.store,
    runAction: actions.run,
    renderBlocks,
    headerCondensed: headerCondensedFor(tabs, currentTab),
    feedCitation: focusFeed && focusRef ? { block: focusFeed, number: focusRef } : feedCitation,
    onTabLink,
    onOpenSession,
    ...events,
    assetUrl: (asset, attempt) => extensionAssetUrl(scope, descriptor.extension, asset, attempt),
  };

  return {
    connection,
    actions,
    host,
    isSwarm,
    tree,
    tabs,
    currentTab,
    /** Part of the tab body key: a new program citation remounts the tab's blocks. */
    citationKey: focusFeed ? focusRef : "",
    selectTab,
  };
}

export type PanelHostView = ReturnType<typeof usePanelHostView>;
