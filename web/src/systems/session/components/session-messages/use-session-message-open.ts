import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { use } from "react";

import {
  SubagentNavigationContext,
  type SubagentNavigation,
} from "@/systems/session/contexts/session-subagents-context-value";

import type { SessionMessageOpen } from "./session-message-party";

/** Opens a party on its own computer, or on the computer that the surface shows. */
export function sessionPartyOpener(
  openSession: SubagentNavigation["openSession"],
  currentComputerId: ComputerId
): SessionMessageOpen {
  return (party, options) => {
    const computerId =
      party.computer?.id ?? (isRemoteComputerId(currentComputerId) ? currentComputerId : null);
    openSession(
      {
        sessionId: party.sessionId,
        agentName: party.agentName ?? "",
        workspaceId: party.workspaceId,
        ...(computerId ? { computerId } : {}),
      },
      options
    );
  };
}

/**
 * Opens the session a message names through the window's navigation (the
 * subagent drill-in's `openSession`): this window, or a new one with ⌘/Ctrl.
 * `undefined` where no window can open it, so the title renders without a link.
 */
export function useSessionMessageOpen(): SessionMessageOpen | undefined {
  const computerId = useCurrentComputerId();
  const navigation = use(SubagentNavigationContext);
  return navigation ? sessionPartyOpener(navigation.openSession, computerId) : undefined;
}
