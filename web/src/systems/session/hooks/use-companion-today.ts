import { useRelativeTick } from "@compozy/ui";

import { useWindowQuery } from "@/hooks/use-window-query";
import { agentDayCardsOptions } from "@/systems/agent";

import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import { presentDayCard, type CompanionToday } from "../lib/day-card";

const NO_INSTANCE = { id: "", profile_name: "" };

/** The day card of the present day. Absent when the computer of the agent has no day cards. */
export function useCompanionToday({
  instance,
  computerId,
  archived,
}: CompanionScope): CompanionToday | undefined {
  const query = useWindowQuery({
    ...agentDayCardsOptions(instance ?? NO_INSTANCE, computerId),
    enabled: Boolean(instance) && !archived,
  });
  // The tick moves the panel to the next day at midnight without a new read.
  const now = useRelativeTick(query.data?.[0]?.updated_at ?? "");
  if (!instance || archived || query.data === null) return undefined;
  return {
    card: presentDayCard(query.data, now),
    loading: query.isLoading,
    failed: query.isError,
    onRetry: () => void query.refetch(),
  };
}
