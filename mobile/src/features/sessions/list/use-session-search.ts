import { useLocale } from "@compozy/i18n/react";
import { useEffect, useMemo, useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { SessionRef } from "@/data/sessions";

import { sessionChangesStoreFor, withChanges } from "./session-changes-store";
import type { SessionListFilter } from "./session-list-filter";
import type { SessionsListState } from "./session-list-model";
import type { ThreadOrder } from "./session-order";
import { searchReads } from "./session-search-reads";
import { sessionSearchStoreFor, withMatches } from "./session-search-store";
import { listedSessions, type ListedSession } from "./session-threads";
import { sessionsListStoreFor } from "./sessions-list-store";
import { useFreshSessionsList } from "./use-sessions-list";

/**
 * The sessions that the list draws: the loaded ones, what a search or a filter finds past them, and
 * the changes that the phone just made.
 */
export function useSessionSearch(
  list: SessionsListState,
  filter: SessionListFilter,
  search: string,
  { sort, labelSort }: ThreadOrder
) {
  const data = useDataSource();
  const store = sessionSearchStoreFor(data.sessions);
  const { matches, searching, loadingMore } = useSyncExternalStore(
    store.subscribe,
    store.getSnapshot
  );
  const changesStore = sessionChangesStoreFor(data.sessions);
  const changes = useSyncExternalStore(changesStore.subscribe, changesStore.getSnapshot);
  const reads = useMemo(
    () =>
      list.status === "ready"
        ? searchReads(list.computers, filter, search, { sort, labelSort })
        : [],
    [list, filter, search, sort, labelSort]
  );
  useEffect(() => store.search(reads), [store, reads]);

  const state = useMemo<SessionsListState>(
    () =>
      list.status === "ready"
        ? {
            status: "ready",
            computers: [...withChanges(withMatches(list.computers, matches), changes)],
          }
        : list,
    [list, matches, changes]
  );
  return {
    state,
    active: reads.length > 0,
    searching,
    loadingMore,
    loadMore: store.loadMore,
    refresh: store.refresh,
  };
}

/** One row of the open list, for the sheet over it. Null after the session left the list. */
export function useListedSession(ref: SessionRef, now: Date): ListedSession | null {
  const locale = useLocale();
  const data = useDataSource();
  const listStore = sessionsListStoreFor(data.sessions);
  const searchStore = sessionSearchStoreFor(data.sessions);
  const { list } = useSyncExternalStore(listStore.subscribe, listStore.getSnapshot);
  const { matches } = useSyncExternalStore(searchStore.subscribe, searchStore.getSnapshot);
  // The sheet has the focus now, and it closes when its session leaves the list.
  useFreshSessionsList();
  if (list.status !== "ready") return null;
  const computers = withMatches(list.computers, matches).filter(
    ({ computer }) => computer.computer.id === ref.computerId
  );
  return (
    listedSessions(computers, now, locale).rows.find(row => row.ref.sessionId === ref.sessionId) ??
    null
  );
}
