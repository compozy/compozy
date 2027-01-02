import { queryOptions } from "@tanstack/react-query";
import type { ComputerId } from "@/lib/computer-scope";
import { fetchAgentDayCards } from "../adapters/agent-day-card-api";
import type { AgentInstanceRef } from "../adapters/agent-instance-api";
import { agentKeys } from "./query-keys";

const DAYS_SHOWN = 14;
/** The daemon keeps a card for this number of days. */
const DAYS_KEPT = 90;

/**
 * One shared read for the panel and the conversation. `agent_instance.updated` marks it stale, also
 * when only the text of a card changed. To leave the conversation clears the "New" marks.
 */
export function agentDayCardsOptions(
  ref: AgentInstanceRef,
  computerId?: ComputerId,
  { kept = false }: { kept?: boolean } = {}
) {
  const limit = kept ? DAYS_KEPT : DAYS_SHOWN;
  return queryOptions({
    queryKey: agentKeys.forComputer(computerId).dayCards(ref.id, ref.profile_name, limit),
    queryFn: ({ signal }) => fetchAgentDayCards(ref, limit, signal, computerId),
    staleTime: 30_000,
    retry: false,
  });
}
