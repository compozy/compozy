import * as actions from "@compozy/i18n/messages/session_actions";
import * as browser from "@compozy/i18n/messages/browser";
import { getLocale } from "@compozy/i18n";
import { toast } from "@compozy/ui";
import { useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSelector } from "@xstate/store-react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import {
  browserApi,
  browserKeys,
  browserQueries,
  browserTabHidden,
  browserTabViewStore,
  useBrowserTabCommands,
  type BrowserHomeId,
  type BrowserScope,
  type BrowserTab,
} from "@/systems/browser";
import { browserLocation } from "@/systems/browser/lib/browser-address";
import { useProfileReadScopeParams } from "@/systems/profiles";

import type { BrowserToolStep } from "../lib/browser-tool-step";
import { sessionReopenableTabsOptions } from "../lib/session-browser-query-options";
import { useOpenSessionBrowser } from "./use-open-session-browser";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

/**
 * `show` selects an open tab. `reopen` returns a closed tab. `address` opens the page of a tab
 * that cannot return in a new tab.
 */
export type BrowserStepLinkKind = "show" | "reopen" | "address";

const LIST_FRESH_MS = 30_000;

/** Whether the daemon can return a closed tab to `home`. Undefined until it answers. */
function useReopenable(scope: BrowserScope, home: BrowserHomeId, tabId: string, enabled: boolean) {
  const { data, isError } = useQuery({
    ...sessionReopenableTabsOptions(scope, home),
    enabled,
    // A computer on an older release answers with its open tabs.
    select: page => Boolean(page.tabs?.some(tab => tab.closed_at && tab.tab_id === tabId)),
  });
  return isError ? false : data;
}

/** Brings the page of a closed tab back: the tab itself, or its address in a new tab. */
function useReturnPage(
  scope: BrowserScope,
  sessionId: string,
  step: BrowserToolStep,
  show: ((tabId?: string) => void) | null
) {
  const client = useQueryClient();
  const { reopenTab } = useBrowserTabCommands(scope);
  const refresh = () => void client.invalidateQueries({ queryKey: browserKeys.tabs(scope) });
  // The window of a tab follows from its home, which the answer of the daemon already names.
  const land = (tab: BrowserTab) => {
    client.setQueryData(browserKeys.tab(scope, tab.tab_id), tab);
    show?.(tab.tab_id);
  };
  const address = browserLocation(step.url).href;
  const openAddress = useMutation({
    mutationFn: () =>
      browserApi.open(scope, {
        url: address,
        session_id: sessionId,
        browser_profile: "default",
        ephemeral: false,
        reuse_existing: true,
        reveal: false,
        runtime: "auto",
        viewport: { mode: "fill", width: 0, height: 0 },
      }),
    onSuccess: result => {
      if ("tab_id" in result) land(result);
      else show?.();
      refresh();
    },
    onError: error =>
      toast.error(
        error.message || actions.session_actions_could_not_open_browser({}, { locale: getLocale() })
      ),
  });
  const reopen = useMutation({
    mutationFn: () => reopenTab(step.tabId),
    onSuccess: land,
    onError: error => {
      toast.error(browser.browser_could_not_reopen_the_tab({}, { locale: getLocale() }), {
        description: error.message,
      });
      // The tab can be open again or past its time. Its lists say which link is true now.
      refresh();
    },
  });
  return { address, openAddress, reopen };
}

/** Whether the page of a step is closed. False until the whole list of open pages is known. */
function useTabClosed(scope: BrowserScope, tabId: string, available: boolean) {
  const leaving = useSelector(browserTabViewStore, state => state.context.closed);
  // The session header owns the live refresh of this list. A transcript line only reads it.
  const { data: closed = false } = useInfiniteQuery({
    ...browserQueries.tabs(scope),
    enabled: available && Boolean(scope.workspaceId),
    refetchInterval: false,
    staleTime: LIST_FRESH_MS,
    select: ({ pages }) =>
      !pages.at(-1)?.next_cursor &&
      !pages.some(page =>
        page.tabs?.some(tab => tab.tab_id === tabId && !browserTabHidden(leaving, scope, tab))
      ),
  });
  return closed;
}

/** How a closed page can return. Null while the daemon has not answered, or when it cannot. */
function useReturnKind(
  scope: BrowserScope,
  sessionId: string,
  { tabId, address }: { tabId: string; address: string },
  returnable: boolean
): Exclude<BrowserStepLinkKind, "show"> | null {
  const inSession = useReopenable(scope, sessionId, tabId, returnable);
  // An agent can also use a page of the workspace Browser.
  const inWorkspace = useReopenable(scope, "", tabId, returnable && inSession === false);
  if (!returnable) return null;
  if (inSession || inWorkspace) return "reopen";
  return inWorkspace === false && address ? "address" : null;
}

export function useSessionBrowserStep(step: BrowserToolStep) {
  const runtime = useSessionRuntimeRenderContext();
  const allProfiles = Boolean(useProfileReadScopeParams().all_profiles);
  const sessionId = runtime?.sessionId ?? "";
  const scope: BrowserScope = {
    workspaceId: runtime?.workspaceId ?? "",
    computerId: useCurrentComputerId(),
    profile: runtime?.sessionProfileName,
  };
  const openBrowser = useOpenSessionBrowser(scope, sessionId);
  const { address, openAddress, reopen } = useReturnPage(scope, sessionId, step, openBrowser);
  const available = Boolean(openBrowser) && !allProfiles;
  const closed = useTabClosed(scope, step.tabId, available);
  // A private page is gone with its tab, and an archived session has no Browser to return to.
  const returnable = available && closed && !step.ephemeral && !runtime?.sessionArchived;
  const back = useReturnKind(scope, sessionId, { tabId: step.tabId, address }, returnable);
  const link: BrowserStepLinkKind | null = available && !closed ? "show" : back;
  return {
    scope,
    link,
    pending: openAddress.isPending || reopen.isPending,
    follow: () => {
      if (link === "address") openAddress.mutate();
      else if (link === "reopen") reopen.mutate();
      else openBrowser?.(step.tabId);
    },
  };
}
