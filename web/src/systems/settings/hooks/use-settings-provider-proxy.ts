import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import {
  useIsMutating,
  useMutation,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";

import { toast } from "@compozy/ui";
import { useWindowQuery } from "@/hooks/use-window-query";
import { modelCatalogKeys } from "@/systems/model-catalog";
import {
  checkProviderProxy,
  connectProviderProxy,
  disconnectProviderProxy,
  providerUsageKeys,
  updateProviderProxy,
  type ProviderProxyPatch,
  type ProviderProxyStatus,
} from "@/systems/provider-usage";
import { providerKeys } from "@/systems/providers";

import type { ProviderProxyChange } from "../lib/provider-proxy";
import { settingsProviderProxyOptions } from "../lib/provider-proxy-query";
import { settingsKeys } from "../lib/query-keys";

export function useSettingsProviderProxy() {
  return useWindowQuery(settingsProviderProxyOptions());
}

function showProviderProxy(queryClient: QueryClient, status: ProviderProxyStatus) {
  queryClient.setQueryData(settingsProviderProxyOptions().queryKey, status);
}

/**
 * A route changes the sign-in of its provider, the models that it has and the accounts in Usage, so
 * their readers read again. A refused check also changes the state that the daemon keeps. No control
 * waits for these reads, because the answer of each request already has the new state.
 */
function rereadProviderRoutes(queryClient: QueryClient) {
  return Promise.all([
    queryClient.invalidateQueries({ queryKey: providerUsageKeys.all }),
    queryClient.invalidateQueries({ queryKey: settingsKeys.providersRoot() }),
    queryClient.invalidateQueries({ queryKey: providerKeys.all }),
    queryClient.invalidateQueries({ queryKey: modelCatalogKeys.all }),
  ]);
}

/**
 * Sends the form of the dialog. The mutation cache would keep the keys after the dialog closes, so
 * the entry has no retention: it ends with the dialog that owns the form.
 */
export function useSaveProviderProxy() {
  const locale = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    gcTime: 0,
    mutationFn: (change: ProviderProxyChange) =>
      change.kind === "connect"
        ? connectProviderProxy(change.body)
        : updateProviderProxy(change.body),
    onSuccess: (status, change) => {
      showProviderProxy(queryClient, status);
      if (change.kind === "connect") {
        toast.success(m.settings_providers_proxy_connected_toast({}, { locale }));
      }
    },
    onSettled: () => void rereadProviderRoutes(queryClient),
  });
}

/** Saves one switch or one route at once. */
export function useUpdateProviderProxy() {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (patch: ProviderProxyPatch) => updateProviderProxy(patch),
    onSuccess: status => showProviderProxy(queryClient, status),
    onSettled: () => void rereadProviderRoutes(queryClient),
  });
}

/**
 * Contacts the proxy now. The daemon keeps the reason of a refusal in the state. `checking` is also
 * true for a check that Usage started, because both surfaces share the key.
 */
export function useCheckProviderProxy() {
  const queryClient = useQueryClient();
  const checking = useIsMutating({ mutationKey: providerUsageKeys.proxyCheck() }) > 0;
  const { mutate, error } = useMutation({
    mutationKey: providerUsageKeys.proxyCheck(),
    mutationFn: () => checkProviderProxy(),
    onSuccess: status => showProviderProxy(queryClient, status),
    onSettled: () => void rereadProviderRoutes(queryClient),
  });
  return { check: () => mutate(), checking, error };
}

export function useDisconnectProviderProxy() {
  const locale = useLocale();
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: () => disconnectProviderProxy(),
    onSuccess: status => {
      showProviderProxy(queryClient, status);
      toast.success(m.settings_providers_proxy_disconnected_toast({}, { locale }));
    },
    onSettled: () => void rereadProviderRoutes(queryClient),
  });
}
