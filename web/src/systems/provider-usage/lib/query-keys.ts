import { computerQueryKey, LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

export const providerUsageKeys = {
  all: computerQueryKey(LOCAL_COMPUTER_ID, "provider-usage"),
  envelope: (profile: string) => [...providerUsageKeys.all, "envelope", profile] as const,
  proxies: () => [...providerUsageKeys.all, "proxy"] as const,
  /** What the daemon knows about the proxy, read again when its state in the envelope changes. */
  proxy: (state: string) => [...providerUsageKeys.all, "proxy", state] as const,
  refresh: (profile: string) => [...providerUsageKeys.all, "refresh", profile] as const,
};
