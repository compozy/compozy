// Suite: Verified owner archived catalog contract for Create and move (UT-007, #82)
// Invariant: Multi-source label catalogs verify complete paginated archived labels at the exact
//            active catalog revision before planBoardLabelDrop allows remote_create; unused
//            archived labels on later pages, unverified/loading snapshots, and mid-scan revision
//            drift refuse both keyboard Move to column and drag-and-drop with zero POST/PATCH.
// Owning layer: hooks & lib (systems/session/hooks, systems/session/lib)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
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
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import {
  fetchVerifiedArchivedLabels,
  verifyOwnerArchivedCatalog,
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
  const labelSources = useSessionLabelSources({ multiSources });
  const groupRef = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };
  return (
    <SessionsBoardLabelColumns
      scope={{ kind: "all" }}
      lens={{ profile: "default" }}
      computerId="cmp_omarchy"
      labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
      labelSources={labelSources}
      onLabelViewChange={vi.fn()}
      onToggleFold={vi.fn()}
      workspaceNameOf={() => null}
      onOpen={vi.fn()}
    />
  );
}

describe("Verified owner archived catalog contract (#82, UT-007)", () => {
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

      if (url.includes("/api/profiles")) {
        return jsonResp([{ id: "default", name: "default" }]);
      }
      if (url.includes("/agents/instances")) {
        return jsonResp({ instances: [] });
      }
      // Peer catalog: active has only Urgent (c7); archived has page 1 (unrelated Legacy) + page 2 (unused archived Normal in Priority).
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
      // Local catalog: active has Urgent + Normal (c3); archived empty.
      if (url.includes("/api/session-labels") && method === "GET") {
        if (url.includes("archived=true")) {
          return jsonResp({
            revision: "c3",
            groups: LOCAL_GROUPS,
            labels: [],
            page: { limit: 100, has_more: false, next_cursor: "" },
          });
        }
        return jsonResp({
          revision: "c3",
          groups: LOCAL_GROUPS,
          labels: LOCAL_ACTIVE_LABELS,
        });
      }
      // Peer sessions: ONLY Urgent has a bucket (unused archived Normal has NO bucket!).
      if (url.includes("/c/cmp_omarchy/api/sessions") && method === "GET") {
        if (url.includes("label_bucket=ol-urgent")) {
          return jsonResp({
            sessions: [omarchyRoot],
            ancestors: [],
            page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
            label_buckets: [{ label_id: "ol-urgent", total: 1 }],
          });
        }
        return jsonResp({
          sessions: [],
          ancestors: [],
          page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
          label_buckets: [{ label_id: "ol-urgent", total: 1 }],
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

    // Wait for both pages of omarchy's archived catalog AND the remote card in Urgent column.
    const card = await screen.findByTestId("board-label-card-root-omarchy");
    await waitFor(() =>
      expect(requests.some(r => r.url.includes("cursor=arch-page-2"))).toBe(true)
    );

    // 1. Keyboard Move to column: Normal is NOT offered (only No Priority is offered).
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

    // 2. Drag-and-drop onto Normal column: refused inline with archived reason, no Create dialog, 0 POST/PATCH.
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

  it("Should fail closed when archived catalog is missing, loading, errored, or revision-mismatched and allow remote_create only after confirmed absence", async () => {
    const localCatalog: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c3",
      groups: LOCAL_GROUPS,
      labels: LOCAL_ACTIVE_LABELS,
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
    const omarchyRoot = {
      ...primarySessionFixture,
      id: "root-omarchy",
      computerId: "cmp_omarchy",
      profile_name: "default",
      label_root_id: "root-omarchy",
      label_revision: "r4",
      session_labels: [OMARCHY_ACTIVE_LABELS[0]!],
    };

    // Missing archivedLabels (undefined) -> refuse, never treat as [].
    expect(isArchivedCatalogVerifiedForRevision(omarchyBase)).toBe(false);
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: omarchyBase,
        destinationGroupFacet: prioFacet,
        targetColumn: normalCol,
      }).kind
    ).toBe("refuse");

    // Loading archivedLabels -> refuse.
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: {
          ...omarchyBase,
          archivedLabels: undefined,
          archivedLabelsStatus: "loading",
        },
        destinationGroupFacet: prioFacet,
        targetColumn: normalCol,
      }).kind
    ).toBe("refuse");

    // Revision mismatch (archived scan at c6, active catalog at c7) -> refuse.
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

    // Verified empty archive at matching revision c7 -> allows remote_create.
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

  it("Should reject mid-scan revision drift in fetchVerifiedArchivedLabels and verifyOwnerArchivedCatalog, and skip archived scan on single-source views", async () => {
    const requestedUrls: string[] = [];
    let driftSecondPage = true;

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      requestedUrls.push(url);
      if (url.includes("/api/profiles")) {
        return jsonResp([{ id: "default", name: "default" }]);
      }
      if (url.includes("/c/cmp_omarchy/api/session-labels") && url.includes("archived=true")) {
        if (url.includes("cursor=p2")) {
          return jsonResp({
            revision: driftSecondPage ? "c8" : "c7",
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
      }
      if (url.includes("/api/session-labels")) {
        return jsonResp({ revision: "c3", groups: LOCAL_GROUPS, labels: LOCAL_ACTIVE_LABELS });
      }
      return jsonResp({});
    });

    // Mid-scan revision drift (page 1 = c7, page 2 = c8) fails closed with session_label_stale.
    await expect(
      fetchVerifiedArchivedLabels({
        profile: "default",
        computerId: "cmp_omarchy",
        expectedRevision: "c7",
      })
    ).rejects.toMatchObject({ labelCode: "session_label_stale" });

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const omarchySource: SessionLabelSourceCatalog = {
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

    const failed = await verifyOwnerArchivedCatalog(qc, omarchySource);
    expect(failed.archivedLabelsStatus).toBe("error");
    expect(failed.archivedLabels).toBeUndefined();

    // When all pages match revision c7, verifyOwnerArchivedCatalog confirms verified absence.
    driftSecondPage = false;
    const verified = await verifyOwnerArchivedCatalog(qc, omarchySource);
    expect(verified.archivedLabelsStatus).toBe("verified");
    expect(verified.archivedLabelsRevision).toBe("c7");
    expect(verified.archivedLabels).toEqual([]);

    // Opting out via includeArchived: false skips archived reads.
    requestedUrls.length = 0;
    const { result } = renderHook(() => useSessionLabelSources({ includeArchived: false }), {
      wrapper: wrap(qc),
    });
    await waitFor(() => expect(result.current.sources[0]?.status).toBe("ok"));
    expect(result.current.sources[0]?.archivedLabelsStatus).toBe("idle");
    expect(requestedUrls.some(u => u.includes("archived=true"))).toBe(false);
    expect(
      sourceCatalogKey(result.current.sources[0]!.computerId, result.current.sources[0]!.profileId)
    ).toBe("local\u0000default");

    qc.clear();
  });

  it("Should preserve historical archived labels by ID alongside recreated same-name active labels (#102)", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/profiles")) {
        return jsonResp([{ id: "default", name: "default" }]);
      }
      if (url.includes("/api/session-labels") && url.includes("archived=true")) {
        return jsonResp({
          revision: "c5",
          groups: [],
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
          revision: "c5",
          groups: [],
          labels: [
            {
              id: "l-release-new",
              name: "Release",
              name_key: "release",
              color: "#3B82F6",
              group_id: null,
              position: 1,
              archived: false,
            },
          ],
        });
      }
      return jsonResp({});
    });

    const { result } = renderHook(() => useSessionLabelSources(), { wrapper: wrap(qc) });
    await waitFor(() => expect(result.current.sources[0]?.archivedLabelsStatus).toBe("verified"));

    const source = result.current.sources[0]!;
    expect(source.labels.map(l => l.id)).toEqual(["l-release-new"]);
    expect(source.archivedLabels?.map(l => l.id)).toEqual(["l-release-old"]);

    const ungroupedFacet = result.current.facets.find(f => f.group === null)!;
    const activeOpt = ungroupedFacet.options.find(o => o.anchor.id === "l-release-new");
    const archivedOpt = ungroupedFacet.options.find(o => o.anchor.id === "l-release-old");
    expect(activeOpt?.archived).toBe(false);
    expect(archivedOpt?.archived).toBe(true);
    expect(activeOpt).not.toBe(archivedOpt);

    qc.clear();
  });

  it("Should emit forbidden with zero HTTP calls when remote lacks canOperate and retrySource only refetches the exact failed source (#112, #119)", async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    let failPeer = true;
    const hitCounts = { local: 0, failPeer: 0, deniedPeer: 0 };

    vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      if (url.includes("/api/profiles")) {
        return jsonResp([{ id: "default", name: "default" }]);
      }
      if (url.includes("/c/cmp_denied/api/session-labels")) {
        hitCounts.deniedPeer += 1;
        return jsonResp({ error: "forbidden" }, 403);
      }
      if (url.includes("/c/cmp_flaky/api/session-labels")) {
        if (!url.includes("archived=true")) hitCounts.failPeer += 1;
        if (failPeer) {
          return jsonResp({ error: "temporary outage" }, 503);
        }
        return jsonResp({
          revision: "f1",
          groups: [],
          labels: url.includes("archived=true")
            ? []
            : [
                {
                  id: "lf-1",
                  name: "Recovered",
                  name_key: "recovered",
                  color: "#10B981",
                  group_id: null,
                  position: 0,
                  archived: false,
                },
              ],
          ...(url.includes("archived=true")
            ? { page: { limit: 100, has_more: false, next_cursor: "" } }
            : {}),
        });
      }
      if (url.includes("/api/session-labels")) {
        if (!url.includes("archived=true")) hitCounts.local += 1;
        return jsonResp({
          revision: "c3",
          groups: LOCAL_GROUPS,
          labels: url.includes("archived=true") ? [] : LOCAL_ACTIVE_LABELS,
          ...(url.includes("archived=true")
            ? { page: { limit: 100, has_more: false, next_cursor: "" } }
            : {}),
        });
      }
      return jsonResp({});
    });

    const multiSources = [
      makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
      makeComputerSource({ key: "cmp_flaky", name: "Flaky Box" }),
      makeComputerSource({
        key: "cmp_denied",
        name: "Denied Box",
        canOperate: false,
        canCreate: false,
      }),
    ];

    const { result } = renderHook(() => useSessionLabelSources({ multiSources }), {
      wrapper: wrap(qc),
    });

    await waitFor(() => {
      expect(
        result.current.bySourceKey.get(sourceCatalogKey(LOCAL_COMPUTER_ID, "default"))?.status
      ).toBe("ok");
      expect(result.current.bySourceKey.get(sourceCatalogKey("cmp_flaky", "default"))?.status).toBe(
        "error"
      );
    });

    const deniedSource = result.current.bySourceKey.get(sourceCatalogKey("cmp_denied", "default"));
    expect(deniedSource?.status).toBe("forbidden");
    expect(deniedSource?.labels).toEqual([]);
    expect(hitCounts.deniedPeer).toBe(0);

    const localHitsBeforeRetry = hitCounts.local;
    failPeer = false;
    result.current.retrySource?.(sourceCatalogKey("cmp_flaky", "default"));

    await waitFor(() =>
      expect(result.current.bySourceKey.get(sourceCatalogKey("cmp_flaky", "default"))?.status).toBe(
        "ok"
      )
    );
    expect(
      result.current.bySourceKey
        .get(sourceCatalogKey("cmp_flaky", "default"))
        ?.labels.map(l => l.name)
    ).toEqual(["Recovered"]);
    expect(hitCounts.local).toBe(localHitsBeforeRetry);
    expect(hitCounts.deniedPeer).toBe(0);

    qc.clear();
  });
});
