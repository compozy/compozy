/**
 * Shows the result of Mark seen in the cache as soon as the daemon confirms it. The reads that
 * follow can take seconds. Until they end, a row must not ask for attention again.
 */
import type { Query, QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { recordCatalogChanges, recordCatalogSessions } from "./session-catalog-changes";
import {
  cachedCatalogRows,
  patchCachedQuery,
  patchCatalogRows,
  patchSessionReads,
} from "./session-catalog-patch";
import { sessionListParentId } from "./session-hierarchy";
import { cancelCatalogReads, sessionCatalogScopes } from "./session-query-invalidation";
import { canMarkSeen } from "./session-seen";
import { invalidateSessionAttention } from "./session-seen-invalidation";

export interface SeenSessions {
  computerId?: ComputerId;
  /** Absent when the sessions can belong to more than one workspace. */
  workspaceId?: string;
  sessionIds: readonly string[];
  /** Every session below this one is seen too. */
  familyOf?: string;
  parentId?: string;
  /** The answer for a single session. */
  confirmed?: SessionPayload;
  /** The sessions of the request that the daemon did not mark. */
  failedIds?: ReadonlySet<string>;
}

type ColumnCounts = NonNullable<SessionPayload["children"]>;
type SubagentSummary = NonNullable<SessionPayload["subagent_summary"]>;

function familyIds(rows: readonly SessionPayload[], rootId: string): Set<string> {
  const ids = new Set([rootId]);
  let known = 0;
  while (known < ids.size) {
    known = ids.size;
    for (const row of rows) if (ids.has(sessionListParentId(row))) ids.add(row.id);
  }
  return ids;
}

/** The daemon answers a batch with counts only, so the row shows what a seen signal leaves. */
function seenRow(row: SessionPayload): SessionPayload {
  if (!canMarkSeen(row)) return row;
  const open = row.attention_acknowledgeable === true;
  const seen: SessionPayload = {
    ...row,
    attention: undefined,
    attention_dismissible: false,
    attention_acknowledgeable: false,
    attention_acknowledged: open || row.attention_acknowledged,
    returned_from_later_at: null,
  };
  if (row.board_column !== "needs_you") return seen;
  if (row.state === "stopped") return { ...seen, badge: "stopped", board_column: "done" };
  // A silenced request stays open, so its session still works.
  return open
    ? { ...seen, badge: "running", board_column: "working" }
    : { ...seen, badge: "idle", board_column: "done" };
}

/** The answer has no pull request state, so it cannot move a row that was not in Needs you. */
function confirmedRow(row: SessionPayload, confirmed: SessionPayload): SessionPayload {
  return {
    ...row,
    badge: confirmed.badge,
    attention: confirmed.attention,
    attention_dismissible: confirmed.attention_dismissible,
    attention_acknowledgeable: confirmed.attention_acknowledgeable,
    attention_acknowledged: confirmed.attention_acknowledged,
    returned_from_later_at: confirmed.returned_from_later_at,
    board_column: row.board_column === "needs_you" ? confirmed.board_column : row.board_column,
  };
}

/** The provider's own subagents can still ask for attention, and the reread corrects the rest. */
function seenSummary(summary: SubagentSummary): SubagentSummary {
  const attention = Math.max(0, summary.attention - (summary.unseen ?? 0));
  return { ...summary, attention, unseen: 0 };
}

function withoutPending(row: SessionPayload): SessionPayload {
  return {
    ...row,
    children: row.children && { ...row.children, needs_you: 0 },
    annotated: row.annotated && { ...row.annotated, needs_you: 0 },
    subagent_summary: row.subagent_summary && seenSummary(row.subagent_summary),
  };
}

function withFewerPending(row: SessionPayload, seenChildren: number): SessionPayload {
  if (!row.children || seenChildren === 0) return row;
  const children: ColumnCounts = {
    ...row.children,
    needs_you: Math.max(0, row.children.needs_you - seenChildren),
  };
  return { ...row, children };
}

interface SubagentRow {
  child_session_id?: string | null;
  status?: string;
  failure_seen?: boolean;
  attention_dismissible?: boolean;
  attention_acknowledgeable?: boolean;
  attention_acknowledged?: boolean;
}

function seenSubagent<T extends SubagentRow>(row: T, ids: ReadonlySet<string>): T {
  if (!row.child_session_id || !ids.has(row.child_session_id) || !canMarkSeen(row)) return row;
  return {
    ...row,
    failure_seen: row.failure_seen || (row.attention_dismissible && row.status === "failed"),
    attention_dismissible: false,
    attention_acknowledgeable: false,
    attention_acknowledged: row.attention_acknowledgeable || row.attention_acknowledged,
  };
}

/** The roster has `rows`, its poll has `subagents`, and the paged lists have pages of them. */
function seenSubagentData(data: unknown, ids: ReadonlySet<string>): unknown {
  if (typeof data !== "object" || data === null) return data;
  for (const field of ["rows", "subagents"] as const) {
    const rows = (data as Record<string, unknown>)[field];
    if (!Array.isArray(rows)) continue;
    const next = (rows as SubagentRow[]).map(row => seenSubagent(row, ids));
    return next.some((row, index) => row !== rows[index]) ? { ...data, [field]: next } : data;
  }
  const { pages } = data as { pages?: unknown };
  if (!Array.isArray(pages)) return data;
  const next = pages.map(page => seenSubagentData(page, ids));
  return next.some((page, index) => page !== pages[index]) ? { ...data, pages: next } : data;
}

const SUBAGENT_READS: ReadonlySet<unknown> = new Set([
  "subagents",
  "subagent-roster",
  "subagent-roster-poll",
]);

function patchSubagentReads(
  client: QueryClient,
  computerId: ComputerId | undefined,
  ids: ReadonlySet<string>
): void {
  const { all } = sessionKeys.forComputer(computerId);
  // The resource name follows the four segments of the session.
  const isSubagentRead = (query: Query) => SUBAGENT_READS.has(query.queryKey[all.length + 4]);
  for (const query of client.getQueryCache().findAll({ queryKey: all })) {
    if (isSubagentRead(query)) patchCachedQuery(client, query, data => seenSubagentData(data, ids));
  }
}

/** Without the names of the sessions, only a read of the whole catalog finds the change. */
function recordSeen(
  client: QueryClient,
  { computerId, workspaceId, familyOf }: SeenSessions,
  ids: ReadonlySet<string>
): void {
  const scopes =
    workspaceId === undefined
      ? [sessionKeys.forComputer(computerId).lists()]
      : sessionCatalogScopes(workspaceId, computerId);
  if (familyOf === undefined) {
    recordCatalogSessions(client, scopes, [...ids]);
    return;
  }
  for (const queryKey of scopes) {
    for (const query of client.getQueryCache().findAll({ queryKey })) {
      recordCatalogChanges(query, { whole: true, sessionIds: ids });
    }
  }
}

/**
 * Puts the seen sessions in every cached read, then rereads them. It settles when the cache shows
 * the change and does not wait for the reread, so the action does not stay busy.
 */
export async function settleSessionsSeen(client: QueryClient, seen: SeenSessions): Promise<void> {
  const { computerId, workspaceId, familyOf, parentId, confirmed, failedIds } = seen;
  await cancelCatalogReads(client, workspaceId, computerId);
  const rows = new Map(cachedCatalogRows(client, computerId).map(row => [row.id, row]));
  const ids = new Set(seen.sessionIds);
  if (familyOf !== undefined) for (const id of familyIds([...rows.values()], familyOf)) ids.add(id);
  for (const id of failedIds ?? []) ids.delete(id);

  const seenChildren = new Map<string, number>();
  for (const id of ids) {
    const row = rows.get(id);
    if (row?.board_column !== "needs_you" || !canMarkSeen(row)) continue;
    const parent = sessionListParentId(row);
    if (parent) seenChildren.set(parent, (seenChildren.get(parent) ?? 0) + 1);
  }
  const change = (row: SessionPayload): SessionPayload => {
    let next = row;
    if (ids.has(row.id)) next = confirmed ? confirmedRow(row, confirmed) : seenRow(row);
    // Every descendant of a seen family is seen, also the ones that no cached catalog has.
    if (familyOf !== undefined && ids.has(row.id) && !failedIds?.size) return withoutPending(next);
    return withFewerPending(next, seenChildren.get(row.id) ?? 0);
  };
  patchCatalogRows(client, computerId, change);
  patchSessionReads(client, computerId, change);
  patchSubagentReads(client, computerId, ids);

  recordSeen(
    client,
    seen,
    new Set([...ids, ...seenChildren.keys(), ...(parentId ? [parentId] : [])])
  );
  void invalidateSessionAttention(client, {
    computerId,
    workspaceId,
    sessionId: seen.sessionIds.length === 1 && !familyOf ? seen.sessionIds[0] : undefined,
    parentId,
  });
}
