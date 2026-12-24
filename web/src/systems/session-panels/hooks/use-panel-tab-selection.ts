import { useEffect, useEffectEvent, useRef } from "react";

import { panelReconnectDelay, PANEL_TAB_SELECT_HANDLER } from "../lib/panel-session";
import type { UsePanelConnectionResult } from "./use-panel-connection";
import { usePanelFocusTab } from "./use-panel-focus-tab";

/** One item in a tab. */
interface TabItem {
  number: number;
  /** The swarm that has the item. Only an item with a swarm goes to a new view. */
  swarmId?: string;
}

/** The tab that the view asked the program for. The identity of the object names one selection. */
interface TabRequest {
  viewSession?: string;
  /** Without a tab, the next look at the screen asks again. */
  tab?: string;
  admitted: boolean;
  /** The item that the selection asked for, until the program's focus answers it. */
  item?: TabItem & { tab: string };
}

/** An event that opens a tab, and perhaps the page of one item in it. */
export interface TabEvent {
  handler: string;
  args: readonly unknown[];
  item?: TabItem;
}

/** The event that opens a tab, or a tab and the page of one item in it. */
export function tabSelectEvent(tab: string, item?: TabItem): TabEvent {
  const target = item && { ref: String(item.number), swarm_id: item.swarmId };
  return { handler: PANEL_TAB_SELECT_HANDLER, args: target ? [tab, target] : [tab], item };
}

export interface UsePanelTabSelectionInput {
  connection: UsePanelConnectionResult;
  /** The tab on screen. */
  tab: string | undefined;
  /** The program starts a new view with this tab. */
  firstTab: string | undefined;
  /** The swarm on screen. */
  swarmId: string | undefined;
  onSelectTab: (tab: string) => void;
}

function citationKey(tab: string, item: number): string {
  return `${tab}:${item}`;
}

/**
 * Keeps the program on the tab that the operator sees. The newest selection goes again until the
 * daemon admits it: a deferred tab has no content before that. A new view of the same swarm gets it
 * with its item. An older selection never comes back, and the program's answer to it does not move
 * the operator.
 */
export function usePanelTabSelection({
  connection,
  tab,
  firstTab,
  swarmId,
  onSelectTab,
}: UsePanelTabSelectionInput) {
  const { store, state, viewSession, trySendEvent } = connection;
  const requested = useRef<TabRequest | undefined>(undefined);
  const retry = useRef<number | undefined>(undefined);
  // The selections that asked the program for an item, until its focus answers them.
  const cited = useRef(new Map<string, TabRequest>());

  const deliver = (request: TabRequest, { handler, args, item }: TabEvent) => {
    const key = item && citationKey(request.tab ?? "", item.number);
    const post = async (attempt: number) => {
      if (key) cited.current.set(key, request);
      const admitted = await trySendEvent(handler, args, "tab");
      // The program did not get the event, so a later focus on the item is its own.
      if (key && !admitted && cited.current.get(key) === request) cited.current.delete(key);
      if (requested.current !== request) return;
      if (admitted) {
        request.admitted = true;
        return;
      }
      retry.current = window.setTimeout(() => {
        if (requested.current === request) void post(attempt + 1);
      }, panelReconnectDelay(attempt));
    };
    window.clearTimeout(retry.current);
    void post(0);
  };

  /** The operator selects a tab. */
  const select = (id: string, event: TabEvent) => {
    const live = viewSession !== undefined && state.handlers.includes(event.handler);
    const item = event.item && { ...event.item, tab: id };
    const request: TabRequest = live
      ? { viewSession, tab: id, admitted: false, item }
      : { viewSession: viewSession ?? requested.current?.viewSession, admitted: false, item };
    requested.current = request;
    onSelectTab(id);
    if (live) deliver(request, event);
  };

  // The program can also move the operator by itself, and then no selection asked for the item.
  usePanelFocusTab(store, (id, item) => {
    const key = citationKey(id, item);
    const request = cited.current.get(key);
    cited.current.delete(key);
    const current = requested.current;
    if (request !== undefined && request !== current) return;
    if (current?.item?.tab === id && current.item.number === item) current.item = undefined;
    onSelectTab(id);
  });

  // A selection without an answer ends with its view. The next view asks for the tab on screen, and
  // for the item of the selection when it is still open.
  useEffect(
    () => () => {
      window.clearTimeout(retry.current);
      retry.current = undefined;
      cited.current = new Map();
      const request = requested.current;
      if (request && !request.admitted) {
        requested.current = {
          viewSession: request.viewSession,
          admitted: false,
          item: request.item,
        };
      }
    },
    [viewSession]
  );

  const sync = useEffectEvent((view: string, id: string) => {
    const previous = requested.current;
    if (previous?.viewSession === view && previous.tab === id) return;
    const open = previous?.item;
    const item = open?.tab === id && open.swarmId && open.swarmId === swarmId ? open : undefined;
    // A change back to the old tab must supersede any pending selection.
    const known = previous?.viewSession !== view && id === firstTab && !item;
    const request: TabRequest = { viewSession: view, tab: id, admitted: known, item };
    requested.current = request;
    if (!known) deliver(request, tabSelectEvent(id, item));
  });
  const canSelectTab = state.handlers.includes(PANEL_TAB_SELECT_HANDLER);
  useEffect(() => {
    if (viewSession && canSelectTab && tab) sync(viewSession, tab);
  }, [canSelectTab, tab, viewSession]);

  return select;
}
