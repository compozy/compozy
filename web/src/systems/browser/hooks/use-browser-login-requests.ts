import { useQueries, useQueryClient, useMutation } from "@tanstack/react-query";
import type { BrowserScope, BrowserTab, BrowserLoginRequest } from "../types";
import { browserApi } from "../adapters/browser-api";
import { browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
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
