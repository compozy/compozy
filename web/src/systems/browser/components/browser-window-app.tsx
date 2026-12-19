import { useEffect, useRef } from "react";
import { isRemoteComputerId } from "@/lib/computer-scope";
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

const closeReasons = {
  closed_by_user: "You closed this tab.",
  closed_by_agent: "The agent closed this tab.",
  closed_by_page: null,
  navigation_blocked: "The browser blocked this popup.",
  idle: "This tab closed after a period of inactivity.",
  loop_cancelled: "The loop stopped.",
  profile_cleared: "The browser profile was cleared.",
  runtime_switch: "This tab moved to another runtime.",
  crashed: "The browser stopped unexpectedly.",
};
function TabBody({ app, id }: { app: BrowserWindowOptions; id: string }) {
  const tab = useBrowserTab(app, id);
  if (tab.isPending) return <BrowserWindowSkeleton page />;
  const error = tab.error;
  const denied = error instanceof BrowserApiError && (error.status === 401 || error.status === 403);
  if (error instanceof BrowserApiError && error.code === "browser_tab_not_found") {
    const reason = error.reason ? closeReasons[error.reason] : error.message;
    if (reason === null && app.onClose) return <ClosedPopup onClose={app.onClose} />;
    if (tab.data && reason) return <ClosedTab app={app} tab={tab.data} reason={reason} />;
    return (
      <BrowserViewportState
        state="closed"
        description={reason ?? undefined}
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
  // The daemon temporarily suspends input while the driver annotates or inspects a page.
  // Keep the driver's host mounted. Remote readers have no viewer permissions.
  const { viewer, state } = tab.data;
  const localTransfer =
    !isRemoteComputerId(app.computerId) && (state === "attaching" || state === "switching");
  const readOnly = viewer
    ? !viewer.can_drive && !viewer.driving && !localTransfer
    : isRemoteComputerId(app.computerId);
  return (
    <BrowserTabWindow
      app={{
        ...app,
        stale: Boolean(error),
        readOnly: Boolean(app.readOnly || readOnly),
      }}
      tab={tab.data}
    />
  );
}

function ClosedPopup({ onClose }: { onClose: () => void }) {
  const requested = useRef(false);
  useEffect(() => {
    if (requested.current) return;
    requested.current = true;
    onClose();
  }, [onClose]);
  return null;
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
      onRetry={
        app.readOnly || tab.viewer?.can_drive === false || !tab.url || tab.vault_tainted
          ? undefined
          : reopen
      }
      pending={open.isPending}
      onBrowser={app.onOpenStart}
    />
  );
}
