import { useSelector } from "@xstate/store-react";
import { useEffect } from "react";

import {
  browserTabKey,
  browserTabViewStore,
  browserViewKey,
} from "../stores/browser-tab-view-store";
import type { BrowserHomeId, BrowserScope, BrowserTab } from "../types";
import { useBrowserHomeTabs } from "./use-browser-home";
import { useBrowserTabCommands } from "./use-browser-tab-commands";

interface BrowserCloseFailure {
  /** The tabs that stayed open, in wire order. */
  tabs: BrowserTab[];
  /** Closes them again. The failure goes at once and returns if the close fails again. */
  retry: () => void;
  dismiss: () => void;
}

/**
 * The tabs of one Browser that could not close. The caller renders them while `shown` is true;
 * without such a view, a failure goes to a toast.
 */
export function useBrowserCloseFailure(
  scope: BrowserScope,
  home: BrowserHomeId,
  shown: boolean
): BrowserCloseFailure | undefined {
  const list = useBrowserHomeTabs(scope, home, { enabled: shown });
  const { closeTabs } = useBrowserTabCommands(scope);
  const failed = useSelector(browserTabViewStore, state => state.context.failed);
  // A window that names a child session shows the Browser of its parent. Its tabs name that one.
  const view = browserViewKey(scope, list.tabs[0]?.home_session_id ?? home);
  useEffect(() => {
    if (!shown) return;
    browserTabViewStore.trigger.failureViewOpened({ view });
    return () => browserTabViewStore.trigger.failureViewClosed({ view });
  }, [shown, view]);

  const tabs = list.tabs.filter(tab => failed[browserTabKey(scope, tab.tab_id)] === tab.life);
  if (!shown || !tabs.length) return;
  return {
    tabs,
    retry: () => closeTabs(tabs),
    dismiss: () =>
      browserTabViewStore.trigger.failuresDismissed({
        keys: tabs.map(tab => browserTabKey(scope, tab.tab_id)),
      }),
  };
}
