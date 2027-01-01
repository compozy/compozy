import { computerReadsAlwaysOnShelf } from "@compozy/client-core/always-on";

import { isSuspended } from "@/data/api-error";
import { updatedRow } from "@/data/session-summary";
import type { SessionsApi, SessionSummary } from "@/data/sessions";

import { shareEqual } from "../share-equal";
import {
  addRows,
  forgetChanges,
  labelsOf,
  redrawConfirmed,
  replaceRows,
  rowOf,
  shareRows,
  type ComputerEntry,
} from "./session-list-entry";
import { profileNames, readList, readProfiles, type ListRead } from "./session-list-reads";
import type { ThreadOrder } from "./session-order";
import { listOrderOn } from "./session-view";

/** With more changed sessions, one complete read costs less than a read of each session. */
export const SESSION_READS = 8;

/** The time between two reads of the profiles of a computer. They seldom change. */
const PROFILES_MAX_AGE_MS = 10 * 60_000;

/** The computer can have sessions of another profile than this one. */
const hasOtherProfiles = (
  { profiles, moreProfiles }: Pick<ComputerEntry, "profiles" | "moreProfiles">,
  profile: string | null
) => moreProfiles || profiles.some(name => name !== profile);

/** The rows that a read finds can name a profile that the last read of the profiles did not. */
function learnProfiles(entry: ComputerEntry, rows: readonly SessionSummary[]): void {
  entry.profiles = shareEqual(entry.profiles, profileNames(rows, entry.profiles));
}

/** What the reader needs from the store of the list. */
interface ReaderHost {
  /** The order that the user chose. */
  order(): ThreadOrder;
  /** The profile that the user chose. Null is every profile. */
  profile(): string | null;
  /** The computer is still in the account, and the user is signed in. */
  has(entry: ComputerEntry): boolean;
  publish(): void;
  saveCache(): void;
}

/**
 * The reads of the session list. A computer gets one read at a time, so a late answer never puts an
 * old value over a newer one.
 */
export class SessionListReader {
  constructor(
    private readonly api: Pick<SessionsApi, "list" | "get" | "labels" | "labelCatalog">,
    private readonly host: ReaderHost
  ) {}

  /** Reads the whole list. During another read, it asks for a complete one after it. */
  load(entry: ComputerEntry): Promise<void> {
    return this.start(entry, () => this.read(entry));
  }

  /** Reads the whole list after the current read, which may have missed a change. */
  async reload(entry: ComputerEntry): Promise<void> {
    entry.labelsDue = true;
    await entry.loading;
    if (this.host.has(entry)) await this.load(entry);
  }

  /** Adds the page after the loaded ones. The changes of the loaded rows come by themselves. */
  async loadNext(entry: ComputerEntry): Promise<void> {
    // react-doctor-disable-next-line react-doctor/async-await-in-loop -- another read can start before this one continues, so each wait depends on the one before it
    while (entry.loading) await entry.loading;
    // The last read can also show the end of the list.
    if (!this.host.has(entry) || entry.nextCursor === null) return;
    entry.pages += 1;
    await this.start(entry, () => this.readNext(entry));
  }

  /** Reads the changed sessions alone, or the whole list when that is not enough or costs more. */
  async loadChanges(entry: ComputerEntry, kind: "sessions" | "progress"): Promise<void> {
    // react-doctor-disable-next-line react-doctor/async-await-in-loop -- another read can start before this one continues, so each wait depends on the one before it
    while (entry.loading) await entry.loading;
    const { pending } = entry;
    const ids = [...pending[kind]];
    if (!this.host.has(entry) || (!pending.whole && ids.length === 0)) return;
    const rows = ids.flatMap(id => rowOf(entry, id) ?? []);
    // Only a list read has the new state of an always-on agent.
    const alwaysOn = kind === "sessions" && rows.some(row => row.instance_summary);
    const alone = !pending.whole && !entry.failed && !alwaysOn && rows.length === ids.length;
    if (!alone || rows.length > SESSION_READS) return this.load(entry);
    for (const id of ids) {
      pending[kind].delete(id);
      pending.progress.delete(id);
    }
    // The progress of a turn changes no label.
    return this.start(entry, () => this.readSessions(entry, rows, kind === "sessions"));
  }

