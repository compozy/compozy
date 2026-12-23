import { useQueryClient } from "@tanstack/react-query";
import { useEffect, useEffectEvent, useRef } from "react";

import { useShellFocusedFilesProject } from "@/systems/os";
import { useRootTurnSettled } from "@/systems/session";

import type { FilesRootRef } from "../adapters/files-api";
import { mediaPreviewKind, type MediaPreviewKind } from "../lib/file-preview";
import { filesKeys } from "../lib/query-keys";

/** Moving between windows fires focus often; the disk does not change that fast. */
const FOCUS_REFRESH_INTERVAL_MS = 2_000;

/** A new read restarts a player and resets a PDF's page, so neither reloads without a reason. */
const PLAYERS: readonly (MediaPreviewKind | null)[] = ["video", "audio"];
const STREAMED: readonly (MediaPreviewKind | null)[] = ["video", "audio", "pdf"];

/**
 * Keeps the tree, its Git status and the open file current without a timer: they are read again
 * when a session of this root ends a turn, and when the operator comes back to the browser window
 * or to the Files window. Only what is on screen is requested.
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
  useRootTurnSettled(root, () => refresh(PLAYERS));

  const lastFocusRef = useRef(Number.NEGATIVE_INFINITY);
  const refreshOnFocus = useEffectEvent(() => {
    const now = Date.now();
    if (now - lastFocusRef.current < FOCUS_REFRESH_INTERVAL_MS) return;
    lastFocusRef.current = now;
    refresh(STREAMED);
  });
  useEffect(() => {
    const onFocus = () => refreshOnFocus();
    window.addEventListener("focus", onFocus);
    return () => window.removeEventListener("focus", onFocus);
  }, []);

  const inFront = useShellFocusedFilesProject(root.workspaceId, root.computerId);
  const wasInFrontRef = useRef(inFront);
  useEffect(() => {
    const wasInFront = wasInFrontRef.current;
    wasInFrontRef.current = inFront;
    if (inFront && !wasInFront) refreshOnFocus();
  }, [inFront]);
}
