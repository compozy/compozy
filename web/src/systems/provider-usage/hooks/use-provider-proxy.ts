"use client";

import { useLocale } from "@compozy/i18n/react";
import {
  keepPreviousData,
  useIsMutating,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";

import { toast } from "@compozy/ui";

import { checkProviderProxy } from "../adapters/provider-usage-api";
import { withProxyStatus } from "../lib/proxy-state";
import { providerUsageKeys } from "../lib/query-keys";
import { providerProxyOptions } from "../lib/query-options";
import { providerUsageErrorMessage } from "../lib/status";
import type { ProviderUsageViewModel } from "../lib/view-model";
import type { ProviderProxyStatus } from "../types";

import { useRefreshProviderUsage } from "./use-refresh-provider-usage";

/** What a panel can say and do about the provider proxy itself. */
export interface ProviderProxyConnection {
  /** Sessions reach the proxy, whether or not its accounts are visible. */
  connected: boolean;
  /** `null` while this client does not know. */
  hasManagementKey: boolean | null;
  /** The proxy's own page; `null` when this client cannot open it. */
  pageUrl: string | null;
  /** Asks the daemon to contact the proxy now, then to read its accounts again. Only a local
   * operator can ask, so it is `null` for a remote client. */
  check: (() => void) | null;
  /** A check that an operator asked for runs now, from this surface or another one. */
  checking: boolean;
  /** Reads the address and the key state again: another surface can have changed them. */
  reread: () => void;
}

export interface ProviderProxyState {
  connection: ProviderProxyConnection;
  /** The usage with the state of the proxy itself. */
  viewModel: ProviderUsageViewModel | null;
}

export interface UseProviderProxyOptions {
  /** This client is not the local operator, and the address is on the daemon's network. */
  remoteClient: boolean;
}

/** The management page of the proxy: its origin and one fixed path, never a credential or query. */
function proxyPageUrl(status: ProviderProxyStatus | undefined): string | null {
  if (!status?.base_url || !URL.canParse(status.base_url)) return null;
  const { origin, protocol } = new URL(status.base_url);
  if (protocol !== "http:" && protocol !== "https:") return null;
  return `${origin}/management.html`;
}

/** The proxy behind the accounts of a usage read. Nothing is read while no provider uses one. */
export function useProviderProxy(
  profile: string,
  viewModel: ProviderUsageViewModel | null,
  { remoteClient }: UseProviderProxyOptions
): ProviderProxyState {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const refresh = useRefreshProviderUsage(profile);
  const proxy = viewModel?.proxy ?? null;
  const {
    data: status,
    isFetching,
    isPlaceholderData,
  } = useQuery({
    ...providerProxyOptions(proxy?.state ?? "none"),
    enabled: proxy !== null,
    placeholderData: keepPreviousData,
  });
  const providerIds = proxy?.providers.map(({ id }) => id) ?? [];
  const reread = () =>
    void queryClient.invalidateQueries({ queryKey: providerUsageKeys.proxies() });
  const checking = useIsMutating({ mutationKey: providerUsageKeys.proxyCheck() }) > 0;
  const check = useMutation({
    mutationKey: providerUsageKeys.proxyCheck(),
    mutationFn: () => checkProviderProxy(),
    onSuccess: () => refresh.mutateAsync({ intent: "explicit", providerIds }),
    onError: error => {
      toast.error(providerUsageErrorMessage(error, locale));
      // The reason can have changed, and the accounts on screen say which one it is.
      refresh.mutate({ intent: "background", providerIds, maxAgeSeconds: 0 });
    },
    onSettled: reread,
  });
  return {
    connection: {
      connected: status?.state === "connected",
      hasManagementKey: status?.has_management_key ?? null,
      pageUrl: remoteClient ? null : proxyPageUrl(status),
      check: remoteClient ? null : () => check.mutate(),
      checking,
      reread,
    },
    viewModel:
      viewModel &&
      withProxyStatus(viewModel, {
        // The state from before the usage changed does not explain the change.
        status: isPlaceholderData ? null : (status ?? null),
        reading: isFetching,
        checking,
      }),
  };
}
