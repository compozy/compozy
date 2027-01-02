import { useInfiniteQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";
import type { SubagentListResponse } from "../adapters/subagent-api";
import type { SubagentView } from "../components/subagents/types";
import { subagentViewFromPayload } from "../lib/subagent-payload";
import { isActiveSubagent, sortSubagentsByUrgency } from "../lib/subagent-roster";
import {
  SUBAGENT_BRANCH_PAGE_SIZE,
  sessionSubagentBranchOptions,
} from "../lib/subagent-query-options";
import { useLiveSubagentRoster } from "./use-session-subagents";
import { useSubagentComputers } from "./use-subagent-computers";

export interface SessionSubagentBranchModel {
  /**
   * The rows the branch mounts, active work first (waiting, working), then
   * failed, queued and settled, newest first within each: every active row,
   * and at least the pages asked for.
   */
  rows: readonly SubagentView[];
  /** Subagents past the shown rows, loaded or not. */
  remaining: number;
  /** The first page is still in flight. */
  loading: boolean;
  /** "Show more" is reading the next page. */
  loadingMore: boolean;
  /** The list read failed and no stream roster stands in. */
  failed: boolean;
  /** Every row of the parent's roster once the read is complete; null while pages remain. */
  roster: readonly SubagentView[] | null;
  showMore: () => void;
  retry: () => void;
}

function pagedSubagentRows(pages: readonly SubagentListResponse[] | undefined): SubagentView[] {
  const rows = new Map<string, SubagentView>();
  for (const page of pages ?? []) {
    for (const payload of page.subagents) {
      const row = subagentViewFromPayload(payload);
      rows.set(row.id, row);
    }
  }
  return [...rows.values()];
}

interface BranchPageRead {
  isSuccess: boolean;
  hasNextPage: boolean;
  isFetchedAfterMount: boolean;
  isFetching: boolean;
}

/**
 * Whether the branch holds the parent's whole roster, and whether that roster may reconcile the
 * selection. Only a roster this branch read is current: cached pages, and a refetch still in
 * flight, can predate rows the selection already holds.
 */
function branchRosterRead(usesLiveRoster: boolean, read: BranchPageRead) {
  if (usesLiveRoster) return { complete: true, current: true };
  const complete = read.isSuccess && !read.hasNextPage;
  return { complete, current: complete && read.isFetchedAfterMount && !read.isFetching };
}

function visibleSubagentRows(
  loaded: readonly SubagentView[],
  limit: number,
  total: number,
  complete: boolean
) {
  const active = loaded.filter(isActiveSubagent).length;
  const shown = Math.max(limit, active);
  const rows = loaded.slice(0, shown);
  const known = complete ? loaded.length : Math.max(total, loaded.length);
  return {
    rows,
    shown,
    remaining: Math.max(0, known - rows.length),
    allLoadedActive: loaded.length > 0 && active === loaded.length,
  };
}

/**
 * A session row's open subagent branch. While the parent's session stream
 * holds a live roster it feeds the rows and no request runs; otherwise the
 * list route serves short pages, the next one only when "Show more" needs it.
 * Both sources order the same way before the branch cuts its rows, and active
 * work never hides behind "Show more": the branch shows every active row past
 * its page size, and reads the next page while the loaded rows are all active
 * (the daemon pages active work first, so more of it may follow). Mount it
 * only while the branch is open: a folded row reads nothing.
 */
export function useSessionSubagentBranch(
  workspaceId: string,
  sessionId: string,
  /** The row's `subagent_summary.total`, the count before any page loads. */
  total: number,
  computerId?: ComputerId,
  enabled = true,
  /**
   * The parent is archived. The stream's roster holds archived rows too, so the branch shows
   * them the way the list route does: only under an archived parent.
   */
  parentArchived = false
): SessionSubagentBranchModel {
  const [limit, setLimit] = useState(SUBAGENT_BRANCH_PAGE_SIZE);
  const withComputers = useSubagentComputers(normalizeComputerId(computerId));
  const scoped = enabled && workspaceId !== "" && sessionId !== "";
  const live = useLiveSubagentRoster(workspaceId, sessionId, scoped, computerId);
  const usesLiveRoster = live !== null;
  const readPages = scoped && !usesLiveRoster;
  const query = useInfiniteQuery({
    ...sessionSubagentBranchOptions(workspaceId, sessionId, computerId),
    enabled: readPages,
  });
  const { hasNextPage, isFetching, isFetchingNextPage, fetchNextPage, isError } = query;
  const liveRows = live?.rows.filter(row => parentArchived || !row.archived_at);
  const loaded = sortSubagentsByUrgency(
    liveRows ?? pagedSubagentRows(scoped ? query.data?.pages : undefined)
  ).map(withComputers);
  const { complete, current } = branchRosterRead(usesLiveRoster, query);
  const { rows, shown, remaining, allLoadedActive } = visibleSubagentRows(
    loaded,
    limit,
    total,
    complete
  );
  const failed = readPages && isError;
  // Every loaded row is active, so the next page may hold more active work.
  const activeTail = !usesLiveRoster && allLoadedActive;
  // Wait for any read in flight: fetchNextPage would cancel a first-page refetch.
  useEffect(() => {
    if (activeTail && hasNextPage && !isFetching && !isError)
      void fetchNextPage().catch(() => undefined);
  }, [activeTail, hasNextPage, isFetching, isError, fetchNextPage]);

  return {
    rows,
    remaining: scoped ? remaining : 0,
    loading: !usesLiveRoster && query.isLoading && !failed,
    loadingMore: isFetchingNextPage,
    failed,
    roster: scoped && current ? loaded : null,
    showMore: () => {
      const next = shown + SUBAGENT_BRANCH_PAGE_SIZE;
      setLimit(next);
      if (readPages && loaded.length < next && hasNextPage && !isFetchingNextPage)
        void fetchNextPage().catch(() => undefined);
    },
    retry: () => {
      if (scoped) void query.refetch();
    },
  };
}
