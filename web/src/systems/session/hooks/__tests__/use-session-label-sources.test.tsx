// Suite: Verified owner archived catalog contract, scoped archive verification, and source health
// Invariant: Archived verification validates the archived page contract (boolean has_more, archived
//            entries, consistent revision) with no periodic polling; planBoardLabelDrop requires
//            positive verified status, matching revision, and server name_key before remote_create;
//            unavailable/denied/failed peers never issue catalog requests or leak stale choices.
// Owning layer: hooks & lib (systems/session/hooks, systems/session/lib)
import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import { SessionsBoardLabelColumns } from "../../components/session-board/sessions-board-label-columns";
import {
  buildBoardLabelColumns,
  isArchivedCatalogVerifiedForRevision,
  planBoardLabelDrop,
} from "../../lib/session-board-label-columns";
import { sessionKeys } from "../../lib/query-keys";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import {
  fetchVerifiedArchivedLabels,
  invalidateSessionLabelCatalog,
} from "../../lib/session-labels-query-options";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import { useSessionLabelSources } from "../use-session-label-sources";

function jsonResp(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

function makeComputerSource(
  overrides: Partial<ComputerSessionsSource> & { key: string; name: string }
): ComputerSessionsSource {
  const isLocal = overrides.key === LOCAL_COMPUTER_ID;
  return {
    isLocal,
    computer: isLocal
      ? LOCAL_COMPUTER
      : makeComputerFixture({ id: overrides.key, name: overrides.name, status: "connected" }),
    read: "ok",
    detail: isLocal ? "This computer" : "via LAN",
    canOperate: true,
    canCreate: true,
    facets: undefined,
    count: 1,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: vi.fn(),
    profiles: [{ id: "default", name: "default", archived: false }],
    ...overrides,
  };
}

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <UIProvider reducedMotion="never" skipAnimations>
        {children}
      </UIProvider>
    </QueryClientProvider>
  );
}

const LOCAL_GROUPS = [
  { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single" as const, position: 0 },
];
const LOCAL_ACTIVE_LABELS = [
  {
    id: "ll-urgent",
    name: "Urgent",
    name_key: "urgent",
    color: "#EF4444",
    group_id: "lg-prio",
    position: 0,
    archived: false,
  },
  {
    id: "ll-normal",
    name: "Normal",
    name_key: "normal",
    color: "#3B82F6",
    group_id: "lg-prio",
    position: 1,
    archived: false,
  },
];

const OMARCHY_GROUPS = [
  { id: "og-prio", name: "Priority", name_key: "priority", mode: "single" as const, position: 0 },
];
const OMARCHY_ACTIVE_LABELS = [
  {
    id: "ol-urgent",
    name: "Urgent",
    name_key: "urgent",
    color: "#EF4444",
    group_id: "og-prio",
    position: 0,
    archived: false,
  },
];

function BoardWithRealSources({
  multiSources,
}: {
  multiSources: readonly ComputerSessionsSource[];
}) {
  const groupRef = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };
  const labelView = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef };
  const labelSources = useSessionLabelSources({ multiSources, labelView });
  return (
    <SessionsBoardLabelColumns
      scope={{ kind: "all" }}
      lens={{ profile: "default" }}
      computerId="cmp_omarchy"
      labelView={labelView}
      labelSources={labelSources}
      onLabelViewChange={vi.fn()}
      onToggleFold={vi.fn()}
      workspaceNameOf={() => null}
      onOpen={vi.fn()}
    />
  );
}

