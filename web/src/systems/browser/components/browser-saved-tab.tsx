import { useEffect, useRef, useState } from "react";
import { useLocale } from "@compozy/i18n/react";
import { useTopbarSlot } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { BrowserApiError, isMissingTab } from "../adapters/browser-http";
import { useBrowserLoadStage } from "../hooks/use-browser-load-stage";
import type { BrowserWindowOptions } from "../hooks/use-browser-window";
import { useLiveTab, useSavedTab } from "../hooks/use-browser-window-tab";
import { browserLocation } from "../lib/browser-address";
import { tabLimitText } from "../lib/browser-page-status";
import type { BrowserTab } from "../types";
import { BrowserChromeBar } from "./browser-chrome-bar";
import { BrowserLoadProgress } from "./browser-load-progress";
import { BrowserMissingTab } from "./browser-missing-tab";
import { BrowserTabWindow } from "./browser-tab-window";
import { BrowserViewportState } from "./browser-viewport-state";
import { BrowserWindowSkeleton } from "./browser-window-skeleton";

interface SavedTabProps {
  app: BrowserWindowOptions;
  id: string;
}

/** The page that a window names. It can be awake, asleep or closed. */
export function BrowserSavedTab(props: SavedTabProps) {
  const [returns, setReturns] = useState(0);
  // The answers of the closed tab are not true of the tab that returned.
  return <SavedTab key={returns} {...props} onReturned={() => setReturns(count => count + 1)} />;
}

function SavedTab({ app, id, onReturned }: SavedTabProps & { onReturned: () => void }) {
  const { cached, inspect, pages, listed, snapshot } = useSavedTab(app, id);
  const missing = { app, id, onReturned };
  if (snapshot?.state === "dormant") {
    if (isMissingTab(cached.error))
      return <BrowserMissingTab {...missing} tab={snapshot} error={cached.error} />;
    return (
      <SleepingTab
        app={app}
        tab={snapshot}
        error={cached.error}
        pending={cached.isFetching}
        onWake={() => void cached.refetch({ cancelRefetch: false })}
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
    <LiveTab {...missing} resuming={listed?.state === "dormant" || cached.isFetchedAfterMount} />
  );
}

const ignore = () => undefined;

/** The address row of a page that is not on screen. It names the page and does nothing. */
function InactivePageBar({ tab }: { tab: BrowserTab }) {
  return (
    <BrowserChromeBar
      url={tab.vault_tainted ? browserLocation(tab.url).host : tab.url}
      favicon={tab.favicon_url}
      incognito={tab.browser_profile === "incognito"}
      protectedPage={tab.vault_tainted}
      active={false}
      locked
      viewer
      loading={false}
      canUseDesktop={false}
      desktop={false}
      remote={false}
      drawer={false}
      device={false}
      annotating={false}
      devtools={false}
      zoom={100}
      appearance="System"
      navigate={ignore}
      reload={ignore}
      more={ignore}
      setZoom={ignore}
      setAppearance={ignore}
    />
  );
}

/** A page that is asleep. It wakes when the operator can see it, with no other step. */
function SleepingTab({
  app,
  tab,
  error,
  pending,
  onWake,
}: {
  app: BrowserWindowOptions;
  tab: BrowserTab;
  error: Error | null;
  pending: boolean;
  onWake: () => void;
}) {
  const shown = app.visible !== false && !app.readOnly;
  // How closely the operator looks at the page: not at all, on screen, or in the focused window.
  const attention = shown ? 1 + Number(Boolean(app.focused)) : 0;
  // A prefetch from Start can already have failed for this selection.
  const seen = useRef(error ? attention : 0);
  useEffect(() => {
    const before = seen.current;
    seen.current = attention;
    if (attention <= before || pending) return;
    // After a failure, only a new look at the page tries again.
    if (before === 0 || error) onWake();
  }, [attention, error, pending, onWake]);
  useTopbarSlot({ toolbar: <InactivePageBar tab={tab} /> });
  const stage = useBrowserLoadStage(!error && (shown || pending), 0);

  if (error) return <WakeFailure app={app} error={error} pending={pending} onRetry={onWake} />;
  if (!shown && !pending)
    return <BrowserViewportState state="dormant" onBrowser={app.onOpenStart} />;
  return (
    <>
      <BrowserLoadProgress stage={stage} />
      <BrowserViewportState state="waking" />
    </>
  );
}

/** Why a page did not wake. A viewer that only reads cannot try again. */
function WakeFailure({
  app,
  error,
  pending,
  onRetry,
}: {
  app: BrowserWindowOptions;
  error: Error;
  pending: boolean;
  onRetry: () => void;
}) {
  const locale = useLocale();
  const limit = error instanceof BrowserApiError ? error.limit : undefined;
  return (
    <BrowserViewportState
      state={limit ? "limit" : "unavailable"}
      description={limit ? tabLimitText(limit, locale) : error.message}
      onRetry={app.readOnly ? undefined : onRetry}
      pending={pending}
      onBrowser={app.onOpenStart}
    />
  );
}

function LiveTab({
  app,
  id,
  resuming,
  onReturned,
}: SavedTabProps & { resuming: boolean; onReturned: () => void }) {
  const tab = useLiveTab(app, id, resuming);
  if (tab.isPending) return <BrowserWindowSkeleton page />;
  const error = tab.error;
  if (isMissingTab(error))
    return (
      <BrowserMissingTab app={app} id={id} tab={tab.data} error={error} onReturned={onReturned} />
    );
  const denied = error instanceof BrowserApiError && (error.status === 401 || error.status === 403);
  // The page never came. A retry mounts it again.
  const stopped = Boolean(error) && !tab.isFetching && tab.data?.state === "attaching";
  if (!tab.data || tab.data.state === "dormant" || denied || stopped)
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
