import { useRelativeTick } from "@compozy/ui";
import { useNavigate } from "@tanstack/react-router";

import { useWindowQuery } from "@/hooks/use-window-query";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { agentDayCardsOptions } from "@/systems/agent";

import type { CompanionScope } from "../components/always-on/companion/always-on-companion-types";
import { companionNeedsOptions } from "../lib/companion-needs-query-options";
import { nextDayRead, presentDayCard, type CompanionToday, type DayNotices } from "../lib/day-card";
import { useDayCardSeen } from "./use-day-card-seen";

const NO_INSTANCE = { id: "", profile_name: "" };

/** The count of the day comes with the pace of the proposals, which **Needs you** keeps current. */
function useDayNotices({ instance, computerId, archived }: CompanionScope): DayNotices | undefined {
  const navigate = useNavigate();
  const { id, profile_name } = instance ?? NO_INSTANCE;
  const { data } = useWindowQuery({
    ...companionNeedsOptions({ computerId, id, profile_name }).kinds,
    enabled: Boolean(instance) && !archived,
    refetchInterval: false,
  });
  // A computer from before the daily limit answers without these fields.
  if (typeof data?.notices_today !== "number" || typeof data.notices_per_day !== "number") {
    return undefined;
  }
  return {
    used: data.notices_today,
    limit: data.notices_per_day,
    onChangeLimit: isRemoteComputerId(computerId)
      ? undefined
      : () => void navigate({ to: "/settings/automation" }),
  };
}

/** The day card of the present day. Absent when the computer of the agent has no day cards. */
export function useCompanionToday(scope: CompanionScope): CompanionToday | undefined {
  const { instance, computerId, archived } = scope;
  const query = useWindowQuery({
    ...agentDayCardsOptions(instance ?? NO_INSTANCE, computerId),
    enabled: Boolean(instance) && !archived,
    refetchInterval: ({ state }) =>
      state.data?.today
        ? nextDayRead(Math.max(state.dataUpdatedAt, state.errorUpdatedAt), Date.now())
        : false,
  });
  const notices = useDayNotices(scope);
  // For a computer that gives no day, the tick moves the panel to the next day at midnight.
  const now = useRelativeTick(query.data?.day_cards[0]?.updated_at ?? "");
  const card = archived ? null : presentDayCard(query.data, now);
  const onCardNode = useDayCardSeen(instance, computerId, card);
  if (!instance || archived || query.data === null) return undefined;
  return {
    card,
    onCardNode,
    loading: query.isLoading,
    failed: query.isError,
    onRetry: () => void query.refetch(),
    notices,
  };
}
