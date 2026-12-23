import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useRef } from "react";

import { useCurrentWindowFocused, useCurrentWindowVisible } from "@/systems/os";
import { useRootTurnSettled } from "@/systems/session";

import type { FilesRootRef } from "../adapters/files-api";
import {
  isAutoRefreshed,
  recordAutoRefresh,
  type AutoRefreshTrigger,
} from "../lib/auto-refresh-log";
import { mediaPreviewKind, type MediaPreviewKind } from "../lib/file-preview";
import { filesKeys } from "../lib/query-keys";

/** The shell can report the focus of a window a moment after it shows the window. */
const SHOW_SETTLE_MS = 2_000;

/** A new read restarts a player and resets a PDF's page, so neither reloads without a reason. */
const PLAYERS: readonly (MediaPreviewKind | null)[] = ["video", "audio"];
const STREAMED: readonly (MediaPreviewKind | null)[] = ["video", "audio", "pdf"];

/**
 * Keeps the tree, its Git status and the open file current without a timer: they are read again
 * when a session of this root ends a turn, and when the operator comes back to the browser window
 * or to the Files window. The shell keeps hidden windows mounted: a hidden one requests nothing,
 * remembers that it missed a refresh, and does that one when it is on screen again.
 */
export function useFilesAutoRefresh(root: FilesRootRef, refreshTree: () => void): void {
  const queryClient = useQueryClient();
  const refresh = (skipped: readonly (MediaPreviewKind | null)[]) => {
    refreshTree();
    void queryClient.invalidateQueries({
      queryKey: filesKeys.contentRoot(root),
      predicate: query => !skipped.includes(mediaPreviewKind(String(query.queryKey.at(-2)))),
    });
    // An open HTML page asks whether a file it uses changed, and stays as it is when none did. A
    // file that has no page is not asked for again, which would replace its static form with a
    // loading state.
    void queryClient.invalidateQueries({
      queryKey: filesKeys.previewRoot(root),
      predicate: query => query.state.data !== undefined,
    });
  };
  const visible = useCurrentWindowVisible();
  const missedRef = useRef<{ trigger: AutoRefreshTrigger; at: number } | null>(null);
  const run = (trigger: AutoRefreshTrigger) => {
    recordAutoRefresh(queryClient, root, trigger);
    refresh(trigger === "turn" ? PLAYERS : STREAMED);
  };
  const signal = (trigger: AutoRefreshTrigger) => {
    const now = Date.now();
    if (isAutoRefreshed(queryClient, root, trigger, now)) return;
    if (visible) {
      run(trigger);
      return;
    }
    // A missed turn stays a turn: its refresh reads more than the one of a focus.
    const missedTurn = missedRef.current?.trigger === "turn";
    missedRef.current = { trigger: missedTurn ? "turn" : trigger, at: now };
  };
  useRootTurnSettled(root, () => signal("turn"));

  const onBrowserFocus = useEffectEvent(() => signal("focus"));
  useEffect(() => {
    const onFocus = () => onBrowserFocus();
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, []);

  const inFront = useCurrentWindowFocused();
  const beforeRef = useRef({ visible, inFront });
  const shownAtRef = useRef(Number.NEGATIVE_INFINITY);
  const onWindowMoved = useEffectEvent(() => {
    const before = beforeRef.current;
    beforeRef.current = { visible, inFront };
    if (!visible) return;
    if (!before.visible) {
      shownAtRef.current = Date.now();
      const missed = missedRef.current;
      missedRef.current = null;
      if (missed && !isAutoRefreshed(queryClient, root, missed.trigger, missed.at)) {
        run(missed.trigger);
      }
      return;
    }
    // The focus that comes with a return is part of it, and not a reason of its own.
    const returning = Date.now() - shownAtRef.current < SHOW_SETTLE_MS;
    if (inFront && !before.inFront && !returning) signal("focus");
  });
  useEffect(() => onWindowMoved(), [visible, inFront]);
}
