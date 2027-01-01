import { AppState } from "react-native";

import { isSuspended } from "@/data/api-error";
import type {
  CachedSessionList,
  SessionRef,
  SessionsApi,
  SessionSummary,
  StreamHandle,
} from "@/data/sessions";
import type { ComputerConnection, ComputerSnapshot } from "@/data/types";
import { pacedRuns } from "@/lib/paced-runs";

import { deriveComputerStatus } from "../../computers/computer-status";
import type { ComputersListState } from "../../computers/computers-list";
import { shareEqual } from "../share-equal";
import type { SessionChange } from "./session-changes-store";
import {
  computerEntry,
  confirmChange,
  leaveProfile,
  noteChange,
  shareListState,
  toCachedList,
  toComputerSessions,
  type ComputerEntry,
} from "./session-list-entry";
import {
  computerListAccess,
  type ComputerListAccess,
  type SessionsListState,
} from "./session-list-model";
import { SessionListReader } from "./session-list-reader";
import type { ThreadOrder } from "./session-order";
import { DEFAULT_PROFILE } from "./session-profiles";
import { listParentId } from "./session-threads";
import { DEFAULT_VIEW } from "./session-view";

/** US-012.AC-2: a change shows within 5 seconds, also while the change stream is down. */
export const SESSIONS_FALLBACK_POLL_MS = 4_000;
/** The time between two complete reads of a computer, for changes that the stream does not report. */
export const COMPLETE_READ_MS = 30_000;
/** One turn can change a session many times in a second. One read covers them. */
const CHANGE_DELAY_MS = 300;
/**
 * The time between the starts of two reads for changes. A computer with agents at work reports
 * changes all the time. After a wait for another read, for example the first one, the next read can
 * start sooner.
 */
export const CHANGE_INTERVAL_MS = 2_000;
/** The same time for a turn that only makes progress. Its row has the same state. */
export const PROGRESS_INTERVAL_MS = 10_000;
const CACHE_DELAY_MS = 1_000;
/** The state of a cached computer while the cloud does not list the computers. */
const CLOUD_UNREACHABLE: ComputerConnection = { state: "grant_error", code: "cloud_unreachable" };
/** The state of a cached computer until the first answer of the cloud. */
const CLOUD_PENDING: ComputerConnection = { state: "connecting" };

export interface SessionsListSnapshot {
  list: SessionsListState;
  loadingMore: boolean;
}

const FIRST: SessionsListSnapshot = { list: { status: "loading" }, loadingMore: false };

/**
 * The sessions of every computer (US-012). Each computer has its own read, its own change stream,
 * and its own failure, so a slow or offline computer never holds back the others.
 *
 * A change names its session, so the store reads that session alone. It reads the whole list for the
 * changes that name none, for an unknown session, and from time to time. While no screen shows the
 * list, it only notes that something changed.
 */
export class SessionsListStore {
  private snapshot = FIRST;
  private computers: ComputersListState = { status: "loading" };
  private order: ThreadOrder = DEFAULT_VIEW;
  private profile: string | null = DEFAULT_PROFILE;
  private readonly entries = new Map<string, ComputerEntry>();
  private readonly listeners = new Set<() => void>();
  private cached: Map<string, CachedSessionList> | null = null;
  private timer: ReturnType<typeof setInterval> | null = null;
  private cacheTimer: ReturnType<typeof setTimeout> | null = null;
  private stopListening: (() => void) | null = null;
  /** Screens that show the list now. */
  private shown = 0;
  private readonly reader: SessionListReader;

