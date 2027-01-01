import { isSuspended } from "@/data/api-error";
import type {
  SessionListOrder,
  SessionListQuery,
  SessionsApi,
  SessionSummary,
} from "@/data/sessions";

import type { ComputerSessions } from "./session-list-model";

/** One read covers a word that the user types without a pause. */
export const SEARCH_DELAY_MS = 250;

export interface SearchRead {
  computerId: string;
  /** The profile to look in. Null looks in every profile. */
  profile: string | null;
  order: SessionListOrder;
  query: SessionListQuery;
}

interface ComputerMatches {
  sessions: SessionSummary[];
  ancestors: SessionSummary[];
  nextCursor: string | null;
}

export interface SessionSearchSnapshot {
  /** The answers of the last search, by computer. */
  matches: ReadonlyMap<string, ComputerMatches>;
  searching: boolean;
  loadingMore: boolean;
}

const IDLE: SessionSearchSnapshot = { matches: new Map(), searching: false, loadingMore: false };

/**
 * Sessions that a search or a filter finds past the pages of the list. The list of every session
 * belongs to `SessionsListStore`, which other screens share, so a search never changes it.
 */
export class SessionSearchStore {
  private snapshot = IDLE;
  private reads: readonly SearchRead[] = [];
  /** The search that `reads` describes. An answer to an older one is dropped. */
  private key = "[]";
  private timer: ReturnType<typeof setTimeout> | null = null;
  private readonly listeners = new Set<() => void>();

  constructor(private readonly api: Pick<SessionsApi, "list">) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => {
      this.listeners.delete(listener);
      if (this.listeners.size === 0) this.clear();
    };
  };

  getSnapshot = () => this.snapshot;

  /** Starts another search. No reads end the search. */
  search = (reads: readonly SearchRead[]) => {
    const key = JSON.stringify(reads);
    if (key === this.key) return;
    this.clearTimer();
    const sameProfile = reads[0]?.profile === this.reads[0]?.profile;
    this.key = key;
    this.reads = reads;
    if (reads.length === 0) {
      this.publish(IDLE);
      return;
    }
    // The old answers stay until the new ones arrive. The screen filters them by the new words, but
    // not by profile.
    const { matches } = sameProfile ? this.snapshot : IDLE;
    this.publish({ matches, searching: true, loadingMore: false });
    this.timer = setTimeout(() => {
      this.timer = null;
      void this.readFirst(key);
    }, SEARCH_DELAY_MS);
  };

  /** Reads the same search again, for a pull to refresh or a changed session. */
  refresh = async (): Promise<void> => {
    if (this.reads.length === 0 || this.timer) return;
    await this.readFirst(this.key);
  };

  loadMore = async (): Promise<void> => {
    const { key, snapshot } = this;
    if (snapshot.searching || snapshot.loadingMore) return;
    const more = this.reads.flatMap(read => {
      const page = snapshot.matches.get(read.computerId);
      return page?.nextCursor ? [{ read, page }] : [];
    });
    if (more.length === 0) return;
    this.publish({ ...snapshot, loadingMore: true });
    const pages = await Promise.all(
      more.map(async ({ read, page }) => {
        const next = await this.page(read, page.nextCursor);
        // A failed page keeps its cursor, so the next scroll tries it again.
        const merged = next && {
          sessions: [...page.sessions, ...next.sessions],
          ancestors: [...page.ancestors, ...next.ancestors],
          nextCursor: next.nextCursor,
        };
        return [read.computerId, merged ?? page] as const;
      })
    );
    if (this.key !== key) return;
    const matches = new Map([...this.snapshot.matches, ...pages]);
    this.publish({ ...this.snapshot, matches, loadingMore: false });
  };

  private async readFirst(key: string): Promise<void> {
    const pages = await Promise.all(
      this.reads.map(async read => [read.computerId, await this.page(read, null)] as const)
    );
    if (this.key !== key) return;
    // A computer that does not answer adds nothing. Its loaded sessions still match on the phone.
    const matches = new Map(pages.flatMap(([id, page]) => (page ? [[id, page] as const] : [])));
    this.publish({ matches, searching: false, loadingMore: false });
  }

  private async page(
    { computerId, profile, order, query }: SearchRead,
    cursor: string | null
  ): Promise<ComputerMatches | null> {
    try {
      const {
        sessions,
        ancestors = [],
        nextCursor,
      } = await this.api.list(computerId, {
        cursor,
        profile: profile ?? undefined,
        order,
        query,
      });
      return { sessions, ancestors, nextCursor };
    } catch (error) {
      if (!isSuspended(error)) return null;
      return this.snapshot.matches.get(computerId) ?? null;
    }
  }

  private clear() {
    this.clearTimer();
    this.reads = [];
    this.key = "[]";
    this.snapshot = IDLE;
  }

  private clearTimer() {
    if (this.timer) clearTimeout(this.timer);
    this.timer = null;
  }

  private publish(snapshot: SessionSearchSnapshot) {
    this.snapshot = snapshot;
    for (const listener of this.listeners) listener();
  }
}

/** Adds the found sessions to the loaded ones. The loaded copy wins, because it stays live. */
export function withMatches(
  computers: readonly ComputerSessions[],
  matches: SessionSearchSnapshot["matches"]
): readonly ComputerSessions[] {
  if (matches.size === 0) return computers;
  return computers.map(entry => {
    const found = matches.get(entry.computer.computer.id);
    if (!found || !entry.live) return entry;
    const loaded = new Set(entry.sessions.map(session => session.id));
    // Two pages can hold the same session when the list moved between the reads.
    const added = new Map(
      found.sessions.flatMap(session =>
        loaded.has(session.id) ? [] : [[session.id, session] as const]
      )
    );
    return {
      ...entry,
      sessions: [...entry.sessions, ...added.values()],
      ancestors: [
        ...new Map(
          [...found.ancestors, ...(entry.ancestors ?? [])].map(item => [item.id, item] as const)
        ).values(),
      ],
    };
  });
}

const stores = new WeakMap<Pick<SessionsApi, "list">, SessionSearchStore>();

/** The list and the sheet of one row read the same search. */
export function sessionSearchStoreFor(api: Pick<SessionsApi, "list">): SessionSearchStore {
  const store = stores.get(api) ?? new SessionSearchStore(api);
  stores.set(api, store);
  return store;
}
