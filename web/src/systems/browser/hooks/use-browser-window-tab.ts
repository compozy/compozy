import { useEffect, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useDocumentVisible } from "@/hooks/use-document-visible";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { browserApi } from "../adapters/browser-api";
import { browserDesktopBridge, subscribeToBrowser } from "../lib/browser-desktop";
import { browserQueries } from "../lib/query-options";
import { browserKeys } from "../lib/query-keys";
import type { BrowserTab } from "../types";
import { useBrowserTabs } from "./use-browser-tabs";
import type { BrowserWindowOptions } from "./use-browser-window";

function useResumeSnapshot(current: BrowserTab | undefined, fetching: boolean, failed: boolean) {
  const [dormant, setDormant] = useState<BrowserTab>();
  // A sibling can refresh the list while the daemon reserves this tab. Only a
  // successful detail response can end the dormant attempt, even after an error.
  // The attaching view does not end it, but a page of the desktop app mounts from that view.
  if (dormant && (fetching || failed))
    return fetching && current?.state === "attaching" ? current : dormant;
  const next = current?.state === "dormant" ? current : undefined;
  if (dormant !== next) setDormant(next);
  return current;
}

/**
 * Gives a page of the desktop app a place to attach to while the daemon wakes it. The read that
 * wakes the page ends only after the app hosts it, so a second read gets the view to mount.
 */
function useAttachingView(app: BrowserWindowOptions, id: string, waiting: boolean) {
  const client = useQueryClient();
  const { workspaceId, profile, computerId } = app;
  const shown = app.visible !== false && !app.readOnly && !isRemoteComputerId(computerId);
  useEffect(() => {
    const bridge = waiting && shown ? browserDesktopBridge() : undefined;
    if (!bridge) return;
    const scope = { workspaceId, profile, computerId };
    const queryKey = browserKeys.tab(scope, id);
    const read = new AbortController();
    const stop = subscribeToBrowser(bridge, id, "open_tab", () => {
      browserApi.get(scope, id, read.signal).then(
        view => {
          // The first read can end before this one. Its answer is the final one.
          const waking = client.getQueryState(queryKey)?.fetchStatus === "fetching";
          if (waking && view.state === "attaching") client.setQueryData(queryKey, view);
        },
        // The read that wakes the page reports the failure.
        () => undefined
      );
    });
    return () => {
      stop();
      read.abort();
    };
  }, [client, computerId, id, profile, shown, waiting, workspaceId]);
}

export function useSavedTab(app: BrowserWindowOptions, id: string) {
  const client = useQueryClient();
  // A detail GET wakes a saved background tab. Read the shared list first on a cold restore.
  const cached = useQuery({ ...browserQueries.tab(app, id), enabled: false });
  const inspect = !cached.data && !cached.error && !cached.isFetching;
  const pages = useBrowserTabs(app, inspect);
  const listed = pages.tabs.find(page => page.tab_id === id);
  const latest =
    listed?.state === "dormant" && pages.dataUpdatedAt > cached.dataUpdatedAt
      ? listed
      : (cached.data ?? listed);
  const snapshot = useResumeSnapshot(latest, cached.fetchStatus !== "idle", cached.isError);
  // The choice of a page starts its wake before this window has a view of it.
  useAttachingView(app, id, !snapshot || snapshot.state === "dormant");
  // Disable the restore list observer before refreshing other windows. A child effect
  // runs first and can refetch the dormant row over a successful detail response.
  const resumed = listed?.state === "dormant" && snapshot?.state === "ready";
  const { workspaceId, profile, computerId } = app;
  useEffect(() => {
    if (resumed)
      void client.invalidateQueries({
        queryKey: browserKeys.tabs({ workspaceId, profile, computerId }),
      });
  }, [client, resumed, workspaceId, profile, computerId]);
  return { cached, inspect, pages, listed, snapshot };
}

export function useLiveTab(app: BrowserWindowOptions, id: string, resuming: boolean) {
  const documentVisible = useDocumentVisible();
  const shown = documentVisible && app.visible !== false;
  const options = browserQueries.tab(app, id);
  return useQuery({
    ...options,
    // A detail GET wakes a sleeping page. Off screen, a change waits until the page shows again.
    enabled: query => options.enabled !== false && (shown || query.state.data === undefined),
    // Start can already have requested this exact tab before its window mounts.
    refetchOnMount: !resuming,
    retryOnMount: !resuming,
  });
}
