import { afterEach, describe, expect, it, vi } from "vitest";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { SessionPayload } from "../../types";
import {
  isHeadConfirmedZeroBucket,
  isValidBoardLabelProjectionPage,
  mergeBoardOrderedEntries,
  reconcileRemoteCreateRetry,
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

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should validate actual HTTP label-projection responses and reject missing metadata or plural units", async () => {
    const jsonResp = (body: unknown) =>
      new Response(JSON.stringify(body), {
        status: 200,
        headers: { "content-type": "application/json" },
      });
    const validContextualRoot = makeSession({
      id: "root-1",
      label_root_id: "root-1",
      label_sort_key: {
        value_id: "l-web",
        archived: false,
        position: 0,
        created_at: "2026-04-01T12:00:00Z",
        root_id: "root-1",
      },
    });
    const validChild = makeSession({
      id: "child-1",
      tree_parent_session_id: "root-1",
      label_root_id: "root-1",
      label_sort_key: {
        value_id: "l-web",
        archived: false,
        position: 0,
        created_at: "2026-04-01T12:00:00Z",
        root_id: "root-1",
      },
    });
    const validPayload = {
      sessions: [validChild],
      ancestors: [validContextualRoot],
      page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
      label_catalog_revision: "c2",
      label_buckets: [{ label_id: "l-web", total: 1 }],
    };

    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(jsonResp(validPayload));
    const livePage = await fetchSessionCatalogPage({
      all_workspaces: true,
      label_view: "threads",
      sort: "label",
      label_sort_group: "g-area",
      label_group_by: "g-area",
      label_catalog_revision: "c2",
    });
    expect(
      isValidBoardLabelProjectionPage(livePage, {
        requestedThreads: true,
        requestedLabelSort: true,
        requestedGroupBy: true,
        expectedCatalogRevision: "c2",
      })
    ).toBe(true);

    // Reject wrong plural unit ("threads") and missing unit.
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, page: { ...validPayload.page, unit: "threads" } },
        { requestedThreads: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, page: { has_more: false, next_cursor: "", limit: 50, total: 1 } },
        { requestedThreads: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);

    // Reject missing or mismatched label_catalog_revision and missing label_buckets.
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, label_catalog_revision: undefined },
        { requestedThreads: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, label_catalog_revision: "c9" },
        { requestedThreads: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, label_buckets: undefined },
        { requestedThreads: true, requestedGroupBy: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);

    // Reject missing label_root_id, child missing contextual root, and missing/invalid label_sort_key.
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, sessions: [makeSession({ id: "child-without-root" })], ancestors: [] },
        { requestedThreads: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, ancestors: [] },
        { requestedThreads: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        {
          ...validPayload,
          ancestors: [{ ...validContextualRoot, label_sort_key: undefined }],
        },
        { requestedThreads: true, requestedLabelSort: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        {
          ...validPayload,
          sessions: [{ ...validChild, label_sort_key: undefined }],
        },
        { requestedThreads: true, requestedLabelSort: true, expectedCatalogRevision: "c2" }
      )
    ).toBe(false);
  });

  it("Should require fresh matching snapshots and exact active ID in original Single group on Create and move retry", async () => {
    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });
    const baseInput = {
      workspaceId: "ws-remote",
      sessionId: "root-1",
      computerId: "cmp_omarchy" as const,
      computerName: "omarchy",
      profileId: "default",
      groupId: "og-prio",
      proposedName: "Normal",
      createdLabelId: "ol-normal",
    };
    const validGroup = {
      id: "og-prio",
      name: "Priority",
      name_key: "priority",
      mode: "single",
      position: 0,
    };
    const validLabel = {
      id: "ol-normal",
      group_id: "og-prio",
      name: "Normal",
      name_key: "normal",
      color: "#3B82F6",
      position: 2,
      archived: false,
    };
    const validRoot = {
      root_id: "root-1",
      revision: "r2",
      catalog_revision: "c9",
      label_ids: ["ol-urgent", "ol-other-cat"],
    };

    const runCase = async (rootHandler: () => Response, catalogHandler: () => Response) => {
      const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url =
          typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
        if (url.includes("/sessions/root-1/labels")) return rootHandler();
        return catalogHandler();
      });
      try {
        return await reconcileRemoteCreateRetry(baseInput);
      } finally {
        fetchMock.mockRestore();
      }
    };

    expect(
      (
        await runCase(
          () => jsonResp({ error: "unavailable" }, 503),
          () => jsonResp({ revision: "c9", groups: [validGroup], labels: [validLabel] })
        )
      ).ok
    ).toBe(false);

    expect(
      (
        await runCase(
          () => jsonResp(validRoot),
          () => jsonResp({ error: "unavailable" }, 503)
        )
      ).ok
    ).toBe(false);

    expect(
      (
        await runCase(
          () => jsonResp({ ...validRoot, catalog_revision: "c8" }),
          () => jsonResp({ revision: "c9", groups: [validGroup], labels: [validLabel] })
        )
      ).ok
    ).toBe(false);

    expect(
      (
        await runCase(
          () => jsonResp({ ...validRoot, root_id: "root-other" }),
          () => jsonResp({ revision: "c9", groups: [validGroup], labels: [validLabel] })
        )
      ).ok
    ).toBe(false);

    expect(
      (
        await runCase(
          () => jsonResp(validRoot),
          () =>
            jsonResp({
              revision: "c9",
              groups: [{ ...validGroup, mode: "multiple" }],
              labels: [validLabel],
            })
        )
      ).ok
    ).toBe(false);

    expect(
      (
        await runCase(
          () => jsonResp(validRoot),
          () =>
            jsonResp({
              revision: "c9",
              groups: [validGroup],
              labels: [{ ...validLabel, archived: true }],
            })
        )
      ).ok
    ).toBe(false);

    expect(
      (
        await runCase(
          () => jsonResp(validRoot),
          () =>
            jsonResp({
              revision: "c9",
              groups: [validGroup],
              labels: [{ ...validLabel, group_id: "og-other" }],
            })
        )
      ).ok
    ).toBe(false);

    expect(
      (
        await runCase(
          () => jsonResp(validRoot),
          () =>
            jsonResp({
              revision: "c9",
              groups: [validGroup],
              labels: [{ ...validLabel, id: "ol-normal-recreated" }],
            })
        )
      ).ok
    ).toBe(false);

    expect(
      await runCase(
        () => jsonResp(validRoot),
        () => jsonResp({ revision: "c9", groups: [validGroup], labels: [validLabel] })
      )
    ).toEqual({
      ok: true,
      labelId: "ol-normal",
      expectedRootRevision: "r2",
      expectedCatalogRevision: "c9",
    });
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
