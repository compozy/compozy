import { showBrowserError } from "../lib/browser-error";
import type { BrowserTab, BrowserWindowAppProps } from "../types";
import { useBrowserTabs } from "./use-browser-tabs";

interface OpenPageOptions {
  background?: boolean;
  onOpened?: () => void;
  /** Shows the failure in place of the usual message. */
  onFailed?: (error: Error) => void;
}

/** Opens a page in the same Browser as `tab`, with its profile and its runtime. */
export function useBrowserOpenPage(
  app: BrowserWindowAppProps,
  tab: BrowserTab,
  supportsOpener = false
) {
  const { open } = useBrowserTabs(app, false);
  function openPage(
    url: string,
    { background = false, onOpened, onFailed = showBrowserError }: OpenPageOptions = {}
  ) {
    open.mutate(
      {
        url,
        ...(supportsOpener && { opener_tab_id: tab.tab_id }),
        session_id: tab.home_session_id || undefined,
        browser_profile: tab.browser_profile,
        ephemeral: tab.browser_profile === "incognito",
        reuse_existing: false,
        reveal: !background,
        ...(background && { background }),
        runtime: tab.runtime,
        viewport: tab.viewport,
      },
      {
        onSuccess: result => {
          onOpened?.();
          if (!("tab_id" in result)) app.onOpenStart?.();
          else if (!background) app.onOpenTab(result.tab_id);
        },
        onError: onFailed,
      }
    );
  }
  return { open, openPage };
}