describe("Verified owner archived catalog contract (UT-007)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should refuse Create and move via both keyboard menu and drag when Normal is unused and archived on page 2 of the peer catalog (zero POST/PATCH)", async () => {
    const user = userEvent.setup();
    const requests: Array<{ url: string; method: string }> = [];
    const omarchyRoot = {
      ...primarySessionFixture,
      id: "root-omarchy",
      name: "Remote root session",
      workspace_id: "ws-remote",
      profile_name: "default",
      computerId: "cmp_omarchy",
      label_root_id: "root-omarchy",
      label_revision: "r4",
      session_labels: [OMARCHY_ACTIVE_LABELS[0]!],
    };

    vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      requests.push({ url, method });

      if (url.includes("/api/profiles")) return jsonResp([{ id: "default", name: "default" }]);
      if (url.includes("/agents/instances")) return jsonResp({ instances: [] });
      if (url.includes("/c/cmp_omarchy/api/session-labels") && method === "GET") {
        if (url.includes("archived=true")) {
          if (url.includes("cursor=arch-page-2")) {
            return jsonResp({
              revision: "c7",
              groups: OMARCHY_GROUPS,
              labels: [
                {
                  id: "ol-normal-archived",
                  name: "Normal",
                  name_key: "normal",
                  color: "#3B82F6",
                  group_id: "og-prio",
                  position: 2,
                  archived: true,
                },
              ],
              page: { limit: 100, has_more: false, next_cursor: "" },
            });
          }
          return jsonResp({
            revision: "c7",
            groups: OMARCHY_GROUPS,
            labels: [
              {
                id: "ol-legacy-archived",
                name: "Legacy",
                name_key: "legacy",
                color: "#64748B",
                group_id: "og-prio",
                position: 1,
                archived: true,
              },
            ],
            page: { limit: 100, has_more: true, next_cursor: "arch-page-2" },
          });
        }
        return jsonResp({
          revision: "c7",
          groups: OMARCHY_GROUPS,
          labels: OMARCHY_ACTIVE_LABELS,
        });
      }
      if (url.includes("/api/session-labels") && method === "GET") {
        if (url.includes("archived=true")) {
          return jsonResp({
            revision: "c3",
            groups: LOCAL_GROUPS,
            labels: [],
            page: { limit: 100, has_more: false, next_cursor: "" },
          });
        }
        return jsonResp({ revision: "c3", groups: LOCAL_GROUPS, labels: LOCAL_ACTIVE_LABELS });
      }
      if (url.includes("/c/cmp_omarchy/api/sessions") && method === "GET") {
        if (url.includes("label_bucket=ol-urgent")) {
          return jsonResp({
            sessions: [omarchyRoot],
            ancestors: [],
            label_catalog_revision: "c7",
            page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
            label_buckets: [
              { label_id: "ol-urgent", total: 1 },
              { label_id: null, total: 0 },
            ],
          });
        }
        return jsonResp({
          sessions: [],
          ancestors: [],
          label_catalog_revision: "c7",
          page: { has_more: false, next_cursor: "", limit: 50, total: 0, unit: "thread" },
          label_buckets: [
            { label_id: "ol-urgent", total: 1 },
            { label_id: null, total: 0 },
          ],
        });
      }
      return jsonResp({});
    });

    const multiSources = [
      makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
      makeComputerSource({ key: "cmp_omarchy", name: "omarchy" }),
    ];
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    render(<BoardWithRealSources multiSources={multiSources} />, { wrapper: wrap(qc) });

    const card = await screen.findByTestId("board-label-card-root-omarchy");
    await waitFor(() =>
      expect(requests.some(r => r.url.includes("cursor=arch-page-2"))).toBe(true)
    );

    const moveTrigger = screen.getByTestId("board-label-card-move-root-omarchy");
    moveTrigger.focus();
    await user.keyboard("{Enter}");
    expect(
      await screen.findByTestId("board-label-card-move-root-omarchy-to-none")
    ).toBeInTheDocument();
    expect(
      screen.queryByTestId("board-label-card-move-root-omarchy-to-ll-normal")
    ).not.toBeInTheDocument();
    await user.keyboard("{Escape}");

    const normalColumn = screen.getByTestId("board-label-column-ll-normal");
    fireEvent.dragStart(card, { dataTransfer: { effectAllowed: "", setData: vi.fn() } });
    fireEvent.dragOver(normalColumn);
    fireEvent.drop(normalColumn);

    expect(
      await screen.findByText(/"Normal" is archived in Priority on omarchy\./i)
    ).toBeInTheDocument();
    expect(screen.queryByText(/Create Normal on omarchy/i)).not.toBeInTheDocument();
    expect(requests.filter(r => r.method === "POST" || r.method === "PATCH")).toHaveLength(0);

    qc.clear();
  });

  it("Should require positive verification, reject bare [] without verification, and match server name_key across Unicode case folding (Straße vs STRASSE)", () => {
    const localCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c3",
      groups: LOCAL_GROUPS,
      labels: [
        ...LOCAL_ACTIVE_LABELS,
        {
          id: "ll-strasse",
          name: "Straße",
          name_key: "strasse",
          color: "#8B5CF6",
          group_id: "lg-prio",
          position: 2,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsRevision: "c3",
      archivedLabelsStatus: "verified",
      status: "ok",
      canManage: true,
    };
    const omarchyBase: SessionLabelSourceCatalog = {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "default",
      profileName: "default",
      revision: "c7",
      groups: OMARCHY_GROUPS,
      labels: OMARCHY_ACTIVE_LABELS,
      status: "ok",
      canManage: true,
    };
    const facets = buildSharedLabelFacets([localCatalog, omarchyBase]);
    const prioFacet = facets.find(f => f.group?.name_key === "priority")!;
    const groupRef = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };
    const columns = buildBoardLabelColumns({ facet: prioFacet, groupRef });
    const normalCol = columns.find(c => c.label === "Normal")!;
    const strasseCol = columns.find(c => c.label === "Straße")!;
    expect(strasseCol.nameKey).toBe("strasse");

    const omarchyRoot = {
      ...primarySessionFixture,
      id: "root-omarchy",
      computerId: "cmp_omarchy",
      profile_name: "default",
      label_root_id: "root-omarchy",
      label_revision: "r4",
      session_labels: [OMARCHY_ACTIVE_LABELS[0]!],
    };

    // Bare archivedLabels: [] with neither verified status nor revision MUST be refused.
    const bareEmpty: SessionLabelSourceCatalog = { ...omarchyBase, archivedLabels: [] };
    expect(isArchivedCatalogVerifiedForRevision(bareEmpty)).toBe(false);
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: bareEmpty,
        destinationGroupFacet: prioFacet,
        targetColumn: normalCol,
      }).kind
    ).toBe("refuse");

    // Revision mismatch MUST be refused.
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: {
          ...omarchyBase,
          archivedLabels: [],
          archivedLabelsRevision: "c6",
          archivedLabelsStatus: "verified",
        },
        destinationGroupFacet: prioFacet,
        targetColumn: normalCol,
      }).kind
    ).toBe("refuse");

    // Server name_key "strasse" for "Straße" matches archived "STRASSE" (name_key "strasse") in Priority.
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: {
          ...omarchyBase,
          archivedLabels: [
            {
              id: "ol-strasse-arch",
              name: "STRASSE",
              name_key: "strasse",
              color: "#64748B",
              group_id: "og-prio",
              position: 1,
              archived: true,
            },
          ],
          archivedLabelsRevision: "c7",
          archivedLabelsStatus: "verified",
        },
        destinationGroupFacet: prioFacet,
        targetColumn: strasseCol,
      })
    ).toMatchObject({ kind: "refuse", reason: expect.stringContaining("Straße") });

    // Positively verified empty archive at matching revision c7 permits remote_create.
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: {
          ...omarchyBase,
          archivedLabels: [],
          archivedLabelsRevision: "c7",
          archivedLabelsStatus: "verified",
        },
        destinationGroupFacet: prioFacet,
        targetColumn: normalCol,
      })
    ).toMatchObject({ kind: "remote_create", proposedName: "Normal", catalogRevision: "c7" });
  });

  it("Should reject missing paging metadata, non-archived entries, and mid-scan revision drift in fetchVerifiedArchivedLabels", async () => {
    let mode: "missing-page" | "non-archived" | "drift" = "missing-page";

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (mode === "missing-page") {
        // Active-only 200 without `page.has_more` must NOT be accepted as proof of absence.
        return jsonResp({ revision: "c7", groups: OMARCHY_GROUPS, labels: [] });
      }
      if (mode === "non-archived") {
        return jsonResp({
          revision: "c7",
          groups: OMARCHY_GROUPS,
          labels: OMARCHY_ACTIVE_LABELS,
          page: { limit: 100, has_more: false, next_cursor: "" },
        });
      }
      if (url.includes("cursor=p2")) {
        return jsonResp({
          revision: "c8",
          groups: OMARCHY_GROUPS,
          labels: [],
          page: { limit: 100, has_more: false, next_cursor: "" },
        });
      }
      return jsonResp({
        revision: "c7",
        groups: OMARCHY_GROUPS,
        labels: [],
        page: { limit: 100, has_more: true, next_cursor: "p2" },
      });
    });

    await expect(
      fetchVerifiedArchivedLabels({
        profile: "default",
        computerId: "cmp_omarchy",
        expectedRevision: "c7",
      })
    ).rejects.toMatchObject({ labelCode: "session_labels_unavailable" });

    mode = "non-archived";
    await expect(
      fetchVerifiedArchivedLabels({
        profile: "default",
        computerId: "cmp_omarchy",
        expectedRevision: "c7",
      })
    ).rejects.toMatchObject({ labelCode: "session_labels_unavailable" });

    mode = "drift";
    await expect(
      fetchVerifiedArchivedLabels({
        profile: "default",
        computerId: "cmp_omarchy",
        expectedRevision: "c7",
      })
    ).rejects.toMatchObject({ labelCode: "session_label_stale" });
  });

  it("Should scope archive reads to activation, reuse by revision, refetch on revision change, and discard cached success after a denied refetch", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    let activeRev = "c1";
    let denyArchive = false;
    let archivedCalls = 0;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/profiles")) return jsonResp([{ id: "default", name: "default" }]);
      if (url.includes("/api/session-labels") && url.includes("archived=true")) {
        archivedCalls += 1;
        if (denyArchive) {
          return jsonResp({ code: "session_label_forbidden", error: "denied" }, 403);
        }
        return jsonResp({
          revision: activeRev,
          groups: LOCAL_GROUPS,
          labels: [
            {
              id: "l-release-old",
              name: "Release",
              name_key: "release",
              color: "#10B981",
              group_id: null,
              position: 0,
              archived: true,
            },
          ],
          page: { limit: 100, has_more: false, next_cursor: "" },
        });
      }
      if (url.includes("/api/session-labels")) {
        return jsonResp({
          revision: activeRev,
          groups: LOCAL_GROUPS,
          labels: [
            ...LOCAL_ACTIVE_LABELS,
            {
              id: "l-release-new",
              name: "Release",
              name_key: "release",
              color: "#3B82F6",
              group_id: null,
              position: 2,
              archived: false,
            },
          ],
        });
      }
      return jsonResp({});
    });

    // 1. Ordinary browsing: ZERO archived catalog requests.
    const { result, rerender } = renderHook(options => useSessionLabelSources(options), {
      initialProps: {
        enabled: true,
        includeArchived: false,
        labelView: null as typeof DEFAULT_SESSION_LABEL_VIEW_STATE | null,
      },
      wrapper: wrap(qc),
    });

    await waitFor(() => expect(result.current.sources[0]?.status).toBe("ok"));
    expect(archivedCalls).toBe(0);
    expect(result.current.sources[0]?.archivedLabelsStatus).toBe("idle");

    // 2. Activating a historical archived filter ref triggers exactly 1 archived read and keeps archived ID distinct from recreated same-name active label.
    const historicalView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      exclude: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "l-release-old" }],
    };
    rerender({ enabled: true, includeArchived: false, labelView: historicalView });

    await waitFor(() => expect(result.current.sources[0]?.archivedLabelsStatus).toBe("verified"));
    expect(archivedCalls).toBe(1);
    const ungrouped = result.current.facets.find(f => f.group === null)!;
    expect(ungrouped.options.find(o => o.anchor.id === "l-release-old")?.archived).toBe(true);
    expect(ungrouped.options.find(o => o.anchor.id === "l-release-new")?.archived).toBe(false);

    // 3. Re-rendering at the same revision reuses the verified snapshot (still 1 call).
    rerender({ enabled: true, includeArchived: true, labelView: historicalView });
    expect(archivedCalls).toBe(1);

    // The closed list releases both observers without discarding the verified revision.
    const catalogs = qc
      .getQueryCache()
      .findAll({ queryKey: sessionKeys.labelCatalogs() })
      .filter(query => query.getObserversCount() > 0);
    expect(catalogs).toHaveLength(2);
    rerender({ enabled: false, includeArchived: true, labelView: historicalView });
    expect(catalogs.every(query => query.getObserversCount() === 0)).toBe(true);
    expect(result.current.facets).toHaveLength(0);
    rerender({ enabled: true, includeArchived: true, labelView: historicalView });
    await waitFor(() => expect(result.current.sources[0]?.archivedLabelsStatus).toBe("verified"));
    expect(archivedCalls).toBe(1);

    // 4. Advancing the catalog revision fetches a fresh verified archived snapshot for c2.
    activeRev = "c2";
    await act(async () => {
      await invalidateSessionLabelCatalog(qc, "default", LOCAL_COMPUTER_ID);
    });
    await waitFor(() => expect(result.current.sources[0]?.archivedLabelsRevision).toBe("c2"));
    expect(archivedCalls).toBe(2);

    // 5. A denied refetch on c2 MUST invalidate the prior verified success (never permit writes from cached data).
    denyArchive = true;
    await act(async () => {
      await qc.refetchQueries({
        predicate: query => query.queryKey.includes("verified"),
      });
    });
    await waitFor(() => expect(result.current.sources[0]?.archivedLabelsStatus).toBe("error"));
    expect(result.current.sources[0]?.archivedLabels).toBeUndefined();
    expect(isArchivedCatalogVerifiedForRevision(result.current.sources[0]!)).toBe(false);

    qc.clear();
  });

  it("Should preserve unavailable/denied peer read states despite cached profiles, clear stale choices on failure, and retry only the exact failed source", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    let failPeer = false;
    const hitCounts = { local: 0, peer: 0, connecting: 0, denied: 0 };

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/profiles")) return jsonResp([{ id: "default", name: "default" }]);
      if (url.includes("/c/cmp_connecting/api/session-labels")) {
        hitCounts.connecting += 1;
        return jsonResp({});
      }
      if (url.includes("/c/cmp_denied/api/session-labels")) {
        hitCounts.denied += 1;
        return jsonResp({ error: "forbidden" }, 403);
      }
      if (url.includes("/c/cmp_peer/api/session-labels")) {
        hitCounts.peer += 1;
        if (failPeer) return jsonResp({ error: "temporary outage" }, 503);
        return jsonResp({
          revision: "p1",
          groups: [],
          labels: [
            {
              id: "lp-1",
              name: "PeerLive",
              name_key: "peerlive",
              color: "#10B981",
              group_id: null,
              position: 0,
              archived: false,
            },
          ],
        });
      }
      if (url.includes("/api/session-labels")) {
        hitCounts.local += 1;
        return jsonResp({ revision: "c3", groups: LOCAL_GROUPS, labels: LOCAL_ACTIVE_LABELS });
      }
      return jsonResp({});
    });

    const okMulti = [
      makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
      makeComputerSource({ key: "cmp_peer", name: "Peer Box" }),
      makeComputerSource({
        key: "cmp_connecting",
        name: "Connecting Box",
        read: "connecting",
        // Cached profile from an earlier connection must NOT enable requests while connecting.
        profiles: [{ id: "default", name: "default", archived: false }],
      }),
      makeComputerSource({
        key: "cmp_denied",
        name: "Denied Box",
        canOperate: false,
        canCreate: false,
        profiles: [{ id: "default", name: "default", archived: false }],
      }),
    ];

    const { result, rerender } = renderHook(
      ({ multiSources }: { multiSources: readonly ComputerSessionsSource[] }) =>
        useSessionLabelSources({ multiSources }),
      { initialProps: { multiSources: okMulti }, wrapper: wrap(qc) }
    );

    await waitFor(() => {
      expect(result.current.bySourceKey.get(sourceCatalogKey("cmp_peer", "default"))?.status).toBe(
        "ok"
      );
    });
    expect(hitCounts.connecting).toBe(0);
    expect(hitCounts.denied).toBe(0);
    expect(result.current.sources.find(s => s.computerId === "cmp_connecting")?.status).toBe(
      "loading"
    );
    expect(result.current.sources.find(s => s.computerId === "cmp_denied")?.status).toBe(
      "forbidden"
    );

    // 1. Peer transitions from ok (with cached profiles & labels) to read="failed": no HTTP call and stale PeerLive choices are cleared.
    const peerHitsBeforeDrop = hitCounts.peer;
    rerender({
      multiSources: okMulti.map(src =>
        src.key === "cmp_peer" ? { ...src, read: "failed" as const, detail: "Route lost" } : src
      ),
    });
    const failedPeer = result.current.sources.find(s => s.computerId === "cmp_peer");
    expect(failedPeer?.status).toBe("error");
    expect(failedPeer?.labels).toEqual([]);
    expect(hitCounts.peer).toBe(peerHitsBeforeDrop);

    // 2. Peer returns to read="ok" but its catalog refetch fails with 503 after earlier cached data: stale PeerLive is cleared, retrySource recovers ONLY cmp_peer.
    failPeer = true;
    rerender({ multiSources: okMulti });
    await act(async () => {
      result.current.retrySource?.(sourceCatalogKey("cmp_peer", "default"));
    });
    await waitFor(() =>
      expect(result.current.bySourceKey.get(sourceCatalogKey("cmp_peer", "default"))?.status).toBe(
        "error"
      )
    );
    expect(result.current.bySourceKey.get(sourceCatalogKey("cmp_peer", "default"))?.labels).toEqual(
      []
    );

    const localHitsBeforeRetry = hitCounts.local;
    failPeer = false;
    result.current.retrySource?.(sourceCatalogKey("cmp_peer", "default"));
    await waitFor(() =>
      expect(result.current.bySourceKey.get(sourceCatalogKey("cmp_peer", "default"))?.status).toBe(
        "ok"
      )
    );
    expect(
      result.current.bySourceKey
        .get(sourceCatalogKey("cmp_peer", "default"))
        ?.labels.map(l => l.name)
    ).toEqual(["PeerLive"]);
    expect(hitCounts.local).toBe(localHitsBeforeRetry);

    qc.clear();
  });

  it("Should refresh the label catalog before invalidating lists and skip refetching superseded labeled list revisions", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    });
    const keys = sessionKeys.forComputer("cmp_peer");
    const order: string[] = [];
    let activeRev = "c4";
    let staleLabeledRefetches = 0;
    let unlabeledRefetches = 0;

    const catalogKey = keys.labelCatalog("default", false);
    const staleLabeledKey = keys.catalogPage({
      all_workspaces: true,
      profile: "default",
      label_catalog_revision: "c4",
      label_group_by: "sg-1",
    });
    const unlabeledListKey = keys.catalogPage({
      all_workspaces: true,
      profile: "default",
    });

    await qc.fetchQuery({
      queryKey: catalogKey,
      queryFn: async () => {
        order.push(`catalog:${activeRev}`);
        return { revision: activeRev, groups: [], labels: [] };
      },
    });

    // Mount active observers on catalog, a c4-pinned labeled query, and an unlabeled list query.
    const staleHook = renderHook(
      () => {
        useQuery({
          queryKey: catalogKey,
          queryFn: async () => {
            order.push(`catalog:${activeRev}`);
            return { revision: activeRev, groups: [], labels: [] };
          },
        });
        useQuery({
          queryKey: staleLabeledKey,
          queryFn: async () => {
            staleLabeledRefetches += 1;
            order.push("stale-labeled");
            return { sessions: [] };
          },
        });
        useQuery({
          queryKey: unlabeledListKey,
          queryFn: async () => {
            unlabeledRefetches += 1;
            order.push("unlabeled-list");
            return { sessions: [] };
          },
        });
      },
      { wrapper: wrap(qc) }
    );

    await waitFor(() => {
      expect(staleLabeledRefetches).toBe(1);
      expect(unlabeledRefetches).toBe(1);
    });
    order.length = 0;
    activeRev = "c5";

    await act(async () => {
      await invalidateSessionLabelCatalog(qc, "default", "cmp_peer");
    });

    // Catalog refreshed to c5 BEFORE unlabeled list refetched; superseded c4 query was marked stale
    // without issuing a doomed 409 refetch.
    expect(order).toEqual(["catalog:c5", "unlabeled-list"]);
    expect(staleLabeledRefetches).toBe(1);
    expect(unlabeledRefetches).toBe(2);
    expect(qc.getQueryState(staleLabeledKey)?.isInvalidated).toBe(true);

    staleHook.unmount();
    qc.clear();
  });
});
