import { useSelector } from "@xstate/store-react";
import { use, useEffect } from "react";

import { TeamPartsContext } from "../contexts/team-parts-context";
import { partContent } from "../lib/team-run/part-content";
import type { TeamPartKind, TeamPartState } from "../lib/team-run/part-types";
import { partKey } from "../lib/team-run/parts";

/**
 * One part of the panel: a long text, a member, or older pages. It asks when `part` is set, and it
 * stops when `part` is `undefined`. `cursor` is the first page to ask for, and a change starts again.
 */
export function useTeamPart<K extends TeamPartKind>(
  kind: K,
  part: string | undefined,
  cursor = ""
): TeamPartState<K> {
  const store = use(TeamPartsContext);
  const key = part ? partKey(part, cursor) : undefined;
  const entry = useSelector(store, snapshot =>
    key === undefined ? undefined : snapshot.context.entries[key]
  );

  useEffect(() => {
    if (!part) return undefined;
    store.trigger.opened({ kind, ref: part, first: cursor });
    return () => store.trigger.closed({ key: partKey(part, cursor) });
  }, [store, kind, part, cursor]);

  const waiting = key === undefined ? "idle" : "loading";
  return {
    status: entry?.status ?? waiting,
    content: partContent(kind, entry),
    more: entry?.next !== undefined && kind !== "text",
    next: entry?.next,
    loadMore: () => {
      if (key !== undefined) store.trigger.moreRequested({ key });
    },
    retry: () => {
      if (key !== undefined) store.trigger.retried({ key });
    },
  };
}
