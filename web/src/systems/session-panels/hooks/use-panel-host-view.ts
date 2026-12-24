import { useState } from "react";

import type { StreamEventSource } from "@/lib/ticketed-event-source";

import { extensionAssetUrl, type PanelScope } from "../adapters/session-panels-api";
import type { PanelBlockHost } from "../contexts/panel-block-context";
import { swarmBlockArgs } from "../lib/panel-events";
import { FEED_EVENT, FEED_RANGE_PAGE } from "../lib/panel-feed";
import { PANEL_TAB_SELECT_HANDLER } from "../lib/panel-session";
import type { PanelDescriptor, PanelTab, PanelTree } from "../types";
import type { PanelAttachmentSource } from "./use-panel-connection";
import { usePanelHostSession } from "./use-panel-host-session";
import { usePanelTabSelection } from "./use-panel-tab-selection";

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

  const tree = connection.state.snapshot?.tree;
  const isSwarm = descriptor.id === "ext.swarm.swarm";
  const swarmId = isSwarm ? tree?.header?.id : undefined;
  const events = blockEvents(connection, swarmId);
  const feedCitation = citation?.swarmId === swarmId ? citation?.target : undefined;
  const tabs = tree?.tabs ?? [];
  const currentTab = currentTabOf(tabs, activeTab);
  const focusFeed = focusFeedOf(tree, currentTab);
  const focusRef = tree?.focus?.ref;

  const select = usePanelTabSelection({
    connection,
    tab: currentTab?.id,
    firstTab: tabs[0]?.id,
    onSelectTab,
  });

  // The program opens the tab and the page of the item in one event. The daemon runs two events at
  // the same time, so a `range` after `tab.select` has no safe order.
  const selectTab = (tab: string, item?: number) => {
    setCitation(undefined);
    const target = item === undefined ? undefined : { ref: String(item), swarm_id: swarmId };
    select(tab, {
      handler: PANEL_TAB_SELECT_HANDLER,
      args: target ? [tab, target] : [tab],
      item,
    });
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
      setCitation({ swarmId, target: { block, number } });
      const range = {
        block,
        first: number,
        last: Math.min(number + FEED_RANGE_PAGE - 1, Number.MAX_SAFE_INTEGER),
        citation: true,
      };
      select(id, {
        handler: FEED_EVENT.range,
        args: swarmId ? swarmBlockArgs(swarmId, FEED_EVENT.range, [range]) : [range],
        item: number,
      });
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
