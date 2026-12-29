import { useSyncExternalStore } from "react";

import { useDataSource } from "@/data/data-source-context";
import type { KeyValueStore } from "@/data/key-value-store";

import type { ComputersListState } from "../../computers/computers-list";
import { NO_FILTER, toggleFilter, type SessionListFilter } from "./session-list-filter";
import { DEFAULT_FOLDS, type SessionFolds } from "./session-list-items";
import { parseFilter, parseFolds } from "./session-list-preferences";
import { parseView, type SessionView } from "./session-view";

const KEY_VIEW = "sessions.view";
const KEY_FILTER = "sessions.filter.v1";
const KEY_FOLDS = "sessions.folds.v1";

type ViewStorage = Pick<KeyValueStore, "getString" | "set" | "remove">;

/** Sign-out clears the encrypted store. Read it again even when the phone reuses the store handle. */
export class SessionViewStore {
  private text: string | undefined;
  private view = parseView(undefined);
  private filterText: string | undefined;
  private filter = NO_FILTER;
  private foldText: string | undefined;
  private folds = DEFAULT_FOLDS;
  private readonly listeners = new Set<() => void>();

  constructor(private readonly storage: ViewStorage) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };

  private read(key: string) {
    try {
      return this.storage.getString(key);
    } catch {
      return undefined;
    }
  }

  private publish() {
    for (const listener of this.listeners) listener();
  }

  getSnapshot = (): SessionView => {
    const text = this.read(KEY_VIEW);
    if (text !== this.text) {
      this.text = text;
      this.view = parseView(text);
    }
    return this.view;
  };

  change = (change: Partial<SessionView>) => {
    this.storage.set(KEY_VIEW, JSON.stringify({ ...this.getSnapshot(), ...change }));
    // Selecting the same depth again also resets the manual folds.
    if (change.folds) this.storage.remove(KEY_FOLDS);
    this.publish();
  };

  getFolds = (): SessionFolds => {
    const depth = this.getSnapshot().folds;
    const text = this.read(KEY_FOLDS);
    if (text !== this.foldText || this.folds.depth !== depth) {
      this.foldText = text;
      this.folds = parseFolds(text, depth);
    }
    return this.folds;
  };

  setFolds = ({ depth, open, more }: SessionFolds) => {
    this.storage.set(
      KEY_FOLDS,
      JSON.stringify({ depth, open: Object.fromEntries(open), more: [...more] })
    );
    this.publish();
  };

  getFilter = (): SessionListFilter => {
    const text = this.read(KEY_FILTER);
    if (text !== this.filterText) {
      this.filterText = text;
      this.filter = parseFilter(text);
    }
    return this.filter;
  };

  setFilter = (filter: SessionListFilter) => {
    if (!filter.automation && !filter.unlabeled && Object.keys(filter.facets).length === 0) {
      this.storage.remove(KEY_FILTER);
    } else {
      this.storage.set(KEY_FILTER, JSON.stringify(filter));
    }
    this.publish();
  };

  /** A tap in Computers always selects the computer, even on a second tap. */
  selectComputer(id: string) {
    const filter = this.getFilter();
    if (filter.facets.computer?.values[0] !== id)
      this.setFilter(toggleFilter(filter, "computer", id));
  }

  /** The cached sessions can precede the account response and omit linked computers. */
  reconcileComputers(state: ComputersListState) {
    if (state.status !== "ready" || state.stale) return;
    const filter = this.getFilter();
    const id = filter.facets.computer?.values[0];
    if (id && !state.snapshots.some(({ computer }) => computer.id === id)) {
      this.setFilter(toggleFilter(filter, "computer", id));
    }
  }
}

const stores = new WeakMap<ViewStorage, SessionViewStore>();

export function sessionViewStoreFor(storage: ViewStorage): SessionViewStore {
  const store = stores.get(storage) ?? new SessionViewStore(storage);
  stores.set(storage, store);
  return store;
}

export function useSessionView() {
  const { storage } = useDataSource();
  const store = sessionViewStoreFor(storage);
  const view = useSyncExternalStore(store.subscribe, store.getSnapshot);
  return { view, store };
}

export function useSessionListPreferences() {
  const { view, store } = useSessionView();
  const filter = useSyncExternalStore(store.subscribe, store.getFilter);
  const folds = useSyncExternalStore(store.subscribe, store.getFolds);
  return {
    view,
    filter,
    folds,
    setView: store.change,
    setFilter: store.setFilter,
    setFolds: store.setFolds,
  };
}
