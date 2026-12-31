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

import { checkProviderProxy, recheckProviderProxyAccount } from "../adapters/provider-usage-api";
import { withProxyCheck } from "../lib/proxy-state";
import { providerUsageKeys } from "../lib/query-keys";
import { providerProxyOptions } from "../lib/query-options";
import { providerUsageErrorMessage } from "../lib/status";
import type { ProviderUsageViewModel } from "../lib/view-model";
import type { ProviderProxyRecheckReason, ProviderProxyStatus } from "../types";

import { useRefreshProviderUsage } from "./use-refresh-provider-usage";

/** The test of one account that waits for quota. */
export interface ProviderAccountTest {
  /** Resolves only when the account passed the test. */
  run: (accountId: string) => Promise<void>;
  /** Why the server cannot test an account; `null` when it can. */
  unavailable: ProviderProxyRecheckReason | null;
}

/** What a panel can say and do about the provider proxy itself. */
export interface ProviderProxyConnection {
  /** The proxy's own page; `null` when this client cannot open it. */
  pageUrl: string | null;
  /** Asks the daemon to contact the proxy now, then to read its accounts again. Only a local
   * operator can ask, so it is `null` for a remote client. */
  check: (() => void) | null;
  /** A check that an operator asked for runs now, from this surface or another one. */
  checking: boolean;
  /** Reads the address and the key state again: another surface can have changed them. */
  reread: () => void;
  /** Only a local operator can test an account, so it is `null` for a remote client. */
  accountTest: ProviderAccountTest | null;
}

export interface ProviderProxyState {
  connection: ProviderProxyConnection;
  /** The usage, which does not call the proxy offline while a check runs. */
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

function recheckUnavailable({
  recheck: { available, reason },
}: ProviderProxyStatus): ProviderProxyRecheckReason | null {
  return available ? null : (reason ?? "verify_endpoint_unavailable");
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
  // Usage says what is wrong with the proxy. Its address is only for the link of a local operator.
  const { data: status } = useQuery({
    ...providerProxyOptions(proxy?.state ?? "none"),
    enabled: proxy !== null && !remoteClient,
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
  const testAccount = async (accountId: string) => {
    try {
      await recheckProviderProxyAccount(accountId);
    } finally {
      // A refused test can also change what the daemon knows about the account or the server.
      reread();
      void queryClient.invalidateQueries({ queryKey: providerUsageKeys.envelope(profile) });
    }
  };
  return {
    connection: {
      pageUrl: remoteClient ? null : proxyPageUrl(status),
      check: remoteClient ? null : () => check.mutate(),
      checking,
      reread,
      accountTest:
        remoteClient || !status
          ? null
          : { run: testAccount, unavailable: recheckUnavailable(status) },
    },
    viewModel: viewModel && withProxyCheck(viewModel, checking),
  };
}
