import {
  mergeSessionPages,
  type ComputerSessionPageInput,
  type MergeableSession,
  type MergedSessionRow,
} from "./merge-sessions";

/** The session list groups in display order (Business Rule 22). */
export const SESSION_ATTENTION_GROUP_IDS = ["needs_you", "working", "recent"] as const;

export type SessionAttentionGroupId = (typeof SESSION_ATTENTION_GROUP_IDS)[number];

/**
 * The daemon derives `board_column` (Sessions Kanban Safety Invariant 11): clients read it and
 * never derive a column themselves.
 */
export interface AttentionSession extends MergeableSession {
  readonly board_column?: string | null;
}

export interface SessionAttentionGroup<T extends AttentionSession = AttentionSession> {
  readonly id: SessionAttentionGroupId;
  readonly rows: readonly MergedSessionRow<T>[];
}

/** Maps the daemon's board column to a list group. Every column other than the first two is Recent. */
export function sessionAttentionGroup(session: AttentionSession): SessionAttentionGroupId {
  switch (session.board_column) {
    case "needs_you":
      return "needs_you";
    case "working":
      return "working";
    default:
      return "recent";
  }
}

/**
 * Merges per-computer pages into the cross-computer session list (US-012): groups Needs you →
 * Working → Recent, most recent activity first inside a group. Rows of an offline computer stay in
 * their last known group with `stale: true` (US-012.EC-1). Empty groups are kept so a view can
 * show a stable section order.
 */
export function mergeSessions<T extends AttentionSession>(
  pages: readonly ComputerSessionPageInput<T>[]
): SessionAttentionGroup<T>[] {
  const buckets = new Map<SessionAttentionGroupId, MergedSessionRow<T>[]>(
    SESSION_ATTENTION_GROUP_IDS.map(id => [id, []])
  );
  for (const row of mergeSessionPages(pages)) {
    buckets.get(sessionAttentionGroup(row.session))!.push(row);
  }
  // The merged rows arrive in activity order, so every bucket is already ordered.
  return SESSION_ATTENTION_GROUP_IDS.map(id => ({ id, rows: buckets.get(id)! }));
}

/** Keeps only the rows of one computer, for the list's computer filter (US-012.AC-3). */
export function filterSessionGroupsByComputer<T extends AttentionSession>(
  groups: readonly SessionAttentionGroup<T>[],
  computerId: string | null
): SessionAttentionGroup<T>[] {
  if (computerId === null) return [...groups];
  return groups.map(group => ({
    id: group.id,
    rows: group.rows.filter(row => row.computerId === computerId),
  }));
}
