import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { browserApi } from "../adapters/browser-api";
import { browserAddress, browserLocation } from "../lib/browser-address";
import { browserKeys } from "../lib/query-keys";
import type { BrowserNavigateRequest, BrowserScope, BrowserTab } from "../types";

/** The address, the history and the loads of one page. */
export function useBrowserNavigation(
  scope: BrowserScope,
  tab: BrowserTab,
  searchUrl: string | undefined
) {
  const locale = useLocale();

  const client = useQueryClient();
  const id = tab.tab_id;
  const queryKey = browserKeys.tab(scope, id);
  const abort = useRef<AbortController | null>(null);
  useEffect(() => () => abort.current?.abort(), []);
  const nav = useMutation({
    mutationFn: (options: Partial<BrowserNavigateRequest>) => {
      abort.current?.abort();
      abort.current = new AbortController();
      return browserApi.navigate(
        scope,
        id,
        { url: "", direction: "", readiness: "", timeout_ms: 30000, reload: false, ...options },
        abort.current.signal
      );
    },
    onSettled: () => void client.invalidateQueries({ queryKey }),
  });
  const stop = useMutation({
    mutationFn: async (request: AbortController | null) => {
      // A pending navigation can start before the first loading snapshot arrives.
      const current = tab.loading
        ? tab
        : await browserApi.get(scope, id, AbortSignal.timeout(3000));
      if (request !== abort.current || request?.signal.aborted || !current.loading) return;
      const generation = current.navigation_id;
      if (!generation)
        throw new Error(m.browser_this_browser_cannot_stop_the_current_navigation({}, { locale }));
      const command: BrowserNavigateRequest = {
        direction: "stop",
        navigation_id: generation,
        url: "",
        readiness: "",
        timeout_ms: 3000,
        reload: false,
      };
      await browserApi.navigate(scope, id, command, AbortSignal.timeout(5000));
      if (request === abort.current) {
        request?.abort();
        abort.current = null;
        nav.reset();
      }
    },
    onSettled: () => void client.invalidateQueries({ queryKey }),
    onError: error => {
      if (error.name !== "AbortError") toast.error(error.message);
    },
  });
  const navigate = (input: string) => {
    const url = browserAddress(input, searchUrl);
    if (!url) {
      toast.error(m.browser_enter_an_http_or_https_address({}, { locale }));
      return;
    }
    nav.mutate({ url });
  };
  const historyAction = (direction: "back" | "forward", allowed?: boolean) =>
    allowed === true || (!tab.state && allowed === undefined)
      ? () => nav.mutate({ direction })
      : undefined;
  // A failed link can leave the previous page active. Only the local operator gets the full URL.
  const retryUrl = tab.load_error?.retry_url && browserLocation(tab.load_error.retry_url).href;
  return {
    address: retryUrl || tab.load_error?.url || tab.url,
    back: historyAction("back", tab.can_go_back),
    forward: historyAction("forward", tab.can_go_forward),
    navigationError:
      nav.isPending || tab.loading
        ? undefined
        : tab.load_error?.code ||
          (nav.error?.name === "AbortError"
            ? undefined
            : nav.error?.message || (nav.data?.url === tab.url ? nav.data.load_error : undefined)),
    retryNavigation: () => {
      if (!tab.load_error) return nav.mutate(nav.variables ?? { reload: true });
      nav.mutate(retryUrl ? { url: retryUrl } : { reload: true });
    },
    nav,
    navigate,
    reload: () => nav.mutate({ reload: true }),
    stop:
      !stop.isPending && (tab.navigation_id || nav.isPending)
        ? () => stop.mutate(abort.current)
        : undefined,
  };
}
