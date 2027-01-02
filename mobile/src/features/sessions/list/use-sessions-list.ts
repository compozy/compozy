import { useFocusEffect } from "expo-router";
import { useCallback, useEffect, useState, useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";

import { useComputers } from "../../computers/use-computers";
import { chosenProfile } from "./session-list-filter";
import { useSessionListPreferences, useSessionView } from "./session-view-store";
import { sessionsListStoreFor } from "./sessions-list-store";

const NOTHING = () => undefined;

/**
 * Keeps the sessions of every computer fresh while this screen has the focus. Without such a screen,
 * for example under an open session, the list keeps its last rows and reads nothing. `needed` is
 * false for a screen that takes nothing from the list now.
 */
export function useFreshSessionsList(needed = true): void {
  const { sessions } = useDataSource();
  useFocusEffect(needed ? sessionsListStoreFor(sessions).show : NOTHING);
}

/** Loads the sessions of every computer. `useFreshSessionsList` keeps them fresh. */
export function useSessionsList() {
  const data = useDataSource();
  const { state: computers, refresh: refreshComputers } = useComputers();
  const store = sessionsListStoreFor(data.sessions);
  const { list, loadingMore } = useSyncExternalStore(store.subscribe, store.getSnapshot);
  const [refreshing, setRefreshing] = useState(false);

  const { store: preferences } = useSessionView();
  const { view, filter } = useSessionListPreferences();
  const { sort, labelSort } = view;
  const profile = chosenProfile(filter);

  // The order and the profile go first, so the first read of a computer already uses them.
  useEffect(() => store.setOrder({ sort, labelSort }), [store, sort, labelSort]);
  useEffect(() => store.setProfile(profile), [store, profile]);
  useEffect(() => {
    // A required app update also empties the snapshots. It says nothing about membership.
    if (!data.computers.appUpdateRequired?.()) preferences.reconcileComputers(computers);
    store.setComputers(computers);
  }, [store, computers, data.computers, preferences]);

  const refresh = useCallback(async () => {
    setRefreshing(true);
    await Promise.all([refreshComputers(), store.refresh()]).finally(() => setRefreshing(false));
  }, [refreshComputers, store]);

  return { state: list, computers, loadingMore, refreshing, refresh, loadMore: store.loadMore };
}
