import type { components } from "@compozy/client";
import {
  OFFLINE_COMPUTER_STATUS,
  PERMISSION_INTERACTION_KIND,
  derivePendingPermissions,
  interactionBlocksAgent,
  isPermissionOfInteraction,
  needsYouItemKey,
  pendingInteractions,
  type InteractionAnswerResult,
  type PendingInteraction,
  type NeedsYouSession,
  type PermissionRequest,
} from "@compozy/client-core";

import { heldInteraction, type HeldAction } from "@/data/held-actions";
import type { AccountApi } from "@/data/account";
import { ComputerApiError, isSuspended, toComputerApiError } from "@/data/api-error";
import { jsonPost, sessionPath, type ComputerCalls } from "@/data/computer-calls";
import type { ComputersApi } from "@/data/data-source";
import {
  CONNECTING_COMPUTER_STATUS,
  type NeedsYouApi,
  type NeedsYouComputer,
  type RequestRecord,
  type RequestTarget,
} from "@/data/needs-you";
import { ALL_PROJECTS_ID } from "@/data/session-summary";
import type { SessionRef, SessionsApi, SessionSummary, StreamHandle } from "@/data/sessions";
import type { ComputerSnapshot } from "@/data/types";
import { deriveComputerStatus } from "@/features/computers/computer-status";
import { computerListAccess } from "@/features/sessions/list/session-list-model";
import { pacedRuns } from "@/lib/paced-runs";

type Schemas = components["schemas"];

/** While a change stream is down, this read keeps US-017.EC-1: a change shows within 5 seconds. */
export const WATCH_FALLBACK_MS = 4_000;
/** One turn can change a session many times in a second. One report covers them. */
const CHANGE_DELAY_MS = 300;
/**
 * The least time between two reports. A computer with agents at work reports changes all the time,
 * and each report reads the requests of that computer. So the phone starts the read for a change
 * within this time. The read itself is not in it, and a slow network can pass the 5 seconds.
 */
export const REPORT_GAP_MS = 2_000;
/** The wait before a second read of a transcript that did not have the request. It doubles. */
const DETAILS_RETRY_MS = 1_000;
const DETAILS_RETRY_MAX_MS = 30_000;
/** The age at which a load reads the computers of the account again. */
const COMPUTERS_MAX_AGE_MS = 8_000;
/**
 * The age at which a load reads a computer that reported no change. It is below the poll of the
 * queue, so each poll covers a change that the stream missed.
 */
const ANSWER_MAX_AGE_MS = 20_000;
const SESSION_LIMIT = 100;
const ONLINE_COMPUTER_STATUS = "online";
/** After this time, a computer that does not answer stops holding back the others. */
const READ_LIMIT_MS = 10_000;

export interface ComputerNeedsYouDeps {
  held?: NeedsYouApi["held"];
  canAnswerSet?(computerId: string): boolean;
  computers: Pick<ComputersApi, "list" | "onChange">;
  sessions: Pick<SessionsApi, "list" | "watchList" | "get" | "transcript">;
  calls: ComputerCalls;
  account: Pick<AccountApi, "devices">;
}

/** What a computer answered last. Its next read is due at `dueAt`, or after a change. */
interface Answer {
  entry: NeedsYouComputer;
  dueAt: number;
}

/** What `watch` holds. It ends with the last watcher, so an account never sees older computers. */
interface Watch {
  snapshots: ComputerSnapshot[];
  readAt: number;
  streams: Map<string, StreamHandle>;
  answers: Map<string, Answer>;
  /** Computers that changed after their last read began. */
  changed: Set<string>;
}

/** Rejects when the read takes too long. */
async function withinLimit<T>(read: Promise<T>): Promise<T> {
  let timer: ReturnType<typeof setTimeout> | undefined;
  const limit = new Promise<never>((_resolve, reject) => {
    timer = setTimeout(() => reject(new ComputerApiError({ status: 0 })), READ_LIMIT_MS);
  });
  try {
    return await Promise.race([read, limit]);
  } finally {
    clearTimeout(timer);
  }
}

