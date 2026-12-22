import * as actions from "@compozy/i18n/messages/session_actions";
import { getLocale } from "@compozy/i18n";
import { toast } from "@compozy/ui";
import { useInfiniteQuery, useMutation, useQueryClient } from "@tanstack/react-query";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { browserApi, browserKeys, browserQueries, type BrowserScope } from "@/systems/browser";
import { browserLocation } from "@/systems/browser/lib/browser-address";
import { useProfileReadScopeParams } from "@/systems/profiles";

import type { BrowserToolStep } from "../lib/browser-tool-step";
import { useOpenSessionBrowser } from "./use-open-session-browser";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

/** `show` selects an open tab. `address` opens the page of a closed tab in a new tab. */
export type BrowserStepLinkKind = "show" | "reopen" | "address";

const LIST_FRESH_MS = 30_000;

export function useSessionBrowserStep(step: BrowserToolStep) {
  const runtime = useSessionRuntimeRenderContext();
  const client = useQueryClient();
  const allProfiles = Boolean(useProfileReadScopeParams().all_profiles);
  const scope: BrowserScope = {
    workspaceId: runtime?.workspaceId ?? "",
    computerId: useCurrentComputerId(),
    profile: runtime?.sessionProfileName,
  };
  const openBrowser = useOpenSessionBrowser(scope);
  const available = Boolean(openBrowser) && !allProfiles;
  // The session header owns the live refresh of this list. A transcript line only reads it.
  const { data: closed } = useInfiniteQuery({
    ...browserQueries.tabs(scope),
    enabled: available && Boolean(scope.workspaceId),
    refetchInterval: false,
    staleTime: LIST_FRESH_MS,
    select: ({ pages }) =>
      !pages.at(-1)?.next_cursor &&
      !pages.some(page => page.tabs?.some(tab => tab.tab_id === step.tabId)),
  });
  const address = browserLocation(step.url).href;
  const openAddress = useMutation({
    mutationFn: () =>
      browserApi.open(scope, {
        url: address,
        browser_profile: "default",
        ephemeral: false,
        reuse_existing: true,
        reveal: false,
        runtime: "auto",
        viewport: { mode: "fill", width: 0, height: 0 },
      }),
    onSuccess: result => {
      // The window of the tab follows from its home, which this answer already names.
      if ("tab_id" in result) client.setQueryData(browserKeys.tab(scope, result.tab_id), result);
      openBrowser?.("tab_id" in result ? result.tab_id : undefined);
      void client.invalidateQueries({ queryKey: browserKeys.tabs(scope) });
    },
    onError: error =>
      toast.error(
        error.message || actions.session_actions_could_not_open_browser({}, { locale: getLocale() })
      ),
  });
  let link: BrowserStepLinkKind | null = null;
  if (available && !closed) link = "show";
  else if (available && address && !runtime?.sessionArchived) link = "address";
  return {
    scope,
    link,
    pending: openAddress.isPending,
    follow: () => {
      if (link === "address") openAddress.mutate();
      else openBrowser?.(step.tabId);
    },
  };
}
