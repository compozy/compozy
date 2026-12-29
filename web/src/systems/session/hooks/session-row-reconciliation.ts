import type { Query, QueryClient } from "@tanstack/react-query";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { runtimeIdentityOptions } from "@/systems/status";

import { fetchSessionRows } from "../adapters/session-catalog-api";
import { sessionKeys } from "../lib/query-keys";
import { sessionFromCatalogPages } from "../lib/session-catalog-options";
import { updateCatalogRows } from "../lib/session-catalog-sharing";
import type { SessionCatalogEventPayload, SessionListFilters, SessionPayload } from "../types";

const MAX_ROW_IDS = 100;
const ROW_INTERVAL_MS = 1_000;
const ORDER_INTERVAL_MS = 30_000;

type Progress = SessionCatalogEventPayload;
interface Target {
  query: Query;
  read: Promise<unknown> | undefined;
  health: boolean;
  rows: Map<string, SessionPayload>;
}

function rowScope(query: Query): SessionListFilters | undefined {
  const family = sessionKeys.lists().length + 1;
  const kind = query.queryKey[family];
  if (kind === "board" || kind === "page") return query.queryKey[family + 1] as SessionListFilters;
  if (typeof kind === "object" && kind) return kind as SessionListFilters;
  return undefined;
}

function sameOwner(row: SessionPayload, event: Progress) {
  return (
    !isRemoteComputerId(row.computerId) &&
    (row.workspace_id || "@user") === (event.workspace_id || "@user") &&
    (!event.profile_id || row.profile_id === event.profile_id) &&
    (!event.profile_name || row.profile_name === event.profile_name)
  );
}

function progressScope(event: Progress) {
  return JSON.stringify([event.profile_name, event.workspace_id]);
}

function visibleTargets(queries: Query[], events: Progress[]) {
  const deferred = new Map<string, Progress>();
  const targets: Target[] = [];
  const ids = new Set<string>();
  let health = false;
  for (const query of queries) {
    const scope = rowScope(query);
    if (!scope || query.state.status !== "success") continue;
    const rows = new Map<string, SessionPayload>();
    for (const event of events) {
      const row = sessionFromCatalogPages(query.state.data, event.session_id);
      if (!row || !sameOwner(row, event)) continue;
      if (query.state.fetchStatus !== "idle") {
        deferred.set(row.id, event);
        continue;
      }
      rows.set(row.id, row);
      ids.add(row.id);
    }
    if (!rows.size) continue;
    health ||= !!scope.include_health;
    targets.push({ query, read: query.promise, health: !!scope.include_health, rows });
  }
  for (const id of ids) deferred.delete(id);
  return { ids: Array.from(ids), health, targets, deferred };
}

// A query can be removed, replaced or fetched again while its row request is in flight.
function stillVisible(client: QueryClient, target: Target) {
  const { query } = target;
  return (
    client.getQueryCache().get(query.queryHash) === query &&
    target.rows.size > 0 &&
    query.isActive() &&
    query.state.status === "success" &&
    query.state.fetchStatus === "idle" &&
    query.promise === target.read
  );
}

