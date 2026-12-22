import type { AgentAppearance } from "@compozy/client-core/identity";
import { memo, useCallback, useSyncExternalStore } from "react";

import { AgentFace, type AgentFaceProps } from "@/components/ui";
import { useOptionalDataSource } from "@/data/data-source-context";

import { agentFacesStoreFor } from "./agent-faces-store";

export interface SessionAgentFaceProps extends Pick<
  AgentFaceProps,
  "size" | "state" | "decorative"
> {
  /** The computer that runs the session. Two computers can give one name two faces. */
  computerId: string;
  /**
   * `workspace_id` of the session. A project can replace a global agent, or have its own. Without
   * one, as for a session that did not load yet, the name makes the face.
   */
  workspaceId: string;
  /** `agent_name` of the session. */
  agentName: string;
}

const NEVER = () => undefined;

/** The saved appearance of an agent, or null until its computer answers. */
function useAgentAppearance(
  computerId: string,
  workspaceId: string,
  agentName: string
): AgentAppearance | null {
  const data = useOptionalDataSource();
  const store = data && workspaceId ? agentFacesStoreFor(data) : null;
  const watch = useCallback(
    (listener: () => void) => store?.watch(computerId, workspaceId, listener) ?? NEVER,
    [store, computerId, workspaceId]
  );
  const read = useCallback(
    () => store?.appearance(computerId, workspaceId, agentName) ?? null,
    [store, computerId, workspaceId, agentName]
  );
  return useSyncExternalStore(watch, read);
}

/**
 * The face of a session's agent, as its computer saved it: a generated face, an icon, or an emoji.
 * Before an answer, and for an unknown agent, the name makes the face. The size never changes.
 */
export const SessionAgentFace = memo(function SessionAgentFace({
  computerId,
  workspaceId,
  agentName,
  size,
  state,
  decorative,
}: SessionAgentFaceProps) {
  const appearance = useAgentAppearance(computerId, workspaceId, agentName);
  return (
    <AgentFace
      agent={{ name: agentName, appearance }}
      size={size}
      state={state}
      decorative={decorative}
    />
  );
});
