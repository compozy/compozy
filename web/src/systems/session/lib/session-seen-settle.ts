/**
 * Shows the result of Mark seen in the cache as soon as the daemon confirms it. The reads that
 * follow can take seconds. Until they end, a row must not ask for attention again.
 */
import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { recordCatalogChanges, recordCatalogSessions } from "./session-catalog-changes";
import {
  cachedCatalogRows,
  cachedFamilyIds,
  patchCatalogRows,
  patchSessionReads,
} from "./session-catalog-patch";
import { sessionListParentId } from "./session-hierarchy";
import { cancelCatalogReads, sessionCatalogScopes } from "./session-query-invalidation";
import { canMarkSeen } from "./session-seen";
import { invalidateSessionAttention } from "./session-seen-invalidation";
import { patchSubagentReads, type CachedSubagent } from "./subagent-cache-patch";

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

function seenSubagent(row: CachedSubagent, ids: ReadonlySet<string>): CachedSubagent {
  if (!row.child_session_id || !ids.has(row.child_session_id) || !canMarkSeen(row)) return row;
  return {
    ...row,
    failure_seen: row.failure_seen || (row.attention_dismissible && row.status === "failed"),
    attention_dismissible: false,
    attention_acknowledgeable: false,
    attention_acknowledged: row.attention_acknowledgeable || row.attention_acknowledged,
  };
}

/** Without the names of the sessions, only a read of the whole catalog finds the change. */
function recordSeen(
  client: QueryClient,
  { computerId, workspaceId, familyOf, sessionIds }: SeenSessions,
  ids: ReadonlySet<string>
): void {
  const scopes =
    workspaceId === undefined
      ? [sessionKeys.forComputer(computerId).lists()]
      : sessionCatalogScopes(workspaceId, computerId);
  if (familyOf === undefined && sessionIds.length > 0) {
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
  if (familyOf !== undefined)
    for (const id of cachedFamilyIds([...rows.values()], familyOf)) ids.add(id);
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
  patchSubagentReads(client, computerId, row => seenSubagent(row, ids));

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
