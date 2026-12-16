// Suite: Kanban label columns profile ownership, Separate/peer/All-profiles resolution, and Create-and-move live access guard (UT-007)
// Invariant: Outside Together, Kanban label columns include every authorized profile of the target
//            computer (never applying a local concrete profile lens to a peer and never dropping
//            sibling local profiles under All profiles), preserve axis identity and original column
//            order, fold missing-axis profiles into `No {group}`, restrict writes strictly to each
//            card's actual owner without synthesizing a profile, and immediately and permanently
//            invalidate `Create and move` confirmations when the target owner is denied, removed,
//            or goes offline (preventing resurrection on reconnect while keeping partial-create retry).
// Owning layer: hook + component consumer (systems/session/hooks & components/session-board)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, renderHook, screen, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks/fixtures";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../use-session-label-sources";
import { useSessionsBoardLabelColumns } from "../use-sessions-board-label-columns";
import { SessionsBoard } from "../../components/session-board/sessions-board";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionCatalogPageResponse, SessionsQuery } from "../../types";

const mockPatchRoot = vi.fn();
const mockCreateAndApply = vi.fn();
const mockReconcileRemoteCreateRetry = vi.fn();

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
}));

vi.mock("../use-session-label-catalog", () => ({
  useSessionRootLabelsMutation: () => ({
    patchRoot: mockPatchRoot,
    createAndApply: mockCreateAndApply,
  }),
}));

vi.mock("../../lib/session-board-label-query", async importOriginal => {
  const actual = await importOriginal<typeof import("../../lib/session-board-label-query")>();
  return {
    ...actual,
    reconcileRemoteCreateRetry: (...args: unknown[]) => mockReconcileRemoteCreateRetry(...args),
  };
});

function makePage(
  sessions: SessionCatalogPageResponse["sessions"],
  overrides: Partial<SessionCatalogPageResponse> = {}
): SessionCatalogPageResponse {
  const { page: pageOverrides, ...rest } = overrides;
  return {
    sessions,
    page: {
      has_more: false,
      limit: 50,
      total: sessions.length,
      working: 0,
      needs_you: 0,
      unit: "thread",
      ...pageOverrides,
    },
    ...rest,
  };
}

function makeLabelSources(catalogs: SessionLabelSourceCatalog[]): SessionLabelSourcesModel {
  return {
    sources: catalogs,
    facets: buildSharedLabelFacets(catalogs),
    bySourceKey: new Map(
      catalogs.map(catalog => [sourceCatalogKey(catalog.computerId, catalog.profileId), catalog])
    ),
    isLoading: false,
    hasAnySupportedSource: catalogs.some(c => c.status === "ok" || c.status === "offline"),
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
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
    workspaces: [primaryWorkspaceFixture],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: ["ws_remote_1"],
    retry: vi.fn(),
    ...overrides,
  };
}

const LOCAL_DEFAULT_PRIO: SessionLabelSourceCatalog = {
  computerId: LOCAL_COMPUTER_ID,
  computerName: "This computer",
  profileId: "default",
  profileName: "default",
  revision: "c3",
  status: "ok",
  canManage: true,
  archivedLabels: [],
  archivedLabelsStatus: "verified",
  archivedLabelsRevision: "c3",
  groups: [{ id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 }],
  labels: [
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
      id: "ll-high",
      name: "High",
      name_key: "high",
      color: "#F97316",
      group_id: "lg-prio",
      position: 1,
      archived: false,
    },
  ],
};