/** The pending requests of the account's computers, over the session calls (US-017 to US-019). */
export function createComputerNeedsYouApi(deps: ComputerNeedsYouDeps): NeedsYouApi {
  const { computers, sessions, calls } = deps;
  const watchers = new Set<() => void>();
  /** A request never changes, so its transcript is read once. */
  const permissions = new Map<string, PermissionRequest>();
  /** Requests that the newest transcript page did not have. The timer runs until their next read. */
  const missing = new Map<string, { wait: number; timer: ReturnType<typeof setTimeout> | null }>();
  let active: Watch | null = null;
  let endWatch: () => void = () => undefined;

  async function readComputers(): Promise<ComputerSnapshot[]> {
    const watch = active;
    if (watch && Date.now() - watch.readAt < COMPUTERS_MAX_AGE_MS) return watch.snapshots;
    const snapshots = await computers.list().catch(cause => {
      throw toComputerApiError(cause);
    });
    if (watch && watch === active) {
      watch.snapshots = snapshots;
      watch.readAt = Date.now();
      syncStreams(watch);
    }
    return snapshots;
  }

  /** The exact command or file change. Null when the newest transcript page does not have it. */
  async function permissionOf(
    ref: SessionRef,
    interaction: PendingInteraction
  ): Promise<PermissionRequest | null> {
    if (interaction.kind !== PERMISSION_INTERACTION_KIND) return null;
    const key = needsYouItemKey(ref.computerId, interaction);
    const known = permissions.get(key);
    if (known) return known;
    try {
      const { entries } = await withinLimit(sessions.transcript(ref));
      const request = derivePendingPermissions(
        entries.map(({ message }) => ({ content: message.parts }))
      ).find(candidate => isPermissionOfInteraction(candidate, interaction));
      if (request) permissions.set(key, request);
      return request ?? null;
    } catch (cause) {
      if (isSuspended(cause)) throw cause;
      // The card says that the details are not available. The next load reads them again.
      return null;
    }
  }

  /**
   * `permissionOf` for the list. A transcript page is large, so a request without details waits for
   * its next read, and the watch reports a change when that read is due. `readNow` does not wait.
   */
  async function listedPermission(
    ref: SessionRef,
    interaction: PendingInteraction,
    readNow: boolean
  ) {
    const key = needsYouItemKey(ref.computerId, interaction);
    if (!readNow && missing.get(key)?.timer) return permissions.get(key) ?? null;
    const watch = active;
    const request = await permissionOf(ref, interaction);
    if (request || interaction.kind !== PERMISSION_INTERACTION_KIND) return request;
    const last = missing.get(key);
    // Without a watch nothing reads the list again and again. Another read can also be first.
    if (!watch || watch !== active || last?.timer) return null;
    const wait = last ? Math.min(last.wait * 2, DETAILS_RETRY_MAX_MS) : DETAILS_RETRY_MS;
    const timer = setTimeout(() => {
      missing.set(key, { wait, timer: null });
      reportChange(watch, ref.computerId);
    }, wait);
    missing.set(key, { wait, timer });
    return null;
  }

  async function waitingSessions(computerId: string): Promise<SessionSummary[]> {
    const rows = new Map<string, SessionSummary>();
    let cursor: string | null = null;
    do {
      const page = await sessions.list(computerId, { cursor, limit: SESSION_LIMIT, waiting: true });
      for (const session of page.sessions) rows.set(session.id, session);
      cursor = page.nextCursor;
    } while (cursor);
    return [...rows.values()];
  }

  async function readComputer(
    { id, name }: ComputerSnapshot["computer"],
    readMissing: boolean
  ): Promise<NeedsYouComputer> {
    const [rows, actions] = await withinLimit(
      Promise.all([waitingSessions(id), deps.held?.list(id) ?? []])
    );
    const requests = new Map<string, PermissionRequest>();
    const waiting = rows.flatMap(session =>
      // The agent does not wait for the other questions. They show in the session only.
      pendingInteractions(session)
        .filter(interactionBlocksAgent)
        .map(interaction => ({ session, interaction }))
    );
    await Promise.all(
      waiting.map(async ({ session, interaction }) => {
        const ref = {
          computerId: id,
          workspaceId: session.workspace_id,
          sessionId: interaction.session_id,
        };
        const request = await listedPermission(ref, interaction, readMissing);
        if (request) requests.set(needsYouItemKey(id, interaction), request);
      })
    );
    const interactions = waiting.map(({ interaction }) => interaction);
    const held = new Map<string, HeldAction>();
    const sessionsById = new Map<string, NeedsYouSession>(
      rows.map(session => [session.id, session])
    );
    for (const action of actions) {
      const item = heldInteraction(action);
      if (!item) continue;
      held.set(needsYouItemKey(id, item), action);
      interactions.push(item);
      const data = action.approval ?? action.operation;
      if (!sessionsById.has(item.session_id))
        sessionsById.set(item.session_id, {
          id: item.session_id,
          // A computer leaves out the workspace of a session of "All projects".
          workspace_id: data.workspace_id || ALL_PROJECTS_ID,
          agent_name: action.approval?.agent_name,
        });
    }
    return {
      computer: { id, name, status: ONLINE_COMPUTER_STATUS },
      interactions,
      held,
      sessions: sessionsById,
      permissions: requests,
    };
  }

  /**
   * The requests of an online computer. It reads the computer only when its last answer can be old.
   * After a failed read, the last answer stays, so a slow computer never looks like one that is
   * offline or has no request.
   */
  async function requestsOf(
    { computer }: ComputerSnapshot,
    readNow: boolean
  ): Promise<NeedsYouComputer> {
    const { id } = computer;
    const watch = active;
    const last = watch?.answers.get(id);
    // A computer that fails gets its pause, also when it reports changes all the time.
    const changed = watch?.changed.has(id) && !last?.entry.stale;
    if (last && !changed && !readNow && Date.now() < last.dueAt) return last.entry;
    watch?.changed.delete(id);
    const startedAt = Date.now();
    try {
      const entry = await readComputer(computer, readNow);
      watch?.answers.set(id, { entry, dueAt: startedAt + ANSWER_MAX_AGE_MS });
      return entry;
    } catch (cause) {
      if (isSuspended(cause)) {
        watch?.changed.add(id);
        throw cause;
      }
      // The other computers still show their requests.
      const known = last?.entry ?? unread(computer, ONLINE_COMPUTER_STATUS);
      const entry = { ...known, stale: true };
      watch?.answers.set(id, { entry, dueAt: Date.now() + WATCH_FALLBACK_MS });
      return entry;
    }
  }

  function unread({ id, name }: ComputerSnapshot["computer"], status: string): NeedsYouComputer {
    return { computer: { id, name, status }, interactions: [] };
  }

  // Changes

  function syncStreams(watch: Watch) {
    const live = new Set(
      watch.snapshots
        .filter(snapshot => computerListAccess(snapshot) === "live")
        .map(({ computer }) => computer.id)
    );
    for (const [id, stream] of watch.streams) {
      if (live.has(id)) continue;
      watch.streams.delete(id);
      stream.close();
    }
    for (const id of watch.answers.keys()) if (!live.has(id)) watch.answers.delete(id);
    for (const id of live) if (!watch.streams.has(id)) openStream(watch, id);
  }

  function reportChange(watch: Watch, computerId: string) {
    watch.changed.add(computerId);
    reports.request();
  }

  function openStream(watch: Watch, computerId: string) {
    const drop = () => {
      if (watch.streams.get(computerId) !== handle) return;
      watch.streams.delete(computerId);
      handle.close();
    };
    // The new stream does not repeat the changes that came before it.
    watch.changed.add(computerId);
    const handle: StreamHandle = sessions.watchList(computerId, {
      onEvent: ({ activityOnly }) => {
        // The progress of a turn neither opens nor closes a request.
        if (!activityOnly) reportChange(watch, computerId);
      },
      // The stream reports nothing while it is down, so the timer reads and opens a new one.
      onError: error => {
        if (!isSuspended(error)) drop();
      },
      onClose: drop,
    });
    watch.streams.set(computerId, handle);
  }

  const reports = pacedRuns(
    () => {
      for (const watcher of watchers) watcher();
    },
    { delayMs: CHANGE_DELAY_MS, intervalMs: REPORT_GAP_MS }
  );

  function startWatch() {
    const watch: Watch = {
      snapshots: [],
      readAt: Number.NEGATIVE_INFINITY,
      streams: new Map(),
      answers: new Map(),
      changed: new Set(),
    };
    active = watch;
    const stopChanges = computers.onChange(snapshots => {
      watch.snapshots = snapshots;
      watch.readAt = Date.now();
      syncStreams(watch);
      reports.request();
    });
    const timer = setInterval(() => {
      const before = watch.streams.size;
      syncStreams(watch);
      const retry = [...watch.answers.values()].some(
        ({ entry, dueAt }) => entry.stale && dueAt <= Date.now()
      );
      for (const [id, answer] of watch.answers) {
        if (answer.entry.held?.size && !answer.entry.stale) reportChange(watch, id);
      }
      if (retry || watch.streams.size !== before) reports.request();
    }, WATCH_FALLBACK_MS);
    endWatch = () => {
      active = null;
      stopChanges();
      clearInterval(timer);
      reports.cancel();
      for (const { timer: retry } of missing.values()) if (retry) clearTimeout(retry);
      for (const stream of watch.streams.values()) stream.close();
      watch.streams.clear();
      permissions.clear();
      missing.clear();
    };
  }

  const send = (target: RequestTarget, path: string, body: unknown) =>
    calls
      .read<InteractionAnswerResult>(
        target.computerId,
        `${sessionPath(target)}${path}`,
        jsonPost(body)
      )
      // The caller reads the list next, often before the stream reports the answer.
      .finally(() => active?.changed.add(target.computerId));

  /** Empty when the list has no such computer. The view then says "your computer". */
  async function computerName(computerId: string): Promise<string> {
    const snapshots = await readComputers().catch(() => []);
    const found = snapshots.find(({ computer }) => computer.id === computerId);
    return found?.computer.name ?? "";
  }

  return {
    held: deps.held,
    canAnswerSet: deps.canAnswerSet,
    async list({ readMissing = false } = {}) {
      const snapshots = await readComputers();
      const read = await Promise.all(
        snapshots.map(snapshot => {
          const access = computerListAccess(snapshot);
          if (access === "live") return requestsOf(snapshot, readMissing);
          // A computer that refuses this phone is not offline, and the Computers tab says why.
          if (access === "none") return null;
          const connecting = deriveComputerStatus(snapshot) === CONNECTING_COMPUTER_STATUS;
          return unread(
            snapshot.computer,
            connecting ? CONNECTING_COMPUTER_STATUS : OFFLINE_COMPUTER_STATUS
          );
        })
      );
      return read.filter(entry => entry !== null);
    },

    watch(onChange) {
      watchers.add(onChange);
      if (watchers.size === 1) startWatch();
      return () => {
        if (watchers.delete(onChange) && watchers.size === 0) endWatch();
      };
    },

    approve: (target, body) => send(target, "/approve", body),
    answer: (target, body) =>
      send(target, `/clarifications/${encodeURIComponent(target.requestId)}/answer`, body),

    async read(target): Promise<RequestRecord> {
      if (deps.held && /^(apr|op)_/.test(target.requestId)) {
        const [held, name] = await Promise.all([
          deps.held.read(target),
          computerName(target.computerId),
        ]);
        const interaction = heldInteraction(held);
        if (!interaction) throw new ComputerApiError({ status: 404 });
        return {
          held,
          interaction,
          computerName: name,
          read: {
            kind: interaction.kind,
            status: held.approval?.approval_status ?? held.operation?.state ?? "pending",
            resolved_by: held.approval?.decided_by,
            resolved_at: held.approval?.resolved_at,
          },
          session: {
            id: target.sessionId,
            workspace_id: (held.approval ?? held.operation).workspace_id || target.workspaceId,
            agent_name: held.approval?.agent_name,
          },
          permission: null,
        };
      }
      const path = `${sessionPath(target)}/interactions/${encodeURIComponent(target.requestId)}`;
      const [read, session, name] = await Promise.all([
        calls.read<Schemas["SessionInteractionOutcomeResponse"]>(target.computerId, path),
        // The request matters more than the title of its session.
        sessions.get(target).catch(() => null),
        computerName(target.computerId),
      ]);
      const interaction = read.request ?? null;
      const permission = interaction && (await permissionOf(target, interaction));
      return { read, computerName: name, session, interaction, permission };
    },

    async deviceNames() {
      const devices = await deps.account.devices();
      return new Map(devices.map(device => [device.id, device.name]));
    },
  };
}
