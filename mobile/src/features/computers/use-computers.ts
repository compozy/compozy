import { useCallback, useState, useSyncExternalStore } from "react";
import { AppState } from "react-native";

import type { ComputersApi } from "@/data/data-source";
import { useDataSource } from "@/data/data-source-context";

import type { ComputersListState } from "./computers-list";

/**
 * US-009.AC-3: a status change shows within 10 seconds without a manual refresh. The interval
 * leaves 2 seconds for the request.
 */
export const COMPUTERS_POLL_MS = 8_000;

const FIRST_STATE: ComputersListState = { status: "loading" };

/** The only poller of the computers. It runs while a screen listens and the app is in the foreground. */
class ComputersStore {
  private state: ComputersListState = FIRST_STATE;
  private readonly listeners = new Set<() => void>();
  private timer: ReturnType<typeof setInterval> | null = null;
  private stopListening: (() => void) | null = null;
  private inFlight: Promise<void> | null = null;

  constructor(private readonly api: ComputersApi) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) this.start();
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) this.stop();
    };
  };

  getSnapshot = () => this.state;

  /** Loads the list. A second call during a load joins it, so an old answer never wins. */
  load = (options?: { reconnect: boolean }): Promise<void> => {
    if (this.inFlight) return this.inFlight;
    const load: Promise<void> = this.api.list(options).then(
      snapshots => this.finish(load, { status: "ready", snapshots, stale: false }),
      // Keep the last good list, marked stale, so old rows never look live.
      () =>
        this.finish(
          load,
          this.state.status === "ready" ? { ...this.state, stale: true } : { status: "error" }
        )
    );
    this.inFlight = load;
    return load;
  };

  /** Loads the list again after the current load, for changes that load may have missed. */
  reload = async (options?: { reconnect: boolean }): Promise<void> => {
    await this.inFlight;
    await this.load(options);
  };

  /** An answer that arrives after `stop` belongs to an older session. */
  private finish(load: Promise<void>, state: ComputersListState) {
    if (this.inFlight !== load) return;
    this.inFlight = null;
    this.set(state);
  }

  private start() {
    const stopChanges = this.api.onChange(snapshots => {
      if (this.state.status === "ready") this.set({ ...this.state, snapshots });
    });
    const appState = AppState.addEventListener("change", next => {
      if (next === "active") {
        void this.load();
        this.startTimer();
      } else {
        this.stopTimer();
      }
    });
    this.stopListening = () => {
      stopChanges();
      appState.remove();
    };
    void this.load();
    this.startTimer();
  }

  /** The last screen left, for example at sign-out. The next one starts with a new list. */
  private stop() {
    this.stopTimer();
    this.stopListening?.();
    this.stopListening = null;
    this.inFlight = null;
    this.state = FIRST_STATE;
  }

  private startTimer() {
    this.timer ??= setInterval(() => void this.load(), COMPUTERS_POLL_MS);
  }

  private stopTimer() {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }

  private set(state: ComputersListState) {
    this.state = state;
    for (const listener of this.listeners) listener();
  }
}

const stores = new WeakMap<ComputersApi, ComputersStore>();

/** Every screen of a data source shares one store, so the app never polls twice. */
export function computersStoreFor(api: ComputersApi): ComputersStore {
  const store = stores.get(api) ?? new ComputersStore(api);
  stores.set(api, store);
  return store;
}

/** Loads the computers and keeps them fresh while the screen shows. */
export function useComputers() {
  const data = useDataSource();
  const store = computersStoreFor(data.computers);
  const state = useSyncExternalStore(store.subscribe, store.getSnapshot);
  const [refreshing, setRefreshing] = useState(false);
  const [retryingId, setRetryingId] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    setRefreshing(true);
    // Pull to refresh also tries the computers that refused this phone again.
    await store.reload({ reconnect: true }).finally(() => setRefreshing(false));
  }, [store]);

  const retry = useCallback(
    async (computerId: string) => {
      setRetryingId(computerId);
      await data.computers
        .retry(computerId)
        // The reload below reports the state of the computer after the attempt.
        .catch(() => undefined)
        .then(() => store.reload())
        .finally(() => setRetryingId(null));
    },
    [data, store]
  );

  return { state, refreshing, retryingId, refresh, retry };
}
