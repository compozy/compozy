import type { ComputerId } from "@/lib/computer-scope";
import type { ProfileScopeParams } from "@/systems/profiles";
import type { DataScope, WorkspaceBadgeIdentity } from "@/systems/workspace";

import type { SessionRowComputerInfo } from "../lib/session-list-computer";
import {
  sessionListNeedsYouFilters,
  sessionListShowNeedsYouTab,
} from "../lib/session-list-needs-you";
import type { SessionListSort } from "../lib/session-list-preferences";
import type { SessionListShelf } from "../lib/session-list-shelf";
import type { SessionListFilters, SessionPayload } from "../types";
import { scopedCatalogFilters } from "../lib/session-catalog-helpers";
import { useSessionCatalog } from "./use-session-catalog";

/** The paginated `Needs you` read across active pinned and unpinned sessions (`US-003` AC-3.2). */
export interface SessionListNeedsYouRead {
  filters?: SessionListFilters;
  total?: number;
  sessions: readonly SessionPayload[];
  loading: boolean;
  failed?: boolean;
  more: boolean;
  retry?: () => void;
  catalog?: Pick<
    ReturnType<typeof useSessionCatalog>,
    "sessions" | "paging" | "hasMore" | "failed" | "loadMore" | "retry"
  >;
  badgeOf?: (session: SessionPayload) => WorkspaceBadgeIdentity;
  computerBySessionId?: ReadonlyMap<string, SessionRowComputerInfo>;
}

/**
 * Paginated `board_column=needs_you` read for the top `Needs you` tab.
 * Suppressed on non-active shelves, under `Sort by: Attention first`, and while `hasAttention`
 * from facets is false (avoiding unnecessary catalog requests when nothing needs attention).
 */
export function useSessionListNeedsYouRead({
  scope,
  groupFilters,
  enabled,
  hasAttention,
  shelf,
  sort,
  pending,
  computerId,
  lens,
  matchedWorkspaceIds,
}: {
  scope: DataScope | null;
  groupFilters: SessionListFilters;
  enabled: boolean;
  /** True when server facets report at least one session in `needs_you` for the current scope. */
  hasAttention: boolean;
  shelf: SessionListShelf;
  sort: SessionListSort;
  pending: boolean;
  computerId?: ComputerId;
  lens?: ProfileScopeParams;
  matchedWorkspaceIds?: readonly string[] | null;
}): SessionListNeedsYouRead | undefined {
  const shown = enabled && sessionListShowNeedsYouTab(shelf, sort);
  const queryEnabled = shown && hasAttention;
  const read = useSessionCatalog(scope, sessionListNeedsYouFilters(groupFilters), queryEnabled, {
    computerId,
    lens,
    matchedWorkspaceIds,
  });
  if (!shown || !hasAttention) return undefined;
  return {
    filters: lens
      ? scopedCatalogFilters(
          scope,
          sessionListNeedsYouFilters(groupFilters),
          lens,
          computerId,
          matchedWorkspaceIds
        ).scoped
      : undefined,
    total: read.total,
    sessions: pending ? [] : read.sessions,
    loading: read.loading || pending,
    failed: read.failed,
    more: read.hasMore,
    retry: read.retry,
    catalog: read,
  };
}
