import type { BrowserTab } from "../types";
import { BrowserApiError } from "../adapters/browser-http";
import { BrowserViewportState } from "./browser-viewport-state";

import type { BrowserWindowOptions } from "../hooks/use-browser-window";
import { useBrowserTabs, useBrowserTab } from "../hooks/use-browser-tabs";
import { browserKeys } from "../lib/query-keys";
import { BrowserStartView } from "./browser-start-view";
import { BrowserWorkspaceJournal } from "./browser-workspace-journal";
import { BrowserTabWindow } from "./browser-tab-window";
import { BrowserWindowSkeleton } from "./browser-window-skeleton";

export function BrowserWindowApp(props: BrowserWindowOptions) {
  const key = JSON.stringify([...browserKeys.all(props), props.mode, props.tabId, props.readOnly]);
  if (props.mode === "journal") return <BrowserWorkspaceJournal key={key} {...props} />;
  if (props.mode === "tab" && props.tabId)
    return <TabBody key={key} app={props} id={props.tabId} />;
  return <BrowserStartView key={key} {...props} />;
}

function TabBody({ app, id }: { app: BrowserWindowOptions; id: string }) {
  const tab = useBrowserTab(app, id);
  if (tab.isPending) return <BrowserWindowSkeleton page />;
  const error = tab.error;
  const denied = error instanceof BrowserApiError && (error.status === 401 || error.status === 403);
  if (error instanceof BrowserApiError && error.code === "browser_tab_not_found") {
    if (tab.data) return <ClosedTab app={app} tab={tab.data} reason={error.message} />;
    return (
      <BrowserViewportState
        state="closed"
        description={error.message}
        onBrowser={app.onOpenStart}
      />
    );
  }
  if (!tab.data || denied)
    return (
      <BrowserViewportState
        state="unavailable"
        description={error?.message}
        onRetry={() => void tab.refetch()}
        pending={tab.isFetching}
        onBrowser={app.onOpenStart}
      />
    );
  return <BrowserTabWindow app={{ ...app, stale: Boolean(error) }} tab={tab.data} />;
}

function ClosedTab({
  app,
  tab,
  reason,
}: {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  reason: string;
}) {
  const { open } = useBrowserTabs(app, false);
  const reopen = () =>
    open.mutate(
      {
        url: tab.url,
        browser_profile: tab.browser_profile,
        ephemeral: tab.browser_profile === "incognito",
        reuse_existing: false,
        reveal: true,
        runtime: tab.runtime,
        viewport: tab.viewport,
      },
      {
        onSuccess: result => {
          if ("tab_id" in result) app.onOpenTab(result.tab_id);
          else app.onOpenStart?.();
        },
      }
    );
  return (
    <BrowserViewportState
      state="closed"
      description={open.error?.message ?? reason}
      onRetry={app.readOnly || !tab.url ? undefined : reopen}
      pending={open.isPending}
      onBrowser={app.onOpenStart}
    />
  );
}
