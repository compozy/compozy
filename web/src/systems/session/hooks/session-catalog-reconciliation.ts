import type { Query, QueryClient, QueryKey } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { documentInUse } from "@/lib/document-in-use";
import { notificationKeys } from "@/systems/notifications";

import {
  catalogReadAffected,
  isStreamCoveredInteractionRead,
  type CatalogChange,
} from "../lib/session-catalog-change-scope";
import {
  hasCatalogChanges,
  isWholeCatalogKey,
  recordCatalogChanges,
} from "../lib/session-catalog-changes";
import { sessionFromCatalogPages } from "../lib/session-catalog-options";
import { sessionKeys } from "../lib/query-keys";
import {
  invalidateIdleLayoutReads,
  invalidateSessionReads,
} from "../lib/session-query-invalidation";
import { queryKeyHasScope } from "../lib/session-query-policy";
import { createSessionSearchReconciler } from "../lib/session-search-removal";
import { isLiveSessionState } from "../lib/session-stream-liveness";
import type { SessionCatalogEventPayload, SessionPayload } from "../types";
import { createSessionRowReconciler } from "./session-row-reconciliation";
import { resetSessionRootReads } from "./session-root-change";

function resolvedSessionState(
  queryClient: QueryClient,
  payload: SessionCatalogEventPayload
): SessionPayload["state"] | undefined {
  const detailKey = sessionKeys.detail(payload.workspace_id, payload.session_id);
  const detailState = queryClient.getQueryData<SessionPayload>(detailKey)?.state;
  if (detailState !== undefined) return detailState;
  const byIdRoot = sessionKeys.byIdRoot(payload.session_id);
  for (const query of queryClient.getQueryCache().findAll({
    queryKey: byIdRoot,
    predicate: candidate => candidate.queryKey.length === byIdRoot.length + 1,
  })) {
    const data = query.state.data as SessionPayload | undefined;
    if (data?.state !== undefined) return data.state;
  }
  return undefined;
}

/**
 * Re-reads the session detail, then wakes a stopped session's mounted transcript.
 *
 * A catalog upsert is the only signal for a transcript entry appended after the
 * session stopped (the post-stop discard marker): the transcript stream has already
 * ended on the terminal frame and a stopped session never polls. The decision is
 * taken from the authoritative detail read, never from the cached state — the wake
 * can arrive while the cache still says active/stopping although the daemon has
 * already stopped — so the transcript is re-read only after the detail and by-id
 * invalidations settle as non-live. Live sessions keep the live tail as the transcript's
 * sole owner, and an unknown state is left to the live tail's own detail read.
 */
async function refreshSessionDetail(
  queryClient: QueryClient,
  payload: SessionCatalogEventPayload,
  isOpen: () => boolean
): Promise<void> {
  const detailKey = sessionKeys.detail(payload.workspace_id, payload.session_id);
  await invalidateSessionReads(
    queryClient,
    [sessionKeys.byIdRoot(payload.session_id)],
    [detailKey]
  );
  if (!isOpen() || payload.kind !== "upserted") return;
  const state = resolvedSessionState(queryClient, payload);
  if (state === undefined || isLiveSessionState(state)) return;
  const transcriptKey = sessionKeys.transcript(payload.workspace_id, payload.session_id);
  const isTranscript = ({ queryKey }: Query) =>
    queryKey.length === transcriptKey.length && queryKeyHasScope(queryKey, transcriptKey);
  await olderPagesSettled(queryClient, isTranscript);
  if (!isOpen()) return;
  await queryClient.invalidateQueries({ predicate: isTranscript });
}

/**
 * Waits for the older pages that a reader loads now. A reread cancels such a load, and the jump of
 * Find that waits for the page then stops at the end of the conversation.
 */
async function olderPagesSettled(
  queryClient: QueryClient,
  isTranscript: (query: Query) => boolean
): Promise<void> {
  for (;;) {
    const loads = queryClient
      .getQueryCache()
      .findAll({
        fetchStatus: "fetching",
        predicate: query => isTranscript(query) && query.state.fetchMeta?.fetchMore !== undefined,
      })
      .flatMap(query => (query.promise ? [query.promise] : []));
    if (loads.length === 0) return;
    await Promise.allSettled(loads);
  }
}

