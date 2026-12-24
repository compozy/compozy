import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { toast } from "@compozy/ui";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { browserApi } from "../adapters/browser-api";
import { BrowserApiError } from "../adapters/browser-http";
import { browserLocation } from "../lib/browser-address";
import { BLOCKED_LOAD_CODE } from "../lib/browser-page-status";
import { browserKeys } from "../lib/query-keys";
import type { BrowserNavigateRequest, BrowserScope, BrowserTab } from "../types";

/** The address, the history and the loads of one page. */
export function useBrowserNavigation(scope: BrowserScope, tab: BrowserTab) {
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
        { url: "", direction: "", readiness: "none", timeout_ms: 30000, reload: false, ...options },
        abort.current.signal
      );
    },
    // The answer does not wait for the load. The mutation stays pending until the snapshot can say
    // that the page loads, so the load has no gap.
    onSettled: () => client.invalidateQueries({ queryKey }),
  });
  const stop = useMutation({
    mutationFn: async (request: AbortController | null) => {
      // A pending navigation can start before the first loading snapshot arrives.
      // A page that waits for its server does not load, but Stop ends the wait.
      const active = (page: BrowserTab) => Boolean(page.loading || page.waiting_for_server);
      const current = active(tab)
        ? tab
        : await browserApi.get(scope, id, AbortSignal.timeout(3000));
      if (request !== abort.current || request?.signal.aborted || !active(current)) return;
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
  const historyAction = (direction: "back" | "forward", allowed?: boolean) =>
    allowed === true || (!tab.state && allowed === undefined)
      ? () => nav.mutate({ direction })
      : undefined;
  // A failed link can leave the previous page active. Only the local operator gets the full URL.
  const retryUrl = tab.load_error?.retry_url && browserLocation(tab.load_error.retry_url).href;
  // The snapshot has no code for a rule. The command that the rule refused knows the cause.
  const blocked =
    nav.error instanceof BrowserApiError && nav.error.code === "browser_navigation_blocked";
  const failure = tab.load_error && (blocked ? BLOCKED_LOAD_CODE : tab.load_error.code);
  return {
    address: retryUrl || tab.load_error?.url || tab.url,
    back: historyAction("back", tab.can_go_back),
    forward: historyAction("forward", tab.can_go_forward),
    // Only the page itself can fail. A command that failed says nothing about the page on screen.
    navigationError: nav.isPending || tab.loading ? undefined : failure,
    commandError:
      tab.load_error || nav.error?.name === "AbortError" ? undefined : nav.error?.message,
    dismissCommandError: nav.reset,
    /** The address that loads. A new address is not in the snapshot before its document starts. */
    loadingUrl: (nav.isPending && nav.variables.url) || tab.url,
    /** Changes with each navigation that starts here, so the load time starts again. */
    loadAttempt: nav.submittedAt,
    retryNavigation: () => nav.mutate(retryUrl ? { url: retryUrl } : { reload: true }),
    nav,
    navigate: (url: string) => nav.mutate({ url }),
    reload: () => nav.mutate({ reload: true }),
    stop:
      !stop.isPending && (tab.navigation_id || nav.isPending)
        ? () => stop.mutate(abort.current)
        : undefined,
  };
}
