import { useSelector } from "@xstate/store-react";
import { createContext, use, type ReactNode } from "react";

import type { RunPanelActionOptions } from "../../hooks/use-panel-actions";
import type { PanelActionStatus } from "../../lib/panel-actions";
import type { PanelActionStore } from "../../stores/panel-action-store";
import type { PanelAction, PanelBlock } from "../../types";

/**
 * What a block renderer may reach in its host: the action runner and its state, the nested
 * block renderer, and the host links. Block renderers never call the daemon themselves.
 */
export interface PanelBlockHost {
  extensionName: string;
  /**
   * The panel's workspace. Session-bound rows and attention items show a session only when it
   * belongs here; any other session reads unavailable and leaks nothing (ADR-007 decision 11).
   */
  workspaceId?: string;
  actions: PanelActionStore;
  runAction: (action: PanelAction, options?: RunPanelActionOptions) => Promise<boolean>;
  /** Renders nested blocks through the registry, each under its own error boundary. */
  renderBlocks: (blocks: readonly PanelBlock[] | undefined) => ReactNode;
  /** The header block reads condensed off the panel's first tab (`_uiux.md` S2). */
  headerCondensed: boolean;
  feedCitation?: { block: string; number: number };
  onTabLink?: (id: string, ref?: string) => (() => void) | undefined;
  onOpenSession?: (sessionId: string) => void;
  /**
   * Sends a program event (`range`, `filter`, `search`, `focus`, `replay`) under the drawn
   * revision. A handler the latest frame did not declare is dropped. Absent outside a live view.
   */
  sendEvent?: (handler: string, args?: readonly unknown[]) => void;
  /**
   * The same-origin URL of an asset of this panel's extension, or null for a reference the host
   * refuses (a remote URL, another path). `attempt` makes a retry a new request.
   */
  assetUrl?: (asset: string | undefined, attempt?: number) => string | null;
}

export const PanelBlockHostContext = createContext<PanelBlockHost | null>(null);

export function usePanelBlockHost(): PanelBlockHost {
  const host = use(PanelBlockHostContext);
  if (!host) throw new Error("A panel block renders only inside the panel host.");
  return host;
}

export function usePanelActionStatus(actionId: string): PanelActionStatus | undefined {
  const { actions } = usePanelBlockHost();
  return useSelector(actions, snapshot => snapshot.context.byAction[actionId]);
}
