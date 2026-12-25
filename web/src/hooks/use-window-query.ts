import {
  useQuery,
  type DefaultError,
  type QueryKey,
  type UseQueryOptions,
} from "@tanstack/react-query";

import { useCurrentWindowLiveDataEnabled } from "./use-window-live-data";

/** Preloaded tabs can read once. Only live views need timers and focus refreshes. */
export function useWindowQueryRefresh() {
  const live = useCurrentWindowLiveDataEnabled();
  return live ? {} : ({ refetchInterval: false, refetchOnWindowFocus: false } as const);
}

export function useWindowQuery<
  TQueryFnData,
  TError = DefaultError,
  TData = TQueryFnData,
  TKey extends QueryKey = QueryKey,
>(options: UseQueryOptions<TQueryFnData, TError, TData, TKey>) {
  const refresh = useWindowQueryRefresh();
  return useQuery({ ...options, ...refresh });
}