/** Let a session read finish, then reconcile any wake that arrived during it. */
export function createSessionReadReconciler(queryClient: QueryClient) {
  const pending = new Map<string, SessionCatalogEventPayload | undefined>();
  const running = new Set<string>();
  const searches = createSessionSearchReconciler(queryClient);
  let closed = false;
  const flush = async (sessionId: string) => {
    try {
      while (!closed && pending.has(sessionId)) {
        const payload = pending.get(sessionId);
        pending.delete(sessionId);
        const detailKey = payload ? sessionKeys.detail(payload.workspace_id, sessionId) : undefined;
        const families: QueryKey[] = [sessionKeys.byIdRoot(sessionId)];
        if (payload) {
          families.push(
            sessionKeys.processes(payload.workspace_id, sessionId),
            sessionKeys.linkedWork(payload.workspace_id, sessionId)
          );
        }
        // A read already in progress can predate this wake. Joining it is safe
        // only if one trailing read observes the change after that read settles.
        const reads = queryClient
          .getQueryCache()
          .findAll({
            fetchStatus: "fetching",
            predicate: ({ queryKey }) =>
              families.some(key => queryKeyHasScope(queryKey, key)) ||
              (detailKey !== undefined &&
                queryKey.length === detailKey.length &&
                queryKeyHasScope(queryKey, detailKey)),
          })
          .flatMap(query => (query.promise ? [query.promise] : []));
        if (reads.length > 0) {
          pending.set(sessionId, payload);
          await Promise.allSettled(reads);
          continue;
        }
        // Let a stopped session refresh its transcript as soon as its detail and by-id
        // reads settle, without waiting on slower process or linked-work scans.
        const sideFamilies: QueryKey[] = payload
          ? [
              sessionKeys.processes(payload.workspace_id, sessionId),
              sessionKeys.linkedWork(payload.workspace_id, sessionId),
            ]
          : [sessionKeys.byIdRoot(sessionId)];
        await Promise.all([
          ...(payload ? [refreshSessionDetail(queryClient, payload, () => !closed)] : []),
          invalidateSessionReads(queryClient, sideFamilies, [], { cancelRefetch: false }),
        ]);
      }
    } finally {
      running.delete(sessionId);
    }
  };
  const wake = (sessionId: string, payload?: SessionCatalogEventPayload) => {
    if (closed) return;
    // Location reads are independent of detail/transcript reconciliation.
    if (payload?.execution_location_changed === true) {
      void resetSessionRootReads(queryClient, payload.workspace_id, sessionId, () => !closed);
    }
    if (payload?.kind === "deleted") searches.wake(sessionId, "deleted");
    else if (payload?.kind === "upserted") searches.wake(sessionId, "changed");
    // Upserts carry a transcript obligation that later layout/attention wakes cannot erase.
    const queued = pending.get(sessionId);
    if (queued?.kind !== "upserted" && (payload || !pending.has(sessionId))) {
      pending.set(sessionId, payload);
    }
    if (running.has(sessionId)) return;
    running.add(sessionId);
    void flush(sessionId);
  };
  return {
    wakeLayout(payload: SessionCatalogEventPayload) {
      if (closed) return;
      for (const id of invalidateIdleLayoutReads(queryClient, payload, running)) {
        wake(id, { ...payload, session_id: id });
      }
    },
    wake,
    reconnect: searches.reconnect,
    close() {
      closed = true;
      pending.clear();
      searches.close();
    },
  };
}

function hasRecentCatalogError(query: Query): boolean {
  return query.state.status === "error" && Date.now() - query.state.errorUpdatedAt < 30_000;
}

