import { AppState } from "react-native";

import { isSuspended } from "@/data/api-error";
import { toCachedSummary } from "@/data/session-summary";
import type { SessionLabelCatalog } from "@/data/session-actions";
import type {
  CachedSessionList,
  SessionListPage,
  SessionProjectOption,
  SessionsApi,
  SessionSummary,
  StreamHandle,
} from "@/data/sessions";
import type { ComputerConnection, ComputerSnapshot } from "@/data/types";
import { pacedRuns, type PacedRuns } from "@/lib/paced-runs";

import { deriveComputerStatus } from "../../computers/computer-status";
import type { ComputersListState } from "../../computers/computers-list";
import { shareEqual } from "../share-equal";
import {
  computerListAccess,
  type ComputerListAccess,
  type SessionsListState,
} from "./session-list-model";
import type { ThreadOrder } from "./session-order";
import { DEFAULT_VIEW, listOrderOn } from "./session-view";

/** US-012.AC-2: a change shows within 5 seconds, also while the change stream is down. */
export const SESSIONS_FALLBACK_POLL_MS = 4_000;
/** Every fourth tick reads every computer, for changes that the stream does not report. */
const FULL_READ_TICKS = 4;
/** One turn can change a session many times in a second. One read covers them. */
const CHANGE_DELAY_MS = 300;
/**
 * The time between the starts of two reads for changes. Each read asks for the pages and the label
 * catalog. A computer with agents at work reports changes all the time. After a wait for another
 * read, for example the first one, the next read can start sooner.
 */
export const CHANGE_INTERVAL_MS = 2_000;
const CACHE_DELAY_MS = 1_000;
/** Rows of one computer in the encrypted cache. */
export const CACHED_ROWS = 50;
/** The state of a cached computer while the cloud does not list the computers. */
const CLOUD_UNREACHABLE: ComputerConnection = { state: "grant_error", code: "cloud_unreachable" };
/** The state of a cached computer until the first answer of the cloud. */
const CLOUD_PENDING: ComputerConnection = { state: "connecting" };

interface ComputerEntry {
  id: string;
  computer: ComputerSnapshot;
  access: ComputerListAccess;
  sessions: SessionSummary[];
  /** Parents that the computer sends with their children, such as an archived one. */
  ancestors: SessionSummary[];
  /** ISO time of the last answer, or of the cached one. Null without rows. */
  savedAt: string | null;
  /** Pages on the screen. A refresh reads all of them again, so no row is lost between pages. */
  pages: number;
  nextCursor: string | null;
  labelCatalog: SessionLabelCatalog | null;
  /** Reads of the label catalog that started. Only the last one can change it. */
  labelReads: number;
  projects: readonly SessionProjectOption[];
  /** More sessions need the user or work now than one page has. */
  moreActive: boolean;
  /** The computer answered or failed at least once. */
  settled: boolean;
  failed: boolean;
  loading: Promise<void> | null;
  /** A change arrived during a read, which may have missed it. */
  dirty: boolean;
  watch: StreamHandle | null;
  /** The reads for the changes that the stream reports. */
  changes: PacedRuns;
}

export interface SessionsListSnapshot {
  list: SessionsListState;
  loadingMore: boolean;
}

const FIRST: SessionsListSnapshot = { list: { status: "loading" }, loadingMore: false };

/**
 * The sessions of every computer (US-012). Each computer has its own read, its own change stream,
 * and its own failure, so a slow or offline computer never holds back the others.
 */
export class SessionsListStore {
  private snapshot = FIRST;
  private computers: ComputersListState = { status: "loading" };
  private order: ThreadOrder = DEFAULT_VIEW;
  private readonly entries = new Map<string, ComputerEntry>();
  private readonly listeners = new Set<() => void>();
  private cached: Map<string, CachedSessionList> | null = null;
  private timer: ReturnType<typeof setInterval> | null = null;
  private cacheTimer: ReturnType<typeof setTimeout> | null = null;
  private stopListening: (() => void) | null = null;
  private ticks = 0;

