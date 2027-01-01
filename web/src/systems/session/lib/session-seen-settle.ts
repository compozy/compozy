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
import { isSubagentSession, sessionListParentId } from "./session-hierarchy";
import { cancelCatalogReads, sessionCatalogScopes } from "./session-query-invalidation";
import { hasActivePrompt } from "./session-running";
import { canMarkSeen } from "./session-seen";
import { invalidateSessionAttention } from "./session-seen-invalidation";
import { cachedSubagents, patchSubagentReads, type CachedSubagent } from "./subagent-cache-patch";

export interface SeenSessions {
  computerId?: ComputerId;
  /** Absent when the sessions can belong to more than one workspace. */
  workspaceId?: string;
  sessionIds: readonly string[];
  /** Every session below this one is seen too. */
  familyOf?: string;
  parentId?: string;
  /** The answers that name their session. A batch has only counts. */
  confirmed?: readonly SessionPayload[];
  /** The sessions of the request that the daemon did not mark. */
  failedIds?: ReadonlySet<string>;
}

type BoardColumn = SessionPayload["board_column"];
type SubagentSummary = NonNullable<SessionPayload["subagent_summary"]>;

/** How many delegated sessions of one parent lost their alert, and how many of those wait. */
interface SeenDelegations {
  seen: number;
  waiting: number;
}

/** What the cached reads tell about the subagents of one parent. */
interface KnownSubagents {
  count: number;
  /** The delegated ones that wait for the user and that a mark clears. */
  waiting: number;
  /** One is a failure of the provider's own subagent, which no mark clears. */
  stuck: boolean;
}

/** Both marks of an always-on agent also clear its failures. */
function withoutFailures(row: SessionPayload): SessionPayload {
  const summary = row.instance_summary;
  return summary?.unread_failures_count
    ? { ...row, instance_summary: { ...summary, unread_failures_count: 0 } }
    : row;
}

/** The daemon answers a batch with counts only, so the row shows what a seen signal leaves. */
function seenRow(row: SessionPayload): SessionPayload {
  if (!canMarkSeen(row)) return row;
  const open = row.attention_acknowledgeable === true;
  const seen: SessionPayload = {
    ...withoutFailures(row),
    attention: undefined,
    attention_dismissible: false,
    attention_acknowledgeable: false,
    attention_acknowledged: open || row.attention_acknowledged,
    returned_from_later_at: null,
  };
  if (row.board_column !== "needs_you") return seen;
  if (row.instance_summary) return restingInstanceRow(seen, row.instance_summary);
  // A session that a restart released keeps its work, so it rests as Idle and not as Stopped.
  if (row.state === "stopped" && !row.restart)
    return { ...seen, badge: "stopped", board_column: "done" };
  // A silenced request stays open, so its session still works.
  return open
    ? { ...seen, badge: "running", board_column: "working" }
    : { ...seen, badge: "idle", board_column: "done" };
}

/** The answer has no pull request state, so it cannot move a row that was not in Needs you. */
function confirmedRow(row: SessionPayload, confirmed: SessionPayload): SessionPayload {
  return {
    ...withoutFailures(row),
    // The session can start again before the mark reaches the daemon.
    state: confirmed.state,
    activity: confirmed.activity,
    badge: confirmed.badge,
    attention: confirmed.attention,
    attention_dismissible: confirmed.attention_dismissible,
    attention_acknowledgeable: confirmed.attention_acknowledgeable,
    attention_acknowledged: confirmed.attention_acknowledged,
    returned_from_later_at: confirmed.returned_from_later_at,
    board_column: row.board_column === "needs_you" ? confirmed.board_column : row.board_column,
  };
}

/**
 * `attention` and `failed` also count the provider's own subagents, which no mark can clear. The
 * counts do not tell them apart. When the cached reads miss subagents, a failure that the mark does
 * not explain keeps its alert until the reread.
 */
function seenSummary(
  summary: SubagentSummary,
  { seen, waiting }: SeenDelegations,
  known: KnownSubagents | undefined
): SubagentSummary {
  const attention = Math.max(0, summary.attention - waiting);
  const unseen = Math.max(0, (summary.unseen ?? 0) - seen);
  const unexplained =
    (known?.count ?? 0) < summary.total &&
    summary.most_urgent === "failed" &&
    summary.failed > seen - waiting;
  let urgent = summary.live > 0 ? "running" : "";
  if (unseen > 0 || known?.stuck || unexplained) urgent = "failed";
  if (attention > 0) urgent = "attention";
  return { ...summary, attention, unseen, most_urgent: urgent };
}

