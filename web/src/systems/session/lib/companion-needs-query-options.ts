import { queryOptions } from "@tanstack/react-query";
import { agentKeys, proposalKindsOptions } from "@/systems/agent";
import {
  fetchCompanionHeld,
  fetchSuspicious,
  type NeedsRef,
} from "../adapters/companion-needs-api";

export function companionNeedsOptions(ref: NeedsRef) {
  const keys = agentKeys.forComputer(ref.computerId);
  const common = {
    enabled: Boolean(ref.id && ref.profile_name),
    retry: false,
    refetchInterval: 5000,
  };
  return {
    held: queryOptions({
      ...common,
      queryKey: keys.needsYou(ref.id, ref.profile_name, "held"),
      queryFn: ({ signal }) => fetchCompanionHeld(ref, signal),
    }),
    suspicious: queryOptions({
      ...common,
      queryKey: keys.needsYou(ref.id, ref.profile_name, "suspicious"),
      queryFn: ({ signal }) => fetchSuspicious(ref, signal),
    }),
    kinds: { ...proposalKindsOptions(ref, ref.computerId), ...common },
  };
}