  constructor(private readonly api: SessionsApi) {
    this.reader = new SessionListReader(api, {
      order: () => this.order,
      profile: () => this.profile,
      has: entry => this.entries.get(entry.id) === entry,
      publish: () => this.publish(),
      saveCache: () => this.saveCache(),
    });
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) this.start();
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) this.stop();
    };
  };

  getSnapshot = () => this.snapshot;

  /** Keeps the list fresh from now on, for a screen that shows it. The returned call ends it. */
  show = (): (() => void) => {
    this.shown += 1;
    if (this.shown === 1) for (const entry of this.entries.values()) this.catchUp(entry);
    return () => {
      this.shown -= 1;
      if (this.shown > 0) return;
      // The noted changes wait for the next screen.
      for (const entry of this.entries.values()) this.cancelReads(entry);
    };
  };

  /** Takes the computers from their one poller. A computer that came online loads at once. */
  setComputers = (computers: ComputersListState) => {
    this.computers = computers;
    if (this.stopListening) this.syncComputers();
  };

  /** Reads the pages in another order. The old rows stay until the first page of it arrives. */
  setOrder = ({ sort, labelSort }: ThreadOrder) => {
    if (sort === this.order.sort && labelSort === this.order.labelSort) return;
    this.order = { sort, labelSort };
    for (const entry of this.entries.values()) {
      entry.pages = 1;
      void this.reader.load(entry);
    }
  };

  /** Reads the sessions of another profile. Null is every profile. */
  setProfile = (profile: string | null) => {
    if (profile === this.profile) return;
    this.profile = profile;
    for (const entry of this.entries.values()) {
      leaveProfile(entry, profile);
      void this.reader.load(entry);
    }
    this.publish();
  };

  /** Reads every online computer again, also while no screen shows the list. */
  refresh = async (): Promise<void> => {
    for (const entry of this.entries.values()) entry.profilesAt = 0;
    await Promise.all([...this.entries.values()].map(entry => this.reader.reload(entry)));
  };

  /** Reads one computer again, after the phone changed one of its sessions. */
  refreshComputer = async (computerId: string): Promise<void> => {
    const entry = this.entries.get(computerId);
    if (entry) await this.reader.reload(entry);
  };

  /**
   * Writes a change that the computer confirmed into its rows. Only a read that starts after it can
   * replace it. The sessions belong to one computer.
   */
  keep = (refs: readonly [SessionRef, ...SessionRef[]], change: SessionChange): void => {
    const entry = this.entries.get(refs[0].computerId);
    if (!entry) return;
    confirmChange(entry, { sessionIds: new Set(refs.map(ref => ref.sessionId)), change });
    this.publish();
    this.saveCache();
  };

  /** The loaded sessions below a session, at every level. */
  descendantsOf = ({ computerId, sessionId }: SessionRef): SessionSummary[] => {
    const rows = this.entries.get(computerId)?.sessions ?? [];
    const family = new Set([sessionId]);
    const found: SessionSummary[] = [];
    // A parent added in this loop also brings its own children.
    for (const id of family) {
      for (const row of rows) {
        if (listParentId(row) !== id || family.has(row.id)) continue;
        family.add(row.id);
        found.push(row);
      }
    }
    return found;
  };

  /** Shows one more page of each computer that has one, or only of the filtered computer. */
  loadMore = async (computerId: string | null): Promise<void> => {
    if (this.snapshot.loadingMore) return;
    const more = [...this.entries.values()].filter(
      entry =>
        entry.nextCursor !== null &&
        !entry.failed &&
        entry.access === "live" &&
        (computerId === null || entry.id === computerId)
    );
    if (more.length === 0) return;
    this.publish({ loadingMore: true });
    await Promise.all(more.map(entry => this.reader.loadNext(entry)));
    this.publish({ loadingMore: false });
  };

  private start() {
    const appState = AppState.addEventListener("change", next => {
      if (next === "active") {
        // The streams resume by themselves, but the changes of the pause are not in them.
        for (const entry of this.entries.values()) this.readAll(entry);
        this.startTimer();
      } else {
        this.stopTimer();
      }
    });
    this.stopListening = () => appState.remove();
    this.startTimer();
    this.syncComputers();
    void this.readCache();
  }

  /** The screen left, for example at sign-out. Nothing stays in memory or gets written after it. */
  private stop() {
    this.stopTimer();
    if (this.cacheTimer) clearTimeout(this.cacheTimer);
    this.cacheTimer = null;
    this.stopListening?.();
    this.stopListening = null;
    for (const entry of this.entries.values()) this.close(entry);
    this.entries.clear();
    this.cached = null;
    // The next account must not load the computers of this one.
    this.computers = { status: "loading" };
    this.snapshot = FIRST;
  }

  private startTimer() {
    this.timer ??= setInterval(this.tick, SESSIONS_FALLBACK_POLL_MS);
  }

  private stopTimer() {
    if (this.timer) clearInterval(this.timer);
    this.timer = null;
  }

  private tick = () => {
    for (const entry of this.entries.values()) {
      if (entry.access !== "live") continue;
      const old = this.isOld(entry);
      this.watch(entry);
      if (old) this.readAll(entry);
    }
  };

  /** The stream is down, the last read failed, or the last complete read was long ago. */
  private isOld({ failed, watch, readAt }: ComputerEntry): boolean {
    return failed || !watch || Date.now() - readAt >= COMPLETE_READ_MS;
  }

  private async readCache() {
    const lists = await this.api.readCache().catch(() => []);
    if (!this.stopListening) return;
    this.cached = new Map(lists.map(list => [list.computer.id, list]));
    for (const entry of this.entries.values()) this.useCached(entry);
    this.syncComputers();
  }

  private useCached(entry: ComputerEntry) {
    const cached = this.cached?.get(entry.id);
    if (!cached || entry.savedAt) return;
    entry.sessions = cached.sessions;
    entry.savedAt = cached.savedAt;
    entry.labelCatalog ??= cached.labelCatalog ?? null;
    if (entry.profiles.length === 0) entry.profiles = cached.profiles ?? [];
  }

  private syncComputers() {
    if (this.computers.status === "ready") {
      const snapshots = this.computers.snapshots;
      const ids = new Set(snapshots.map(({ computer }) => computer.id));
      for (const entry of this.entries.values()) {
        if (ids.has(entry.id)) continue;
        this.close(entry);
        this.entries.delete(entry.id);
      }
      for (const computer of snapshots) this.syncComputer(computer);
    } else if (this.computers.status === "error") {
      // An offline launch has no list of computers, so the cache names them.
      for (const { computer } of this.cached?.values() ?? []) {
        this.syncComputer({ computer, connection: CLOUD_UNREACHABLE });
      }
    } else {
      // The cached rows show at launch, before the cloud answers.
      for (const { computer } of this.cached?.values() ?? []) {
        if (this.entries.has(computer.id)) continue;
        this.syncComputer({ computer, connection: CLOUD_PENDING });
      }
    }
    this.publish();
  }

  private syncComputer(computer: ComputerSnapshot) {
    const access = computerListAccess(computer);
    const known = this.entries.get(computer.computer.id);
    const entry = known ?? this.newEntry(computer, access);
    const cameOnline = access === "live" && (!known || known.access !== "live");
    entry.computer = shareEqual(entry.computer, computer);
    entry.access = access;
    if (!known) {
      this.entries.set(entry.id, entry);
      this.useCached(entry);
    }
    if (access !== "live") this.close(entry);
    if (cameOnline) {
      this.watch(entry);
      this.readAll(entry);
    }
  }

  private newEntry(computer: ComputerSnapshot, access: ComputerListAccess): ComputerEntry {
    const entry: ComputerEntry = computerEntry(computer, access, {
      changes: pacedRuns(() => this.reader.loadChanges(entry, "sessions"), {
        delayMs: CHANGE_DELAY_MS,
        intervalMs: CHANGE_INTERVAL_MS,
      }),
      progress: pacedRuns(() => this.reader.loadChanges(entry, "progress"), {
        delayMs: CHANGE_DELAY_MS,
        intervalMs: PROGRESS_INTERVAL_MS,
      }),
    });
    return entry;
  }

  private watch(entry: ComputerEntry) {
    if (entry.watch) return;
    const drop = () => {
      if (entry.watch !== handle) return;
      entry.watch = null;
      handle.close();
    };
    const handle: StreamHandle = this.api.watchList(entry.id, {
      onEvent: change => {
        noteChange(entry, change);
        this.requestReads(entry);
      },
      // The stream reports a change only while it is connected. After a drop the next tick opens
      // a new one, and until then the ticks read the list.
      onError: error => {
        if (!isSuspended(error)) drop();
      },
      onClose: drop,
    });
    entry.watch = handle;
  }

  private close(entry: ComputerEntry) {
    entry.watch?.close();
    entry.watch = null;
    this.cancelReads(entry);
  }

  private cancelReads(entry: ComputerEntry) {
    entry.changes.cancel();
    entry.progress.cancel();
  }

  /** Reads what a computer reported while no screen showed the list. */
  private catchUp(entry: ComputerEntry) {
    if (entry.access !== "live") return;
    if (entry.pending.whole || this.isOld(entry)) this.readAll(entry);
    else this.requestReads(entry);
  }

  /** Asks for the reads of the noted changes, while a screen shows the list. */
  private requestReads({ pending, changes, progress }: ComputerEntry) {
    if (this.shown === 0) return;
    if (pending.whole || pending.sessions.size > 0) changes.request();
    if (pending.progress.size > 0) progress.request();
  }

  /**
   * Reads the whole list now, or when a screen shows it again. The first read never waits, because
   * an open session also takes its labels and its children from the list.
   */
  private readAll(entry: ComputerEntry) {
    entry.labelsDue = true;
    if (this.shown > 0 || !entry.settled) void this.reader.load(entry);
    else entry.pending.whole = true;
  }

  private saveCache() {
    this.cacheTimer ??= setTimeout(() => {
      this.cacheTimer = null;
      const lists = [...this.entries.values()].flatMap(entry => toCachedList(entry) ?? []);
      // The cache only serves the next offline launch. A failed write changes nothing now.
      this.api.writeCache(lists).catch(() => undefined);
    }, CACHE_DELAY_MS);
  }

  private listState(): SessionsListState {
    const shown = [...this.entries.values()].filter(entry => entry.access !== "none");
    const waiting = shown.some(
      ({ access, computer, settled }) =>
        !settled && (access === "live" || deriveComputerStatus(computer) === "connecting")
    );
    const computers = shown.map(entry => toComputerSessions(entry, this.profile));
    const empty = computers.every(entry => entry.sessions.length === 0);
    if (!this.cached || (this.computers.status === "loading" && empty)) {
      return { status: "loading" };
    }
    if (this.computers.status === "error" && empty) return { status: "error" };
    if (waiting && empty) return { status: "loading" };
    return { status: "ready", computers };
  }

  private publish(change: Partial<SessionsListSnapshot> = {}) {
    if (!this.stopListening) return;
    const { list, loadingMore } = this.snapshot;
    const next = { loadingMore, ...change, list: shareListState(list, this.listState()) };
    // A read that finds nothing new draws nothing again.
    if (next.list === list && next.loadingMore === loadingMore) return;
    this.snapshot = next;
    for (const listener of this.listeners) listener();
  }
}

const stores = new WeakMap<SessionsApi, SessionsListStore>();

/** Every screen of a data source shares one store, so the app reads each computer once. */
export function sessionsListStoreFor(api: SessionsApi): SessionsListStore {
  const store = stores.get(api) ?? new SessionsListStore(api);
  stores.set(api, store);
  return store;
}
