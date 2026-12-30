import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";
import type { ComputerId } from "@/lib/computer-scope";
import { readAutomaticDecisions, readAskRules } from "../adapters/agent-decision-api";
import type { AgentInstanceRef } from "../adapters/agent-instance-api";
import { agentKeys } from "./query-keys";

export function automaticDecisionOptions(ref: AgentInstanceRef, computerId: ComputerId) {
  return infiniteQueryOptions({
    queryKey: [
      ...agentKeys.forComputer(computerId).instanceReports(ref.id),
      "without-question",
      ref.profile_name,
    ],
    initialPageParam: "",
    queryFn: ({ signal, pageParam }) => readAutomaticDecisions(ref, computerId, pageParam, signal),
    getNextPageParam: page => page.next_cursor || undefined,
    retry: false,
  });
}

export function agentAskRulesOptions(ref: AgentInstanceRef, computerId: ComputerId) {
  return queryOptions({
    queryKey: [
      ...agentKeys.forComputer(computerId).instanceReports(ref.id),
      "always-ask",
      ref.profile_name,
    ],
    queryFn: ({ signal }) => readAskRules(ref, computerId, signal),
    retry: false,
  });
}
