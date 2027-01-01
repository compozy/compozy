import { toComputerApiError } from "@/data/api-error";
import type { SessionRef, SessionsApi, SessionSummary } from "@/data/sessions";

/** A name that is older than this is read again when a screen shows it. */
const FRESH_MS = 30_000;

/** The other session of a message. Null until its computer answers. */
export type PeerSession = SessionSummary | "deleted" | null;

interface PeerEntry {
  session: PeerSession;
  /** Zero before the first answer. */
  readAt: number;
  reading: boolean;
  listeners: Set<() => void>;
}

const keyOf = ({ computerId, sessionId }: SessionRef) => `${computerId}\n${sessionId}`;

/**
 * The sessions that the messages of a transcript name. A session is read when its name shows, so a
 * rename shows the new name, and a deleted session says so. A read without an answer keeps what the
 * message recorded, and the next row that shows the name asks again.
 */
export class PeerSessionsStore {
  private readonly entries = new Map<string, PeerEntry>();

  constructor(private readonly sessions: Pick<SessionsApi, "get">) {}

  watch(ref: SessionRef, listener: () => void): () => void {
    const entry = this.entry(ref);
    entry.listeners.add(listener);
    if (!entry.reading && Date.now() - entry.readAt > FRESH_MS) void this.read(ref, entry);
    return () => void entry.listeners.delete(listener);
  }

  get(ref: SessionRef): PeerSession {
    return this.entries.get(keyOf(ref))?.session ?? null;
  }

  private entry(ref: SessionRef): PeerEntry {
    const key = keyOf(ref);
    const known = this.entries.get(key);
    if (known) return known;
    const entry: PeerEntry = { session: null, readAt: 0, reading: false, listeners: new Set() };
    this.entries.set(key, entry);
    return entry;
  }

  private async read(ref: SessionRef, entry: PeerEntry): Promise<void> {
    entry.reading = true;
    try {
      entry.session = await this.sessions.get(ref);
      entry.readAt = Date.now();
    } catch (error) {
      if (toComputerApiError(error).status !== 404) return;
      entry.session = "deleted";
      entry.readAt = Date.now();
    } finally {
      entry.reading = false;
    }
    for (const listener of entry.listeners) listener();
  }
}

const stores = new WeakMap<SessionsApi, PeerSessionsStore>();

/** Every transcript of a data source shares one store. */
export function peerSessionsStoreFor(sessions: SessionsApi): PeerSessionsStore {
  const store = stores.get(sessions) ?? new PeerSessionsStore(sessions);
  stores.set(sessions, store);
  return store;
}
