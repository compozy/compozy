import { useSession } from "./use-sessions";

import type { AgentInstancePayload } from "@/systems/agent";

import { reportAgent } from "../lib/session-report-identity";

/** Reads the session a report points at; a deleted one keeps the sentence honest. */
export function useReportSource(
  sessionId: string | undefined,
  instances: readonly AgentInstancePayload[]
) {
  const { data: session } = useSession(sessionId ?? "");
  const name = session?.agent_name ?? "";
  const instance = instances.find(
    candidate =>
      candidate.agent_name === name &&
      candidate.profile_id === session?.profile_id &&
      candidate.workspace_id === session?.workspace_id
  );
  return {
    agent: reportAgent(instance, name || "An agent"),
    session: session?.name?.trim() || "another session",
  };
}
