import type { TeamPartKind, TeamPartState } from "../lib/team-run/types";

const IDLE = { status: "idle", more: false, loadMore: () => {}, retry: () => {} } as const;

/**
 * One part of the panel: a long text, a member, or older pages. It asks when `part` is set, and it
 * stops when `part` is `undefined`. `cursor` is the first page to ask for, and another cursor starts
 * again. The parts client replaces this stub with the panel connection.
 */
export function useTeamPart<K extends TeamPartKind>(
  _kind: K,
  _part: string | undefined,
  _cursor?: string
): TeamPartState<K> {
  return IDLE;
}