  private start(entry: ComputerEntry, read: () => Promise<void>): Promise<void> {
    if (entry.access !== "live") return Promise.resolve();
    if (entry.loading) {
      entry.dirty = true;
      return entry.loading;
    }
    entry.loading = read().finally(() => {
      entry.loading = null;
      if (!entry.dirty) return;
      entry.dirty = false;
      if (this.host.has(entry)) void this.load(entry);
    });
    return entry.loading;
  }

  /** The complete read: every page on the screen, from the first one. */
  private async read(entry: ComputerEntry): Promise<void> {
    const order = this.host.order();
    const profile = this.host.profile();
    entry.readAt = Date.now();
    entry.confirmed = [];
    forgetChanges(entry);
    let found: ListRead;
    try {
      // The label that sorts the pages has another ID on each computer. A failed read can mean that
      // the computer no longer has the group, so the next one asks for the groups again.
      if (order.labelSort !== null && (!entry.labelCatalog || entry.failed)) {
        await this.readLabels(entry);
      }
      const listOrder = listOrderOn(entry.labelCatalog, order, profile);
      found = await readList(this.api, entry.id, {
        pages: entry.pages,
        order: listOrder,
        profile,
        readsAlwaysOn: computerReadsAlwaysOnShelf(entry.computer.computer.version),
        hasOtherProfiles: hasOtherProfiles(entry, profile),
      });
    } catch (error) {
      if (!this.host.has(entry)) return;
      if (isSuspended(error)) {
        entry.pending.whole = true;
        return;
      }
      entry.failed = true;
      entry.settled = true;
      this.host.publish();
      return;
    }
    if (!this.host.has(entry)) return;
    // The user chose another list during the read. The store already asked for the next one.
    if (this.host.order() !== order || this.host.profile() !== profile) return;
    entry.sessions = shareRows(entry.sessions, found.sessions);
    entry.ancestors = shareRows(entry.ancestors, found.ancestors);
    redrawConfirmed(entry);
    entry.projects = shareEqual(entry.projects, found.projects ?? entry.projects);
    entry.nextCursor = found.nextCursor;
    entry.moreActive = found.moreActive;
    entry.otherProfiles = shareRows(entry.otherProfiles, found.otherProfiles);
    learnProfiles(entry, [...found.sessions, ...found.otherProfiles]);
    entry.savedAt = new Date().toISOString();
    entry.failed = false;
    entry.settled = true;
    this.host.publish();
    this.host.saveCache();
    if (entry.labelsDue) void this.refreshLabels(entry);
    if (Date.now() - entry.profilesAt >= PROFILES_MAX_AGE_MS) void this.refreshProfiles(entry);
  }

  private async readNext(entry: ComputerEntry): Promise<void> {
    const order = this.host.order();
    const profile = this.host.profile();
    entry.confirmed = [];
    try {
      const page = await this.api.list(entry.id, {
        ...(profile === null ? {} : { profile }),
        cursor: entry.nextCursor,
        order: listOrderOn(entry.labelCatalog, order, profile),
      });
      if (!this.host.has(entry)) return;
      if (this.host.order() !== order || this.host.profile() !== profile) return;
      entry.sessions = addRows(entry.sessions, page.sessions);
      entry.ancestors = addRows(entry.ancestors, page.ancestors ?? []);
      redrawConfirmed(entry);
      learnProfiles(entry, page.sessions);
      entry.nextCursor = page.nextCursor;
      entry.moreActive &&= page.nextCursor !== null;
    } catch (error) {
      return this.recover(entry, error);
    }
    this.host.publish();
    this.host.saveCache();
  }

