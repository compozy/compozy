import { queryOptions } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { fetchSessionCatalogPage } from "../adapters/session-catalog-api";
import type { SessionListFilters } from "../types";
import { sessionKeys } from "./query-keys";
import { scopedCatalogFilters } from "./session-catalog-helpers";
import { REMOTE_SESSION_REFETCH_MS } from "./session-catalog-options";
import type { SessionListGroupSpec } from "./session-list-groups";
import { normalizeSessionListFilters } from "./session-list-query";
import type { ProjectGroupTree } from "./workspace-folders";

/** How many sessions of each group match the text, by group key. A group with no answer is absent. */
export type SessionListGroupMatches = Readonly<Record<string, number>>;

/** One group's count: the group's own catalog filters, read for the total alone. */
export interface SessionListGroupMatchRead {
  key: string;
  computerId: ComputerId;
  filters: SessionListFilters;
}

/**
 * The reads that count the matches of each group. The facets that name the groups do not see the
 * text, so a group can hold sessions and no match. An empty group needs no read, and an offline
 * computer answers from its cached rows alone.
 */
export function sessionListGroupMatchReads(
  groups: readonly SessionListGroupSpec[],
  view: { groupFilters: SessionListFilters; computerId?: ComputerId }
): SessionListGroupMatchRead[] {
  const {
    include_health: _health,
    include_ancestors: _ancestors,
    ancestor_scope: _ancestorScope,
    include_labels: _labels,
    label_view: _labelView,
    label_sort_group: _labelSortGroup,
    label_sort_order: _labelSortOrder,
    label_group_by: _labelGroupBy,
    label_bucket: _labelBucket,
    label_catalog_revision: _labelCatalogRevision,
    sort: _sort,
    ...matching
  } = view.groupFilters;
  return groups.flatMap(group => {
    if (group.total === 0 || group.offline) return [];
    const computerId = group.computerId ?? group.pair?.computerId ?? view.computerId;
    const { scoped, emptyRemoteMatch } = scopedCatalogFilters(
      group.scope,
      { ...matching, limit: 1, skip_total: false },
      group.lens,
      computerId,
      group.matchedWorkspaceIds
    );
    if (emptyRemoteMatch) return [];
    return [
      {
        key: group.key,
        computerId: computerId ?? LOCAL_COMPUTER_ID,
        filters: normalizeSessionListFilters(scoped),
      },
    ];
  });
}

/**
 * One query for all the groups, so the counts of the previous text stay in place until the counts
 * of the new text arrive together. A group whose read fails is absent: its own body reports it.
 */
export function sessionListGroupMatchesOptions(reads: readonly SessionListGroupMatchRead[]) {
  return queryOptions({
    queryKey: [...sessionKeys.workspaceLists(""), "group-matches", reads] as const,
    queryFn: async ({ signal }): Promise<SessionListGroupMatches> => {
      const answers = await Promise.allSettled(
        reads.map(read =>
          isRemoteComputerId(read.computerId)
            ? fetchSessionCatalogPage(read.filters, signal, read.computerId)
            : fetchSessionCatalogPage(read.filters, signal)
        )
      );
      return Object.fromEntries(
        answers.flatMap((answer, index) => {
          const total = answer.status === "fulfilled" ? answer.value.page.total : undefined;
          return typeof total === "number" ? [[reads[index]!.key, total] as const] : [];
        })
      );
    },
    staleTime: 5_000,
    ...(reads.some(read => isRemoteComputerId(read.computerId))
      ? { refetchInterval: REMOTE_SESSION_REFETCH_MS }
      : {}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}

/** The groups that hold a match, each with its count of matches. No text keeps the groups as is. */
export function matchedSessionListGroups(
  groups: readonly SessionListGroupSpec[],
  matches: SessionListGroupMatches | null
): readonly SessionListGroupSpec[] {
  if (matches === null) return groups;
  return groups.flatMap(group => {
    if (group.total === 0) return [];
    const total = matches[group.key];
    if (total === undefined) return [group];
    return total === 0 ? [] : [{ ...group, total }];
  });
}

/** `matchedSessionListGroups` for project folders: a folder with no match in it leaves too. */
export function matchedProjectGroupTree(
  tree: ProjectGroupTree,
  matches: SessionListGroupMatches | null
): ProjectGroupTree {
  if (matches === null) return tree;
  return {
    folders: tree.folders.flatMap(node => {
      const groups = [...matchedSessionListGroups(node.groups, matches)];
      return groups.length === 0 ? [] : [{ ...node, groups }];
    }),
    root: [...matchedSessionListGroups(tree.root, matches)],
  };
}
