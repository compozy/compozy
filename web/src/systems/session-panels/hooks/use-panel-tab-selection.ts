import { useEffect, useEffectEvent, useRef } from "react";

import { panelReconnectDelay, PANEL_TAB_SELECT_HANDLER } from "../lib/panel-session";
import type { UsePanelConnectionResult } from "./use-panel-connection";
import { usePanelFocusTab } from "./use-panel-focus-tab";

/** The tab that the view asked the program for. The identity of the object names one selection. */
interface TabRequest {
  viewSession?: string;
  /** Without a tab, the next look at the screen asks again. */
  tab?: string;
  admitted: boolean;
}

/** An event that opens a tab, and perhaps the page of one item in it. */
export interface TabEvent {
  handler: string;
  args: readonly unknown[];
  item?: number;
}

export interface UsePanelTabSelectionInput {
  connection: UsePanelConnectionResult;
  /** The tab on screen. */
  tab: string | undefined;
  /** The program starts a new view with this tab. */
  firstTab: string | undefined;
  onSelectTab: (tab: string) => void;
}

function citationKey(tab: string, item: number): string {
  return `${tab}:${item}`;
}

/**
 * Keeps the program on the tab that the operator sees. The newest selection goes again until the
 * daemon admits it: a deferred tab has no content before that. An older selection never comes back,
 * and the program's answer to it does not move the operator.
 */
export function usePanelTabSelection({
  connection,
  tab,
  firstTab,
  onSelectTab,
}: UsePanelTabSelectionInput) {
  const { store, state, viewSession, trySendEvent } = connection;
  const requested = useRef<TabRequest | undefined>(undefined);
  const retry = useRef<number | undefined>(undefined);
  // The selections that asked for an item, until the program's focus answers them.
  const cited = useRef(new Map<string, TabRequest>());

  const deliver = (request: TabRequest, { handler, args }: TabEvent) => {
    const post = async (attempt: number) => {
      const admitted = await trySendEvent(handler, args, "tab");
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
    const request: TabRequest = live
      ? { viewSession, tab: id, admitted: false }
      : { viewSession: viewSession ?? requested.current?.viewSession, admitted: false };
    requested.current = request;
    if (event.item !== undefined) cited.current.set(citationKey(id, event.item), request);
    onSelectTab(id);
    if (live) deliver(request, event);
  };

  // The program can also move the operator by itself, and then no selection asked for the item.
  usePanelFocusTab(store, (id, item) => {
    const key = citationKey(id, item);
    const request = cited.current.get(key);
    cited.current.delete(key);
    if (request === undefined || request === requested.current) onSelectTab(id);
  });

  // A selection without an answer ends with its view. The next view asks for the tab on screen.
  useEffect(
    () => () => {
      window.clearTimeout(retry.current);
      retry.current = undefined;
      cited.current = new Map();
      const request = requested.current;
      if (request && !request.admitted) {
        requested.current = { viewSession: request.viewSession, admitted: false };
      }
    },
    [viewSession]
  );

  const sync = useEffectEvent((request: TabRequest, id: string) => {
    deliver(request, { handler: PANEL_TAB_SELECT_HANDLER, args: [id] });
  });
  const canSelectTab = state.handlers.includes(PANEL_TAB_SELECT_HANDLER);
  useEffect(() => {
    if (!viewSession || !canSelectTab || !tab) return;
    const previous = requested.current;
    if (previous?.viewSession === viewSession && previous.tab === tab) return;
    // A change back to the old tab must supersede any pending selection.
    const known = previous?.viewSession !== viewSession && tab === firstTab;
    const request: TabRequest = { viewSession, tab, admitted: known };
    requested.current = request;
    if (!known) sync(request, tab);
  }, [canSelectTab, firstTab, tab, viewSession]);

  return select;
}
