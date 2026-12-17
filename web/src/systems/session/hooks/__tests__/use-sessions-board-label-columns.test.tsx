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
import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import type { DataScope } from "@/systems/workspace";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks/fixtures";

import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../use-session-label-sources";
import { useBoardStatusLaneLabelMoves } from "../use-board-status-lane-label-moves";
import { useSessionsBoardLabelColumns } from "../use-sessions-board-label-columns";
import { SessionsBoard } from "../../components/session-board/sessions-board";
import { SessionsBoardLabelColumns } from "../../components/session-board/sessions-board-label-columns";
import { sessionKeys } from "../../lib/query-keys";
import { sessionRowKeyFor } from "../../lib/session-row-ref";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type { BoardStatusLabelLane } from "../../lib/session-board-status-label-lanes";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionCatalogPageResponse, SessionsQuery } from "../../types";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
}));

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

function requestUrl(input: RequestInfo | URL): string {
  if (typeof input === "string") return input;
  if (input instanceof URL) return input.toString();
  return input.url;
}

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

  afterEach(() => {
    vi.unstubAllGlobals();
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
    const patchCalls: Array<{ url: string; method: string }> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (init?.method ?? "GET").toUpperCase();
        if (method === "PATCH" && url.includes("/labels")) {
          patchCalls.push({ url, method });
          return jsonResponse({
            root_id: "sess-pw",
            revision: "r2",
            catalog_revision: "c1",
            label_ids: [],
          });
        }
        return jsonResponse({});
      })
    );
    await act(async () => {
      await result.current.executeTransition(workCard, workPlan, urgentCol);
    });
    expect(patchCalls).toHaveLength(1);
    expect(patchCalls[0]?.url).toContain("/c/cmp_peer/api/workspaces/");
    expect(patchCalls[0]?.url).toContain("/sessions/sess-pw/labels");
    expect(patchCalls[0]?.url).toContain("profile=work");

    // Card with missing profile_name on multi-profile computer is refused (never synthesizes "default").
    patchCalls.length = 0;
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
    expect(patchCalls).toHaveLength(0);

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

  it("Should permanently invalidate in-flight Create and move on revoke or offline->online reconnect with zero PATCH through the real mutation hook, reconcile pending state, and preserve healthy partial retry", async () => {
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

    const createCalls: string[] = [];
    const patchCalls: string[] = [];
    let handleCreate: () => Promise<Response> = async () => jsonResponse({}, 500);
    let handlePatch: () => Promise<Response> = async () => jsonResponse({}, 500);
    let handleCatalogGet: () => Promise<Response> = async () =>
      jsonResponse({
        revision: "c5",
        groups: [...peerNormalOnly.groups],
        labels: [...peerNormalOnly.labels],
      });
    let handleRootGet: () => Promise<Response> = async () =>
      jsonResponse({
        root_id: "sess-peer-1",
        revision: "r2",
        catalog_revision: "c5",
        label_ids: ["pw-normal"],
      });

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (init?.method ?? "GET").toUpperCase();
        if (method === "POST" && url.includes("/api/session-labels/edits")) {
          createCalls.push(url);
          return handleCreate();
        }
        if (method === "PATCH" && url.includes("/sessions/sess-peer-1/labels")) {
          patchCalls.push(url);
          return handlePatch();
        }
        if (method === "GET" && url.includes("/sessions/sess-peer-1/labels")) {
          return handleRootGet();
        }
        if (method === "GET" && url.includes("/api/session-labels")) {
          return handleCatalogGet();
        }
        return jsonResponse({});
      })
    );

    // 1. Revoke access AFTER create starts, then re-grant BEFORE it resolves:
    // busy state and dialog clear immediately on revocation, stay cleared on re-grant,
    // and resolving create triggers ZERO PATCH requests.
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    expect(result.current.remoteCreate?.card.name).toBe("Secret Peer Session");

    let resolveCreateRevoked!: (resp: Response) => void;
    handleCreate = () =>
      new Promise<Response>(resolve => {
        resolveCreateRevoked = resolve;
      });
    let confirmPromise!: Promise<void>;
    act(() => {
      confirmPromise = result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    expect(result.current.pendingCardId).toBe("sess-peer-1");

    currentSources = makeLabelSources([
      LOCAL_DEFAULT_PRIO,
      { ...peerNormalOnly, status: "forbidden", canManage: false },
    ]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    // Re-grant before the deferred create settles: neither dialog nor pending state resurrects.
    currentSources = makeLabelSources([LOCAL_DEFAULT_PRIO, peerNormalOnly]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    resolveCreateRevoked(
      jsonResponse({
        revision: "c6",
        label: {
          id: "pw-high-revoked",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      })
    );
    await act(async () => {
      await confirmPromise;
    });
    expect(patchCalls).toHaveLength(0);
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    // 2. Disconnect (ok -> offline) AFTER create starts, then reconnect (offline -> ok)
    // BEFORE it resolves (ownerKey stays unchanged because offline profiles remain active):
    // pendingCardId + remoteCreate reconcile cleanly and zero PATCH is issued.
    createCalls.length = 0;
    patchCalls.length = 0;
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    let resolveCreateOffline!: (resp: Response) => void;
    handleCreate = () =>
      new Promise<Response>(resolve => {
        resolveCreateOffline = resolve;
      });
    act(() => {
      confirmPromise = result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    expect(result.current.pendingCardId).toBe("sess-peer-1");

    currentSources = makeLabelSources([
      LOCAL_DEFAULT_PRIO,
      { ...peerNormalOnly, status: "offline", canManage: false },
    ]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    currentSources = makeLabelSources([LOCAL_DEFAULT_PRIO, peerNormalOnly]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    resolveCreateOffline(
      jsonResponse({
        revision: "c7",
        label: {
          id: "pw-high-offline",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      })
    );
    await act(async () => {
      await confirmPromise;
    });
    expect(patchCalls).toHaveLength(0);
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    // 3. Healthy partial-create retry while owner stays accessible:
    // create succeeds, apply fails -> retry reconciles and issues ONLY PATCH (no second create).
    createCalls.length = 0;
    patchCalls.length = 0;
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    const createdHighLabel = {
      id: "pw-high-healthy",
      name: "High",
      name_key: "high",
      color: "#F97316",
      group_id: "pw-prio",
      position: 1,
      archived: false,
    };
    handleCreate = async () => jsonResponse({ revision: "c8", label: createdHighLabel });
    handlePatch = async () => jsonResponse({ error: "transient apply timeout" }, 503);
    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    expect(patchCalls).toHaveLength(1);
    expect(result.current.remoteCreate?.createdLabelId).toBe("pw-high-healthy");
    expect(result.current.pendingCardId).toBeNull();

    handleCatalogGet = async () =>
      jsonResponse({
        revision: "c8",
        groups: [...peerNormalOnly.groups],
        labels: [...peerNormalOnly.labels, createdHighLabel],
      });
    handleRootGet = async () =>
      jsonResponse({
        root_id: "sess-peer-1",
        revision: "r2",
        catalog_revision: "c8",
        label_ids: ["pw-normal"],
      });
    handlePatch = async () =>
      jsonResponse({
        root_id: "sess-peer-1",
        revision: "r3",
        catalog_revision: "c8",
        label_ids: [createdHighLabel.id],
      });
    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    expect(patchCalls).toHaveLength(2);
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    // 4. Offline -> online during partial-create retry reconciliation:
    // permanent invalidation prevents PATCH even when peer reconnects before reconciliation finishes.
    createCalls.length = 0;
    patchCalls.length = 0;
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    const createdRetryLabel = {
      ...createdHighLabel,
      id: "pw-high-retry-race",
    };
    handleCreate = async () => jsonResponse({ revision: "c9", label: createdRetryLabel });
    handlePatch = async () => jsonResponse({ error: "transient apply timeout" }, 503);
    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    expect(patchCalls).toHaveLength(1);
    patchCalls.length = 0;

    handleCatalogGet = async () =>
      jsonResponse({
        revision: "c9",
        groups: [...peerNormalOnly.groups],
        labels: [...peerNormalOnly.labels, createdRetryLabel],
      });
    let resolveRootRead!: (resp: Response) => void;
    handleRootGet = () =>
      new Promise<Response>(resolve => {
        resolveRootRead = resolve;
      });
    let retryPromise!: Promise<void>;
    act(() => {
      retryPromise = result.current.handleConfirmRemoteCreate();
    });
    expect(result.current.pendingCardId).toBe("sess-peer-1");

    currentSources = makeLabelSources([
      LOCAL_DEFAULT_PRIO,
      { ...peerNormalOnly, status: "offline", canManage: false },
    ]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    currentSources = makeLabelSources([LOCAL_DEFAULT_PRIO, peerNormalOnly]);
    rerender({ sources: currentSources });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    resolveRootRead(
      jsonResponse({
        root_id: "sess-peer-1",
        revision: "r2",
        catalog_revision: "c9",
        label_ids: ["pw-normal"],
      })
    );
    await act(async () => {
      await retryPromise;
    });
    expect(createCalls).toHaveLength(1);
    expect(patchCalls).toHaveLength(0);
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();
  });

  it("Should permanently invalidate Create and move when target leaves effective workspace scope or unmounts while tolerating equivalent scope rerenders", async () => {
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
      id: "sess-peer-scope",
      name: "Scoped Peer Session",
      workspace_id: "ws-peer-a",
      computerId: "cmp_peer",
      profile_name: "work",
      label_root_id: "sess-peer-scope",
      label_revision: "r2",
      session_labels: [peerNormalOnly.labels[0]!],
    };

    const createCalls: string[] = [];
    const patchCalls: string[] = [];
    let handleCreate: () => Promise<Response> = async () => jsonResponse({}, 500);
    let handlePatch: () => Promise<Response> = async () =>
      jsonResponse({
        root_id: "sess-peer-scope",
        revision: "r3",
        catalog_revision: "c6",
        label_ids: ["pw-high-scope"],
      });

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (init?.method ?? "GET").toUpperCase();
        if (method === "POST" && url.includes("/api/session-labels/edits")) {
          createCalls.push(url);
          return handleCreate();
        }
        if (method === "PATCH" && url.includes("/sessions/sess-peer-scope/labels")) {
          patchCalls.push(url);
          return handlePatch();
        }
        return jsonResponse({});
      })
    );

    const sources = makeLabelSources([LOCAL_DEFAULT_PRIO, peerNormalOnly]);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const initialProps: {
      scope: DataScope;
      matched: ReadonlyMap<ComputerId, readonly string[] | undefined>;
    } = {
      scope: { kind: "project", workspaceId: "ws-local-a" },
      matched: new Map<ComputerId, readonly string[] | undefined>([["cmp_peer", ["ws-peer-a"]]]),
    };

    const { result, rerender, unmount } = renderHook(
      ({ scope, matched }) =>
        useSessionsBoardLabelColumns({
          scope,
          lens: { profile: "default" },
          computerId: LOCAL_COMPUTER_ID,
          together: true,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: LOCAL_GROUP_REF },
          labelSources: sources,
          baseFilters: {},
          matchedWorkspaceIdsByComputer: matched,
          offline: false,
          canOperate: true,
        }),
      { wrapper: wrap(client), initialProps }
    );

    const highCol = result.current.columns.find(c => c.label === "High")!;
    const plan = result.current.planFor(peerCard, highCol);
    expect(plan.kind).toBe("remote_create");

    // 1. Equivalent scope rerenders (fresh object + Map containing same workspace) must NOT cancel
    // a pending dialog OR an in-flight create+PATCH.
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    expect(result.current.remoteCreate?.workspaceId).toBe("ws-peer-a");
    rerender({
      scope: { kind: "project", workspaceId: "ws-local-a" },
      matched: new Map<ComputerId, readonly string[] | undefined>([["cmp_peer", ["ws-peer-a"]]]),
    });
    expect(result.current.remoteCreate?.workspaceId).toBe("ws-peer-a");

    let resolveEquivalentCreate!: (resp: Response) => void;
    handleCreate = () =>
      new Promise<Response>(resolve => {
        resolveEquivalentCreate = resolve;
      });
    let confirmPromise!: Promise<void>;
    act(() => {
      confirmPromise = result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    rerender({
      scope: { kind: "project", workspaceId: "ws-local-a" },
      matched: new Map<ComputerId, readonly string[] | undefined>([["cmp_peer", ["ws-peer-a"]]]),
    });
    resolveEquivalentCreate(
      jsonResponse({
        revision: "c6",
        label: {
          id: "pw-high-scope",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      })
    );
    await act(async () => {
      await confirmPromise;
    });
    expect(patchCalls).toHaveLength(1);
    expect(result.current.remoteCreate).toBeNull();

    // 2. Pending dialog clears immediately when switching to another project (same 2 profiles in Together)
    // and never resurrects when switching back.
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    expect(result.current.remoteCreate).not.toBeNull();
    rerender({
      scope: { kind: "project", workspaceId: "ws-local-b" },
      matched: new Map<ComputerId, readonly string[] | undefined>([["cmp_peer", ["ws-peer-b"]]]),
    });
    expect(result.current.remoteCreate).toBeNull();
    rerender({
      scope: { kind: "project", workspaceId: "ws-local-a" },
      matched: new Map<ComputerId, readonly string[] | undefined>([["cmp_peer", ["ws-peer-a"]]]),
    });
    expect(result.current.remoteCreate).toBeNull();

    // 3. In-flight create: peer matchedWorkspaceIds drops to [] (emptyRemoteMatch), then restores
    // before create settles -> permanently invalidated, zero PATCH.
    createCalls.length = 0;
    patchCalls.length = 0;
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    let resolveEmptyMatchCreate!: (resp: Response) => void;
    handleCreate = () =>
      new Promise<Response>(resolve => {
        resolveEmptyMatchCreate = resolve;
      });
    act(() => {
      confirmPromise = result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    expect(result.current.pendingCardId).toBe("sess-peer-scope");

    rerender({
      scope: { kind: "project", workspaceId: "ws-local-a" },
      matched: new Map<ComputerId, readonly string[] | undefined>([["cmp_peer", []]]),
    });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    // Restore matched workspace before create resolves: must NOT resurrect or issue PATCH.
    rerender({
      scope: { kind: "project", workspaceId: "ws-local-a" },
      matched: new Map<ComputerId, readonly string[] | undefined>([["cmp_peer", ["ws-peer-a"]]]),
    });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    resolveEmptyMatchCreate(
      jsonResponse({
        revision: "c7",
        label: {
          id: "pw-high-empty-match",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      })
    );
    await act(async () => {
      await confirmPromise;
    });
    expect(patchCalls).toHaveLength(0);

    // 4. Owner unmount while create is in flight -> layout cleanup invalidates permanently -> zero PATCH.
    createCalls.length = 0;
    patchCalls.length = 0;
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    let resolveUnmountCreate!: (resp: Response) => void;
    handleCreate = () =>
      new Promise<Response>(resolve => {
        resolveUnmountCreate = resolve;
      });
    act(() => {
      confirmPromise = result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);

    unmount();

    resolveUnmountCreate(
      jsonResponse({
        revision: "c8",
        label: {
          id: "pw-high-unmount",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      })
    );
    await confirmPromise;
    expect(patchCalls).toHaveLength(0);
  });

  it("Should invalidate mounted Create and move on a source column bucket 403 during confirmation or in-flight creation even after reauthorization while ignoring unrelated column 403s", async () => {
    const user = userEvent.setup();
    const localWithNormal: SessionLabelSourceCatalog = {
      ...LOCAL_DEFAULT_PRIO,
      labels: [
        ...LOCAL_DEFAULT_PRIO.labels,
        {
          id: "ll-normal",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "lg-prio",
          position: 2,
          archived: false,
        },
      ],
    };
    const peerNormalAndUrgent: SessionLabelSourceCatalog = {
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
          id: "pw-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "pw-prio",
          position: 0,
          archived: false,
        },
        {
          id: "pw-normal",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      ],
    };

    const peerNormalCard = {
      ...primarySessionFixture,
      id: "sess-peer-pane",
      name: "Secret Peer Normal Session",
      computerId: "cmp_peer",
      profile_name: "work",
      label_root_id: "sess-peer-pane",
      label_revision: "r2",
      session_labels: [peerNormalAndUrgent.labels[1]!],
    };

    let peerNormalDenied = false;
    let peerUrgentDenied = false;
    const forbiddenError = () =>
      Object.assign(new Error("Access denied"), { status: 403, code: "forbidden" });

    const peerBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-normal", total: 1 },
      { label_id: null, total: 0 },
    ];
    const localBuckets = [
      { label_id: "ll-urgent", total: 0 },
      { label_id: "ll-high", total: 0 },
      { label_id: "ll-normal", total: 0 },
      { label_id: null, total: 0 },
    ];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionsQuery;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === "cmp_peer") {
        // Bucketless head summary continues returning 200 throughout the scenario.
        if (!req.label_bucket && !req.unlabeled) {
          return makePage([], {
            label_catalog_revision: "c5",
            label_buckets: peerBuckets,
            page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
          });
        }
        if (req.label_bucket === "pw-normal") {
          if (peerNormalDenied) throw forbiddenError();
          return makePage([peerNormalCard], {
            label_catalog_revision: "c5",
            label_buckets: peerBuckets,
            page: { has_more: false, limit: 50, total: 1, working: 0, needs_you: 0 },
          });
        }
        if (req.label_bucket === "pw-urgent") {
          if (peerUrgentDenied) throw forbiddenError();
          return makePage([], {
            label_catalog_revision: "c5",
            label_buckets: peerBuckets,
            page: { has_more: false, limit: 50, total: 0, working: 0, needs_you: 0 },
          });
        }
        return makePage([], {
          label_catalog_revision: "c5",
          label_buckets: peerBuckets,
          page: { has_more: false, limit: 50, total: 0, working: 0, needs_you: 0 },
        });
      }
      if (!req.label_bucket && !req.unlabeled) {
        return makePage([], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets,
          page: { has_more: false, limit: 1, total: 0, working: 0, needs_you: 0 },
        });
      }
      return makePage([], {
        label_catalog_revision: "c3",
        label_buckets: localBuckets,
        page: { has_more: false, limit: 50, total: 0, working: 0, needs_you: 0 },
      });
    });

    const createCalls: string[] = [];
    const patchCalls: string[] = [];
    let handleCreate: () => Promise<Response> = async () => jsonResponse({}, 500);
    let handlePatch: () => Promise<Response> = async () =>
      jsonResponse({
        root_id: "sess-peer-pane",
        revision: "r3",
        catalog_revision: "c6",
        label_ids: ["pw-high-ok"],
      });

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (init?.method ?? "GET").toUpperCase();
        if (method === "POST" && url.includes("/api/session-labels/edits")) {
          createCalls.push(url);
          return handleCreate();
        }
        if (method === "PATCH" && url.includes("/sessions/sess-peer-pane/labels")) {
          patchCalls.push(url);
          return handlePatch();
        }
        if (method === "GET" && url.includes("/api/profiles")) {
          return jsonResponse([]);
        }
        return jsonResponse({});
      })
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labelSources = makeLabelSources([localWithNormal, peerNormalAndUrgent]);

    render(
      <QueryClientProvider client={client}>
        <SessionsBoardLabelColumns
          scope={{ kind: "all" }}
          lens={{ profile: "default" }}
          computerId={LOCAL_COMPUTER_ID}
          together
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: LOCAL_GROUP_REF }}
          labelSources={labelSources}
          onLabelViewChange={vi.fn()}
          onToggleFold={vi.fn()}
          workspaceNameOf={() => "storefront"}
          onOpen={vi.fn()}
          offline={false}
          canOperate
        />
      </QueryClientProvider>
    );

    const openCreateModal = async () => {
      const moveTrigger = await screen.findByTestId("board-label-card-move-sess-peer-pane");
      await user.click(moveTrigger);
      const highItem = await screen.findByTestId("board-label-card-move-sess-peer-pane-to-ll-high");
      await user.click(highItem);
      await screen.findByText("Create High on peer-box and move this session?");
    };

    // 1. Source column (Normal) returns 403 during confirmation while catalog & bucketless summary
    // remain 200 -> modal closes immediately, 0 POST / 0 PATCH, and reauthorization never resurrects it.
    await openCreateModal();
    expect(
      screen.getByText("“Secret Peer Normal Session” stays where it is until both changes succeed.")
    ).toBeInTheDocument();

    peerNormalDenied = true;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });

    await waitFor(() => {
      expect(screen.getByTestId("board-label-column-denied-ll-normal")).toHaveTextContent(
        "Access denied for peer-box."
      );
      expect(
        screen.queryByText("Create High on peer-box and move this session?")
      ).not.toBeInTheDocument();
      expect(screen.queryByText(/Secret Peer Normal Session/)).not.toBeInTheDocument();
    });
    expect(createCalls).toHaveLength(0);
    expect(patchCalls).toHaveLength(0);

    // Reauthorize Normal bucket -> card reappears, modal stays closed.
    peerNormalDenied = false;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    await screen.findByTestId("board-label-card-move-sess-peer-pane");
    expect(
      screen.queryByText("Create High on peer-box and move this session?")
    ).not.toBeInTheDocument();
    expect(createCalls).toHaveLength(0);
    expect(patchCalls).toHaveLength(0);

    // 2. Source column (Normal) returns 403 while creation POST is in flight, then reauthorizes
    // BEFORE the POST settles -> modal closes immediately, stays closed, and resolving POST sends 0 PATCH.
    await openCreateModal();
    let resolveInFlightCreate!: (resp: Response) => void;
    handleCreate = () =>
      new Promise<Response>(resolve => {
        resolveInFlightCreate = resolve;
      });
    await user.click(screen.getByRole("button", { name: "Create and move" }));
    await waitFor(() => expect(createCalls).toHaveLength(1));

    peerNormalDenied = true;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    await waitFor(() => {
      expect(screen.getByTestId("board-label-column-denied-ll-normal")).toBeInTheDocument();
      expect(
        screen.queryByText("Create High on peer-box and move this session?")
      ).not.toBeInTheDocument();
    });

    // Reauthorize BEFORE deferred POST settles: modal stays closed and op stays permanently invalid.
    peerNormalDenied = false;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    await screen.findByTestId("board-label-card-move-sess-peer-pane");
    expect(
      screen.queryByText("Create High on peer-box and move this session?")
    ).not.toBeInTheDocument();

    await act(async () => {
      resolveInFlightCreate(
        jsonResponse({
          revision: "c6",
          label: {
            id: "pw-high-denied-bucket",
            name: "High",
            name_key: "high",
            color: "#F97316",
            group_id: "pw-prio",
            position: 2,
            archived: false,
          },
        })
      );
      await Promise.resolve();
      await Promise.resolve();
    });
    expect(patchCalls).toHaveLength(0);
    expect(
      screen.queryByText("Create High on peer-box and move this session?")
    ).not.toBeInTheDocument();

    // 3. Unrelated column (Urgent) returning 403 does NOT cancel a valid Normal confirmation.
    createCalls.length = 0;
    patchCalls.length = 0;
    handleCreate = async () =>
      jsonResponse({
        revision: "c7",
        label: {
          id: "pw-high-ok",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 2,
          archived: false,
        },
      });
    await openCreateModal();
    peerUrgentDenied = true;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    await screen.findByTestId("board-label-column-denied-ll-urgent");
    expect(screen.getByText("Create High on peer-box and move this session?")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Create and move" }));
    await waitFor(() => {
      expect(createCalls).toHaveLength(1);
      expect(patchCalls).toHaveLength(1);
      expect(
        screen.queryByText("Create High on peer-box and move this session?")
      ).not.toBeInTheDocument();
    });
  });

  it("Should cancel an active drag and block direct set and clear PATCHes when the source column bucket returns 403 while keeping healthy owners writable", async () => {
    const localWithNormal: SessionLabelSourceCatalog = {
      ...LOCAL_DEFAULT_PRIO,
      labels: [
        ...LOCAL_DEFAULT_PRIO.labels,
        {
          id: "ll-normal",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "lg-prio",
          position: 2,
          archived: false,
        },
      ],
    };
    const peerWithAllThree: SessionLabelSourceCatalog = {
      ...PEER_WORK_PRIO,
      labels: [
        ...PEER_WORK_PRIO.labels,
        {
          id: "pw-normal",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "pw-prio",
          position: 2,
          archived: false,
        },
      ],
    };

    const peerNormalCard = {
      ...primarySessionFixture,
      id: "sess-peer-drag",
      name: "Peer Drag Session",
      computerId: "cmp_peer",
      profile_name: "work",
      label_root_id: "sess-peer-drag",
      label_revision: "r2",
      session_labels: [peerWithAllThree.labels[2]!],
    };
    const localNormalCard = {
      ...primarySessionFixture,
      id: "sess-local-drag",
      name: "Local Healthy Session",
      computerId: LOCAL_COMPUTER_ID,
      profile_name: "default",
      label_root_id: "sess-local-drag",
      label_revision: "r1",
      session_labels: [localWithNormal.labels[2]!],
    };

    let peerNormalDenied = false;
    const forbiddenError = () =>
      Object.assign(new Error("Access denied"), { status: 403, code: "forbidden" });
    const peerBuckets = [
      { label_id: "pw-high", total: 0 },
      { label_id: "pw-urgent", total: 0 },
      { label_id: "pw-normal", total: 1 },
      { label_id: null, total: 0 },
    ];
    const localBuckets = [
      { label_id: "ll-urgent", total: 0 },
      { label_id: "ll-high", total: 0 },
      { label_id: "ll-normal", total: 1 },
      { label_id: null, total: 0 },
    ];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionsQuery;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === "cmp_peer") {
        // Bucketless head summary stays 200 throughout.
        if (!req.label_bucket && !req.unlabeled) {
          return makePage([], {
            label_catalog_revision: "c5",
            label_buckets: peerBuckets,
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          });
        }
        if (req.label_bucket === "pw-normal") {
          if (peerNormalDenied) throw forbiddenError();
          return makePage([peerNormalCard], {
            label_catalog_revision: "c5",
            label_buckets: peerBuckets,
            page: { has_more: false, limit: 50, total: 1, working: 0, needs_you: 0 },
          });
        }
        return makePage([], {
          label_catalog_revision: "c5",
          label_buckets: peerBuckets,
          page: { has_more: false, limit: 50, total: 0, working: 0, needs_you: 0 },
        });
      }
      if (!req.label_bucket && !req.unlabeled) {
        return makePage([], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets,
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-normal") {
        return makePage([localNormalCard], {
          label_catalog_revision: "c3",
          label_buckets: localBuckets,
          page: { has_more: false, limit: 50, total: 1, working: 0, needs_you: 0 },
        });
      }
      return makePage([], {
        label_catalog_revision: "c3",
        label_buckets: localBuckets,
        page: { has_more: false, limit: 50, total: 0, working: 0, needs_you: 0 },
      });
    });

    const patchCalls: Array<{ url: string; body: Record<string, unknown> }> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (init?.method ?? "GET").toUpperCase();
        if (method === "PATCH" && url.includes("/labels")) {
          const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
          patchCalls.push({ url, body });
          return jsonResponse({
            root_id: url.includes("sess-local-drag") ? "sess-local-drag" : "sess-peer-drag",
            revision: "r3",
            catalog_revision: "c3",
            label_ids: ["ll-high"],
          });
        }
        if (method === "GET" && url.includes("/api/profiles")) {
          return jsonResponse([]);
        }
        return jsonResponse({});
      })
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labelSources = makeLabelSources([localWithNormal, peerWithAllThree]);
    const dragTransfer = () => ({ effectAllowed: "move", setData: vi.fn() });

    render(
      <QueryClientProvider client={client}>
        <SessionsBoardLabelColumns
          scope={{ kind: "all" }}
          lens={{ profile: "default" }}
          computerId={LOCAL_COMPUTER_ID}
          together
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: LOCAL_GROUP_REF }}
          labelSources={labelSources}
          onLabelViewChange={vi.fn()}
          onToggleFold={vi.fn()}
          workspaceNameOf={() => "storefront"}
          onOpen={vi.fn()}
          offline={false}
          canOperate
        />
      </QueryClientProvider>
    );

    const startDrag = async (sessionId: string) => {
      const card = await screen.findByTestId(`session-board-card-${sessionId}`);
      const draggable = card.closest('[draggable="true"]');
      expect(draggable).not.toBeNull();
      fireEvent.dragStart(draggable!, { dataTransfer: dragTransfer() });
    };

    // 1. Start dragging peer Normal card -> source Normal bucket returns 403 while catalog & summary
    // stay 200 -> drag is cancelled, dragOver/drop on existing High column sends 0 PATCH.
    await startDrag("sess-peer-drag");
    const highCol = screen.getByTestId("board-label-column-ll-high");
    fireEvent.dragOver(highCol);
    expect(screen.getByTestId("board-label-drop-hint-ll-high")).toBeInTheDocument();

    peerNormalDenied = true;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    await waitFor(() => {
      expect(screen.getByTestId("board-label-column-denied-ll-normal")).toHaveTextContent(
        "Access denied for peer-box."
      );
      expect(screen.queryByTestId("board-label-drop-hint-ll-high")).not.toBeInTheDocument();
    });

    fireEvent.dragOver(highCol);
    expect(screen.queryByTestId("board-label-drop-hint-ll-high")).not.toBeInTheDocument();
    fireEvent.drop(highCol);
    await act(async () => {
      await Promise.resolve();
    });
    expect(patchCalls).toHaveLength(0);

    // 2. Reauthorize Normal, start a fresh drag -> 403 again -> dragOver/drop on No Priority
    // (clear) also sends 0 PATCH.
    peerNormalDenied = false;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    await startDrag("sess-peer-drag");
    const noneCol = screen.getByTestId("board-label-column-none");
    fireEvent.dragOver(noneCol);
    expect(screen.getByTestId("board-label-drop-hint-none")).toBeInTheDocument();

    peerNormalDenied = true;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    await waitFor(() => {
      expect(screen.getByTestId("board-label-column-denied-ll-normal")).toHaveTextContent(
        "Access denied for peer-box."
      );
      expect(screen.queryByTestId("board-label-drop-hint-none")).not.toBeInTheDocument();
    });

    fireEvent.dragOver(noneCol);
    fireEvent.drop(noneCol);
    await act(async () => {
      await Promise.resolve();
    });
    expect(patchCalls).toHaveLength(0);

    // 3. While peer Normal remains 403, the healthy local owner in the same Normal column still
    // drags and drops to High cleanly (1 PATCH for sess-local-drag).
    await startDrag("sess-local-drag");
    fireEvent.dragOver(highCol);
    expect(screen.getByTestId("board-label-drop-hint-ll-high")).toBeInTheDocument();
    fireEvent.drop(highCol);

    await waitFor(() => {
      expect(patchCalls).toHaveLength(1);
    });
    expect(patchCalls[0]?.url).toContain("/sessions/sess-local-drag/labels");
    expect(patchCalls[0]?.body).toMatchObject({ add: ["ll-high"] });
  });

  it("Should finish Create and move with 1 PATCH during transient 409 revision conflicts or 503 head errors while cancelling with 0 PATCH on a real 403 head denial", async () => {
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

    const peerCard = {
      ...primarySessionFixture,
      id: "sess-peer-409",
      name: "Peer 409 Session",
      computerId: "cmp_peer",
      profile_name: "work",
      label_root_id: "sess-peer-409",
      label_revision: "r2",
      session_labels: [peerNormalOnly.labels[0]!],
    };

    let peerHeadFailure: Error | null = null;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionsQuery;
      if (computerId === "cmp_peer") {
        if (peerHeadFailure) throw peerHeadFailure;
        return makePage([], {
          label_catalog_revision: req.label_catalog_revision ?? "c5",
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

    const createCalls: string[] = [];
    const patchCalls: Array<{ url: string; body: Record<string, unknown> }> = [];
    let handleCreate: () => Promise<Response> = async () => jsonResponse({}, 500);
    let currentCatalogRev = "c5";

    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (init?.method ?? "GET").toUpperCase();
        if (method === "POST" && url.includes("/api/session-labels/edits")) {
          createCalls.push(url);
          return handleCreate();
        }
        if (method === "PATCH" && url.includes("/sessions/sess-peer-409/labels")) {
          const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
          patchCalls.push({ url, body });
          return jsonResponse({
            root_id: "sess-peer-409",
            revision: "r3",
            catalog_revision: body.catalog_revision ?? currentCatalogRev,
            label_ids: (body.add as string[]) ?? [],
          });
        }
        return jsonResponse({});
      })
    );

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const sources = makeLabelSources([LOCAL_DEFAULT_PRIO, peerNormalOnly]);
    const { result } = renderHook(
      () =>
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
      { wrapper: wrap(client) }
    );

    await waitFor(() =>
      expect(result.current.headStatusBySource.get("cmp_peer\0work")?.settled).toBe(true)
    );

    const highCol = result.current.columns.find(c => c.label === "High")!;
    const plan = result.current.planFor(peerCard, highCol);
    expect(plan.kind).toBe("remote_create");

    // 1. Transient 409 (session_label_stale) on the peer's source head during catalog revision bump
    // (c5 -> c6) must NOT invalidate Create and move; exactly 1 PATCH lands with revision c6.
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    expect(result.current.remoteCreate).not.toBeNull();

    handleCreate = async () => {
      currentCatalogRev = "c6";
      peerHeadFailure = Object.assign(new Error("Label catalog revision mismatch"), {
        status: 409,
        code: "session_label_stale",
      });
      return jsonResponse({
        revision: "c6",
        label: {
          id: "pw-high-409",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      });
    };

    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    expect(patchCalls).toHaveLength(1);
    expect(patchCalls[0]?.body).toMatchObject({
      expected_revision: "r2",
      catalog_revision: "c6",
      add: ["pw-high-409"],
    });
    expect(result.current.remoteCreate).toBeNull();
    expect(result.current.pendingCardId).toBeNull();

    // 2. Transient 503 on the source head while Create and move is in flight also finishes with 1 PATCH.
    peerHeadFailure = null;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    createCalls.length = 0;
    patchCalls.length = 0;
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    handleCreate = async () => {
      currentCatalogRev = "c7";
      peerHeadFailure = Object.assign(new Error("Service unavailable"), { status: 503 });
      return jsonResponse({
        revision: "c7",
        label: {
          id: "pw-high-503",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      });
    };
    await act(async () => {
      await result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);
    expect(patchCalls).toHaveLength(1);
    expect(patchCalls[0]?.body).toMatchObject({
      catalog_revision: "c7",
      add: ["pw-high-503"],
    });
    expect(result.current.remoteCreate).toBeNull();

    // 3. Real 403 on the source head STILL cancels immediately and sends 0 PATCH.
    peerHeadFailure = null;
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    createCalls.length = 0;
    patchCalls.length = 0;
    await act(async () => {
      await result.current.executeTransition(peerCard, plan, highCol);
    });
    let resolveForbiddenCreate!: (resp: Response) => void;
    handleCreate = () =>
      new Promise<Response>(resolve => {
        resolveForbiddenCreate = resolve;
      });
    let confirmPromise!: Promise<void>;
    act(() => {
      confirmPromise = result.current.handleConfirmRemoteCreate();
    });
    expect(createCalls).toHaveLength(1);

    peerHeadFailure = Object.assign(new Error("Access denied"), {
      status: 403,
      code: "session_label_forbidden",
    });
    await act(async () => {
      await client.invalidateQueries({ queryKey: sessionKeys.forComputer("cmp_peer").lists() });
    });
    await waitFor(() => expect(result.current.remoteCreate).toBeNull());
    expect(result.current.pendingCardId).toBeNull();

    resolveForbiddenCreate(
      jsonResponse({
        revision: "c8",
        label: {
          id: "pw-high-403",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pw-prio",
          position: 1,
          archived: false,
        },
      })
    );
    await act(async () => {
      await confirmPromise;
    });
    expect(patchCalls).toHaveLength(0);
  });
});

describe("Kanban label moves for Multiple groups", () => {
  const multiLabel = (id: string, name: string, groupId: string, position: number) => ({
    id,
    name,
    name_key: name.toLowerCase(),
    color: "#3B82F6",
    group_id: groupId,
    position,
    archived: false,
  });
  const LOCAL_MULTI: SessionLabelSourceCatalog = {
    computerId: LOCAL_COMPUTER_ID,
    computerName: "This computer",
    profileId: "default",
    profileName: "default",
    revision: "c8",
    status: "ok",
    canManage: true,
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: "c8",
    groups: [
      { id: "lg-needs", name: "Needs me", name_key: "needs me", mode: "multiple", position: 0 },
      { id: "lg-flags", name: "Flags", name_key: "flags", mode: "multiple", position: 1 },
    ],
    labels: [
      multiLabel("ll-approve", "Approve", "lg-needs", 0),
      multiLabel("ll-decide", "Decide", "lg-needs", 1),
      multiLabel("ll-feedback", "Feedback", "lg-needs", 2),
      multiLabel("ll-test", "Test", "lg-needs", 3),
      multiLabel("ll-reference", "Reference", "lg-flags", 0),
      multiLabel("ll-focus", "Focus", "lg-flags", 1),
    ],
  };
  const NEEDS_REF = {
    computerId: LOCAL_COMPUTER_ID,
    profileId: "default",
    id: "lg-needs",
    fallbackGroupName: "Needs me",
    fallbackGroupNameKey: "needs me",
    fallbackGroupMode: "multiple" as const,
  };
  const [approve, decide, , , reference] = LOCAL_MULTI.labels;
  const multiRoot = {
    ...primarySessionFixture,
    id: "sess-multi",
    name: "Multi value session",
    computerId: LOCAL_COMPUTER_ID,
    profile_name: "default",
    label_root_id: "sess-multi",
    label_revision: "r1",
    session_labels: [approve!, decide!, reference!],
  };

  function stubLabelPatches() {
    const calls: Array<{ url: string; method: string; body: Record<string, unknown> }> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = requestUrl(input);
        const method = (init?.method ?? "GET").toUpperCase();
        if (method !== "GET") {
          calls.push({ url, method, body: JSON.parse(String(init?.body ?? "{}")) });
        }
        if (method === "PATCH" && url.includes("/labels")) {
          return jsonResponse({
            root_id: "sess-multi",
            revision: "r2",
            catalog_revision: "c8",
            label_ids: [],
          });
        }
        if (method === "GET" && url.includes("/api/profiles")) return jsonResponse([]);
        return jsonResponse({});
      })
    );
    return calls;
  }

  beforeEach(() => {
    vi.clearAllMocks();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("Should drag one occurrence between label columns and remove only the source value", async () => {
    const buckets = [
      { label_id: "ll-approve", total: 1 },
      { label_id: "ll-decide", total: 1 },
      { label_id: "ll-feedback", total: 0 },
      { label_id: "ll-test", total: 0 },
      { label_id: null, total: 0 },
    ];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionsQuery;
      const inBucket = req.label_bucket === "ll-approve" || req.label_bucket === "ll-decide";
      return makePage(inBucket ? [multiRoot] : [], {
        label_catalog_revision: "c8",
        label_buckets: buckets,
        page: {
          has_more: false,
          limit: req.label_bucket || req.unlabeled ? 50 : 1,
          total: inBucket ? 1 : 0,
          working: 0,
          needs_you: 0,
        },
      });
    });
    const calls = stubLabelPatches();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const dragTransfer = () => ({ effectAllowed: "move", setData: vi.fn() });

    render(
      <QueryClientProvider client={client}>
        <SessionsBoardLabelColumns
          scope={{ kind: "all" }}
          lens={{ profile: "default" }}
          computerId={LOCAL_COMPUTER_ID}
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: NEEDS_REF }}
          labelSources={makeLabelSources([LOCAL_MULTI])}
          onLabelViewChange={vi.fn()}
          onToggleFold={vi.fn()}
          workspaceNameOf={() => "storefront"}
          onOpen={vi.fn()}
          offline={false}
          canOperate
        />
      </QueryClientProvider>
    );

    const dragFrom = async (bucketId: string) => {
      const column = await screen.findByTestId(`board-label-column-${bucketId}`);
      const cardEl = await within(column).findByTestId("session-board-card-sess-multi");
      fireEvent.dragStart(cardEl.closest('[draggable="true"]')!, { dataTransfer: dragTransfer() });
    };

    // The root shows once per assigned value.
    await dragFrom("ll-approve");
    await within(screen.getByTestId("board-label-column-ll-decide")).findByTestId(
      "session-board-card-sess-multi"
    );

    // Approve -> Feedback: add Feedback and remove only Approve.
    const feedback = screen.getByTestId("board-label-column-ll-feedback");
    fireEvent.dragOver(feedback);
    expect(screen.getByTestId("board-label-drop-hint-ll-feedback")).toHaveTextContent(
      "Move from Approve to Feedback"
    );
    fireEvent.drop(feedback);
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]?.url).toContain("/sessions/sess-multi/labels");
    expect(calls[0]?.body).toEqual({
      expected_revision: "r1",
      catalog_revision: "c8",
      add: ["ll-feedback"],
      remove: ["ll-approve"],
    });

    // Decide -> No Needs me: remove only Decide, never clear the group.
    await dragFrom("ll-decide");
    const none = screen.getByTestId("board-label-column-none");
    fireEvent.dragOver(none);
    fireEvent.drop(none);
    await waitFor(() => expect(calls).toHaveLength(2));
    expect(calls[1]?.body).toEqual({
      expected_revision: "r1",
      catalog_revision: "c8",
      remove: ["ll-decide"],
    });

    // Same target is a no-op.
    await dragFrom("ll-approve");
    const approveCol = screen.getByTestId("board-label-column-ll-approve");
    fireEvent.dragOver(approveCol);
    fireEvent.drop(approveCol);
    await act(async () => {
      await Promise.resolve();
    });
    expect(calls).toHaveLength(2);
    expect(calls.every(call => call.method === "PATCH" && call.url.includes("/labels"))).toBe(true);
  });

  it("Should keep keyboard focus on the correct computer when Together shows matching session IDs", async () => {
    const user = userEvent.setup();
    const peerCatalog = { ...LOCAL_MULTI, computerId: "cmp_peer", computerName: "Peer" };
    const calls = stubLabelPatches();
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const peer = computerId === peerCatalog.computerId;
      const moved = peer && calls.length > 0;
      const root = {
        ...multiRoot,
        computerId,
        name: peer ? "Peer review" : "Local review",
        label_last_activity_at: peer ? "2026-12-17T10:00:00Z" : "2026-12-17T11:00:00Z",
        session_labels: moved ? [approve!, reference!] : multiRoot.session_labels,
      };
      const inBucket =
        filters?.label_bucket === "ll-approve" || (!moved && filters?.label_bucket === "ll-decide");
      return makePage(!filters?.label_bucket || inBucket ? [root] : [], {
        label_catalog_revision: "c8",
        label_buckets: [
          { label_id: "ll-approve", total: 1 },
          { label_id: "ll-decide", total: moved ? 0 : 1 },
          { label_id: "ll-feedback", total: 0 },
          { label_id: "ll-test", total: 0 },
          { label_id: null, total: 0 },
        ],
      });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <SessionsBoardLabelColumns
          together
          scope={{ kind: "all" }}
          lens={{ profile: "default" }}
          currentSessionId={sessionRowKeyFor({
            id: multiRoot.id,
            computerId: peerCatalog.computerId,
          })}
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: NEEDS_REF }}
          labelSources={makeLabelSources([LOCAL_MULTI, peerCatalog])}
          onLabelViewChange={vi.fn()}
          onToggleFold={vi.fn()}
          workspaceNameOf={() => "storefront"}
          onOpen={vi.fn()}
        />
      </QueryClientProvider>
    );

    const target = within(await screen.findByTestId("board-label-column-ll-approve"));
    const source = within(await screen.findByTestId("board-label-column-ll-decide"));
    const peerMove = "Move Peer review to column";
    const trigger = await source.findByRole("button", { name: peerMove });
    expect(await target.findByRole("button", { name: /^Local review/ })).not.toHaveAttribute(
      "aria-current",
      "true"
    );
    expect(await target.findByRole("button", { name: /Peer review/, current: true })).toBeVisible();
    trigger.focus();
    await user.keyboard("{Enter}");
    await user.click(await screen.findByTestId("board-label-card-move-sess-multi-to-ll-approve"));
    await waitFor(() => expect(calls).toHaveLength(1));
    expect(calls[0]?.body).toEqual({
      expected_revision: "r1",
      catalog_revision: "c8",
      remove: ["ll-decide"],
    });
    await waitFor(() => expect(target.getByRole("button", { name: peerMove })).toHaveFocus());
    expect(source.queryByRole("button", { name: peerMove })).toBeNull();
    expect(source.getByRole("button", { name: "Move Local review to column" })).toBeVisible();
    client.clear();
  });

  it("Should move a card between Status label swimlanes with drag and Move to lane", async () => {
    const calls = stubLabelPatches();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labelSources = makeLabelSources([LOCAL_MULTI]);
    const needsFacet = labelSources.facets.find(f => f.group?.name_key === "needs me")!;
    const sk = sourceCatalogKey(LOCAL_COMPUTER_ID, "default");
    const lane = (id: string | null, name: string): BoardStatusLabelLane => {
      const key = id ? `${LOCAL_COMPUTER_ID}:default:${id}` : "none";
      return {
        key,
        bucket: { key, isMissing: id === null, labelIdBySource: new Map([[sk, id]]) },
        foldBucketId: id,
        testIdSuffix: id ?? "none",
        name,
        color: null,
        archived: false,
        count: 1,
        countBySource: new Map([[sk, 1]]),
      };
    };
    const lanes = [
      lane("ll-approve", "Approve"),
      lane("ll-decide", "Decide"),
      lane("ll-test", "Test"),
    ];
    const keyOf = (name: string) => lanes.find(l => l.name === name)!.key;

    const { result, rerender } = renderHook(
      ({ facet }) =>
        useBoardStatusLaneLabelMoves({
          groupRef: NEEDS_REF,
          facet,
          lanes,
          labelSources,
          computerId: LOCAL_COMPUTER_ID,
          offline: false,
        }),
      { wrapper: wrap(client), initialProps: { facet: needsFacet } }
    );
    expect(result.current.enabled).toBe(true);

    // Drag Approve -> Test: add Test and remove only Approve.
    act(() => result.current.startDrag(multiRoot, keyOf("Approve")));
    expect(result.current.dragPlanFor(keyOf("Test"))).toMatchObject({
      kind: "set",
      labelId: "ll-test",
      removeLabelIds: ["ll-approve"],
    });
    expect(result.current.dragPlanFor(keyOf("Approve"))?.kind).toBe("noop");
    await act(async () => {
      await result.current.dropOn(keyOf("Test"));
    });
    expect(calls).toHaveLength(1);
    expect(calls[0]?.body).toEqual({
      expected_revision: "r1",
      catalog_revision: "c8",
      add: ["ll-test"],
      remove: ["ll-approve"],
    });

    // Move to lane Decide (already assigned): remove only Approve.
    await act(async () => {
      await result.current.move(multiRoot, keyOf("Decide"), keyOf("Approve"));
    });
    expect(calls[1]?.body).toEqual({
      expected_revision: "r1",
      catalog_revision: "c8",
      remove: ["ll-approve"],
    });

    // Neither Feedback nor No Needs me has a visible lane. Both remain keyboard destinations.
    const feedback = result.current.targets.find(target => target.label === "Feedback")!;
    const missing = result.current.targets.find(target => target.label === "No Needs me")!;
    await act(async () => {
      await result.current.move(multiRoot, feedback.key, keyOf("Decide"));
      await result.current.move(multiRoot, missing.key, keyOf("Approve"));
    });
    expect(calls[2]?.body).toEqual({
      expected_revision: "r1",
      catalog_revision: "c8",
      add: ["ll-feedback"],
      remove: ["ll-decide"],
    });
    expect(calls[3]?.body).toEqual({
      expected_revision: "r1",
      catalog_revision: "c8",
      remove: ["ll-approve"],
    });

    // Only label PATCHes ran: the runtime Status of the session never changes.
    expect(calls.every(call => call.method === "PATCH" && call.url.includes("/labels"))).toBe(true);

    // Single groups keep read-only swimlanes.
    const singleFacet = makeLabelSources([LOCAL_DEFAULT_PRIO]).facets[0]!;
    rerender({ facet: singleFacet });
    expect(result.current.enabled).toBe(false);
    expect(result.current.targets).toEqual([]);
  });
});
