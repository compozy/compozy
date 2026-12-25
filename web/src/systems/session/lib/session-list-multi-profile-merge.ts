import { type Locale, getLocale } from "@compozy/i18n";
import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type { fetchSessionFacets } from "../adapters/session-catalog-api";
import {
  buildSharedLabelFacets,
  findFacetByGroupRef,
  sourceCatalogKey,
  type SharedLabelFacet,
} from "./session-labels-model";
import {
  compareCommonLabelSortTuples,
  type CommonLabelSortTuple,
} from "./session-labels-query-model";
import type { SessionLabelSourceCatalog, SessionLabelViewState } from "./session-labels-types";
import type { SessionListSort } from "./session-list-preferences";
import { compareSessionThreadUnits } from "./session-thread-sort";
import type { SessionPayload } from "../types";

export type SessionFacetsData = Awaited<ReturnType<typeof fetchSessionFacets>>;

export function computerProfileCatalogs(
  labelSources: { sources: readonly SessionLabelSourceCatalog[] } | undefined,
  computerId: ComputerId
): SessionLabelSourceCatalog[] {
  if (!labelSources) return [];
  const normalized = normalizeComputerId(computerId);
  return labelSources.sources.filter(item => normalizeComputerId(item.computerId) === normalized);
}

export interface MultiProfileSortContext {
  computerFacets: SharedLabelFacet[];
  computerSortFacet: SharedLabelFacet | undefined;
  useCommonSortOrder: boolean;
}

/**
 * Computes sort facets restricted to one computer's own profiles so a scoped remote computer
 * keeps its own stored order when only one profile on that computer defines the sort group.
 */
export function resolveMultiProfileSortContext(
  catalogs: readonly SessionLabelSourceCatalog[],
  allFacets: readonly SharedLabelFacet[],
  computerId: ComputerId,
  sortGroup: SessionLabelViewState["sortGroup"] | undefined
): MultiProfileSortContext {
  const normalizedComputer = normalizeComputerId(computerId);
  const computerFacets = buildSharedLabelFacets(catalogs);
  const sortFacet = sortGroup ? findFacetByGroupRef(allFacets, sortGroup) : undefined;
  const directComputerFacet = sortGroup
    ? findFacetByGroupRef(computerFacets, sortGroup)
    : undefined;
  const computerSortFacet =
    directComputerFacet ??
    (sortFacet?.group && !sortFacet.ambiguousOnComputer
      ? computerFacets.find(
          f =>
            !f.ambiguousOnComputer &&
            f.group?.name_key === sortFacet.group?.name_key &&
            f.group?.mode === sortFacet.group?.mode
        )
      : undefined);
  const profilesWithSortGroup = computerSortFacet
    ? catalogs.filter(src =>
        computerSortFacet.bySource.has(sourceCatalogKey(normalizedComputer, src.profileId))
      ).length
    : 0;
  return {
    computerFacets,
    computerSortFacet,
    useCommonSortOrder: profilesWithSortGroup > 1,
  };
}

export interface ThreadUnit {
  sourceKey: string;
  rootId: string;
  root: SessionPayload;
  rows: SessionPayload[];
  sortTuple: CommonLabelSortTuple | null;
}

export function compareThreadUnits(
  a: ThreadUnit,
  b: ThreadUnit,
  sort: SessionListSort,
  locale: Locale = getLocale()
): number {
  if (a.sortTuple && b.sortTuple) {
    return compareCommonLabelSortTuples(a.sortTuple, b.sortTuple);
  }
  return compareSessionThreadUnits(
    { owner: a.root, ownerId: a.rootId, sourceKey: a.sourceKey },
    { owner: b.root, ownerId: b.rootId, sourceKey: b.sourceKey },
    sort,
    locale
  );
}

export function groupRowsIntoThreads(
  rows: readonly SessionPayload[],
  sourceKey: string,
  tupleOf: (root: SessionPayload) => CommonLabelSortTuple | null
): ThreadUnit[] {
  const byRoot = new Map<string, SessionPayload[]>();
  const order: string[] = [];
  for (const row of rows) {
    const rootId = row.label_root_id || row.id;
    let bucket = byRoot.get(rootId);
    if (!bucket) {
      bucket = [];
      byRoot.set(rootId, bucket);
      order.push(rootId);
    }
    bucket.push(row);
  }
  return order.map(rootId => {
    const members = byRoot.get(rootId)!;
    const root = members.find(row => row.id === rootId) ?? members[0]!;
    return {
      sourceKey,
      rootId,
      root,
      rows: members,
      sortTuple: tupleOf(root),
    };
  });
}

function emptyFacetCounts(): SessionFacetsData["facets"] {
  return {
    all: 0,
    needs_you: 0,
    working: 0,
    finished: 0,
    idle: 0,
    terminal_approvals: 0,
    instances_needing_attention: 0,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  };
}

function addFacetCounts(dst: SessionFacetsData["facets"], src: SessionFacetsData["facets"]): void {
  dst.all += src.all;
  dst.needs_you += src.needs_you;
  dst.working += src.working;
  dst.finished += src.finished;
  dst.idle += src.idle;
  dst.terminal_approvals += src.terminal_approvals;
  dst.instances_needing_attention += src.instances_needing_attention;
  dst.board.needs_you += src.board.needs_you;
  dst.board.working += src.board.working;
  dst.board.waiting += src.board.waiting;
  dst.board.in_review += src.board.in_review;
  dst.board.done += src.board.done;
}

export function mergeSessionFacetsResponses(
  responses: readonly SessionFacetsData[]
): SessionFacetsData {
  const totalFacets = emptyFacetCounts();
  const byWorkspace = new Map<string, SessionFacetsData["facets"]>();
  const byProfile = new Map<string, SessionFacetsData["facets"]>();
  let later = 0;

  for (const item of responses) {
    later += item.later ?? 0;
    addFacetCounts(totalFacets, item.facets);
    for (const row of item.by_workspace) {
      let existing = byWorkspace.get(row.workspace_id);
      if (!existing) {
        existing = emptyFacetCounts();
        byWorkspace.set(row.workspace_id, existing);
      }
      addFacetCounts(existing, row.facets);
    }
    for (const row of item.by_profile) {
      let existing = byProfile.get(row.profile_id);
      if (!existing) {
        existing = emptyFacetCounts();
        byProfile.set(row.profile_id, existing);
      }
      addFacetCounts(existing, row.facets);
    }
  }

  // One daemon answers every profile: its echo holds only when every response carries it.
  const echo = responses[0]?.instance_threads;
  const instanceThreads =
    echo && responses.every(item => item.instance_threads === echo) ? echo : undefined;
  return {
    facets: totalFacets,
    ...(instanceThreads ? { instance_threads: instanceThreads } : {}),
    by_workspace: [...byWorkspace.entries()].map(([workspace_id, facets]) => ({
      workspace_id,
      facets,
    })),
    by_profile: [...byProfile.entries()].map(([profile_id, facets]) => ({
      profile_id,
      facets,
    })),
    later,
  };
}