function withSeenDelegations(
  row: SessionPayload,
  seen: SeenDelegations | undefined,
  known: KnownSubagents | undefined
): SessionPayload {
  if (!seen || !row.subagent_summary?.unseen) return row;
  return { ...row, subagent_summary: seenSummary(row.subagent_summary, seen, known) };
}

function withoutPending(row: SessionPayload, known: KnownSubagents | undefined): SessionPayload {
  const { unseen = 0, attention = 0, failed = 0 } = row.subagent_summary ?? {};
  // `unseen` counts failures and open requests. More of them than failures must be requests.
  const waiting = Math.min(attention, Math.max(unseen - failed, known?.waiting ?? 0));
  return {
    ...withSeenDelegations(row, { seen: unseen, waiting }, known),
    children: row.children && { ...row.children, needs_you: 0 },
    annotated: row.annotated && { ...row.annotated, needs_you: 0 },
  };
}

/** Counts each seen child in its new column. */
function withMovedChildren(row: SessionPayload, columns: readonly BoardColumn[]): SessionPayload {
  if (!row.children || columns.length === 0) return row;
  const children = { ...row.children };
  for (const column of columns) {
    if (children.needs_you === 0) break;
    children.needs_you -= 1;
    children[column] += 1;
  }
  return { ...row, children };
}

/** A failure that the parent keeps, because the provider's own subagent has no session to mark. */
const holdsFailure = ({ origin, status, failure_seen: seen }: CachedSubagent) =>
  origin === "provider_native" && status === "failed" && !seen;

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

function knownSubagents(subagents: readonly CachedSubagent[]): Map<string, KnownSubagents> {
  const known = new Map<string, KnownSubagents>();
  for (const row of subagents) {
    if (!row.parent_session_id) continue;
    const former = known.get(row.parent_session_id) ?? { count: 0, waiting: 0, stuck: false };
    const waits = Boolean(row.child_session_id) && row.status === "waiting" && canMarkSeen(row);
    known.set(row.parent_session_id, {
      count: former.count + 1,
      waiting: former.waiting + (waits ? 1 : 0),
      stuck: former.stuck || holdsFailure(row),
    });
  }
  return known;
}

/**
 * The alerts that each parent loses. The subagent reads come first. The catalog and the answer add
 * the delegated sessions that no subagent read holds.
 */
