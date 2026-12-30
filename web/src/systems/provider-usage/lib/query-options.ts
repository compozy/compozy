import { hashKey, queryOptions } from "@tanstack/react-query";

import { getProviderProxy, getProviderUsage } from "../adapters/provider-usage-api";
import { ProviderUsageApiError } from "../adapters/provider-usage-error";

import type { ProviderUsageEnvelope } from "../types";

import { providerUsageKeys } from "./query-keys";

const PROVIDER_USAGE_RETRY_LIMIT = 2;

/** Retries transient reads; an unreachable daemon surfaces at once as the banner. */
export function shouldRetryProviderUsageQuery(failureCount: number, error: unknown): boolean {
  if (error instanceof ProviderUsageApiError && (error.unreachable || error.status < 500)) {
    return false;
  }
  return failureCount < PROVIDER_USAGE_RETRY_LIMIT;
}

/**
 * The profile's cached usage envelope. The stream owns freshness: every
 * `ready` and `provider_usage_changed` frame invalidates this key.
 */
export function providerUsageOptions(profile: string) {
  return queryOptions({
    queryKey: providerUsageKeys.envelope(profile),
    queryFn: ({ signal }) => getProviderUsage(profile, signal),
    staleTime: 0,
    retry: shouldRetryProviderUsageQuery,
  });
}

/** An account keeps its name, so a surface that opens again does not read it again. */
const ACCOUNT_NAMES_STALE_MS = 60_000;

/** The complete name of each account, by its ID. */
function accountNamesOf({ targets }: ProviderUsageEnvelope): Record<string, string> {
  return Object.fromEntries(
    targets.flatMap(({ accounts }) => (accounts ?? []).map(({ id, label }) => [id, label] as const))
  );
}

/**
 * The complete names of a profile's proxy accounts. The envelope never has them, so a read for
 * hidden names or for a remote client cannot find them there.
 */
export function providerUsageAccountNamesOptions(
  profile: string,
  profileId: string,
  accountIds: readonly string[]
) {
  const queryKey = providerUsageKeys.accountNames(profile, profileId, accountIds);
  return queryOptions({
    queryKey,
    queryFn: async ({ signal }) => {
      const envelope = await getProviderUsage(profile, signal, { accountNames: "full" });
      // The profile's name can move to another profile between two reads.
      return envelope.profile_id === profileId ? accountNamesOf(envelope) : {};
    },
    staleTime: ACCOUNT_NAMES_STALE_MS,
    retry: shouldRetryProviderUsageQuery,
    // An account that joins or leaves does not take the names of the others away.
    placeholderData: (names: Record<string, string> | undefined, previous) =>
      previous && hashKey(previous.queryKey.slice(0, -1)) === hashKey(queryKey.slice(0, -1))
        ? names
        : undefined,
  });
}

/** The daemon says nothing when a check ends without a change of the usage. */
const PROXY_CHECK_INTERVAL_MS = 2_000;

/** The proxy's address and key state, for the actions of a panel that shows its accounts. */
export function providerProxyOptions(state: string) {
  return queryOptions({
    queryKey: providerUsageKeys.proxy(state),
    queryFn: ({ signal }) => getProviderProxy(signal),
    staleTime: 0,
    // Without an answer the panel only loses the link to the proxy.
    retry: false,
    refetchInterval: ({ state: read }) =>
      read.data?.state === "checking" ? PROXY_CHECK_INTERVAL_MS : false,
  });
}
