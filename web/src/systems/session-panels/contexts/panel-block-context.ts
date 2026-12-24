import { createContext, type ReactNode } from "react";

import type { ProfileScopeParams } from "@/systems/profiles";

import type { RunPanelActionOptions } from "../hooks/use-panel-actions";
import type { MemberInspectorStore } from "../stores/member-inspector-store";
import type { PanelActionStore } from "../stores/panel-action-store";
import type { PanelAction, PanelBlock } from "../types";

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
  /** True while the drawn content is older than the current revision. Its actions cannot run. */
  actionsDisabled?: boolean;
  /** Renders nested blocks through the registry, each under its own error boundary. */
  renderBlocks: (blocks: readonly PanelBlock[] | undefined) => ReactNode;
  /** The header block reads condensed off the panel's first tab (`_uiux.md` S2). */
  headerCondensed: boolean;
  feedCitation?: { block: string; number: number };
  onTabLink?: (id: string, ref?: string) => (() => void) | undefined;
  onOpenSession?: (sessionId: string) => void;
  /** Originating header identity, supplied only by the Swarm inspector host. */
  swarmId?: string;
  /** A member read may use all profiles, but the Swarm has one owner. `SwarmPanelScope` sets it. */
  memberReadScope?: { params: ProfileScopeParams; owner: string };
  memberInspector?: MemberInspectorStore;
  /** A local member destination, available only inside the owning panel. */
  inspectMember?: (sessionId: string, trigger?: HTMLElement) => void;
  /** A live ask can outlast the visible roster when the panel drops a tab for space. */
  canInspectActiveMember?: (sessionId: string) => boolean;
  memberSessionId?: (name: string) => string | undefined;
  /**
   * Sends a program event (`range`, `filter`, `search`, `focus`, `replay`) under the drawn
   * revision. A handler the latest frame did not declare is dropped. Absent outside a live view.
   */
  sendEvent?: (handler: string, args?: readonly unknown[]) => void;
  /** True records HTTP admission. The frame stream supplies the rendered state. */
  trySendEvent?: (handler: string, args?: readonly unknown[]) => Promise<boolean>;
  /**
   * The same-origin URL of an asset of this panel's extension, or null for a reference the host
   * refuses (a remote URL, another path). `attempt` makes a retry a new request.
   */
  assetUrl?: (asset: string | undefined, attempt?: number) => string | null;
}

export const PanelBlockHostContext = createContext<PanelBlockHost | null>(null);
export const PanelGraphViewContext = createContext<"graph" | "table" | null>(null);

/**
 * Where a block sits among sections: `depth` counts the enclosing sections, and `card` is true
 * inside a notice card. A collapsed section at the tab root draws as a framed disclosure; a
 * section inside a card draws as a quiet inline toggle.
 */
export interface PanelSectionPlacement {
  depth: number;
  card: boolean;
}

export const PanelSectionContext = createContext<PanelSectionPlacement>({ depth: 0, card: false });
