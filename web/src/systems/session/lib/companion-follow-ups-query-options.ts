import { queryOptions } from "@tanstack/react-query";
import { agentKeys } from "@/systems/agent";
import { fetchCompanionFollowUps, type FollowUpTarget } from "../adapters/companion-follow-ups-api";

export function followUpsOptions(target: FollowUpTarget) {
  return queryOptions({
    queryKey: [
      ...agentKeys.forComputer(target.computerId).instances(),
      target.id,
      "follow-ups",
      target.profile,
    ] as const,
    queryFn: ({ signal }) => fetchCompanionFollowUps(target, signal),
    enabled: !!target.id,
    refetchInterval: 30_000,
  });
}
