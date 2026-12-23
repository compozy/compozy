import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useRef } from "react";

import { useCurrentWindowFocused, useCurrentWindowVisible } from "@/systems/os";
import { useRootTurnSettled } from "@/systems/session";

import type { FilesRootRef } from "../adapters/files-api";
import {
  expireAutoRefresh,
  isAutoRefreshed,
  recordAutoRefresh,
  type AutoRefreshTrigger,
} from "../lib/auto-refresh-log";
import { mediaPreviewKind, type MediaPreviewKind } from "../lib/file-preview";
import { isPreviewRefusal } from "../lib/file-preview-grant";
import { filesKeys } from "../lib/query-keys";

/** A changed file restarts its player, so only the reader's Refresh reads these again. */
const PLAYERS: readonly (MediaPreviewKind | null)[] = ["video", "audio"];

/**
 * Keeps what the Files window shows current without a timer: it is read again when a session of
 * this root ends a turn, and when the operator comes back to the browser window or to the Files
 * window. The shell keeps hidden windows mounted: a hidden one requests nothing, and reads once
 * when it is on screen again. This is the only automatic refresh of the root's queries, so they
 * turn off the one that TanStack Query has.
 */
export function useFilesAutoRefresh(root: FilesRootRef, refreshTree: () => void): void {
  const queryClient = useQueryClient();
  const refresh = () => {
    refreshTree();
    void queryClient.invalidateQueries({
      queryKey: filesKeys.contentRoot(root),
      predicate: query => !PLAYERS.includes(mediaPreviewKind(String(query.queryKey.at(-2)))),
    });
    // An open HTML page asks whether a file it uses changed, and stays as it is when none did. A
    // file that the daemon does not serve as a page is not asked for again, which would replace its
    // static form with a loading state.
    void queryClient.invalidateQueries({
      queryKey: filesKeys.previewRoot(root),
      predicate: ({ state }) => state.data !== undefined || !isPreviewRefusal(state.error),
    });
    void queryClient.invalidateQueries({ queryKey: filesKeys.findRoot(root) });
    void queryClient.invalidateQueries({ queryKey: filesKeys.searchRoot(root) });
  };
  const visible = useCurrentWindowVisible();
  const signal = (trigger: AutoRefreshTrigger) => {
    if (isAutoRefreshed(queryClient, root, trigger)) return;
    if (visible) {
      recordAutoRefresh(queryClient, root, trigger);
      refresh();
    } else if (trigger === "turn") {
      // The files changed after the last refresh, so it does not answer for the return.
      expireAutoRefresh(queryClient, root);
    }
  };
  useRootTurnSettled(root, () => signal("turn"));

  const onBrowserFocus = useEffectEvent(() => signal("focus"));
  useEffect(() => {
    const onFocus = () => onBrowserFocus();
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, []);

  // A return is a window that comes on screen, or that gets the shell's focus. The first also
  // covers a browser page that is shown again with the focus inside an HTML preview's frame, where
  // this page gets no focus event.
  const inFront = useCurrentWindowFocused();
  const beforeRef = useRef({ visible, inFront });
  const onWindowMoved = useEffectEvent(() => {
    const before = beforeRef.current;
    beforeRef.current = { visible, inFront };
    if (visible && (!before.visible || (inFront && !before.inFront))) signal("focus");
  });
  useEffect(() => onWindowMoved(), [visible, inFront]);
}