// One wake window per stream, independent of the number of lifecycle/attention frames.
// An in-flight read is allowed to finish; cancelling it on every frame amplified
// one background transition into repeated full-catalog walks.
// A linked computer has its own reconciler, which reaches only the queries of that computer.
export function createCatalogReconciler(
  queryClient: QueryClient,
  {
    computerId = LOCAL_COMPUTER_ID,
    windowMs = 5_000,
  }: { computerId?: ComputerId; windowMs?: number } = {}
) {
  const remote = isRemoteComputerId(computerId);
  const keys = sessionKeys.forComputer(computerId);
  const workspaces = new Set<string>();
  const pending = new Set<string>();
  const changes = new Map<string, CatalogChange | undefined>();
  // Each session that changed. `changes` keeps only one change of each kind.
  const named = new Map<string, CatalogChange>();
  // A manual rename can refresh an already visible row before the next full reconciliation.
  const renamedPages = new Map<Query, Promise<unknown> | undefined>();
  let renameTimer: ReturnType<typeof setTimeout> | undefined;
  let nextRenameRead = 0;
  let everyWorkspace = false;
  let lastRead = -Infinity;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let recheckTimer: ReturnType<typeof setTimeout> | undefined;
  // A blur says only that the focus left this window. It can be in a page that the window embeds.
  let focused = true;
  // The poll that a remote wake replaces also runs in a window that is on screen without focus.
  const visible = () =>
    typeof document === "undefined" ||
    (document.visibilityState !== "hidden" && (remote || focused || documentInUse()));
  // The focus can also come back directly to an embedded page, and this window then gets no event.
  // While a wake waits in a window that is on screen, look again.
  const recheck = () => {
    if (recheckTimer !== undefined || document.visibilityState === "hidden") return;
    recheckTimer = setTimeout(() => {
      recheckTimer = undefined;
      onVisibility();
    }, 5_000);
  };
  const scheduleRenames = () => {
    if (renamedPages.size === 0 || renameTimer !== undefined || !visible()) return;
    // The first read runs on the next tick. Only a burst waits for the rest of the 25 ms window.
    const delay = Math.max(0, Math.ceil(nextRenameRead - performance.now()));
    renameTimer = setTimeout(() => {
      renameTimer = undefined;
      if (!visible()) return;
      const ready = new Set<Query>();
      for (const [query, waiting] of renamedPages) {
        const active = query.isActive();
        const read = query.promise;
        if (active && query.state.fetchStatus === "fetching" && read) {
          if (waiting !== read) {
            renamedPages.set(query, read);
            void read.then(scheduleRenames, scheduleRenames);
          }
          continue;
        }
        renamedPages.delete(query);
        if (active && !hasRecentCatalogError(query)) ready.add(query);
      }
      if (ready.size === 0) return;
      nextRenameRead = performance.now() + 25;
      // Scan the cache once. A replacement under the same key did not receive this wake.
      void queryClient.refetchQueries(
        { predicate: query => ready.has(query) && query.isActive() },
        { cancelRefetch: false }
      );
    }, delay);
  };
  const note = (change: CatalogChange) => {
    named.set(
      JSON.stringify([change.workspace_id, change.profile_name, change.session_id]),
      change
    );
  };
  /** Tells each whole catalog which sessions its next read must have. */
  const recordChanges = (affected: readonly (CatalogChange | undefined)[]) => {
    const everything = affected.filter(change => !change?.session_id);
    const sessions = [...named.values()];
    named.clear();
    const reads = queryClient.getQueryCache().findAll({
      queryKey: keys.lists(),
      predicate: ({ queryKey }) => isWholeCatalogKey(queryKey),
    });
    for (const query of reads) {
      const reaches = (change: CatalogChange | undefined) =>
        catalogReadAffected(query.queryKey, change, keys);
      const sessionIds = new Set<string>();
      for (const change of sessions) {
        if (change.session_id && reaches(change)) sessionIds.add(change.session_id);
      }
      const whole = everything.some(reaches);
      if (whole || sessionIds.size > 0) recordCatalogChanges(query, { whole, sessionIds });
    }
  };
  const flush = () => {
    timer = undefined;
    if (workspaces.size === 0 && pending.size === 0) return;
    if (!visible()) return recheck();
    lastRead = Date.now();
    const affected = [...changes.values()];
    changes.clear();
    recordChanges(affected);
    const matches = (query: { queryKey: QueryKey }) =>
      affected.some(change => catalogReadAffected(query.queryKey, change, keys));
    const hashes = new Set(pending);
    pending.clear();
    const prefixes = [
      ...Array.from(workspaces, workspace => keys.workspaceLists(workspace)),
      // These families have no remote read, and a remote change does not reach the local ones.
      ...(workspaces.size > 0 && !remote
        ? [
            sessionKeys.attentionSummary(),
            notificationKeys.attentionRoot(),
            sessionKeys.processesLeftRunning(),
          ]
        : []),
    ];
    const wokenWorkspaces = new Set(workspaces);
    const wokeEveryWorkspace = everyWorkspace;
    everyWorkspace = false;
    workspaces.clear();
    const coveredInteraction = ({ queryKey }: { queryKey: QueryKey }) =>
      wokenWorkspaces.size > 0 &&
      isStreamCoveredInteractionRead(queryKey, keys, wokenWorkspaces, wokeEveryWorkspace);
    // Only pending reads can overlap this wake. Their hashes already identify them.
    for (const hash of hashes) {
      const query = queryClient.getQueryCache().get(hash);
      if (!query) continue;
      if (
        coveredInteraction(query) ||
        (prefixes.some(key => queryKeyHasScope(query.queryKey, key)) && matches(query))
      )
        hashes.delete(hash);
    }
    // A retry retains only blocked identities. Healthy siblings require a new wake.
    const predicate = (query: Query) => {
      const blocked =
        query.getObserversCount() > 0 &&
        (query.state.fetchStatus === "fetching" || hasRecentCatalogError(query));
      if (!blocked) renamedPages.delete(query);
      // A failed remote read keeps its own poll, so only a read in flight needs a trailing one.
      else if (!remote || query.state.fetchStatus === "fetching") pending.add(query.queryHash);
      return !blocked;
    };
    for (const queryKey of prefixes) {
      void queryClient.invalidateQueries(
        { queryKey, predicate: query => matches(query) && predicate(query) },
        { cancelRefetch: false }
      );
    }
    // A covered interaction read has only a safety cadence while the stream is live, so one in flight
    // (it may predate this change) or recently failed is retained for a trailing read.
    void queryClient.invalidateQueries(
      { predicate: query => coveredInteraction(query) && predicate(query) },
      { cancelRefetch: false }
    );
    if (hashes.size > 0) {
      void queryClient.invalidateQueries(
        { predicate: query => hashes.has(query.queryHash) && predicate(query) },
        { cancelRefetch: false }
      );
    }
    schedule();
  };
  const schedule = (renameOnly = false) => {
    if (workspaces.size === 0 && pending.size === 0) return;
    if (!visible()) return recheck();
    const delay = Math.max(0, windowMs - (Date.now() - lastRead));
    if (delay === 0 && !renameOnly) {
      if (timer !== undefined) clearTimeout(timer);
      flush();
    } else if (timer === undefined) {
      // After an idle period, a rename still gives visible pages the first read.
      timer = setTimeout(flush, delay || windowMs);
    }
  };
  const rows = createSessionRowReconciler(queryClient, visible, event =>
    wake(event.workspace_id, event)
  );
  const onVisibility = () => {
    rows.schedule();
    schedule();
    scheduleRenames();
  };
  const onFocus = () => {
    focused = true;
    onVisibility();
  };
  const onBlur = () => {
    focused = false;
  };
  if (typeof window !== "undefined") {
    window.addEventListener("focus", onFocus);
    window.addEventListener("blur", onBlur);
  }
  if (typeof document !== "undefined") document.addEventListener("visibilitychange", onVisibility);
  // A read of a linked computer sends one request and can leave changes. They wait for the next
  // window, so this computer never gets a second read in the same one.
  const stopUnread = !remote
    ? undefined
    : queryClient.getQueryCache().subscribe(event => {
        if (event.type !== "updated" || event.action.type !== "success") return;
        const { query } = event;
        if (!queryKeyHasScope(query.queryKey, keys.lists()) || !hasCatalogChanges(query)) return;
        pending.add(query.queryHash);
        timer ??= setTimeout(flush, Math.max(0, windowMs - (Date.now() - lastRead)));
      });
  function wake(workspace?: string, change?: CatalogChange) {
    if (workspace === undefined && !change) rows.reset();
    else if (workspace !== undefined) rows.fullRead(workspace, change?.profile_name);
    if (change?.session_id) note(change);
    changes.set(JSON.stringify([workspace, change?.profile_name, change?.kind]), change);
    workspaces.add("");
    if (workspace !== undefined) workspaces.add(workspace || "@user");
    else {
      everyWorkspace = true;
      for (const query of queryClient.getQueryCache().findAll({ queryKey: keys.lists() })) {
        const workspaceSegment = query.queryKey[keys.lists().length];
        if (typeof workspaceSegment === "string") workspaces.add(workspaceSegment);
      }
    }
    // A remote window is short, so a rename there needs no earlier read.
    const renamedId =
      !remote && change?.kind === "upserted" && change.name_changed === true
        ? change.session_id
        : undefined;
    if (renamedId) {
      for (const query of queryClient.getQueryCache().findAll({
        queryKey: keys.lists(),
        type: "active",
        predicate: query =>
          !renamedPages.has(query) &&
          catalogReadAffected(query.queryKey, change, keys) &&
          !!sessionFromCatalogPages(query.state.data, renamedId),
      })) {
        recordCatalogChanges(query, { whole: false, sessionIds: new Set([renamedId]) });
        renamedPages.set(query, undefined);
      }
    }
    schedule(!!renamedId);
    scheduleRenames();
  }
  return {
    /** Keeps a change for the next wake, when its own wake can come later and joined. */
    note,
    wake,
    progress(event: SessionCatalogEventPayload) {
      const handled = rows.progress(event);
      // A whole catalog then reads only this session when the order refresh comes.
      if (handled) note(event);
      if (handled && !visible()) recheck();
      return handled;
    },
    close() {
      stopUnread?.();
      rows.close();
      if (typeof window !== "undefined") {
        window.removeEventListener("focus", onFocus);
        window.removeEventListener("blur", onBlur);
      }
      if (timer !== undefined) clearTimeout(timer);
      if (renameTimer !== undefined) clearTimeout(renameTimer);
      if (recheckTimer !== undefined) clearTimeout(recheckTimer);
      renamedPages.clear();
      if (typeof document !== "undefined")
        document.removeEventListener("visibilitychange", onVisibility);
    },
  };
}
