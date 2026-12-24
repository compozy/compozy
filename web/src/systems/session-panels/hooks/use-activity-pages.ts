import { useSelector } from "@xstate/store-react";
import { useEffect } from "react";

import {
  canLoadOlder,
  ENTRY_LIMIT,
  isComplete,
  shownFrom,
  wantedCursor,
} from "../lib/team-run/activity-entries";
import { isOlderTurn } from "../lib/team-run/activity-moment";
import type { TeamActivity } from "../lib/team-run/types";
import type { TeamActivityStore } from "../stores/team-activity-store";
import { useTeamPart } from "./use-team-part";

export interface ActivityPages {
  /** Start of the loaded part, when the run began before it. */
  startsAt?: number;
  /** The program can give an older page, and the tab has room for it. */
  canLoad: boolean;
  loading: boolean;
  failed: boolean;
  loadEarlier: () => void;
  retry: () => void;
}

/** Keeps the store filled: each frame, the pages that the tab wants, and the pages between two frames. */
export function useActivityPages(store: TeamActivityStore, activity: TeamActivity): ActivityPages {
  const held = useSelector(store, snapshot => snapshot.context.held);
  const target = useSelector(store, ({ context }) =>
    isOlderTurn(context.held, context) ? ENTRY_LIMIT : context.target
  );
  const cursor = activity.part ? wantedCursor(held, target) : undefined;
  const page = useTeamPart("activity", cursor ? activity.part : undefined, cursor);
  const { content, next, status } = page;

  useEffect(() => {
    store.trigger.frameArrived({ activity });
  }, [store, activity]);

  useEffect(() => {
    if (cursor && content && status === "ready") {
      store.trigger.pageArrived({ page: content, cursor, next });
    }
  }, [store, cursor, content, next, status]);

  useEffect(() => {
    if (status === "failed") store.trigger.pageFailed();
  }, [store, status]);

  return {
    startsAt: isComplete(held) ? undefined : shownFrom(held),
    canLoad: Boolean(activity.part) && canLoadOlder(held),
    loading: cursor !== undefined && status !== "failed",
    failed: status === "failed",
    loadEarlier: () => store.trigger.earlierRequested(),
    retry: page.retry,
  };
}
