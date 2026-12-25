import { isSuspended, toComputerApiError } from "@/data/api-error";
import type { SessionChangeFile, SessionChangePatch, SessionChanges } from "@/data/session-actions";
import type { SessionRef, SessionsApi } from "@/data/sessions";

/** The diff of one file. A diff that loads again keeps the last one in view. */
export interface FileDiff {
  status: "loading" | "ready" | "failed";
  patch: SessionChangePatch | null;
}

export interface ChangesSnapshot {
  /** `failed` only when nothing loaded yet. A loaded list stays on the screen. */
  status: "loading" | "ready" | "not-git" | "failed";
  changes: SessionChanges | null;
  /** Why the last read failed. */
  failure: unknown;
  refreshing: boolean;
  /** The files that the user opened. */
  open: ReadonlySet<string>;
  diffs: ReadonlyMap<string, FileDiff>;
}

const FIRST: ChangesSnapshot = {
  status: "loading",
  changes: null,
  failure: null,
  refreshing: false,
  open: new Set(),
  diffs: new Map(),
};

const NOT_GIT = "not_a_git_repository";
const STALE = "changes_stale";

/** The computer has a diff to send for the file. It never sends one of a sensitive file. */
export function hasDiff(file: SessionChangeFile): boolean {
  return !file.binary && !file.sensitive;
}

/**
 * Reads the changes of one session: the list first, and the diff of a file when the user opens it.
 * Everything stays in memory and goes away with the screen.
 *
 * An agent can write files between two reads. A diff of another revision never shows: the reader
 * reads the list again once, and the open files stay open. A second change in a row is a failure
 * that the user can retry, so a busy agent never causes an endless loop.
 */
export class ChangesReader {
  private state = FIRST;
  private readonly listeners = new Set<() => void>();
  private reading: Promise<void> | null = null;

  constructor(
    private readonly session: SessionRef,
    private readonly api: Pick<SessionsApi, "changes" | "changePatches">
  ) {}

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => void this.listeners.delete(listener);
  };

  getSnapshot = () => this.state;

  /** Reads the list again. Calls at the same time share one read. */
  refresh = (): Promise<void> => this.read(false);

  /** Opens a file and loads its diff, or closes it. */
  toggle = (path: string): void => {
    const open = new Set(this.state.open);
    if (open.delete(path)) {
      this.publish({ open });
      return;
    }
    this.publish({ open: open.add(path) });
    const known = this.state.diffs.get(path);
    if (!known || known.status === "failed") void this.load(path, false);
  };

  retryDiff = (path: string): void => void this.load(path, false);

  private read(afterStale: boolean): Promise<void> {
    this.reading ??= this.readList().then(done => {
      this.reading = null;
      if (!done) return;
      for (const path of this.state.open) {
        if (this.state.diffs.get(path)?.status !== "ready") void this.load(path, afterStale);
      }
    });
    return this.reading;
  }

  /** True when a new list arrived. */
  private async readList(): Promise<boolean> {
    const loaded = this.state.changes !== null;
    this.publish({ refreshing: true, ...(loaded ? {} : { status: "loading" }) });
    try {
      this.accept(await this.api.changes(this.session));
      return true;
    } catch (cause) {
      if (isSuspended(cause)) {
        // The app left the screen. Its return reads the list again, and then the diffs that wait.
        this.publish({ refreshing: false });
        return false;
      }
      if (toComputerApiError(cause).code === NOT_GIT) {
        this.publish({ ...FIRST, status: "not-git" });
      } else {
        this.publish({
          refreshing: false,
          failure: cause,
          ...(loaded ? {} : { status: "failed" }),
        });
      }
      this.failWaiting();
      return false;
    }
  }

  /** Keeps the open files that still exist, and the diffs that did not change. */
  private accept(changes: SessionChanges) {
    const before = new Map(this.state.changes?.files.map(file => [file.path, file] as const));
    const open = new Set<string>();
    const diffs = new Map<string, FileDiff>();
    for (const { path, fingerprint, old_path } of changes.files) {
      if (this.state.open.has(path)) open.add(path);
      const diff = this.state.diffs.get(path);
      if (!diff) continue;
      const same =
        diff.status === "ready" &&
        diff.patch?.fingerprint === fingerprint &&
        before.get(path)?.old_path === old_path;
      if (same) diffs.set(path, diff);
      // A closed file loads its diff when the user opens it again.
      else if (open.has(path)) diffs.set(path, { status: "loading", patch: diff.patch });
    }
    this.publish({ status: "ready", changes, failure: null, refreshing: false, open, diffs });
  }

  private async load(path: string, afterStale: boolean): Promise<void> {
    const { changes, diffs } = this.state;
    const file = changes?.files.find(item => item.path === path);
    if (!changes || !file || !hasDiff(file)) return;
    const loading: FileDiff = { status: "loading", patch: diffs.get(path)?.patch ?? null };
    this.setDiff(path, loading);
    // A newer read of the file replaced this one.
    const replaced = () => this.state.diffs.get(path) !== loading;
    try {
      const { old_path } = file;
      const target = old_path ? { path, old_path } : { path };
      const patches = await this.api.changePatches(this.session, changes.revision, [target]);
      if (replaced()) return;
      const patch = patches.find(item => item.path === path);
      if (!patch) this.setDiff(path, { ...loading, status: "failed" });
      else if (patch.fingerprint === file.fingerprint)
        this.setDiff(path, { status: "ready", patch });
      else await this.moved(path, loading, afterStale);
    } catch (cause) {
      // The return of the app reads the list again, and then this diff.
      if (replaced() || isSuspended(cause)) return;
      if (toComputerApiError(cause).code === STALE) await this.moved(path, loading, afterStale);
      else this.setDiff(path, { ...loading, status: "failed" });
    }
  }

  /** The working copy moved after the list. */
  private async moved(path: string, diff: FileDiff, again: boolean): Promise<void> {
    if (!again) return this.read(true);
    this.setDiff(path, { ...diff, status: "failed" });
  }

  /** No list came, so the diffs that waited for one cannot load. */
  private failWaiting() {
    const diffs = new Map(this.state.diffs);
    for (const [path, diff] of diffs) {
      if (diff.status === "loading") diffs.set(path, { ...diff, status: "failed" });
    }
    this.publish({ diffs });
  }

  private setDiff(path: string, diff: FileDiff) {
    this.publish({ diffs: new Map(this.state.diffs).set(path, diff) });
  }

  private publish(change: Partial<ChangesSnapshot>) {
    this.state = { ...this.state, ...change };
    for (const listener of this.listeners) listener();
  }
}
