import type { SessionsApi } from "@/data/sessions";

/** What a notice says. The bar selects the words, so a new language also changes an open notice. */
export type SessionNoticeText =
  | { kind: "seen"; marked: number; acknowledged: number; skipped: number; failed: boolean }
  /** `count` has the session and its child sessions. */
  | { kind: "archived"; count: number }
  | { kind: "later" }
  | { kind: "forking" }
  | { kind: "changingFolder" }
  /** A new session started after the user closed its sheet. */
  | { kind: "started" };

/** The result of a verb, over the screen that the user is on. */
export type SessionNotice = SessionNoticeText & {
  /** The verb still runs. The notice stays until the verb ends. */
  busy?: boolean;
  /** Takes the verb back. */
  onUndo?(): void;
  /** Opens the session of the notice. */
  onOpen?(): void;
};

/** Holds one notice. A new one takes the place of the old one. */
export class SessionNoticeStore {
  private notice: SessionNotice | null = null;
  private readonly listeners = new Set<() => void>();

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };

  getSnapshot = () => this.notice;

  show = (notice: SessionNotice) => this.publish(notice);

  /** Removes this notice. A newer one stays. */
  clear = (notice: SessionNotice) => {
    if (this.notice === notice) this.publish(null);
  };

  private publish(notice: SessionNotice | null) {
    this.notice = notice;
    for (const listener of this.listeners) listener();
  }
}

const stores = new WeakMap<SessionsApi, SessionNoticeStore>();

export function sessionNoticeStoreFor(api: SessionsApi): SessionNoticeStore {
  const store = stores.get(api) ?? new SessionNoticeStore();
  stores.set(api, store);
  return store;
}
