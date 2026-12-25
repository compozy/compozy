import { useFocusEffect } from "expo-router";
import { useCallback, useEffect, useState, useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";

import { useComputers } from "../../computers/use-computers";
import { useSessionView } from "./session-view-store";
import { sessionsListStoreFor } from "./sessions-list-store";

/**
 * Keeps the sessions of every computer fresh while this screen has the focus. Without such a screen,
 * for example under an open session, the list keeps its last rows and reads nothing.
 */
export function useFreshSessionsList(): void {
  const { sessions } = useDataSource();
  useFocusEffect(sessionsListStoreFor(sessions).show);
}

/** Loads the sessions of every computer. `useFreshSessionsList` keeps them fresh. */
export function useSessionsList() {
  const data = useDataSource();
  const { state: computers, refresh: refreshComputers } = useComputers();
  const store = sessionsListStoreFor(data.sessions);
  const { list, loadingMore } = useSyncExternalStore(store.subscribe, store.getSnapshot);
  const [refreshing, setRefreshing] = useState(false);

  const { sort, labelSort } = useSessionView().view;

  // The order goes first, so the first read of a computer already uses it.
  useEffect(() => store.setOrder({ sort, labelSort }), [store, sort, labelSort]);
  useEffect(() => store.setComputers(computers), [store, computers]);

  const refresh = useCallback(async () => {
    setRefreshing(true);
    await Promise.all([refreshComputers(), store.refresh()]).finally(() => setRefreshing(false));
  }, [refreshComputers, store]);

  return { state: list, loadingMore, refreshing, refresh, loadMore: store.loadMore };
}