function seenDelegations(
  subagents: readonly CachedSubagent[],
  rows: ReadonlyMap<string, SessionPayload>,
  ids: ReadonlySet<string>,
  { parentId, confirmed = [] }: SeenSessions
): Map<string, SeenDelegations> {
  const delegations = new Map<string, SeenDelegations>();
  const counted = new Set<string>();
  const count = (id: string, parent: string | undefined, waits: boolean) => {
    if (!parent || counted.has(id)) return;
    counted.add(id);
    const { seen, waiting } = delegations.get(parent) ?? { seen: 0, waiting: 0 };
    delegations.set(parent, { seen: seen + 1, waiting: waiting + (waits ? 1 : 0) });
  };
  for (const row of subagents) {
    if (row.child_session_id && seenSubagent(row, ids) !== row)
      count(row.child_session_id, row.parent_session_id, row.status === "waiting");
  }
  for (const id of ids) {
    const row = rows.get(id);
    if (row && isSubagentSession(row) && canMarkSeen(row))
      count(id, sessionListParentId(row), row.attention_acknowledgeable === true);
  }
  for (const answer of confirmed) {
    if (ids.has(answer.id) && isSubagentSession(answer))
      count(
        answer.id,
        parentId ?? sessionListParentId(answer),
        answer.attention_acknowledged === true
      );
  }
  return delegations;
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
export function settleSessionsSeen(client: QueryClient, seen: SeenSessions): Promise<void> {
  const answers = new Map(seen.confirmed?.map(answer => [answer.id, answer]));
  return settleSeen(client, seen, row => {
    const answer = answers.get(row.id);
    return answer ? confirmedRow(row, answer) : seenRow(row);
  });
}

async function settleSeen(
  client: QueryClient,
  seen: SeenSessions,
  marked: (row: SessionPayload) => SessionPayload
): Promise<void> {
  const { computerId, workspaceId, familyOf, parentId, confirmed, failedIds } = seen;
  await cancelCatalogReads(client, workspaceId, computerId);
  const rows = new Map(cachedCatalogRows(client, computerId).map(row => [row.id, row]));
  const ids = new Set(seen.sessionIds);
  if (familyOf !== undefined)
    for (const id of cachedFamilyIds([...rows.values()], familyOf)) ids.add(id);
  for (const id of failedIds ?? []) ids.delete(id);

  const subagents = cachedSubagents(client, computerId);
  const known = knownSubagents(subagents);
  // An answer can still need the user, for example after a new failure.
  const cleared = new Set(ids);
  for (const answer of confirmed ?? []) if (canMarkSeen(answer)) cleared.delete(answer.id);
  const delegations = seenDelegations(subagents, rows, cleared, seen);
  const movedChildren = new Map<string, BoardColumn[]>();
  for (const id of ids) {
    const row = rows.get(id);
    if (row?.board_column !== "needs_you" || !canMarkSeen(row)) continue;
    const parent = sessionListParentId(row);
    const column = marked(row).board_column;
    if (!parent || column === "needs_you") continue;
    movedChildren.set(parent, [...(movedChildren.get(parent) ?? []), column]);
  }
  const change = (row: SessionPayload): SessionPayload => {
    const seenHere = ids.has(row.id);
    const next = withMovedChildren(seenHere ? marked(row) : row, movedChildren.get(row.id) ?? []);
    // Every descendant of a seen family is seen, also the ones that no cached catalog has. The
    // reread gives the columns of those.
    return familyOf !== undefined && seenHere && !failedIds?.size
      ? withoutPending(next, known.get(row.id))
      : withSeenDelegations(next, delegations.get(row.id), known.get(row.id));
  };
  patchCatalogRows(client, computerId, change);
  patchSessionReads(client, computerId, change);
  patchSubagentReads(client, computerId, row => seenSubagent(row, cleared));

  recordSeen(
    client,
    seen,
    new Set([...ids, ...movedChildren.keys(), ...(parentId ? [parentId] : [])])
  );
  void invalidateSessionAttention(client, {
    computerId,
    workspaceId,
    sessionId: seen.sessionIds.length === 1 && !familyOf ? seen.sessionIds[0] : undefined,
    parentId,
  });
}

/** The daemon takes the badge of an always-on agent from its column, also when it is stopped. */
const INSTANCE_BADGES = { working: "running", waiting: "waiting", done: "idle" } as const;

/** The place of an always-on agent that has nothing new to see. */
function restingInstanceRow(
  row: SessionPayload,
  summary: NonNullable<SessionPayload["instance_summary"]>
): SessionPayload {
  const waits =
    summary.state === "active" && (summary.checks_enabled || summary.active_schedules_count > 0);
  let column: keyof typeof INSTANCE_BADGES = waits ? "waiting" : "done";
  // A check can run outside the turns of the main session.
  if (hasActivePrompt(row) || summary.last_check_status === "running") column = "working";
  return { ...row, badge: INSTANCE_BADGES[column], board_column: column };
}

/**
 * The mark of an always-on agent clears its failures only. Unanswered proposals, skill reviews,
 * requests and a pause keep the row in Needs you until the operator acts on them. The mark of its
 * main session clears all of them, so `seenRow` does not use this rule.
 */
function seenInstanceRow(row: SessionPayload): SessionPayload {
  const { instance_summary: summary } = row;
  if (!summary) return row;
  const next = withoutFailures(row);
  if (
    row.board_column !== "needs_you" ||
    row.attention_acknowledgeable ||
    summary.pending_proposals_count > 0 ||
    summary.pending_skill_reviews_count > 0 ||
    summary.state === "paused"
  ) {
    return next;
  }
  return restingInstanceRow(
    { ...next, attention: undefined, attention_dismissible: false },
    summary
  );
}

/** Settles the mark of an always-on agent on its main session. */
export function settleInstanceSeen(
  client: QueryClient,
  { sessionId, ...owner }: { computerId?: ComputerId; workspaceId: string; sessionId: string }
): Promise<void> {
  return settleSeen(client, { ...owner, sessionIds: [sessionId] }, seenInstanceRow);
}
