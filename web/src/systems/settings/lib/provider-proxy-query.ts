import { queryOptions } from "@tanstack/react-query";

import { getProviderProxy, providerUsageKeys } from "@/systems/provider-usage";

/** The state follows the daemon, which learns in 60 seconds or less that a proxy in use stopped. */
const PROXY_REFETCH_INTERVAL = 15_000;
const PROXY_CHECKING_REFETCH_INTERVAL = 2_000;

/** The state of the provider proxy for Settings. A read never contacts the proxy. */
export function settingsProviderProxyOptions() {
  return queryOptions({
    queryKey: providerUsageKeys.proxy("settings"),
    queryFn: ({ signal }) => getProviderProxy(signal),
    staleTime: 0,
    refetchInterval: query =>
      query.state.data?.state === "checking"
        ? PROXY_CHECKING_REFETCH_INTERVAL
        : PROXY_REFETCH_INTERVAL,
    retry: false,
  });
}
