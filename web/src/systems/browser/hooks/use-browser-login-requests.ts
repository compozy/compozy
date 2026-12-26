import { useWindowQuery } from "@/hooks/use-window-query";
import { useMutation, useQueries, useQueryClient } from "@tanstack/react-query";
import type { BrowserScope, BrowserTab, BrowserLoginRequest } from "../types";
import { browserApi } from "../adapters/browser-api";
import { BROWSER_RECOVERY_INTERVAL_MS, browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
import { useBrowserCatalogStream } from "./use-browser-catalog-stream";

/** The sign-ins that wait for a session and its subagents, on any page of the workspace. */
export function useBrowserPendingLogins(
  scope: BrowserScope,
  sessionId: string,
  { enabled = true }: { enabled?: boolean } = {}
) {
  const active = enabled && Boolean(scope.workspaceId && sessionId);
  const live = useBrowserCatalogStream(scope, { enabled: active });
  const query = useWindowQuery({
    ...browserQueries.pendingLogins(scope, sessionId),
    enabled: active,
    refetchInterval: live ? false : BROWSER_RECOVERY_INTERVAL_MS,
  });
  return { requests: query.data?.requests ?? [], error: query.error };
}

/**
 * Whether a request still waits after an import for it. The daemon ends the import after it tried to
 * load the page again, so the page of such a request did not load.
 */
export function useBrowserLoginWaits(
  scope: BrowserScope,
  { tabId, requestId, imported }: { tabId: string; requestId: string; imported: boolean }
) {
  const { data } = useWindowQuery({
    ...browserQueries.loginAfterImport(scope, tabId, requestId),
    enabled: imported && Boolean(scope.workspaceId && tabId),
  });
  return imported && data?.status === "pending";
}

export function useBrowserLoginRequests(scope: BrowserScope, tabs: readonly BrowserTab[]) {
  const client = useQueryClient();
  const owner = (id: string) =>
    scope.workspaceId === "global"
      ? { ...scope, workspaceId: tabs.find(tab => tab.tab_id === id)?.workspace_id ?? "" }
      : scope;
  const queries = useQueries({
    queries: tabs.flatMap(tab =>
      tab.control.login_req_id
        ? [browserQueries.login(owner(tab.tab_id), tab.tab_id, tab.control.login_req_id)]
        : []
    ),
  });
  function onSuccess(request: BrowserLoginRequest) {
    client.setQueryData(
      browserKeys.login(owner(request.tab_id), request.tab_id, request.request_id),
      request
    );
    void client.invalidateQueries({
      queryKey: browserKeys.tab(owner(request.tab_id), request.tab_id),
    });
    void client.invalidateQueries({ queryKey: browserKeys.tabs(scope) });
    void client.invalidateQueries({
      queryKey: browserKeys.pendingLogins(owner(request.tab_id)),
    });
  }
  const resolve = useMutation({
    mutationFn: ({
      tabId,
      requestId,
      outcome,
    }: {
      tabId: string;
      requestId: string;
      outcome: string;
    }) => browserApi.resolveLogin(owner(tabId), tabId, requestId, { outcome }),
    onSuccess,
  });
  const ack = useMutation({
    mutationFn: (item: BrowserLoginRequest) =>
      browserApi.ackLogin(owner(item.tab_id), item.tab_id, item.request_id),
    onSuccess,
  });
  return {
    requests: queries.flatMap(q => (q.data ? [q.data] : [])),
    isLoading: queries.some(q => q.isLoading),
    error: queries.find(q => q.error)?.error,
    resolve,
    ack,
  };
}
