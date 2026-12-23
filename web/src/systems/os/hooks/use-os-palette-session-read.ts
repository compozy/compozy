import { useRemoteSessionsFanout, useSessionCatalog } from "@/systems/session";
import type { DataScope } from "@/systems/workspace";

const PAGE = 100;

export interface UseOsPaletteSessionReadOptions {
  /** `null` while the destination is unsettled: no read runs. */
  readonly scope: DataScope | null;
  /** The settled text of the field. Empty lists the sessions a destination offers. */
  readonly query: string;
  /** The focused window's worktree. Only the list without text stays inside it. */
  readonly worktree: { readonly worktreeId?: string; readonly resolved: boolean };
  readonly localEnabled: boolean;
  readonly remoteEnabled: boolean;
}

/** Every session the words can name: on a shelf or not, and in any worktree. */
function searchFilters(query: string) {
  return { q: query, archive: "include", later: "include" } as const;
}

function listFilters(query: string) {
  return { q: query, search_fields: "title_agent" } as const;
}

/** The palette's session catalog, on this computer and on the linked ones. */
export function useOsPaletteSessionRead({
  scope,
  query,
  worktree,
  localEnabled,
  remoteEnabled,
}: UseOsPaletteSessionReadOptions) {
  const searching = query !== "";
  const filters = searching ? searchFilters(query) : listFilters(query);
  const scopedToWorktree = !searching && scope?.kind === "project";
  const local = useSessionCatalog(
    scope,
    {
      limit: PAGE,
      ...filters,
      ...(scopedToWorktree ? { worktree: worktree.worktreeId } : {}),
    },
    localEnabled && (searching || worktree.resolved)
  );
  const remote = useRemoteSessionsFanout({ enabled: remoteEnabled, filters });
  return {
    local,
    remoteSessions: remote.remoteSessions,
    /** The first answer is on its way. A later one keeps the rows it replaces. */
    loading: local.loading || remote.loadingComputers.length > 0,
    failed: local.failed,
  };
}
