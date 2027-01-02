import { isRemoteComputerId, normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import { createStore } from "@xstate/store";

import { isSubagentOpenable } from "../components/subagents/subagent-status";
import type { SubagentComputerView, SubagentView } from "../components/subagents/types";
import type { SubagentNavigationTarget } from "../contexts/session-subagents-context-value";
import { resolveSessionPeerComputer, type SessionPeerRegistry } from "./session-peer-computer";
import { sessionRowKeyFor } from "./session-row-ref";

interface SubagentRevealRequest {
  key: number;
  workspaceId: string;
  sessionId: string;
  subagentId: string;
  computerId?: ComputerId;
}

/** One pending user navigation, retained while its parent window mounts. Never persisted. */
export const subagentRevealStore = createStore({
  context: { key: 0, request: null as SubagentRevealRequest | null },
  on: {
    requested: (context, event: Omit<SubagentRevealRequest, "key">) => {
      const key = context.key + 1;
      return { key, request: { ...event, key } };
    },
    settled: (context, event: { key: number }) =>
      context.request?.key === event.key ? { ...context, request: null } : context,
  },
});

/**
 * The session of a subagent on another computer, or `null` until that computer confirms it and
 * after the link ended. `registry` resolves the computer when the parent is remote too: the child
 * can run on this computer, or on one that this app does not know.
 */
function remoteSubagentTarget(
  subagent: SubagentView,
  computer: SubagentComputerView,
  parentComputerId: ComputerId,
  registry: SessionPeerRegistry
): SubagentNavigationTarget | null {
  const { session_id: sessionId, workspace_id: workspaceId } = computer;
  if (!sessionId || !workspaceId || computer.connection === "removed") return null;
  const computerId = isRemoteComputerId(parentComputerId)
    ? resolveSessionPeerComputer({ computerId: computer.id }, registry, parentComputerId)?.id
    : computer.id;
  if (!computerId) return null;
  return {
    sessionId,
    agentName: subagent.runtime.agent ?? "",
    workspaceId,
    ...(isRemoteComputerId(computerId) ? { computerId } : {}),
  };
}

const NO_REGISTRY: SessionPeerRegistry = { computers: [], local: undefined };

/**
 * Delegated work owns a session, here or on another computer. Provider-native work lives in the
 * parent's transcript. `computerId` is the computer of the parent.
 */
export function subagentNavigationTarget(
  subagent: SubagentView,
  workspaceId: string,
  computerId?: ComputerId,
  registry: SessionPeerRegistry = NO_REGISTRY
): SubagentNavigationTarget | null {
  if (subagent.computer) {
    return remoteSubagentTarget(
      subagent,
      subagent.computer,
      normalizeComputerId(computerId),
      registry
    );
  }
  const owner = isRemoteComputerId(computerId) ? { computerId } : {};
  const child = subagent.child_session_id;
  if (child)
    return { sessionId: child, agentName: subagent.runtime.agent ?? "", workspaceId, ...owner };
  if (subagent.origin !== "provider_native" || !subagent.parent_session_id) return null;
  return {
    sessionId: subagent.parent_session_id,
    // Resolve the parent owner; the native runtime describes the subagent.
    agentName: "",
    workspaceId,
    subagentId: subagent.id,
    ...owner,
  };
}

/** The list key of the subagent's own session, or `null` while it has none that opens. */
export function subagentSessionRowKey(
  subagent: SubagentView,
  target: SubagentNavigationTarget | null,
  parentComputerId?: ComputerId
): string | null {
  if (subagent.computer) {
    return target && sessionRowKeyFor({ id: target.sessionId, computerId: target.computerId });
  }
  const child = subagent.child_session_id;
  return child && sessionRowKeyFor({ id: child, computerId: parentComputerId });
}

/** A list row opens its session, or the drawer where a window has one. */
export function canOpenSubagent(
  subagent: SubagentView,
  target: SubagentNavigationTarget | null,
  hasDrawer: boolean
): boolean {
  return target !== null || (hasDrawer && isSubagentOpenable(subagent));
}
