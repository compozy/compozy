import { useAutomationJobs, useAutomationTriggers } from "@/systems/automation";

type ListFilters = Parameters<typeof useAutomationJobs>[0];

/**
 * Both automation lists for the listing. They load in every Start view so the
 * view counts and the window total stay honest on a cold load; a Start view only
 * decides which kind renders.
 */
export function useAutomationLists({
  enabled = true,
  filters,
  start,
}: {
  /** False while the window's data scope is unsettled: nothing loads. */
  enabled?: boolean;
  filters: ListFilters;
  start: "schedule" | "event" | null;
}) {
  const showJobs = start !== "event";
  const showTriggers = start !== "schedule";
  const jobsQuery = useAutomationJobs(filters, { enabled });
  const triggersQuery = useAutomationTriggers(filters, { enabled });
  // While an edited search loads, the previous rows stay on screen; their cursor is not the new
  // search's, so there is no next page to offer yet.
  const jobsMore = Boolean(jobsQuery.hasNextPage) && !jobsQuery.isPlaceholderData;
  const triggersMore = Boolean(triggersQuery.hasNextPage) && !triggersQuery.isPlaceholderData;

  return {
    fetchTriggers: true,
    showJobs,
    showTriggers,
    jobsQuery,
    triggersQuery,
    loadedTriggers: triggersQuery.triggers,
    triggersError: triggersQuery.error,
    /** Some list still has pages the loaded rows don't cover. */
    hasMorePages: jobsMore || triggersMore,
    canLoadMore: (showJobs && jobsMore) || (showTriggers && triggersMore),
    isFetchingMore: jobsQuery.isFetchingNextPage || triggersQuery.isFetchingNextPage,
    isPaused: jobsQuery.isPaused || triggersQuery.isPaused,
    loadMore: () => {
      if (showJobs && jobsMore) void jobsQuery.fetchNextPage();
      if (showTriggers && triggersMore) void triggersQuery.fetchNextPage();
    },
    retry: () => {
      void jobsQuery.refetch();
      void triggersQuery.refetch();
    },
  };
}
