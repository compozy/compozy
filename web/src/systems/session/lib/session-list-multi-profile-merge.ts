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

function parseTimestampMs(iso: string | undefined): number {
  if (!iso) return 0;
  const parsed = Date.parse(iso);
  return Number.isNaN(parsed) ? 0 : parsed;
}

export function compareThreadUnits(a: ThreadUnit, b: ThreadUnit, sort: SessionListSort): number {
  if (a.sortTuple && b.sortTuple) {
    return compareCommonLabelSortTuples(a.sortTuple, b.sortTuple);
  }
  if (sort === "name") {
    const left = (a.root.name ?? a.root.id).toLowerCase();
    const right = (b.root.name ?? b.root.id).toLowerCase();
    return left.localeCompare(right) || b.rootId.localeCompare(a.rootId);
  }
  if (sort === "created") {
    return (
      parseTimestampMs(b.root.created_at) - parseTimestampMs(a.root.created_at) ||
      b.rootId.localeCompare(a.rootId)
    );
  }
  return (
    parseTimestampMs(b.root.updated_at ?? b.root.created_at) -
      parseTimestampMs(a.root.updated_at ?? a.root.created_at) || b.rootId.localeCompare(a.rootId)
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

  return {
    facets: totalFacets,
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