  private async readSessions(
    entry: ComputerEntry,
    rows: readonly SessionSummary[],
    withLabels: boolean
  ): Promise<void> {
    let updated: SessionSummary[];
    entry.confirmed = [];
    try {
      updated = await Promise.all(rows.map(row => this.readSession(entry, row, withLabels)));
    } catch (error) {
      return this.recover(entry, error);
    }
    if (!this.host.has(entry)) return;
    const former = entry.sessions;
    if (!replaceRows(entry, updated)) return this.read(entry);
    redrawConfirmed(entry);
    this.host.publish();
    if (entry.sessions !== former) this.host.saveCache();
  }

  /** A session read has no labels, so another read gives them. Without it, the row keeps its own. */
  private async readSession(
    entry: ComputerEntry,
    row: SessionSummary,
    withLabels: boolean
  ): Promise<SessionSummary> {
    const ref = { computerId: entry.id, workspaceId: row.workspace_id, sessionId: row.id };
    const [session, labels] = await Promise.all([
      this.api.get(ref),
      withLabels ? this.api.labels(ref).catch(() => null) : null,
    ]);
    return labels
      ? updatedRow(row, session, labelsOf(entry, row, labels.label_ids))
      : updatedRow(row, session);
  }

  /**
   * After a failed read of a part. The session is gone, the place in the list is too old, or the
   * computer does not answer. A complete read finds out.
   */
  private async recover(entry: ComputerEntry, error: unknown): Promise<void> {
    if (!this.host.has(entry)) return;
    if (isSuspended(error)) entry.pending.whole = true;
    else await this.read(entry);
  }

  /** A failed read keeps the old catalog. The next complete read asks for it again. */
  private async readLabels(entry: ComputerEntry): Promise<void> {
    entry.labelReads += 1;
    entry.labelsDue = false;
    const read = entry.labelReads;
    const catalog = await this.api.labelCatalog(entry.id).catch(() => null);
    if (!catalog) entry.labelsDue = true;
    // A later read has a newer catalog, also when this one answers last.
    else if (entry.labelReads === read) {
      entry.labelCatalog = shareEqual(entry.labelCatalog, catalog);
    }
  }

  /** The rows do not wait for this read. A failed one keeps the names, and the next one is later. */
  private async refreshProfiles(entry: ComputerEntry): Promise<void> {
    entry.profilesAt = Date.now();
    entry.profileReads += 1;
    const read = entry.profileReads;
    const known = new Set(entry.profiles);
    const found = await readProfiles(this.api, entry.id).catch(() => null);
    // A later read has newer names, also when this one answers last.
    if (!found || !this.host.has(entry) || entry.profileReads !== read) return;
    const profile = this.host.profile();
    const hadOthers = hasOtherProfiles(entry, profile);
    const { profiles: former, moreProfiles: hadMore } = entry;
    // This answer can be older than a name that came with the rows during the read.
    const kept = found.more ? former : former.filter(name => !known.has(name));
    entry.profiles = shareEqual(former, profileNames([], [...found.names, ...kept]));
    entry.moreProfiles = found.more;
    if (entry.profiles === former && found.more === hadMore) return;
    this.host.publish();
    this.host.saveCache();
    // The activity of the other profiles was not in the last read.
    if (profile !== null && !hadOthers && hasOtherProfiles(entry, profile)) void this.load(entry);
  }

  /** The rows do not wait for this read. */
  private async refreshLabels(entry: ComputerEntry): Promise<void> {
    const former = entry.labelCatalog;
    const before = listOrderOn(former, this.host.order(), this.host.profile());
    await this.readLabels(entry);
    // An equal catalog changes no row, so the list does not draw again.
    if (!this.host.has(entry) || entry.labelCatalog === former) return;
    this.host.publish();
    this.host.saveCache();
    // The group that sorts the pages came, left, or has another ID.
    const after = listOrderOn(entry.labelCatalog, this.host.order(), this.host.profile());
    if (JSON.stringify(after) !== JSON.stringify(before)) void this.load(entry);
  }
}
