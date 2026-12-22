import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/browser";
import { useEffect, useRef } from "react";
import { useLiveTab, useSavedTab } from "../hooks/use-browser-window-tab";
import { useTopbarSlot } from "@compozy/ui";
import { isRemoteComputerId } from "@/lib/computer-scope";
import type { BrowserTab } from "../types";
import { BrowserApiError } from "../adapters/browser-http";
import { BrowserViewportState } from "./browser-viewport-state";
import { BrowserControlStrip } from "./browser-control-strip";

import type { BrowserWindowOptions } from "../hooks/use-browser-window";
import { useBrowserTabs } from "../hooks/use-browser-tabs";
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

const closeReasons = (locale: Locale) => ({
  closed_by_user: m.browser_you_closed_this_tab({}, { locale }),
  closed_by_agent: m.browser_the_agent_closed_this_tab({}, { locale }),
  closed_by_page: null,
  navigation_blocked: m.browser_the_browser_blocked_this_popup({}, { locale }),
  idle: m.browser_this_tab_closed_after_a_period_of_inactivity({}, { locale }),
  loop_cancelled: m.browser_the_loop_stopped({}, { locale }),
  loop_ended: m.browser_this_tab_closed_when_its_loop_finished({}, { locale }),
  session_archived: m.browser_this_tab_closed_when_its_session_was_archived({}, { locale }),
  session_deleted: m.browser_this_tab_closed_when_its_session_was_deleted({}, { locale }),
  profile_cleared: m.browser_the_browser_profile_was_cleared({}, { locale }),
  runtime_switch: m.browser_this_tab_moved_to_another_runtime({}, { locale }),
  crashed: m.browser_the_browser_stopped_unexpectedly({}, { locale }),
});
type TabProps = { app: BrowserWindowOptions; id: string };

function TabBody({ app, id }: TabProps) {
  const { cached, inspect, pages, listed, snapshot } = useSavedTab(app, id);
  if (snapshot?.state === "dormant") {
    if (isMissingTab(cached.error))
      return <MissingTab app={app} tab={snapshot} error={cached.error} />;
    return (
      <DormantTab
        app={app}
        tab={snapshot}
        error={cached.error}
        pending={cached.isFetching}
        onReopen={() => void cached.refetch({ cancelRefetch: false })}
      />
    );
  }
  if (inspect && !snapshot) {
    if (pages.isError)
      return (
        <BrowserViewportState
          state="unavailable"
          description={pages.error.message}
          onRetry={() => void pages.refetch()}
          pending={pages.isFetching}
          onBrowser={app.onOpenStart}
        />
      );
    if (pages.isPending || pages.hasNextPage) return <BrowserWindowSkeleton page />;
  }
  return (
    <LiveTab
      app={app}
      id={id}
      resuming={listed?.state === "dormant" || cached.isFetchedAfterMount}
    />
  );
}

function DormantTab({
  app,
  tab,
  error,
  pending,
  onReopen,
}: {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  error: Error | null;
  pending: boolean;
  onReopen: () => void;
}) {
  const locale = useLocale();

  const active = Boolean(app.focused && app.visible !== false && !app.readOnly);
  // An earlier Start or Journal prefetch can already have failed for this selection.
  const wasActive = useRef(active && Boolean(error));
  useEffect(() => {
    if (!wasActive.current && active && !pending) onReopen();
    wasActive.current = active;
  }, [active, pending, onReopen]);
  const title = tab.vault_tainted
    ? m.browser_browser({}, { locale })
    : tab.title || m.browser_browser({}, { locale });
  useTopbarSlot({
    tabLabel: error
      ? m.browser_browser({}, { locale })
      : m.browser_dormant_title({ title }, { locale }),
  });
  const retry = app.readOnly ? undefined : onReopen;
  if (error)
    return (
      <BrowserViewportState
        state="unavailable"
        description={error.message}
        onRetry={retry}
        pending={pending}
        onBrowser={app.onOpenStart}
      />
    );
  if (active || pending) return <BrowserWindowSkeleton page />;
  return (
    <>
      <BrowserControlStrip state="dormant" agent="" detail={title} />
      <BrowserViewportState state="dormant" onRetry={retry} onBrowser={app.onOpenStart} />
    </>
  );
}

function isMissingTab(error: Error | null): error is BrowserApiError {
  return error instanceof BrowserApiError && error.code === "browser_tab_not_found";
}

function LiveTab({ app, id, resuming }: TabProps & { resuming: boolean }) {
  const tab = useLiveTab(app, id, resuming);
  if (tab.isPending) return <BrowserWindowSkeleton page />;
  const error = tab.error;
  if (isMissingTab(error)) return <MissingTab app={app} tab={tab.data} error={error} />;
  const denied = error instanceof BrowserApiError && (error.status === 401 || error.status === 403);
  if (!tab.data || tab.data.state === "dormant" || denied)
    return (
      <BrowserViewportState
        state="unavailable"
        description={error?.message}
        onRetry={() => void tab.refetch()}
        pending={tab.isFetching}
        onBrowser={app.onOpenStart}
      />
    );
  return (
    <BrowserTabWindow
      app={{
        ...app,
        stale: Boolean(error),
        readOnly: isViewOnly(app, tab.data),
      }}
      tab={tab.data}
    />
  );
}

function isViewOnly(app: BrowserWindowOptions, tab: BrowserTab) {
  if (app.readOnly) return true;
  const remote = isRemoteComputerId(app.computerId);
  if (!tab.viewer) return remote;
  if (tab.viewer.can_drive || tab.viewer.driving) return false;
  if (remote) return true;
  if (tab.state === "attaching" || tab.state === "switching") return false;
  // DevTools temporarily suspends input even if nobody has claimed the native tab.
  return !(tab.runtime === "desktop" && tab.control.devtools && tab.control.owner === "unclaimed");
}

function MissingTab({
  app,
  tab,
  error,
}: {
  app: BrowserWindowOptions;
  tab: BrowserTab | undefined;
  error: BrowserApiError;
}) {
  const locale = useLocale();

  const reason = error.reason ? closeReasons(locale)[error.reason] : error.message;
  if (reason === null && app.onClose) return <ClosedPopup onClose={app.onClose} />;
  if (tab && reason) return <ClosedTab app={app} tab={tab} reason={reason} />;
  return (
    <BrowserViewportState
      state="closed"
      description={reason ?? undefined}
      onBrowser={app.onOpenStart}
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