const PEER_WORK_PRIO: SessionLabelSourceCatalog = {
  computerId: "cmp_peer",
  computerName: "peer-box",
  profileId: "work",
  profileName: "work",
  revision: "c5",
  status: "ok",
  canManage: true,
  archivedLabels: [],
  archivedLabelsStatus: "verified",
  archivedLabelsRevision: "c5",
  groups: [{ id: "pw-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 }],
  labels: [
    {
      id: "pw-high",
      name: "High",
      name_key: "high",
      color: "#F97316",
      group_id: "pw-prio",
      position: 0,
      archived: false,
    },
    {
      id: "pw-urgent",
      name: "Urgent",
      name_key: "urgent",
      color: "#EF4444",
      group_id: "pw-prio",
      position: 1,
      archived: false,
    },
  ],
};

const PEER_OPS_NO_PRIO: SessionLabelSourceCatalog = {
  computerId: "cmp_peer",
  computerName: "peer-box",
  profileId: "ops",
  profileName: "ops",
  revision: "c2",
  status: "ok",
  canManage: true,
  groups: [],
  labels: [],
};

const LOCAL_GROUP_REF = {
  computerId: LOCAL_COMPUTER_ID,
  profileId: "default",
  id: "lg-prio",
  fallbackGroupName: "Priority",
  fallbackGroupNameKey: "priority",
  fallbackGroupMode: "single" as const,
};

function wrap(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
  };
}

describe("useSessionsBoardLabelColumns & SessionsBoard profile ownership (UT-007)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should render a Separate peer band with its own distinct work profile order without applying local default lens", async () => {
    const requests: Array<{ computerId: string; filters: SessionsQuery }> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionsQuery;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      requests.push({ computerId: cid, filters: req });
      if (cid === LOCAL_COMPUTER_ID) {
        return makePage([], {
          label_catalog_revision: "c3",
          label_buckets: [
            { label_id: "ll-urgent", total: 1 },
            { label_id: "ll-high", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
        });
      }
      return makePage([], {
        label_catalog_revision: "c5",
        label_buckets: [
          { label_id: "pw-high", total: 2 },
          { label_id: "pw-urgent", total: 1 },
          { label_id: null, total: 0 },
        ],
        page: { has_more: false, limit: 1, total: 3, working: 0, needs_you: 0 },
      });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labelSources = makeLabelSources([LOCAL_DEFAULT_PRIO, PEER_WORK_PRIO]);

    const emptyShelf = {
      sessions: [],
      count: 0,
      total: 0,
      hasMore: false,
      loading: false,
      loadingMore: false,
      failure: null,
      retrying: false,
      fetching: false,
      retry: vi.fn(),
      loadMore: vi.fn(),
    };

    render(
      <QueryClientProvider client={client}>
        <SessionsBoard
          board={{
            columns: [],
            later: emptyShelf,
            archive: emptyShelf,
            lanes: null,
            lanesLoading: false,
            groupBy: "none",
            groupByOptions: ["none"],
            focusedWorkspaceId: null,
            selectionKey: "separate-test",
            computerBySessionId: new Map(),
            writableComputers: new Set([LOCAL_COMPUTER_ID, "cmp_peer"]),
            workspaceNameOf: () => "storefront",
            computerBands: [
              {
                source: makeComputerSource({ key: LOCAL_COMPUTER_ID, name: "This computer" }),
                collapsed: false,
                onToggle: vi.fn(),
                baseFilters: {},
                lanes: null,
                boardCounts: undefined,
                workspaceNameOf: () => "storefront",
              },
              {
                source: makeComputerSource({ key: "cmp_peer", name: "peer-box" }),
                collapsed: false,
                onToggle: vi.fn(),
                baseFilters: {},
                lanes: null,
                boardCounts: undefined,
                workspaceNameOf: () => "storefront",
              },
            ],
            labelReadContext: {
              baseFilters: {},
              matchedWorkspaceIdsByComputer: new Map(),
              sort: "last_activity",
            },
          }}
          labelBoard={{
            scope: { kind: "all" },
            lens: { profile: "default" },
            labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: LOCAL_GROUP_REF },
            labelSources,
            onLabelViewChange: vi.fn(),
            onToggleFold: vi.fn(),
          }}
          onOpen={vi.fn()}
        />
      </QueryClientProvider>
    );

    const peerBand = await screen.findByTestId("sessions-board-label-band-cmp_peer");
    await waitFor(() => {
      const cols = [...peerBand.querySelectorAll('[data-testid^="board-label-column-"]')].filter(
        el => {
          const id = el.getAttribute("data-testid") ?? "";
          return (
            !id.startsWith("board-label-column-heading-") &&
            !id.startsWith("board-label-column-count-")
          );
        }
      );
      expect(cols.map(el => el.getAttribute("data-testid"))).toEqual([
        "board-label-column-pw-high",
        "board-label-column-pw-urgent",
        "board-label-column-none",
      ]);
    });

    // Peer band queried ONLY profile "work", NEVER local lens "default".
    const peerReqs = requests.filter(r => r.computerId === "cmp_peer");
    expect(peerReqs.length).toBeGreaterThan(0);
    expect(peerReqs.every(r => r.filters.profile === "work")).toBe(true);
  });

  it("Should include all authorized peer profiles when peer-scoped, sum missing-axis ops into No Priority, and enforce owner-only PATCHes", async () => {
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionsQuery;
      if (computerId === "cmp_peer" && req.profile === "work") {
        return makePage([], {
          label_catalog_revision: "c5",
          label_buckets: [
            { label_id: "pw-high", total: 2 },
            { label_id: "pw-urgent", total: 1 },
            { label_id: null, total: 1 },
          ],
          page: { has_more: false, limit: 1, total: 4, working: 0, needs_you: 0 },
        });
      }
      if (computerId === "cmp_peer" && req.profile === "ops") {
        return makePage([], {
          label_catalog_revision: "c2",
          page: { has_more: false, limit: 1, total: 3, working: 0, needs_you: 0 },
        });
      }
      return makePage([]);
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labelSources = makeLabelSources([LOCAL_DEFAULT_PRIO, PEER_WORK_PRIO, PEER_OPS_NO_PRIO]);

    const { result } = renderHook(
      () =>
        useSessionsBoardLabelColumns({
          scope: { kind: "all" },
          lens: { profile: "default" },
          computerId: "cmp_peer",
          bandComputerId: "cmp_peer",
          together: false,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: LOCAL_GROUP_REF },
          labelSources,
          baseFilters: {},
          offline: false,
          canOperate: true,
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => {
      expect(result.current.columns.map(c => [c.label, c.count])).toEqual([
        ["High", 2],
        ["Urgent", 1],
        ["No Priority", 4],
      ]);
    });
    expect(result.current.activeSources.map(s => s.profileId)).toEqual(["work", "ops"]);

    const urgentCol = result.current.columns.find(c => c.label === "Urgent")!;

    // Card owned by peer/work moves cleanly via PATCH to profile "work".
    const workCard = {
      ...primarySessionFixture,
      id: "sess-pw",
      computerId: "cmp_peer",
      profile_name: "work",
      label_root_id: "sess-pw",
      label_revision: "r1",
      session_labels: [],
    };
    const workPlan = result.current.planFor(workCard, urgentCol);
    expect(workPlan.kind).toBe("set");
    mockPatchRoot.mockResolvedValue({});
    await act(async () => {
      await result.current.executeTransition(workCard, workPlan, urgentCol);
    });
    expect(mockPatchRoot).toHaveBeenCalledTimes(1);
    expect(mockPatchRoot.mock.calls[0]?.[0]).toMatchObject({
      sessionId: "sess-pw",
      profile: "work",
    });

    // Card with missing profile_name on multi-profile computer is refused (never synthesizes "default").
    mockPatchRoot.mockClear();
    const unknownOwnerCard = {
      ...primarySessionFixture,
      id: "sess-unknown",
      computerId: "cmp_peer",
      profile_name: "",
      label_root_id: "sess-unknown",
      session_labels: [],
    };
    const unknownPlan = result.current.planFor(unknownOwnerCard, urgentCol);
    expect(unknownPlan.kind).toBe("refuse");
    await act(async () => {
      await result.current.executeTransition(unknownOwnerCard, workPlan, urgentCol);
    });
    expect(mockPatchRoot).not.toHaveBeenCalled();

    // Card owned by peer/ops (no Priority group) is refused (0 PATCH).
    const opsCard = {
      ...primarySessionFixture,
      id: "sess-ops",
      computerId: "cmp_peer",
      profile_name: "ops",
      label_root_id: "sess-ops",
      session_labels: [],
    };
    expect(result.current.planFor(opsCard, urgentCol).kind).toBe("refuse");
  });

  it("Should include sibling local profiles under All profiles local, preserve ADR-002 axis identity, and never synthesize a missing concrete local profile", async () => {
    const localWorkNoPrio: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "work",
      profileName: "work",
      revision: "c2",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [],
    };
    const localWorkWithPrio: SessionLabelSourceCatalog = {
      ...localWorkNoPrio,
      groups: [
        { id: "lw-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "lw-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "lw-prio",
          position: 0,
          archived: false,
        },
      ],
    };

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionsQuery;
      if (req.profile === "default") {
        return makePage([], {
          label_catalog_revision: "c3",
          label_buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 1 },
            { label_id: null, total: 1 },
          ],
          page: { has_more: false, limit: 1, total: 4, working: 0, needs_you: 0 },
        });
      }
      return makePage([], {
        label_catalog_revision: "c2",
        page: { has_more: false, limit: 1, total: 5, working: 0, needs_you: 0 },
      });
    });

    // Case 1: All profiles local with default (Priority) + work (also has Priority -> ADR-002 keeps them separate).
    // default's Priority stays the axis; work rolls into No Priority (total = 1 + 5 = 6).
    const client1 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result: allProfiles } = renderHook(
      () =>
        useSessionsBoardLabelColumns({
          scope: { kind: "all" },
          lens: { all_profiles: true },
          computerId: LOCAL_COMPUTER_ID,
          together: false,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: LOCAL_GROUP_REF },
          labelSources: makeLabelSources([LOCAL_DEFAULT_PRIO, localWorkWithPrio]),
          baseFilters: {},
          offline: false,
          canOperate: true,
        }),
      { wrapper: wrap(client1) }
    );

    await waitFor(() => {
      expect(allProfiles.current.columns.map(c => [c.label, c.count])).toEqual([
        ["Urgent", 2],
        ["High", 1],
        ["No Priority", 6],
      ]);
    });
    expect(allProfiles.current.activeSources.map(s => s.profileId)).toEqual(["default", "work"]);

    // Case 2: Concrete local profile "missing" is never synthesized into default.
    vi.mocked(fetchSessionCatalogPage).mockClear();
    const client2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result: missingConcrete } = renderHook(
      () =>
        useSessionsBoardLabelColumns({
          scope: { kind: "all" },
          lens: { profile: "missing" },
          computerId: LOCAL_COMPUTER_ID,
          together: false,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: LOCAL_GROUP_REF },
          labelSources: makeLabelSources([LOCAL_DEFAULT_PRIO]),
          baseFilters: {},
          offline: false,
          canOperate: true,
        }),
      { wrapper: wrap(client2) }
    );
    expect(missingConcrete.current.activeSources).toEqual([]);
    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
  });

  it("Should permanently invalidate Create and move on owner denial or offline disconnect, block resurrection on reconnect, and preserve legitimate partial-create retry", async () => {
    const peerNormalOnly: SessionLabelSourceCatalog = {
      computerId: "cmp_peer",
      computerName: "peer-box",
      profileId: "work",
      profileName: "work",
      revision: "c5",
      status: "ok",
      canManage: true,
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c5",
      groups: [
        { id: "pw-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "pw-normal",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "pw-prio",
          position: 0,
          archived: false,
        },
      ],
    };

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      if (computerId === "cmp_peer") {
        return makePage([], {
          label_catalog_revision: "c5",
          label_buckets: [
            { label_id: "pw-normal", total: 1 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
        });
      }
      return makePage([], {
        label_catalog_revision: "c3",
        label_buckets: [
          { label_id: "ll-urgent", total: 0 },
          { label_id: "ll-high", total: 1 },
          { label_id: null, total: 0 },
        ],
        page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
      });
    });

    const peerCard = {
      ...primarySessionFixture,
      id: "sess-peer-1",
      name: "Secret Peer Session",
      computerId: "cmp_peer",
      profile_name: "work",
      label_root_id: "sess-peer-1",
      label_revision: "r2",
      session_labels: [
        {
          id: "pw-normal",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "pw-prio",
          position: 0,
          archived: false,
        },
      ],
    };

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    let currentSources = makeLabelSources([LOCAL_DEFAULT_PRIO, peerNormalOnly]);
    const { result, rerender } = renderHook(
      ({ sources }) =>
        useSessionsBoardLabelColumns({
          scope: { kind: "all" },
          lens: { profile: "default" },
          computerId: LOCAL_COMPUTER_ID,
          together: true,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: LOCAL_GROUP_REF },
          labelSources: sources,
          baseFilters: {},
          offline: false,
          canOperate: true,
        }),
      { wrapper: wrap(client), initialProps: { sources: currentSources } }
    );

    const highCol = result.current.columns.find(c => c.label === "High")!;
    const plan = result.current.planFor(peerCard, highCol);
    expect(plan.kind).toBe("remote_create");

    // 1. Open confirmation dialog, then revoke peer access (403 forbidden):
    // dialog must clear immediately, zero writes, and re-granting must NOT resurrect it.
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    expect(result.current.remoteCreate?.card.name).toBe("Secret Peer Session");

    currentSources = makeLabelSources([
      LOCAL_DEFAULT_PRIO,
      { ...peerNormalOnly, status: "forbidden", canManage: false },
    ]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();

    // Re-granting access must NOT resurrect the stale confirmation.
    currentSources = makeLabelSources([LOCAL_DEFAULT_PRIO, peerNormalOnly]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();
    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    expect(mockCreateAndApply).not.toHaveBeenCalled();
    expect(mockPatchRoot).not.toHaveBeenCalled();

    // 2. Open confirmation dialog, then take peer offline:
    // dialog invalidates immediately, cannot submit offline, and reconnect does NOT resurrect it.
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    expect(result.current.remoteCreate).not.toBeNull();
    currentSources = makeLabelSources([
      LOCAL_DEFAULT_PRIO,
      { ...peerNormalOnly, status: "offline", canManage: false },
    ]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();
    currentSources = makeLabelSources([LOCAL_DEFAULT_PRIO, peerNormalOnly]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();

    // 3. Legitimate partial-create retry while owner stays ok:
    // createAndApply succeeds in creating label but fails apply -> retry uses patchRoot ONLY (no duplicate create).
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    mockCreateAndApply.mockResolvedValueOnce({
      createdLabel: { id: "pw-high-new", name: "High" },
      newCatalogRevision: "c6",
      applyError: new Error("transient apply timeout"),
    });
    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    expect(mockCreateAndApply).toHaveBeenCalledTimes(1);
    expect(result.current.remoteCreate?.createdLabelId).toBe("pw-high-new");

    mockReconcileRemoteCreateRetry.mockResolvedValueOnce({
      ok: true,
      labelId: "pw-high-new",
      expectedRootRevision: "r2",
      expectedCatalogRevision: "c6",
    });
    mockPatchRoot.mockResolvedValueOnce({});
    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    expect(mockCreateAndApply).toHaveBeenCalledTimes(1);
    expect(mockPatchRoot).toHaveBeenCalledTimes(1);
    expect(result.current.remoteCreate).toBeNull();

    // 4. Async revocation during partial-create retry reconciliation -> 0 patchRoot calls!
    mockCreateAndApply.mockClear();
    mockPatchRoot.mockClear();
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    mockCreateAndApply.mockResolvedValueOnce({
      createdLabel: { id: "pw-high-2", name: "High" },
      newCatalogRevision: "c7",
      applyError: new Error("transient apply timeout"),
    });
    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    let resolveReconcile!: (val: unknown) => void;
    mockReconcileRemoteCreateRetry.mockImplementationOnce(
      () => new Promise(resolve => (resolveReconcile = resolve))
    );
    const retryPromise = result.current.handleConfirmRemoteCreate();
    currentSources = makeLabelSources([
      LOCAL_DEFAULT_PRIO,
      { ...peerNormalOnly, status: "forbidden", canManage: false },
    ]);
    rerender({ sources: currentSources });
    resolveReconcile({
      ok: true,
      labelId: "pw-high-2",
      expectedRootRevision: "r2",
      expectedCatalogRevision: "c7",
    });
    await act(async () => {
      await retryPromise;
    });
    expect(mockPatchRoot).not.toHaveBeenCalled();
    expect(result.current.remoteCreate).toBeNull();
  });
});
