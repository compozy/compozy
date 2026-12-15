import { describe, expect, it } from "vitest";

import type { SessionPayload } from "../../types";
import {
  isHeadConfirmedZeroBucket,
  isValidBoardLabelProjectionPage,
  mergeBoardOrderedEntries,
  scopeLabelBoardFilters,
} from "../session-board-label-query";
import { buildSharedLabelFacets } from "../session-labels-model";
import { compileLabelReadForSource } from "../session-labels-query-model";
import type { SessionLabelSourceCatalog } from "../session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../session-labels-view-state";

function makeSession(overrides: Partial<SessionPayload> & { id: string }): SessionPayload {
  return {
    name: overrides.id,
    status: "idle",
    agent_name: "claude",
    workspace_id: "ws-a",
    profile_name: "default",
    created_at: "2026-04-01T12:00:00Z",
    updated_at: "2026-04-01T12:00:00Z",
    ...overrides,
  } as SessionPayload;
}

describe("session-board-label-query", () => {
  it("Should preserve project workspace boundaries and zero-match empty remote reads without widening", () => {
    const remoteSource: Pick<SessionLabelSourceCatalog, "computerId" | "profileId"> = {
      computerId: "cmp_peer",
      profileId: "default",
    };
    const compiled = {
      impossible: false,
      blockedByCatalog: false,
      params: { include_labels: true, label_catalog_revision: "c2", label_sort_group: "g-area" },
      sourceGroupId: null,
      missingGroupingAxis: false,
      sourceSortGroupId: "g-area",
    };
    const matched = scopeLabelBoardFilters({
      source: remoteSource,
      scope: { kind: "project", workspaceId: "ws-local-a" },
      matchedWorkspaceIdsByComputer: new Map([["cmp_peer", ["ws-peer-a"]]]),
      baseFilters: { exclude_instance_main: true },
      compiled,
    });
    expect(matched.emptyRemoteMatch).toBe(false);
    expect(matched.filters.workspace_ids).toEqual(["ws-peer-a"]);
    expect(matched.filters.exclude_instance_main).toBe(true);
    expect(matched.filters.sort).toBe("label");

    const unmatched = scopeLabelBoardFilters({
      source: remoteSource,
      scope: { kind: "project", workspaceId: "ws-local-a" },
      matchedWorkspaceIdsByComputer: new Map([["cmp_peer", []]]),
      baseFilters: { exclude_instance_main: true },
      compiled,
    });
    expect(unmatched.emptyRemoteMatch).toBe(true);
  });

  it("Should reject malformed legacy thread responses missing label_root_id or label_sort_key", () => {
    expect(
      isValidBoardLabelProjectionPage(
        {
          sessions: [makeSession({ id: "child-without-root" })],
          ancestors: [],
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        },
        { requestedThreads: true }
      )
    ).toBe(false);

    expect(
      isValidBoardLabelProjectionPage(
        {
          sessions: [makeSession({ id: "root-1", label_root_id: "root-1" })],
          ancestors: [],
          page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "threads" },
        },
        { requestedThreads: true, requestedLabelSort: true }
      )
    ).toBe(false);

    expect(
      isValidBoardLabelProjectionPage(
        {
          sessions: [
            makeSession({
              id: "root-1",
              label_root_id: "root-1",
              label_sort_key: {
                value_id: "l-web",
                archived: false,
                position: 0,
                created_at: "2026-04-01T12:00:00Z",
                root_id: "root-1",
              },
            }),
          ],
          ancestors: [],
          page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "threads" },
          label_catalog_revision: "c2",
        },
        { requestedThreads: true, requestedLabelSort: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(true);
  });

  it("Should treat unknown or errored head buckets as non-zero and only suppress confirmed zeros", () => {
    expect(isHeadConfirmedZeroBucket(undefined, "l-1", false)).toBe(false);
    expect(
      isHeadConfirmedZeroBucket({ settled: false, error: false, missingAxis: false }, "l-1", false)
    ).toBe(false);
    expect(
      isHeadConfirmedZeroBucket({ settled: true, error: true, missingAxis: false }, "l-1", false)
    ).toBe(false);
    expect(
      isHeadConfirmedZeroBucket(
        { settled: true, error: false, missingAxis: false, buckets: undefined },
        "l-1",
        false
      )
    ).toBe(false);
    expect(
      isHeadConfirmedZeroBucket(
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [{ label_id: "l-urgent", total: 1 }],
        },
        "l-empty",
        false
      )
    ).toBe(true);
    expect(
      isHeadConfirmedZeroBucket(
        { settled: true, error: false, missingAxis: true, missingAxisTotal: 2 },
        null,
        true
      )
    ).toBe(false);
    expect(
      isHeadConfirmedZeroBucket(
        { settled: true, error: false, missingAxis: true, missingAxisTotal: 0 },
        null,
        true
      )
    ).toBe(true);
  });

  it("Should merge opposing multi-source label sort order and advance only the limiting source cursor", () => {
    const localCat: SessionLabelSourceCatalog = {
      computerId: "local",
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      revision: "c3",
      status: "ok",
      groups: [
        {
          id: "lg-area",
          name: "Area",
          name_key: "area",
          mode: "single",
          position: 0,
        },
      ],
      labels: [
        {
          id: "ll-web",
          group_id: "lg-area",
          name: "Web",
          name_key: "web",
          color: "#3B82F6",
          position: 0,
          archived: false,
        },
        {
          id: "ll-api",
          group_id: "lg-area",
          name: "API",
          name_key: "api",
          color: "#10B981",
          position: 1,
          archived: false,
        },
      ],
    };
    const peerCat: SessionLabelSourceCatalog = {
      computerId: "cmp_peer",
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      revision: "c3",
      status: "ok",
      groups: [
        {
          id: "pg-area",
          name: "Area",
          name_key: "area",
          mode: "single",
          position: 0,
        },
      ],
      labels: [
        {
          id: "pl-api",
          group_id: "pg-area",
          name: "API",
          name_key: "api",
          color: "#10B981",
          position: 0,
          archived: false,
        },
        {
          id: "pl-web",
          group_id: "pg-area",
          name: "Web",
          name_key: "web",
          color: "#3B82F6",
          position: 1,
          archived: false,
        },
      ],
    };
    const facets = buildSharedLabelFacets([localCat, peerCat]);
    const sortGroup = { computerId: "local" as const, profileId: "default", id: "lg-area" };

    // Local has [API] with cursor c-local; peer has [Web] with cursor c-peer.
    // Common order is Web (rank 0) -> API (rank 1), so peer's boundary (Web) is earlier than local's (API).
    const merged = mergeBoardOrderedEntries({
      entries: [
        {
          specKey: "local::default",
          computerId: "local",
          profileId: "default",
          sessions: [
            makeSession({
              id: "local-api",
              label_root_id: "local-api",
              label_sort_key: {
                value_id: "ll-api",
                archived: false,
                position: 1,
                created_at: "2026-04-01T12:00:00Z",
                root_id: "local-api",
              },
            }),
          ],
          hasMore: true,
          nextCursor: "cur-local-2",
        },
        {
          specKey: "cmp_peer::default",
          computerId: "cmp_peer",
          profileId: "default",
          sessions: [
            makeSession({
              id: "peer-web",
              label_root_id: "peer-web",
              label_sort_key: {
                value_id: "pl-web",
                archived: false,
                position: 0,
                created_at: "2026-04-01T11:00:00Z",
                root_id: "peer-web",
              },
            }),
          ],
          hasMore: true,
          nextCursor: "cur-peer-2",
        },
      ],
      sortGroup,
      facets,
      boardSort: "last_activity",
    });

    expect(merged.sessions.map(s => s.id)).toEqual(["peer-web"]);
    expect(merged.nextTarget).toEqual({
      specKey: "cmp_peer::default",
      computerId: "cmp_peer",
      cursor: "cur-peer-2",
    });
  });

  it("Should preserve historical archived label filters by source and ID without name equivalence after recreate", () => {
    const releaseOld = {
      id: "sl-release-old",
      group_id: null,
      name: "Release",
      name_key: "release",
      color: "#F97316",
      position: 0,
      archived: true,
    };
    const releaseNew = {
      id: "sl-release-new",
      group_id: null,
      name: "Release",
      name_key: "release",
      color: "#F97316",
      position: 0,
      archived: false,
    };
    const peerRelease = {
      id: "peer-release",
      group_id: null,
      name: "Release",
      name_key: "release",
      color: "#F97316",
      position: 0,
      archived: false,
    };

    const ref = { computerId: "local" as const, profileId: "default", id: "sl-release-old" };

    // 1) Archived while archivedLabels is still pending/empty AND a new active Release exists under a new ID.
    const localAfterRecreatePending: SessionLabelSourceCatalog = {
      computerId: "local",
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      revision: "c4",
      status: "ok",
      groups: [],
      labels: [releaseNew],
    };
    const peerCatalog: SessionLabelSourceCatalog = {
      computerId: "cmp_peer",
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      revision: "c2",
      status: "ok",
      groups: [],
      labels: [peerRelease],
    };
    const facetsPending = buildSharedLabelFacets([localAfterRecreatePending, peerCatalog]);

    const incLocalPending = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [ref] },
      facets: facetsPending,
      source: localAfterRecreatePending,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(incLocalPending.impossible).toBe(false);
    expect(incLocalPending.params.label).toEqual(["sl-release-old"]);

    const excLocalPending = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, exclude: [ref] },
      facets: facetsPending,
      source: localAfterRecreatePending,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(excLocalPending.params.exclude_label).toEqual(["sl-release-old"]);

    // Peer's active "Release" must NOT match the archived local ref by name!
    const incPeerPending = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [ref] },
      facets: facetsPending,
      source: peerCatalog,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(incPeerPending.impossible).toBe(true);
    const excPeerPending = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, exclude: [ref] },
      facets: facetsPending,
      source: peerCatalog,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(excPeerPending.params.exclude_label).toBeUndefined();

    // 2) With archivedLabels populated on local, behavior stays strictly source- & ID-bound.
    const localWithArchived: SessionLabelSourceCatalog = {
      ...localAfterRecreatePending,
      archivedLabels: [releaseOld],
    };
    const facetsVerified = buildSharedLabelFacets([localWithArchived, peerCatalog]);
    const incLocalVerified = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, include: [ref] },
      facets: facetsVerified,
      source: localWithArchived,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(incLocalVerified.impossible).toBe(false);
    expect(incLocalVerified.params.label).toEqual(["sl-release-old"]);
    const excLocalVerified = compileLabelReadForSource({
      view: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, exclude: [ref] },
      facets: facetsVerified,
      source: localWithArchived,
      mode: "list",
      useCommonSortOrder: false,
    });
    expect(excLocalVerified.params.exclude_label).toEqual(["sl-release-old"]);
  });
});
