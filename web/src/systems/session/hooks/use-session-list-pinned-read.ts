import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope } from "@/systems/workspace";

import type { SessionLabelViewState } from "../lib/session-labels-types";
import type { SessionListPair } from "../lib/session-list-groups";
import type { SessionListSort } from "../lib/session-list-preferences";
import { sessionListPinnedFilters, sessionListShelfReadsPins } from "../lib/session-list-pinned";
import type { SessionListShelf } from "../lib/session-list-shelf";
import type { SessionListFilters, SessionPayload } from "../types";
import { useSessionCatalog } from "./use-session-catalog";
import type { SessionLabelSourcesModel } from "./use-session-label-sources";
import { useMultiProfileLabelPinned } from "./use-session-list-multi-profile-labels";
import type { SessionListPartitions } from "./use-session-list-partitions";
import { useSessionPinnedOrder } from "./use-session-pinned-order";

/** The pins of the list's scope and filters with the subtrees they carry, in Pinned order. */
export interface SessionListPinnedRead {
  sessions: readonly SessionPayload[];
  loading: boolean;
  failed: boolean;
  /** More pins than one page of the read holds. */
  more: boolean;
  retry: () => void;
  /** The read's own load-more continuation (by pin), independent of the list's pages. */
  catalog?: Pick<
    ReturnType<typeof useSessionCatalog>,
    "sessions" | "paging" | "hasMore" | "failed" | "loadMore" | "retry"
  >;
  partitions?: SessionListPartitions;
  folderOf?: ReadonlyMap<string, string | null>;
  /**
   * Gives the listed pins their order among the Pinned slots they hold; present where the list
   * reads one (computer, workspace, profile) pair, the scope a reorder is authorized in (`O6`).
   */
  reorder?: (sessionIds: readonly string[]) => void;
}

/**
 * The Pinned section's read: the list's own filters over pins and what they carry, in Pinned
 * order. Absent on the archive and Later shelves.
 */
export function useSessionListPinnedRead({
  scope,
  pair,
  groupFilters,
  sort,
  enabled,
  shelf,
  pending,
  computerId,
  lens,
  matchedWorkspaceIds,
  allowReorder = true,
  multiProfileLabel,
}: {
  scope: DataScope | null;
  pair: SessionListPair | null;
  groupFilters: SessionListFilters;
  /** The window's sort: the Always-on shelf lists its agents in it (US-007 AC-2). */
  sort?: SessionListSort;
  enabled: boolean;
  shelf: SessionListShelf;
  pending: boolean;
  computerId?: ComputerId;
  lens?: ProfileScopeParams;
  matchedWorkspaceIds?: readonly string[] | null;
  allowReorder?: boolean;
  multiProfileLabel?: {
    enabled: boolean;
    labelView: SessionLabelViewState;
    labelSources: SessionLabelSourcesModel;
  };
}): SessionListPinnedRead | undefined {
  // Only the active list's Pinned section and the Pinned shelf read pins.
  const shown = enabled && sessionListShelfReadsPins(shelf);
  const useMultiProfile = shown && multiProfileLabel?.enabled === true;
  const read = useSessionCatalog(
    scope,
    sessionListPinnedFilters(groupFilters, shelf, sort),
    shown && !useMultiProfile,
    {
      computerId,
      lens,
      matchedWorkspaceIds,
    }
  );
  const multiRead = useMultiProfileLabelPinned({
    scope,
    computerId: computerId ?? LOCAL_COMPUTER_ID,
    matchedWorkspaceIds,
    groupFilters,
    labelView: multiProfileLabel?.labelView,
    labelSources: multiProfileLabel?.labelSources,
    enabled: useMultiProfile,
    pending,
    shelf,
    sort,
  });
  // Agents keep the list's order: only pins reorder.
  const reorder = useSessionPinnedOrder(
    allowReorder && !useMultiProfile && shelf !== "always_on" ? pair : null,
    read.sessions
  );
  if (!shown) return undefined;
  if (useMultiProfile) return multiRead;
  // While what the list reads under is unresolved, its pins read as loading, never as rows.
  return {
    sessions: pending ? [] : read.sessions,
    loading: read.loading || pending,
    failed: read.failed,
    more: read.hasMore,
    retry: read.retry,
    catalog: read,
    reorder,
  };
}
