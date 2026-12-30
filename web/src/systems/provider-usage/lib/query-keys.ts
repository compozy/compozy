import { computerQueryKey, LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

export const providerUsageKeys = {
  all: computerQueryKey(LOCAL_COMPUTER_ID, "provider-usage"),
  envelope: (profile: string) => [...providerUsageKeys.all, "envelope", profile] as const,
  /** The complete names of the proxy accounts, apart from the envelope that has them masked. */
  accountNames: (profile: string, profileId: string, accountIds: readonly string[]) =>
    [...providerUsageKeys.all, "account-names", profile, profileId, accountIds] as const,
  proxies: () => [...providerUsageKeys.all, "proxy"] as const,
  /** What the daemon knows about the proxy, read again when its state in the envelope changes. */
  proxy: (state: string) => [...providerUsageKeys.all, "proxy", state] as const,
  /** The check that an operator asked for: every surface shows that it runs. */
  proxyCheck: () => [...providerUsageKeys.all, "proxy-check"] as const,
  refresh: (profile: string) => [...providerUsageKeys.all, "refresh", profile] as const,
};
