import type { QueryClient } from "@tanstack/react-query";

import { sessionKeys } from "./query-keys";
import { isSessionSidesQuery } from "./session-side-query-options";

export const SIDE_CHAT_REREAD_MS = 1_000;

interface SideChatRef {
  workspaceId: string;
  parentId: string;
  sideId: string;
}

/**
 * Rereads a side chat and its parent's side lists after a change. A side chat reports each tool
 * call of its turn, so a burst rereads at once and then one time per interval, with the last
 * change always read.
 */
export function createSideChatReconciler(queryClient: QueryClient) {
  /** The running intervals, by side chat. `waiting` marks a change that arrived inside one. */
  const intervals = new Map<string, { timer: ReturnType<typeof setTimeout>; waiting: boolean }>();

  const reread = (key: string, side: SideChatRef) => {
    void queryClient.invalidateQueries({
      predicate: query => isSessionSidesQuery(query.queryKey, side.parentId),
    });
    void queryClient.invalidateQueries({
      queryKey: sessionKeys.detail(side.workspaceId, side.sideId),
      exact: true,
    });
    const timer = setTimeout(() => {
      const waiting = intervals.get(key)?.waiting === true;
      intervals.delete(key);
      if (waiting) reread(key, side);
    }, SIDE_CHAT_REREAD_MS);
    intervals.set(key, { timer, waiting: false });
  };

  return {
    changed(side: SideChatRef) {
      const key = JSON.stringify([side.workspaceId, side.parentId, side.sideId]);
      const interval = intervals.get(key);
      if (interval) interval.waiting = true;
      else reread(key, side);
    },
    close() {
      for (const { timer } of intervals.values()) clearTimeout(timer);
      intervals.clear();
    },
  };
}
