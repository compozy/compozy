import type { QueryClient } from "@tanstack/react-query";

import { sessionKeys } from "./query-keys";
import { isSessionSidesQuery } from "./session-side-query-options";

export const SIDE_CHAT_REREAD_MS = 1_000;

interface SideChatRef {
  workspaceId: string;
  parentId: string;
  sideId: string;
}

interface RereadInterval {
  timer: ReturnType<typeof setTimeout>;
  side: SideChatRef;
  /** A change arrived inside the interval and is not read yet. */
  waiting: boolean;
}

/**
 * Rereads a side chat and its parent's side lists after a change. A side chat reports each tool
 * call of its turn, so a burst rereads at once and then one time per interval. The last change is
 * always read, also when the stream closes: a reconnect rereads the lists only.
 */
export function createSideChatReconciler(queryClient: QueryClient) {
  const intervals = new Map<string, RereadInterval>();

  const reread = (side: SideChatRef) => {
    void queryClient.invalidateQueries({
      predicate: query => isSessionSidesQuery(query.queryKey, side.parentId),
    });
    void queryClient.invalidateQueries({
      queryKey: sessionKeys.detail(side.workspaceId, side.sideId),
      exact: true,
    });
  };

  const startInterval = (key: string, side: SideChatRef) => {
    reread(side);
    const timer = setTimeout(() => {
      const waiting = intervals.get(key)?.waiting === true;
      intervals.delete(key);
      if (waiting) startInterval(key, side);
    }, SIDE_CHAT_REREAD_MS);
    intervals.set(key, { timer, side, waiting: false });
  };

  return {
    changed(side: SideChatRef) {
      const key = JSON.stringify([side.workspaceId, side.parentId, side.sideId]);
      const interval = intervals.get(key);
      if (interval) interval.waiting = true;
      else startInterval(key, side);
    },
    close() {
      for (const { timer, side, waiting } of intervals.values()) {
        clearTimeout(timer);
        if (waiting) reread(side);
      }
      intervals.clear();
    },
  };
}