  constructor(private readonly api: SessionsApi) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    if (this.listeners.size === 1) this.start();
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) this.stop();
    };
  };

  getSnapshot = () => this.snapshot;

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
      void this.load(entry);
    }
  };

  /** Reads every online computer again. */
  refresh = async (): Promise<void> => {
    await Promise.all([...this.entries.values()].map(entry => this.reload(entry)));
  };

  /** Reads one computer again, after the phone changed one of its sessions. */
  refreshComputer = async (computerId: string): Promise<void> => {
    const entry = this.entries.get(computerId);
    if (entry) await this.reload(entry);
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
    await Promise.all(
      more.map(async entry => {
        await entry.loading;
        entry.pages += 1;
        await this.load(entry);
      })
    );
    this.publish({ loadingMore: false });
  };

  private start() {
    const appState = AppState.addEventListener("change", next => {
      if (next === "active") {
        // The streams resume by themselves, but the changes of the pause are not in them.
        void this.refresh();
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
    this.ticks += 1;
    const full = this.ticks % FULL_READ_TICKS === 0;
    for (const entry of this.entries.values()) {
      if (entry.access !== "live") continue;
      if (full || entry.failed || !entry.watch) void this.load(entry);
      this.watch(entry);
    }
  };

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
    const entry: ComputerEntry = known ?? {
      id: computer.computer.id,
      computer,
      access,
      sessions: [],
      ancestors: [],
      savedAt: null,
      pages: 1,
      nextCursor: null,
      labelCatalog: null,
      labelReads: 0,
      projects: [],
      moreActive: false,
      settled: false,
      failed: false,
      loading: null,
      dirty: false,
      watch: null,
      changes: pacedRuns(() => this.reload(entry), {
        delayMs: CHANGE_DELAY_MS,
        intervalMs: CHANGE_INTERVAL_MS,
      }),
    };
    const cameOnline = access === "live" && (!known || known.access !== "live");
    entry.computer = computer;
    entry.access = access;
    if (!known) {
      this.entries.set(entry.id, entry);
      this.useCached(entry);
    }
    if (access !== "live") this.close(entry);
    if (cameOnline) {
      void this.load(entry);
      this.watch(entry);
    }
  }

  private watch(entry: ComputerEntry) {
    if (entry.watch) return;
    const drop = () => {
      if (entry.watch !== handle) return;
      entry.watch = null;
      handle.close();
    };
    const handle: StreamHandle = this.api.watchList(entry.id, {
      onEvent: entry.changes.request,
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
    entry.changes.cancel();
  }

  /** Reads after the current read, which may have missed a change. */
  private async reload(entry: ComputerEntry): Promise<void> {
    await entry.loading;
    // The computer can leave the account, or the user can sign out, during that read.
    if (this.entries.get(entry.id) === entry) await this.load(entry);
  }

  private load(entry: ComputerEntry): Promise<void> {
    if (entry.access !== "live") return Promise.resolve();
    if (entry.loading) {
      entry.dirty = true;
      return entry.loading;
    }
    entry.loading = this.read(entry).finally(() => {
      entry.loading = null;
      if (!entry.dirty) return;
      entry.dirty = false;
      if (this.entries.get(entry.id) === entry) void this.load(entry);
    });
    return entry.loading;
  }

  /** A failed read keeps the old catalog. The next page of the list asks for it again. */
  private async readLabels(entry: ComputerEntry): Promise<void> {
    entry.labelReads += 1;
    const read = entry.labelReads;
    const catalog = await this.api.labelCatalog(entry.id).catch(() => null);
    // A later read has a newer catalog, also when this one answers last.
    if (catalog && entry.labelReads === read) {
      entry.labelCatalog = shareEqual(entry.labelCatalog, catalog);
    }
  }

  private async read(entry: ComputerEntry): Promise<void> {
    const { order } = this;
    const rows = new Map<string, SessionSummary>();
    const ancestors = new Map<string, SessionSummary>();
    const keep = (page: SessionListPage) => {
      for (const session of page.sessions) rows.set(session.id, session);
      for (const session of page.ancestors ?? []) ancestors.set(session.id, session);
    };
    let cursor: string | null = null;
    let moreActive = false;
    try {
      // The label that sorts the pages has another ID on each computer. A failed read can mean that
      // the computer no longer has the group, so the next one asks for the groups again.
      if (order.labelSort !== null && (!entry.labelCatalog || entry.failed)) {
        await this.readLabels(entry);
      }
      const listOrder = listOrderOn(entry.labelCatalog, order);
      const pages: SessionListPage[] = [];
      for (let page = 0; page < entry.pages; page += 1) {
        const result = await this.api.list(entry.id, { cursor, order: listOrder });
        pages.push(result);
        cursor = result.nextCursor;
        if (!cursor) break;
      }
      let first: SessionListPage[] = [];
      let last: SessionListPage[] = [];
      if (cursor) {
        // A session that is pinned, needs the user, or works can be past the pages on the screen.
        const [pinned, active] = await Promise.all([
          this.api.list(entry.id, { pinned: true, order: { sort: "created" } }),
          this.api.list(entry.id, { active: true }),
        ]);
        moreActive = active.nextCursor !== null;
        // The cache keeps only the first rows, so the pinned ones go first. The answers of these reads
        // are newer than the pages, so they also go last. A row keeps its first place.
        first = [pinned, active];
        last = [active, pinned];
      }
      for (const page of [...first, ...pages, ...last]) keep(page);
      entry.projects = pages.at(-1)?.projects ?? entry.projects;
    } catch (error) {
      if (this.entries.get(entry.id) !== entry || isSuspended(error)) return;
      entry.failed = true;
      entry.settled = true;
      this.publish();
      return;
    }
    // The computer left the account, or the user signed out during the read.
    if (this.entries.get(entry.id) !== entry) return;
    // The user chose another order during the read. `setOrder` already asked for the next one.
    if (this.order !== order) return;
    entry.sessions = [...rows.values()];
    entry.ancestors = [...ancestors.values()];
    entry.nextCursor = cursor;
    entry.moreActive = moreActive;
    entry.savedAt = new Date().toISOString();
    entry.failed = false;
    entry.settled = true;
    this.publish();
    this.saveCache();
    void this.refreshLabels(entry);
  }

  /** The list does not tell when the label catalog changes. The rows do not wait for this read. */
  private async refreshLabels(entry: ComputerEntry): Promise<void> {
    const former = entry.labelCatalog;
    const before = listOrderOn(former, this.order);
    await this.readLabels(entry);
    // An equal catalog changes no row, so the list does not draw again.
    if (this.entries.get(entry.id) !== entry || entry.labelCatalog === former) return;
    this.publish();
    this.saveCache();
    // The group that sorts the pages came, left, or has another ID.
    const after = listOrderOn(entry.labelCatalog, this.order);
    if (JSON.stringify(after) !== JSON.stringify(before)) void this.load(entry);
  }

  private saveCache() {
    this.cacheTimer ??= setTimeout(() => {
      this.cacheTimer = null;
      const lists = [...this.entries.values()].flatMap((entry): CachedSessionList[] => {
        const { computer, access, sessions, savedAt, labelCatalog } = entry;
        if (!savedAt || access === "none") return [];
        return [
          {
            computer: computer.computer,
            sessions: sessions.slice(0, CACHED_ROWS).map(toCachedSummary),
            ...(labelCatalog ? { labelCatalog } : {}),
            savedAt,
          },
        ];
      });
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
    const empty = shown.every(entry => entry.sessions.length === 0);
    if (!this.cached || (this.computers.status === "loading" && empty)) {
      return { status: "loading" };
    }
    if (this.computers.status === "error" && empty) return { status: "error" };
    if (waiting && empty) return { status: "loading" };
    return {
      status: "ready",
      computers: shown.map(entry => {
        const { computer, sessions, ancestors, labelCatalog, projects, access, savedAt } = entry;
        const live = access === "live" && !entry.failed;
        return {
          computer,
          sessions,
          ancestors,
          labelCatalog,
          projects,
          live,
          loaded: savedAt !== null,
          nextCursor: live ? entry.nextCursor : null,
          moreActive: live && entry.moreActive,
        };
      }),
    };
  }

  private publish(change: Partial<SessionsListSnapshot> = {}) {
    if (!this.stopListening) return;
    this.snapshot = { ...this.snapshot, ...change, list: this.listState() };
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
