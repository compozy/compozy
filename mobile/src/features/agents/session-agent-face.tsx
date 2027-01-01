import { humanizeAgentSlug, writerInk } from "@compozy/client-core/identity";
import { memo, useCallback, useSyncExternalStore } from "react";
import { useUniwind } from "uniwind";

import { AgentFace, type AgentFaceProps } from "@/components/ui";
import { agentColor } from "@/components/ui/agent-color";
import { useOptionalDataSource } from "@/data/data-source-context";

import { agentFacesStoreFor, type AgentFacesStore } from "./agent-faces-store";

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

type AgentKey = Pick<SessionAgentFaceProps, "computerId" | "workspaceId" | "agentName">;

/** One saved value of an agent, or null until its computer answers. */
function useAgentValue<Value>(
  { computerId, workspaceId, agentName }: AgentKey,
  valueOf: (store: AgentFacesStore, ...agent: [string, string, string]) => Value | null
): Value | null {
  const data = useOptionalDataSource();
  const store = data && workspaceId && agentName ? agentFacesStoreFor(data) : null;
  const watch = useCallback(
    (listener: () => void) => store?.watch(computerId, workspaceId, listener, agentName) ?? NEVER,
    [store, computerId, workspaceId, agentName]
  );
  const read = useCallback(
    () => (store ? valueOf(store, computerId, workspaceId, agentName) : null),
    [store, valueOf, computerId, workspaceId, agentName]
  );
  return useSyncExternalStore(watch, read);
}

const appearanceIn = (store: AgentFacesStore, ...agent: [string, string, string]) =>
  store.appearance(...agent);

const displayNameIn = (store: AgentFacesStore, ...agent: [string, string, string]) =>
  store.displayName(...agent);

/** The name of an agent for the user. Without a saved one, the slug makes it. */
export function useAgentName(agent: AgentKey): string {
  return useAgentValue(agent, displayNameIn) ?? humanizeAgentSlug(agent.agentName);
}

/** The color of the name of an agent that writes a message. Null means the color of the text. */
export function useAgentInk(agent: AgentKey): string | null {
  const { theme } = useUniwind();
  const appearance = useAgentValue(agent, appearanceIn);
  if (!agent.agentName) return null;
  return writerInk(agentColor(agent.agentName, appearance), theme === "dark" ? "dark" : "light");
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
  const appearance = useAgentValue({ computerId, workspaceId, agentName }, appearanceIn);
  return (
    <AgentFace
      agent={{ name: agentName, appearance }}
      size={size}
      state={state}
      decorative={decorative}
    />
  );
});
