import { useMemo, useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { KeyValueStore } from "@/data/key-value-store";

import { parseView, type SessionView } from "./session-view";

const KEY_VIEW = "sessions.view";

type ViewStorage = Pick<KeyValueStore, "getString" | "set">;

/**
 * The view of the session list, which survives a restart. It is in the encrypted storage that
 * sign-out deletes, because the name of a label group belongs to the account.
 */
export class SessionViewStore {
  private text: string | undefined;
  private view = parseView(undefined);
  private readonly listeners = new Set<() => void>();

  constructor(private readonly storage: ViewStorage) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };

  /** Reads the storage each time, so the view of an account ends with its sign-out. */
  getSnapshot = (): SessionView => {
    const text = this.storage.getString(KEY_VIEW);
    if (text !== this.text) {
      this.text = text;
      this.view = parseView(text);
    }
    return this.view;
  };

  change = (change: Partial<SessionView>) => {
    this.storage.set(KEY_VIEW, JSON.stringify({ ...this.getSnapshot(), ...change }));
    for (const listener of this.listeners) listener();
  };
}

const stores = new WeakMap<ViewStorage, SessionViewStore>();

function sessionViewStoreFor(storage: ViewStorage): SessionViewStore {
  const store = stores.get(storage) ?? new SessionViewStore(storage);
  stores.set(storage, store);
  return store;
}

/** The view of the session list, with its change. */
export function useSessionView() {
  const { storage } = useDataSource();
  const store = sessionViewStoreFor(storage);
  const view = useSyncExternalStore(store.subscribe, store.getSnapshot);
  return useMemo(() => ({ view, change: store.change }), [view, store]);
}