export function createSessionRowReconciler(
  client: QueryClient,
  visible: () => boolean,
  refresh: (event: Progress) => void
) {
  const pending = new Map<string, Progress>();
  const busy = new Set<string>();
  const orderScopes = new Map<string, Progress>();
  let controller = new AbortController();
  let nextRead = 0;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let orderTimer: ReturnType<typeof setTimeout> | undefined;

  const read = async (queries: Query[], events: Progress[]) => {
    const { ids, health, targets, deferred } = visibleTargets(queries, events);
    // An earlier page read may finish without the progress that arrived during it.
    for (const [id, event] of deferred) pending.set(id, event);
    if (deferred.size) schedule();
    if (!ids.length) return;
    const first = events[0]!;
    const { signal } = controller;
    for (const id of ids) busy.add(id);
    // Leaving a scope invalidates its response even if the same page mounts again.
    const release = client.getQueryCache().subscribe(event => {
      if (event.type !== "observerRemoved" || event.query.isActive()) return;
      for (const target of targets) if (target.query === event.query) target.rows.clear();
    });
    signal.addEventListener("abort", release, { once: true });
    try {
      const response = await fetchSessionRows(
        {
          session_id: ids,
          workspace_id: first.workspace_id || "@user",
          profile: first.profile_name || undefined,
          include_health: health,
          include_capabilities: false,
        },
        signal
      );
      if (signal.aborted) return;
      const fresh = new Map(response.sessions.map(row => [row.id, row]));
      for (const id of response.missing) fresh.delete(id);
      let missing = false;
      for (const target of targets) {
        if (!stillVisible(client, target)) continue;
        const replacements = new Map<string, SessionPayload>();
        for (const [id, previous] of target.rows) {
          if (sessionFromCatalogPages(target.query.state.data, id) !== previous) continue;
          const next = fresh.get(id);
          if (
            !next ||
            next.profile_id !== previous.profile_id ||
            (next.workspace_id ?? "") !== (previous.workspace_id ?? "")
          ) {
            missing = true;
            continue;
          }
          replacements.set(id, next);
        }
        if (replacements.size) {
          client.setQueryData(target.query.queryKey, (data: unknown) =>
            updateCatalogRows(data, replacements, target.health)
          );
        }
      }
      if (missing) refresh(first);
    } catch {
      if (!signal.aborted && targets.some(target => stillVisible(client, target))) refresh(first);
    } finally {
      signal.removeEventListener("abort", release);
      release();
      if (!signal.aborted) {
        for (const id of ids) busy.delete(id);
        schedule();
      }
    }
  };

  function flush() {
    timer = undefined;
    if (!visible() || controller.signal.aborted) return;
    const groups = new Map<string, Progress[]>();
    for (const [id, event] of pending) {
      if (busy.has(id)) continue;
      pending.delete(id);
      const key = progressScope(event);
      const group = groups.get(key) ?? [];
      group.push(event);
      groups.set(key, group);
    }
    if (!groups.size) return;
    nextRead = Date.now() + ROW_INTERVAL_MS;
    const queries = client
      .getQueryCache()
      .findAll({ queryKey: sessionKeys.lists(), type: "active" });
    for (const events of groups.values()) {
      for (let i = 0; i < events.length; i += MAX_ROW_IDS) {
        void read(queries, events.slice(i, i + MAX_ROW_IDS));
      }
    }
  }

  function schedule() {
    if (controller.signal.aborted || !pending.size || timer !== undefined || !visible()) return;
    timer = setTimeout(flush, Math.max(0, nextRead - Date.now()));
  }

  function reset() {
    controller.abort();
    controller = new AbortController();
    orderScopes.clear();
    busy.clear();
    pending.clear();
    if (timer !== undefined) clearTimeout(timer);
    if (orderTimer !== undefined) clearTimeout(orderTimer);
    timer = orderTimer = undefined;
  }

  return {
    progress(event: Progress) {
      const identity = client.getQueryData(runtimeIdentityOptions().queryKey);
      if (!identity?.capabilities?.includes("session_rows.v1")) return false;
      pending.set(event.session_id, event);
      orderScopes.set(progressScope(event), event);
      if (orderTimer === undefined) {
        orderTimer = setTimeout(() => {
          orderTimer = undefined;
          // Each refresh removes its scope, so the loop needs its own list.
          for (const scope of Array.from(orderScopes.values())) refresh(scope);
        }, ORDER_INTERVAL_MS);
      }
      schedule();
      return true;
    },
    fullRead(workspace: string, profile?: string) {
      for (const [key, event] of orderScopes) {
        if (event.workspace_id === workspace && (!profile || profile === event.profile_name))
          orderScopes.delete(key);
      }
      if (orderScopes.size === 0 && orderTimer !== undefined) {
        clearTimeout(orderTimer);
        orderTimer = undefined;
      }
    },
    schedule,
    reset,
    close() {
      reset();
      controller.abort();
    },
  };
}
