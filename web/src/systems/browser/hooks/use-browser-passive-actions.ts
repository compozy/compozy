import { useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import type { BrowserWireInput } from "../lib/browser-wire-client";
import { browserKeys } from "../lib/query-keys";
import type { BrowserScope, BrowserTab } from "../types";

/** The stream of the page on screen, and what its daemon can do. */
export interface BrowserPageStream {
  send: (input: BrowserWireInput) => boolean;
  /** False after another window took the page, or after the daemon refused the stream. */
  connected: boolean;
  passive: boolean;
  menu: boolean;
  opener: boolean;
}

type PassiveInput = Extract<BrowserWireInput, { type: "passive_action" }>;

/** What the operator can do to a page without a change of its control. */
export function useBrowserPassiveActions(scope: BrowserScope, tab: BrowserTab, blocked: boolean) {
  const client = useQueryClient();
  const [stream, connect] = useState<BrowserPageStream>();
  const { control } = tab;
  const supported = Boolean(stream?.passive) && !blocked && !control.login_req_id;
  const act = (input: PassiveInput) => supported && Boolean(stream?.send(input));
  return {
    connect,
    stream,
    supported,
    /** An agent has control, so these are the only actions that the page accepts. */
    active: supported && control.owner.startsWith("agent:"),
    copy: () => act({ type: "passive_action", action: "copy" }),
    zoom(zoom: number) {
      if (!act({ type: "passive_action", action: "zoom", zoom })) return false;
      // A desktop page gets its zoom from this client, and the daemon sends no event for it.
      client.setQueryData<BrowserTab>(
        browserKeys.tab(scope, tab.tab_id),
        current => current && { ...current, zoom }
      );
      return true;
    },
  };
}

export type BrowserPassiveActions = ReturnType<typeof useBrowserPassiveActions>;
