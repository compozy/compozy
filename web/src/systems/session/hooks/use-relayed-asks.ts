import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useQuery } from "@tanstack/react-query";

import { useAgentInstances } from "@/systems/agent";

import { sessionRelayedInteractionsOptions } from "../lib/query-options";
import type { SessionPendingInteraction } from "../types";
import { useSessionCatalogStreamLive } from "./use-session-catalog-streams";

/** Only a main session relays; a child's asks stay in its own dock. */
export function useRelayedAsks(sessionId: string, workspaceId: string) {
  const computerId = useCurrentComputerId();
  const instances = useAgentInstances(computerId);
  const instance = instances.find(candidate => candidate.main_session_id === sessionId);
  const streamLive = useSessionCatalogStreamLive(instance?.profile_name);
  const { data } = useQuery(
    sessionRelayedInteractionsOptions(
      workspaceId,
      sessionId,
      Boolean(instance),
      streamLive,
      computerId
    )
  );
  const asks = (data ?? []).filter(
    (ask: SessionPendingInteraction) =>
      ask.kind === "permission" && ask.status === "pending" && ask.session_id !== sessionId
  );
  return { asks, instance, instances };
}
