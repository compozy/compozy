/** The events of one case: pages from the start, and the newest page when there is a middle. */
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";

import { useProfileReadScope } from "@/systems/profiles";

import { caseEventsEndOptions, caseEventsOptions } from "../lib/query-options";

export function useCaseEvents(id: string, kinds: readonly string[]) {
  const { params } = useProfileReadScope();
  const head = useInfiniteQuery(caseEventsOptions(id, params, kinds));
  const end = useQuery({ ...caseEventsEndOptions(id, params, kinds), enabled: head.hasNextPage });
  const first = head.data?.pages.at(-1);
  const events = head.data?.pages.flatMap(page => page.events) ?? [];
  const known = new Set(events.map(event => event.id));
  const newest = head.hasNextPage
    ? (end.data?.events ?? []).filter(item => !known.has(item.id))
    : [];
  const total = first?.total ?? 0;
  return {
    events,
    newest,
    total,
    totalUnfiltered: first?.total_unfiltered ?? 0,
    completeFrom: first?.complete_from,
    /** Events between the two loaded stretches, or after the only one. */
    unloaded: Math.max(0, total - events.length - newest.length),
    loading: head.isPending,
    failed: head.isError,
    fetching: head.isFetching,
    hasMore: head.hasNextPage,
    loadMore: () => void head.fetchNextPage(),
    retry: () => void head.refetch(),
  };
}
