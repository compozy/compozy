import { useEffect } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import type { FileReference } from "@/systems/files";
import { canPromptSession, useSessionCatalog, type SessionListFilters } from "@/systems/session";

const RECENT_SESSIONS: SessionListFilters = {
  archive: "exclude",
  subagents: "exclude",
  sort: "recent",
  limit: 100,
};

export function useFilesChatCatalog(root: FileReference["root"], computerId: ComputerId) {
  const worktreeId = root.kind === "workspace" ? root.worktreeId : undefined;
  const catalog = useSessionCatalog(
    { kind: "project", workspaceId: root.workspaceId },
    worktreeId ? { ...RECENT_SESSIONS, worktree: worktreeId } : RECENT_SESSIONS,
    true,
    { computerId, facets: false }
  );
  // The daemon filters by a worktree, but not by "none": the checkout keeps its own sessions here.
  const sessions = catalog.sessions.filter(
    session => canPromptSession(session) && (worktreeId || !session.worktree_id)
  );
  const empty = sessions.length === 0;
  const { hasMore, paging, loadMore } = catalog;
  const failed = catalog.failed && empty;
  // A page can hold only sessions that this list leaves out, so an empty list reads on to the end.
  const readOn = empty && hasMore && !paging && !catalog.failed;
  useEffect(() => {
    if (readOn) loadMore();
  }, [readOn, loadMore]);
  const loading =
    catalog.loading || (empty && !failed && (catalog.placeholder || paging || hasMore));
  return { sessions, worktreeId, empty, failed, loading, retry: catalog.retry };
}
