import { afterEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { SessionPayload } from "../../types";
import {
  evaluateBoardLabelHeadQueries,
  isHeadConfirmedZeroBucket,
  isValidBoardLabelProjectionPage,
  mergeBoardOrderedEntries,
  reconcileRemoteCreateRetry,
  scopeLabelBoardFilters,
} from "../session-board-label-query";
import { buildSharedLabelFacets, sourceCatalogKey } from "../session-labels-model";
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
      label_buckets: [
        { label_id: "l-web", total: 1 },
        { label_id: null, total: 0 },
      ],
    };

    vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(jsonResp(validPayload));
    const liveFilters = {
      all_workspaces: true,
      label_view: "threads" as const,
      sort: "label" as const,
      label_sort_group: "g-area",
      label_group_by: "g-area",
      label_catalog_revision: "c2",
    };
    const livePage = await fetchSessionCatalogPage(liveFilters);
    expect(
      isValidBoardLabelProjectionPage(livePage, liveFilters, {
        expectedActiveLabelIds: ["l-web"],
      })
    ).toBe(true);
    // Reject omitted active label ID from expectedActiveLabelIds.
    expect(
      isValidBoardLabelProjectionPage(livePage, liveFilters, {
        expectedActiveLabelIds: ["l-web", "l-missing"],
      })
    ).toBe(false);

    const threadFilters = {
      label_view: "threads" as const,
      label_catalog_revision: "c2",
    };
    const sortedThreadFilters = {
      ...threadFilters,
      sort: "label" as const,
      label_sort_group: "g-area",
    };

    // Reject wrong plural unit ("threads") and missing unit.
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, page: { ...validPayload.page, unit: "threads" } },
        threadFilters
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, page: { has_more: false, next_cursor: "", limit: 50, total: 1 } },
        threadFilters
      )
    ).toBe(false);

    // Reject missing or mismatched label_catalog_revision and missing label_buckets.
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, label_catalog_revision: undefined },
        threadFilters
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, label_catalog_revision: "c9" },
        threadFilters
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, label_buckets: undefined },
        { ...threadFilters, label_group_by: "g-area" }
      )
    ).toBe(false);

    // Reject missing label_root_id, child missing contextual root, and missing/invalid label_sort_key.
    expect(
      isValidBoardLabelProjectionPage(
        { ...validPayload, sessions: [makeSession({ id: "child-without-root" })], ancestors: [] },
        threadFilters
      )
    ).toBe(false);
    expect(isValidBoardLabelProjectionPage({ ...validPayload, ancestors: [] }, threadFilters)).toBe(
      false
    );
    expect(
      isValidBoardLabelProjectionPage(
        {
          ...validPayload,
          ancestors: [{ ...validContextualRoot, label_sort_key: undefined }],
        },
        sortedThreadFilters
      )
    ).toBe(false);
    expect(
      isValidBoardLabelProjectionPage(
        {
          ...validPayload,
          sessions: [{ ...validChild, label_sort_key: undefined }],
        },
        sortedThreadFilters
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
    // Absent bucket ID or absent null entry is NEVER a confirmed zero; only explicit total: 0 or confirmedEmpty suppresses reads.
    expect(
      isHeadConfirmedZeroBucket(
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [
            { label_id: "l-urgent", total: 1 },
            { label_id: null, total: 0 },
          ],
        },
        "l-empty",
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
        null,
        true
      )
    ).toBe(false);
    expect(
      isHeadConfirmedZeroBucket(
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [
            { label_id: "l-urgent", total: 1 },
            { label_id: "l-empty", total: 0 },
            { label_id: null, total: 0 },
          ],
        },
        "l-empty",
        false
      )
    ).toBe(true);
    expect(
      isHeadConfirmedZeroBucket(
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [
            { label_id: "l-urgent", total: 1 },
            { label_id: null, total: 0 },
          ],
        },
        null,
        true
      )
    ).toBe(true);
    expect(
      isHeadConfirmedZeroBucket(
        {
          settled: true,
          error: false,
          confirmedEmpty: true,
          missingAxis: false,
          buckets: [],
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

  it("Should reject incomplete board head label_buckets (omitted active ID, missing null, duplicates, unsafe totals) while keeping explicit-zero optimization and archived/missing-axis support", () => {
    const prioCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      revision: "c5",
      status: "ok",
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#EF4444",
          position: 0,
          archived: false,
        },
        {
          id: "ll-low",
          group_id: "lg-prio",
          name: "Low",
          name_key: "low",
          color: "#3B82F6",
          position: 1,
          archived: false,
        },
      ],
    };
    const sk = sourceCatalogKey(LOCAL_COMPUTER_ID, "default");
    const headSpec = {
      src: prioCatalog,
      sk,
      compiled: {
        impossible: false,
        blockedByCatalog: false,
        params: {
          include_labels: true,
          label_catalog_revision: "c5",
          label_view: "threads" as const,
          label_group_by: "lg-prio",
        },
        sourceGroupId: "lg-prio",
        missingGroupingAxis: false,
        sourceSortGroupId: null,
      },
      filters: {
        include_labels: true,
        label_catalog_revision: "c5",
        label_view: "threads" as const,
        label_group_by: "lg-prio",
        limit: 1,
      },
      emptyRemoteMatch: false,
      enabled: true,
    };

    // 1. Omitted active ID (Priority has High + Low, peer returns only Low=1 + null=0) -> unavailable!
    const omittedActive = evaluateBoardLabelHeadQueries(
      [headSpec],
      [
        {
          isLoading: false,
          isError: false,
          data: {
            sessions: [],
            label_catalog_revision: "c5",
            label_buckets: [
              { label_id: "ll-low", total: 1 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
          },
        },
      ]
    );
    expect(omittedActive.headFailedSources).toEqual([prioCatalog]);
    expect(omittedActive.sourceBuckets.has(sk)).toBe(false);
    expect(
      isHeadConfirmedZeroBucket(omittedActive.headStatusBySource.get(sk), "ll-high", false)
    ).toBe(false);

    // 2. Missing explicit null bucket -> unavailable!
    const missingNull = evaluateBoardLabelHeadQueries(
      [headSpec],
      [
        {
          isLoading: false,
          isError: false,
          data: {
            sessions: [],
            label_catalog_revision: "c5",
            label_buckets: [
              { label_id: "ll-high", total: 0 },
              { label_id: "ll-low", total: 1 },
            ],
            page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
          },
        },
      ]
    );
    expect(missingNull.headFailedSources).toEqual([prioCatalog]);
    expect(isHeadConfirmedZeroBucket(missingNull.headStatusBySource.get(sk), null, true)).toBe(
      false
    );

    // 3. Complete buckets with explicit total: 0 + legitimate archived bucket + explicit null -> valid!
    const complete = evaluateBoardLabelHeadQueries(
      [headSpec],
      [
        {
          isLoading: false,
          isError: false,
          data: {
            sessions: [],
            label_catalog_revision: "c5",
            label_buckets: [
              { label_id: "ll-high", total: 0 },
              { label_id: "ll-low", total: 1 },
              {
                label_id: "ll-arch",
                total: 2,
                archived_label: {
                  id: "ll-arch",
                  group_id: "lg-prio",
                  name: "Legacy",
                  name_key: "legacy",
                  color: "#6B7280",
                  position: 2,
                  archived: true,
                },
              },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, next_cursor: "", limit: 1, unit: "thread" },
          },
        },
      ]
    );
    expect(complete.headFailedSources).toEqual([]);
    expect(complete.sourceBuckets.get(sk)).toHaveLength(4);
    expect(isHeadConfirmedZeroBucket(complete.headStatusBySource.get(sk), "ll-high", false)).toBe(
      true
    );
    expect(isHeadConfirmedZeroBucket(complete.headStatusBySource.get(sk), "ll-low", false)).toBe(
      false
    );
    expect(isHeadConfirmedZeroBucket(complete.headStatusBySource.get(sk), null, true)).toBe(true);

    // 4. Missing-axis source preserves page.total semantics without requiring label_buckets.
    const missingAxisCatalog: SessionLabelSourceCatalog = {
      ...prioCatalog,
      computerId: "cmp_plain",
      groups: [],
      labels: [],
    };
    const skPlain = sourceCatalogKey("cmp_plain", "default");
    const missingAxisResult = evaluateBoardLabelHeadQueries(
      [
        {
          src: missingAxisCatalog,
          sk: skPlain,
          compiled: {
            impossible: false,
            blockedByCatalog: false,
            params: {
              include_labels: true,
              label_catalog_revision: "c5",
              label_view: "threads",
            },
            sourceGroupId: null,
            missingGroupingAxis: true,
            sourceSortGroupId: null,
          },
          filters: {
            include_labels: true,
            label_catalog_revision: "c5",
            label_view: "threads" as const,
            skip_total: false,
            limit: 1,
          },
          emptyRemoteMatch: false,
          enabled: true,
        },
      ],
      [
        {
          isLoading: false,
          isError: false,
          data: {
            sessions: [],
            label_catalog_revision: "c5",
            page: { has_more: false, next_cursor: "", limit: 1, total: 0, unit: "thread" },
          },
        },
      ]
    );
    expect(missingAxisResult.headFailedSources).toEqual([]);
    expect(missingAxisResult.missingAxisTotals.get(skPlain)).toBe(0);
    expect(
      isHeadConfirmedZeroBucket(missingAxisResult.headStatusBySource.get(skPlain), null, true)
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

  it("Should merge board label-column cards by shared comparator across reversed Name vs update, Attention, label_last_activity_at, exact ties, single source, and Together limit=1 pagination", () => {
    const skLocal = sourceCatalogKey(LOCAL_COMPUTER_ID, "default");
    const skPeer = sourceCatalogKey("cmp_peer", "default");

    // 1. Single source: reversed Name vs updated_at (old Alpha vs newly updated Zulu) sorts by Name ASC.
    const alphaOld = makeSession({
      id: "s-alpha",
      name: "Alpha",
      created_at: "2026-12-01T08:00:00.000000000Z",
      updated_at: "2026-12-01T09:00:00.000000000Z",
      label_root_id: "s-alpha",
    });
    const zuluRecent = makeSession({
      id: "s-zulu",
      name: "Zulu",
      created_at: "2026-12-10T08:00:00.000000000Z",
      updated_at: "2026-12-10T15:00:00.000000000Z",
      label_root_id: "s-zulu",
    });
    const singleByName = mergeBoardOrderedEntries({
      entries: [
        {
          specKey: skLocal,
          computerId: LOCAL_COMPUTER_ID,
          profileId: "default",
          sessions: [zuluRecent, alphaOld],
          hasMore: true,
          nextCursor: "cur-single-2",
        },
      ],
      sortGroup: null,
      facets: [],
      boardSort: "name",
    });
    expect(singleByName.sessions.map(s => s.id)).toEqual(["s-alpha", "s-zulu"]);
    expect(singleByName.nextTarget?.cursor).toBe("cur-single-2");

    // 2. Single source with sortGroup active preserves server stored label order untouched.
    const singleLabelSort = mergeBoardOrderedEntries({
      entries: [
        {
          specKey: skLocal,
          computerId: LOCAL_COMPUTER_ID,
          profileId: "default",
          sessions: [zuluRecent, alphaOld],
          hasMore: false,
          nextCursor: null,
        },
      ],
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
      facets: [],
      boardSort: "name",
    });
    expect(singleLabelSort.sessions.map(s => s.id)).toEqual(["s-zulu", "s-alpha"]);

    // 3. Together multi-source: Attention 3-band order + exact nanosecond ties + ownerId DESC.
    const equalTs = "2026-12-10T10:00:00.123456789Z";
    const localDone = makeSession({
      id: "l-done",
      name: "Beta",
      badge: "done",
      created_at: equalTs,
      updated_at: "2026-12-10T09:00:00.000000000Z",
      label_root_id: "l-done",
    });
    const localRunning = makeSession({
      id: "l-run",
      name: "Alpha",
      badge: "running",
      created_at: "2026-12-10T12:00:00.000000000Z",
      updated_at: "2026-12-10T12:00:00.000000000Z",
      label_root_id: "l-run",
    });
    const peerNeeds = makeSession({
      id: "p-needs",
      computerId: "cmp_peer",
      name: "Gamma",
      badge: "waiting-for-input",
      attention_changed_at: equalTs,
      created_at: "2026-12-10T08:00:00.000000000Z",
      updated_at: "2026-12-10T08:00:00.000000000Z",
      label_root_id: "p-needs",
    });
    const attnPage1 = mergeBoardOrderedEntries({
      entries: [
        {
          specKey: skLocal,
          computerId: LOCAL_COMPUTER_ID,
          profileId: "default",
          sessions: [localDone],
          hasMore: true,
          nextCursor: "cur-l-2",
        },
        {
          specKey: skPeer,
          computerId: "cmp_peer",
          profileId: "default",
          sessions: [peerNeeds],
          hasMore: false,
          nextCursor: null,
        },
      ],
      sortGroup: null,
      facets: [],
      boardSort: "attention",
    });
    expect(attnPage1.sessions.map(s => s.id)).toEqual(["p-needs", "l-done"]);
    expect(attnPage1.nextTarget).toEqual({
      specKey: skLocal,
      computerId: LOCAL_COMPUTER_ID,
      cursor: "cur-l-2",
    });

    const attnFull = mergeBoardOrderedEntries({
      entries: [
        {
          specKey: skLocal,
          computerId: LOCAL_COMPUTER_ID,
          profileId: "default",
          sessions: [localDone, localRunning],
          hasMore: false,
          nextCursor: null,
        },
        {
          specKey: skPeer,
          computerId: "cmp_peer",
          profileId: "default",
          sessions: [peerNeeds],
          hasMore: false,
          nextCursor: null,
        },
      ],
      sortGroup: null,
      facets: [],
      boardSort: "attention",
    });
    expect(attnFull.sessions.map(s => s.id)).toEqual(["p-needs", "l-done", "l-run"]);

    // 4. Together Name paged (limit=1) vs full equivalence + settled label_last_activity_at + manual fallback.
    const localAlpha = makeSession({
      id: "l-alpha",
      name: "Alpha",
      created_at: equalTs,
      updated_at: "2026-12-10T08:00:00.000000000Z",
      label_last_activity_at: "2026-12-10T10:00:00.000000001Z",
      label_root_id: "l-alpha",
    });
    const localZulu = makeSession({
      id: "l-zulu",
      name: "Zulu",
      created_at: equalTs,
      updated_at: "2026-12-10T15:00:00.000000000Z",
      label_last_activity_at: "2026-12-10T09:00:00.000000000Z",
      label_root_id: "l-zulu",
    });
    const peerMiddle = makeSession({
      id: "p-middle",
      computerId: "cmp_peer",
      name: "Middle",
      created_at: equalTs,
      updated_at: "2026-12-10T11:00:00.000000000Z",
      label_last_activity_at: "2026-12-10T11:00:00.000000000Z",
      label_root_id: "p-middle",
    });
    const namePage1 = mergeBoardOrderedEntries({
      entries: [
        {
          specKey: skLocal,
          computerId: LOCAL_COMPUTER_ID,
          profileId: "default",
          sessions: [localAlpha],
          hasMore: true,
          nextCursor: "cur-l-name-2",
        },
        {
          specKey: skPeer,
          computerId: "cmp_peer",
          profileId: "default",
          sessions: [peerMiddle],
          hasMore: false,
          nextCursor: null,
        },
      ],
      sortGroup: null,
      facets: [],
      boardSort: "name",
    });
    // local's boundary is "Alpha" < "Middle", so peer's "Middle" is held until local advances!
    expect(namePage1.sessions.map(s => s.id)).toEqual(["l-alpha"]);
    expect(namePage1.nextTarget?.cursor).toBe("cur-l-name-2");

    const nameFull = mergeBoardOrderedEntries({
      entries: [
        {
          specKey: skLocal,
          computerId: LOCAL_COMPUTER_ID,
          profileId: "default",
          sessions: [localAlpha, localZulu],
          hasMore: false,
          nextCursor: null,
        },
        {
          specKey: skPeer,
          computerId: "cmp_peer",
          profileId: "default",
          sessions: [peerMiddle],
          hasMore: false,
          nextCursor: null,
        },
      ],
      sortGroup: null,
      facets: [],
      boardSort: "name",
    });
    expect(nameFull.sessions.map(s => s.id)).toEqual(["l-alpha", "p-middle", "l-zulu"]);

    // Manual fallback uses last_activity (ranking by label_last_activity_at over newer metadata updated_at).
    const manualFallback = mergeBoardOrderedEntries({
      entries: [
        {
          specKey: skLocal,
          computerId: LOCAL_COMPUTER_ID,
          profileId: "default",
          sessions: [localAlpha, localZulu],
          hasMore: false,
          nextCursor: null,
        },
        {
          specKey: skPeer,
          computerId: "cmp_peer",
          profileId: "default",
          sessions: [peerMiddle],
          hasMore: false,
          nextCursor: null,
        },
      ],
      sortGroup: null,
      facets: [],
      boardSort: "manual",
    });
    expect(manualFallback.sessions.map(s => s.id)).toEqual(["p-middle", "l-alpha", "l-zulu"]);
  });

  it("Should validate label_view=rows label-sorted pages omitting page.unit (empty, root, and child row with contextual root)", () => {
    const rowsSortedQuery = {
      include_labels: true,
      label_view: "rows" as const,
      sort: "label" as const,
      label_sort_group: "g-prio",
      label_catalog_revision: "c4",
    };
    const rootSession = makeSession({
      id: "root-1",
      label_root_id: "root-1",
      label_sort_key: {
        value_id: "l-high",
        archived: false,
        position: 0,
        created_at: "2026-04-01T12:00:00Z",
        root_id: "root-1",
      },
    });
    const childSession = makeSession({
      id: "child-1",
      tree_parent_session_id: "root-1",
      label_root_id: "root-1",
      label_sort_key: {
        value_id: "l-high",
        archived: false,
        position: 0,
        created_at: "2026-04-01T12:00:00Z",
        root_id: "root-1",
      },
    });

    // Empty rows page omitting page.unit is valid.
    expect(
      isValidBoardLabelProjectionPage(
        {
          sessions: [],
          ancestors: [],
          label_catalog_revision: "c4",
          page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
        },
        rowsSortedQuery
      )
    ).toBe(true);

    // Populated root row omitting page.unit is valid.
    expect(
      isValidBoardLabelProjectionPage(
        {
          sessions: [rootSession],
          ancestors: [],
          label_catalog_revision: "c4",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        },
        rowsSortedQuery
      )
    ).toBe(true);

    // Individual child row omitting page.unit is valid when contextual root owner + sort key are present in ancestors.
    expect(
      isValidBoardLabelProjectionPage(
        {
          sessions: [childSession],
          ancestors: [rootSession],
          label_catalog_revision: "c4",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        },
        rowsSortedQuery
      )
    ).toBe(true);

    // Individual child row missing its contextual root owner is rejected under label sort.
    expect(
      isValidBoardLabelProjectionPage(
        {
          sessions: [childSession],
          ancestors: [],
          label_catalog_revision: "c4",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        },
        rowsSortedQuery
      )
    ).toBe(false);

    // Thread mode still rejects omitted page.unit.
    expect(
      isValidBoardLabelProjectionPage(
        {
          sessions: [rootSession],
          ancestors: [],
          label_catalog_revision: "c4",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        },
        { ...rowsSortedQuery, label_view: "threads" }
      )
    ).toBe(false);
  });
});
