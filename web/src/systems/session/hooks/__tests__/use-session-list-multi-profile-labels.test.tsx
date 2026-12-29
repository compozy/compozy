// Suite: Session List label bucket-head wiring and single-computer multi-profile label reads.
// Invariant:
//   1. Real useSessionListView compiles label_group_by into a limit=1 bucket-head read so
//      view.catalog.labelBuckets populates used archived buckets and hides empty sections.
//   2. Single-computer multi-profile reads (All profiles or scoped remote with >= 2 profiles)
//      fan out per concrete { profile } across catalog, pinned, groups, and totals without ever
//      sending all_profiles=true under label constraints.
//   3. Scoped remote computers with one profile defining a sort group preserve that remote's
//      exact stored order without injecting local's opposing label_sort_order override.
//   4. Failing a sibling profile catalog or page read keeps healthy siblings visible without
//      broadening or surfacing stale rows from the failed profile.
// Owning layer: hooks (systems/session/hooks)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import type { DataScope } from "@/systems/workspace";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage, fetchSessionFacets } from "../../adapters/session-catalog-api";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type {
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import type {
  SessionCatalogPageResponse,
  SessionFolderPayload,
  SessionListFilters,
  SessionPayload,
} from "../../types";
import type { SessionLabelSourcesModel } from "../use-session-label-sources";
import { useMultiProfileLabelCatalog } from "../use-session-list-multi-profile-labels";
import { unanimousInstanceThreads } from "../../lib/session-list-multi-profile-labels-helpers";
import { useSessionListView } from "../use-session-list-view";
import { useSessionWindowFilters } from "../use-session-window-filters";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

let mockProfileScope: {
  params: { profile: string } | { all_profiles: true };
  key: string;
  aggregate: boolean;
  destination: string;
  scopeLabel: string;
  ownerOf: () => undefined;
} = {
  params: { profile: "default" },
  key: "profile:default",
  aggregate: false,
  destination: "default",
  scopeLabel: "default",
  ownerOf: () => undefined,
};

vi.mock("@/systems/profiles/hooks/use-profile-read-scope", async importOriginal => {
  const actual =
    await importOriginal<typeof import("@/systems/profiles/hooks/use-profile-read-scope")>();
  return {
    ...actual,
    useProfileReadScope: () => mockProfileScope,
  };
});

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => mockProfileScope,
    useProfiles: () => ({ data: [], isLoading: false, isError: false, refetch: vi.fn() }),
  };
});

let mockDataScope: DataScope = { kind: "all" };

vi.mock("@/systems/workspace/hooks/use-active-workspace", () => ({
  useActiveWorkspace: () => ({
    dataScope: mockDataScope,
    registeredWorkspaces: [
      { id: "ws-alpha", name: "Alpha" },
      { id: "ws-beta", name: "Beta" },
    ],
  }),
  useDataScope: () => mockDataScope,
}));

vi.mock("@/systems/agent", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/agent")>();
  return {
    ...actual,
    useAgentInstances: () => [],
  };
});

let mockLabelView: SessionLabelViewState = DEFAULT_SESSION_LABEL_VIEW_STATE;

vi.mock("../use-session-label-sources", async importOriginal => {
  const actual = await importOriginal<typeof import("../use-session-label-sources")>();
  return {
    ...actual,
    useSessionLabelViewState: () => ({
      view: mockLabelView,
      setView: vi.fn(),
      clearFilters: vi.fn(),
      toggleFold: vi.fn(),
    }),
  };
});

let mockWindowGroupBy: "none" | "project" = "none";
let mockWindowSort: "updated" | "manual" = "updated";

vi.mock("../use-session-window-order", () => ({
  useSessionWindowOrder: () => ({
    sort: mockWindowSort,
    groupBy: mockWindowGroupBy,
    computers: "all" as const,
    computerScope: "all",
    setSort: vi.fn(),
    setGroupBy: vi.fn(),
    alwaysOn: "inline" as const,
    setComputers: vi.fn(),
    setAlwaysOn: vi.fn(),
    setComputerScope: vi.fn(),
  }),
}));

vi.mock("../use-session-sidebar-state", async importOriginal => {
  const actual = await importOriginal<typeof import("../use-session-sidebar-state")>();
  return {
    ...actual,
    useSessionSidebarState: () => ({
      shelf: "active" as const,
      setShelf: vi.fn(),
      filters: { type: null, agent: null, model: null, project: null, automation: false },
      setFilters: vi.fn(),
      showEmptyProjects: false,
      setShowEmptyProjects: vi.fn(),
      foldAll: false,
      setFoldAll: vi.fn(),
      openThreadIds: new Set<string>(),
      folderFolds: new Set<string>(),
    }),
  };
});

let mockFoldersLayout: { folders: SessionFolderPayload[] } | undefined = undefined;

vi.mock("../use-session-folders", () => ({
  useSessionFolders: () => ({
    layout: mockFoldersLayout,
    loading: false,
    loadError: undefined,
    pendingEdits: [],
  }),
}));

vi.mock("../use-workspace-layout", () => ({
  useProjectFolderGroups: ({ groups }: { groups: unknown[] }) => ({
    groups,
    projectFolders: undefined,
    loadError: undefined,
  }),
}));

function makeSession(
  id: string,
  name: string,
  overrides: Partial<SessionPayload> = {}
): SessionPayload {
  return {
    ...primarySessionFixture,
    id,
    name,
    label_root_id: id,
    ...overrides,
  };
}

function makePage(
  sessions: SessionPayload[],
  overrides: Partial<SessionCatalogPageResponse> = {},
  req?: SessionListFilters
): SessionCatalogPageResponse {
  return {
    ...(req?.label_catalog_revision ? { label_catalog_revision: req.label_catalog_revision } : {}),
    ...overrides,
    sessions,
    page: {
      has_more: false,
      limit: 50,
      total: sessions.length,
      working: 0,
      needs_you: 0,
      unit: "thread",
      ...overrides.page,
    },
  };
}

function makeFacets(
  all: number,
  needsYou: number,
  working: number,
  idle: number,
  wsId = "ws-alpha"
) {
  const counts = {
    all,
    needs_you: needsYou,
    working,
    finished: 0,
    idle,
    terminal_approvals: 0,
    instances_needing_attention: 0,
    board: { needs_you: needsYou, working, waiting: 0, in_review: 0, done: idle },
  };
  return {
    facets: counts,
    by_workspace: [{ workspace_id: wsId, facets: counts }],
    by_profile: [],
    later: 0,
  };
}

function makeSources(sources: SessionLabelSourceCatalog[]): SessionLabelSourcesModel {
  return {
    sources,
    bySourceKey: new Map(
      sources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
    ),
    facets: buildSharedLabelFacets(sources),
    isLoading: false,
    hasAnySupportedSource: sources.some(src => src.status === "ok"),
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false }),
  };
}

function createWrapper() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  );
}

function setWindowLabelView(
  _computerScope: string,
  _profileKey: string,
  view: SessionLabelViewState
) {
  mockLabelView = view;
}

describe("useSessionListView label bucket head and multi-profile label reads", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockLabelView = DEFAULT_SESSION_LABEL_VIEW_STATE;
    mockDataScope = { kind: "all" };
    mockWindowGroupBy = "none";
    mockWindowSort = "updated";
    mockFoldersLayout = undefined;
    mockProfileScope = {
      params: { profile: "default" },
      key: "profile:default",
      aggregate: false,
      destination: "default",
      scopeLabel: "default",
      ownerOf: () => undefined,
    };
  });

  // Invariant: the list, the board and the map of one window read the same search text.
  it("Should keep the search text of a window for its other views and for the next list", async () => {
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(makePage([]));
    vi.mocked(fetchSessionFacets).mockResolvedValue(makeFacets(0, 0, 0, 0));
    const Client = createWrapper();
    const inWindow = (scopeId: string) => ({
      wrapper: ({ children }: { children: ReactNode }) => (
        <WindowScopeContext value={scopeId}>
          <Client>{children}</Client>
        </WindowScopeContext>
      ),
    });
    const list = renderHook(() => useSessionListView({ sharesSearch: true }), inWindow("win-one"));
    act(() => list.result.current.setSearch?.(" fix "));
    const other = renderHook(() => useSessionWindowFilters(), inWindow("win-one"));
    await waitFor(() =>
      expect(other.result.current.params).toEqual({ q: "fix", search_fields: "title_agent" })
    );
    list.unmount();
    expect(
      renderHook(() => useSessionListView({ sharesSearch: true }), inWindow("win-one")).result
        .current.search
    ).toBe(" fix ");
    expect(
      renderHook(() => useSessionWindowFilters(), inWindow("win-two")).result.current.params
    ).toEqual({});
    act(() => other.result.current.setSearch(""));
    expect(other.result.current.params).toEqual({});
  });

  it("Should compile label_group_by into a limit=1 bucket-head read on useSessionListView so labelBuckets populate without unbucketed rows", async () => {
    const localSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c5",
      status: "ok",
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "lg-prio",
          position: 0,
          archived: false,
        },
      ],
    };
    const groupRef = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };
    setWindowLabelView("all", "profile:default", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: groupRef,
    });

    const catalogCalls: SessionListFilters[] = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      catalogCalls.push(req);
      if (req.pinned === "only") return makePage([]);
      return makePage([makeSession("sess-arch-1", "Archived Root")], {
        label_buckets: [
          { label_id: "ll-high", total: 0 },
          {
            label_id: "ll-arch-1",
            total: 1,
            archived_label: {
              id: "ll-arch-1",
              name: "Legacy Urgent",
              name_key: "legacy urgent",
              color: "#EF4444",
              group_id: "lg-prio",
              position: 0,
              archived: true,
            },
          },
          { label_id: null, total: 0 },
        ],
        page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
      });
    });
    vi.mocked(fetchSessionFacets).mockResolvedValue(makeFacets(1, 0, 0, 1));

    const { result } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([localSource]),
        }),
      { wrapper: createWrapper() }
    );

    await waitFor(() => expect(result.current.catalog?.labelBuckets).toHaveLength(3));
    const headCalls = catalogCalls.filter(req => req.pinned !== "only");
    expect(headCalls).toHaveLength(1);
    expect(headCalls[0]?.label_group_by).toBe("lg-prio");
    expect(headCalls[0]?.limit).toBe(1);
    expect(headCalls[0]?.label_view).toBe("threads");
    expect(result.current.catalog?.labelBuckets?.find(b => b.label_id === "ll-arch-1")?.total).toBe(
      1
    );
  });

  it("Should bypass folder partitions for label bucket-head reads in project scope with manual folders and restore partitions when grouping clears", async () => {
    mockDataScope = { kind: "project", workspaceId: "ws-alpha" };
    mockWindowSort = "manual";
    mockFoldersLayout = {
      folders: [
        {
          id: "f-release",
          name: "Release prep",
          workspace_id: "ws-alpha",
          profile_id: "default",
          position: 0,
          session_count: 1,
          created_at: "2026-10-17T00:00:00Z",
          updated_at: "2026-10-17T00:00:00Z",
        },
      ],
    };
    const localSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c6",
      status: "ok",
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-crit",
          name: "Critical",
          name_key: "critical",
          color: "#EF4444",
          group_id: "lg-prio",
          position: 0,
          archived: false,
        },
      ],
    };
    const groupRef = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };
    setWindowLabelView("all", "profile:default", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: groupRef,
    });

    const catalogCalls: SessionListFilters[] = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      catalogCalls.push(req);
      if (req.pinned === "only") return makePage([]);
      if (req.label_group_by === "lg-prio") {
        return makePage([makeSession("sess-crit", "Critical thread")], {
          label_catalog_revision: "c6",
          label_buckets: [
            { label_id: "ll-crit", total: 1 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0, unit: "thread" },
        });
      }
      return makePage([makeSession("sess-foldered", "Foldered thread")]);
    });
    vi.mocked(fetchSessionFacets).mockResolvedValue(makeFacets(1, 0, 0, 1));

    const { result, rerender } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([localSource]),
        }),
      { wrapper: createWrapper() }
    );

    await waitFor(() => expect(result.current.catalog?.labelBuckets).toHaveLength(2));
    expect(result.current.partitions).toBeUndefined();
    expect(result.current.catalog?.failed).toBe(false);
    const headCalls = catalogCalls.filter(req => req.pinned !== "only");
    expect(headCalls).toHaveLength(1);
    expect(headCalls[0]?.workspace_id).toBe("ws-alpha");
    expect(headCalls[0]?.all_workspaces).toBeUndefined();
    expect(headCalls[0]?.label_group_by).toBe("lg-prio");
    expect(headCalls[0]?.limit).toBe(1);
    expect(headCalls[0]?.folder).toBeUndefined();

    // Clearing Group by restores folder partitions cleanly.
    act(() => {
      setWindowLabelView("all", "profile:default", {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        groupBy: null,
      });
    });
    rerender();
    await waitFor(() => expect(result.current.partitions?.has("f-release")).toBe(true));
  });

  it("Should fan out per-profile reads for local All profiles under No labels without ever sending all_profiles=true", async () => {
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
      ownerOf: () => undefined,
    };
    const defaultSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c2",
      status: "ok",
      groups: [],
      labels: [],
    };
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c4",
      status: "ok",
      groups: [],
      labels: [],
    };
    setWindowLabelView("all", "all-profiles", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    });

    const pageCalls: SessionListFilters[] = [];
    const facetCalls: SessionListFilters[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      pageCalls.push(req);
      if (req.pinned === "only") {
        if (req.profile === "default")
          return makePage([makeSession("pin-def", "Default Pin")], {}, req);
        if (req.profile === "personal")
          return makePage([makeSession("pin-per", "Personal Pin")], {}, req);
        return makePage([], {}, req);
      }
      if (req.profile === "default") {
        return makePage(
          [
            makeSession("sess-def-unlab", "Default Unlabeled", {
              updated_at: "2026-12-15T10:00:00Z",
            }),
          ],
          {},
          req
        );
      }
      if (req.profile === "personal") {
        return makePage(
          [
            makeSession("sess-per-unlab", "Personal Unlabeled", {
              updated_at: "2026-12-15T11:00:00Z",
            }),
          ],
          {},
          req
        );
      }
      return makePage([], {}, req);
    });

    vi.mocked(fetchSessionFacets).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      facetCalls.push(req);
      if (req.profile === "default") return makeFacets(2, 1, 0, 1, "ws-alpha");
      if (req.profile === "personal") return makeFacets(3, 0, 2, 1, "ws-beta");
      return makeFacets(0, 0, 0, 0);
    });

    const { result } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([defaultSource, personalSource]),
        }),
      { wrapper: createWrapper() }
    );

    await waitFor(() => expect(result.current.catalog?.sessions).toHaveLength(2));
    await waitFor(() => expect(result.current.pinned?.sessions).toHaveLength(2));
    await waitFor(() =>
      expect(result.current.totals).toEqual({ needsYou: 1, working: 2, idle: 2 })
    );

    expect(result.current.catalog?.sessions.map(s => s.id)).toEqual([
      "sess-per-unlab",
      "sess-def-unlab",
    ]);
    expect(result.current.pinned?.sessions.map(s => s.id)).toEqual(["pin-def", "pin-per"]);

    // Zero scoped label reads may carry all_profiles=true.
    expect(pageCalls.some(c => c.all_profiles === true)).toBe(false);
    expect(
      pageCalls.every(
        c => c.unlabeled === true && (c.profile === "default" || c.profile === "personal")
      )
    ).toBe(true);
    const labelFacetCalls = facetCalls.filter(c => c.unlabeled === true);
    expect(labelFacetCalls.length).toBeGreaterThanOrEqual(2);
    expect(labelFacetCalls.some(c => c.all_profiles === true)).toBe(false);
  });

  it("Should preserve a scoped remote computer's opposing Priority order across default + open-design and advance only the blocking cursor", async () => {
    const remoteId = "comp_remote" as ComputerId;
    const localSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "cl1",
      status: "ok",
      groups: [
        {
          id: "lg-local-prio",
          name: "Priority",
          name_key: "priority",
          mode: "single",
          position: 0,
        },
      ],
      labels: [
        {
          id: "ll-l-u",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "lg-local-prio",
          position: 0,
          archived: false,
        },
        {
          id: "ll-l-h",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "lg-local-prio",
          position: 1,
          archived: false,
        },
        {
          id: "ll-l-n",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "lg-local-prio",
          position: 2,
          archived: false,
        },
        {
          id: "ll-l-l",
          name: "Low",
          name_key: "low",
          color: "#64748B",
          group_id: "lg-local-prio",
          position: 3,
          archived: false,
        },
      ],
    };
    const remoteDefault: SessionLabelSourceCatalog = {
      computerId: remoteId,
      computerName: "Peer",
      profileId: "default",
      profileName: "default",
      revision: "cr1",
      status: "ok",
      groups: [
        {
          id: "lg-remote-prio",
          name: "Priority",
          name_key: "priority",
          mode: "single",
          position: 0,
        },
      ],
      labels: [
        {
          id: "ll-r-l",
          name: "Low",
          name_key: "low",
          color: "#64748B",
          group_id: "lg-remote-prio",
          position: 0,
          archived: false,
        },
        {
          id: "ll-r-n",
          name: "Normal",
          name_key: "normal",
          color: "#3B82F6",
          group_id: "lg-remote-prio",
          position: 1,
          archived: false,
        },
        {
          id: "ll-r-h",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "lg-remote-prio",
          position: 2,
          archived: false,
        },
        {
          id: "ll-r-u",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "lg-remote-prio",
          position: 3,
          archived: false,
        },
      ],
    };
    const remoteOpenDesign: SessionLabelSourceCatalog = {
      computerId: remoteId,
      computerName: "Peer",
      profileId: "open-design",
      profileName: "Open Design",
      revision: "cr2",
      status: "ok",
      groups: [],
      labels: [],
    };

    // Sort anchor points to local's Priority while viewing scoped remote computer comp_remote.
    setWindowLabelView("all", "profile:default", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-local-prio" },
    });

    const remoteCalls: (SessionListFilters & { cursor?: string })[] = [];
    const lowRoot = makeSession("rem-low", "Remote Low", {
      created_at: "2026-12-15T10:00:00Z",
      label_sort_key: {
        root_id: "rem-low",
        created_at: "2026-12-15T10:00:00Z",
        value_id: "ll-r-l",
        archived: false,
        position: 0,
      },
    });
    const urgentRoot = makeSession("rem-urgent", "Remote Urgent", {
      created_at: "2026-12-15T09:00:00Z",
      label_sort_key: {
        root_id: "rem-urgent",
        created_at: "2026-12-15T09:00:00Z",
        value_id: "ll-r-u",
        archived: false,
        position: 3,
      },
    });
    const openDesignRoot = makeSession("rem-od", "Open Design Thread", {
      created_at: "2026-12-15T08:00:00Z",
      label_sort_key: {
        root_id: "rem-od",
        created_at: "2026-12-15T08:00:00Z",
        value_id: null,
        archived: false,
        position: null,
      },
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      remoteCalls.push(req);
      if (req.pinned === "only") return makePage([], {}, req);
      if (req.profile === "default") {
        if (req.cursor === "cur-rem-2") {
          return makePage(
            [urgentRoot],
            {
              page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
            },
            req
          );
        }
        return makePage(
          [lowRoot],
          {
            page: {
              has_more: true,
              next_cursor: "cur-rem-2",
              limit: 1,
              total: 2,
              working: 0,
              needs_you: 0,
            },
          },
          req
        );
      }
      if (req.profile === "open-design") {
        return makePage(
          [openDesignRoot],
          {
            page: { has_more: false, limit: 50, total: 1, working: 0, needs_you: 0 },
          },
          req
        );
      }
      return makePage([], {}, req);
    });
    vi.mocked(fetchSessionFacets).mockResolvedValue(makeFacets(1, 0, 0, 1));

    const { result } = renderHook(
      () =>
        useSessionListView({
          computerId: remoteId,
          labelSourcesOverride: makeSources([localSource, remoteDefault, remoteOpenDesign]),
        }),
      { wrapper: createWrapper() }
    );

    // Page 1 stops at blocking cutoff (rem-low) because default has more rows before open-design.
    await waitFor(() =>
      expect(result.current.catalog?.sessions.map(s => s.id)).toEqual(["rem-low"])
    );
    expect(result.current.catalog?.hasMore).toBe(true);

    // Remote default must NOT receive local's label_sort_order override; open-design gets label_sort_group="none".
    const defaultCall = remoteCalls.find(c => c.profile === "default" && c.pinned !== "only");
    const openDesignCall = remoteCalls.find(
      c => c.profile === "open-design" && c.pinned !== "only"
    );
    expect(defaultCall?.label_sort_group).toBe("lg-remote-prio");
    expect(defaultCall?.label_sort_order).toBeUndefined();
    expect(defaultCall?.sort).toBe("label");
    expect(openDesignCall?.label_sort_group).toBe("none");
    expect(openDesignCall?.sort).toBe("label");
    expect(remoteCalls.some(c => c.all_profiles === true)).toBe(false);

    // Load more advances ONLY default's cursor, releasing rem-urgent then rem-od in remote's stored order.
    act(() => {
      result.current.catalog?.loadMore();
    });
    await waitFor(() =>
      expect(result.current.catalog?.sessions.map(s => s.id)).toEqual([
        "rem-low",
        "rem-urgent",
        "rem-od",
      ])
    );
    expect(
      remoteCalls.filter(c => c.profile === "open-design" && c.pinned !== "only")
    ).toHaveLength(1);
    expect(remoteCalls.some(c => c.profile === "default" && c.cursor === "cur-rem-2")).toBe(true);
  });

  it("Should preserve healthy sibling profile rows, pins, and totals when another profile catalog fails without broadening", async () => {
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
      ownerOf: () => undefined,
    };
    const healthyDefault: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c2",
      status: "ok",
      groups: [],
      labels: [],
    };
    const failedPersonal: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "",
      status: "error",
      error: "catalog unavailable",
      groups: [],
      labels: [],
    };
    setWindowLabelView("all", "all-profiles", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    });

    const calls: SessionListFilters[] = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      calls.push(req);
      if (req.pinned === "only") return makePage([makeSession("pin-ok", "Healthy Pin")], {}, req);
      return makePage([makeSession("sess-ok", "Healthy Root")], {}, req);
    });
    vi.mocked(fetchSessionFacets).mockResolvedValue(makeFacets(1, 0, 1, 0));

    const { result } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([healthyDefault, failedPersonal]),
        }),
      { wrapper: createWrapper() }
    );

    await waitFor(() =>
      expect(result.current.catalog?.sessions.map(s => s.id)).toEqual(["sess-ok"])
    );
    await waitFor(() => expect(result.current.pinned?.sessions.map(s => s.id)).toEqual(["pin-ok"]));
    await waitFor(() =>
      expect(result.current.totals).toEqual({ needsYou: 0, working: 1, idle: 0 })
    );

    // Only healthy default was queried; failed personal was neither queried nor broadened via all_profiles.
    expect(calls.every(c => c.profile === "default" && c.all_profiles !== true)).toBe(true);
  });

  it("Should fan out per-profile project group facets under All profiles + No labels without all_profiles=true", async () => {
    mockWindowGroupBy = "project";
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
      ownerOf: () => undefined,
    };
    const defaultSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c2",
      status: "ok",
      groups: [],
      labels: [],
    };
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c4",
      status: "ok",
      groups: [],
      labels: [],
    };
    setWindowLabelView("all", "all-profiles", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    });

    const facetCalls: SessionListFilters[] = [];
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(makePage([]));
    vi.mocked(fetchSessionFacets).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      facetCalls.push(req);
      if (req.profile === "default") return makeFacets(2, 1, 0, 1, "ws-alpha");
      if (req.profile === "personal") return makeFacets(3, 0, 2, 1, "ws-beta");
      return makeFacets(0, 0, 0, 0);
    });

    const { result } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([defaultSource, personalSource]),
        }),
      { wrapper: createWrapper() }
    );

    await waitFor(() => expect(result.current.groups).toHaveLength(2));
    const totalsByWorkspace = new Map(
      result.current.groups.map(group => [
        group.scope.kind === "project" ? group.scope.workspaceId : "",
        group.total,
      ])
    );
    expect(totalsByWorkspace.get("ws-alpha")).toBe(2);
    expect(totalsByWorkspace.get("ws-beta")).toBe(3);

    const groupFacetCalls = facetCalls.filter(c => c.pinned === "exclude");
    expect(groupFacetCalls).toHaveLength(2);
    expect(groupFacetCalls.some(c => c.all_profiles === true)).toBe(false);
    expect(groupFacetCalls.every(c => c.unlabeled === true)).toBe(true);
  });

  it("Should gate failed sibling page reads without surfacing stale rows while preserving healthy siblings and retry", async () => {
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
      ownerOf: () => undefined,
    };
    const defaultSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c2",
      status: "ok",
      groups: [],
      labels: [],
    };
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c4",
      status: "ok",
      groups: [],
      labels: [],
    };
    setWindowLabelView("all", "all-profiles", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    });

    let personalPage1Calls = 0;
    let personalCursorCalls = 0;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      if (req.pinned === "only") return makePage([], {}, req);
      if (req.profile === "default") {
        return makePage(
          [
            makeSession("sess-def-healthy", "Healthy Default", {
              updated_at: "2026-12-15T12:00:00Z",
            }),
          ],
          {},
          req
        );
      }
      if (req.profile === "personal") {
        if (req.cursor === "cur-per-2") {
          personalCursorCalls += 1;
          throw new Error("503 personal page 2 failure");
        }
        personalPage1Calls += 1;
        if (personalPage1Calls === 1) {
          return makePage(
            [
              makeSession("sess-per-p1", "Personal Page 1", {
                updated_at: "2026-12-15T11:00:00Z",
              }),
            ],
            {
              page: {
                has_more: true,
                next_cursor: "cur-per-2",
                limit: 1,
                total: 2,
                working: 0,
                needs_you: 0,
              },
            },
            req
          );
        }
        return makePage(
          [
            makeSession("sess-per-rebuilt", "Personal Rebuilt Page 1", {
              updated_at: "2026-12-15T11:30:00Z",
            }),
          ],
          {},
          req
        );
      }
      return makePage([], {}, req);
    });
    vi.mocked(fetchSessionFacets).mockResolvedValue(makeFacets(1, 0, 0, 1));

    const { result } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([defaultSource, personalSource]),
        }),
      { wrapper: createWrapper() }
    );

    await waitFor(() =>
      expect(result.current.catalog?.sessions.map(s => s.id)).toEqual([
        "sess-def-healthy",
        "sess-per-p1",
      ])
    );

    // Trigger page 2 on personal -> fails; personal is removed from live merge without stale rows.
    act(() => {
      result.current.catalog?.loadMore();
    });
    await waitFor(() => expect(result.current.catalog?.failed).toBe(true));
    expect(result.current.catalog?.sessions.map(s => s.id)).toEqual(["sess-def-healthy"]);
    expect(personalCursorCalls).toBe(1);

    // Retry rebuilds personal cleanly from page 1 without replaying the failed cursor.
    act(() => {
      result.current.catalog?.retry();
    });
    await waitFor(() => expect(result.current.catalog?.failed).toBe(false));
    expect(personalCursorCalls).toBe(1);
    expect(personalPage1Calls).toBe(2);
    expect(result.current.catalog?.sessions.map(s => s.id)).toEqual([
      "sess-def-healthy",
      "sess-per-rebuilt",
    ]);
  });

  it("Should permanently invalidate cursors when a profile disappears and returns at the same revision", async () => {
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
      ownerOf: () => undefined,
    };
    const defaultSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c2",
      status: "ok",
      groups: [],
      labels: [],
    };
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c4",
      status: "ok",
      groups: [],
      labels: [],
    };
    setWindowLabelView("all", "all-profiles", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    });

    let curA2Calls = 0;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      if (req.pinned === "only") return makePage([], {}, req);
      if (req.profile === "default") {
        if (req.cursor === "cur-a2") {
          curA2Calls += 1;
          return makePage(
            [makeSession("sess-a2", "Default A2", { updated_at: "2026-12-15T10:00:00Z" })],
            {},
            req
          );
        }
        return makePage(
          [makeSession("sess-a1", "Default A1", { updated_at: "2026-12-15T12:00:00Z" })],
          {
            page: {
              has_more: true,
              next_cursor: "cur-a2",
              limit: 1,
              total: 2,
              working: 0,
              needs_you: 0,
            },
          },
          req
        );
      }
      return makePage(
        [makeSession("sess-b1", "Personal B1", { updated_at: "2026-12-15T11:00:00Z" })],
        {},
        req
      );
    });
    vi.mocked(fetchSessionFacets).mockResolvedValue(makeFacets(2, 0, 0, 2));

    const bothSources = makeSources([defaultSource, personalSource]);
    const withoutDefault = makeSources([
      { ...defaultSource, status: "error", error: "transiently gone" },
      personalSource,
    ]);

    const { result, rerender } = renderHook(
      ({ sources }: { sources: SessionLabelSourcesModel }) =>
        useSessionListView({ labelSourcesOverride: sources }),
      { wrapper: createWrapper(), initialProps: { sources: bothSources } }
    );

    await waitFor(() => expect(result.current.catalog?.hasMore).toBe(true));
    act(() => {
      result.current.catalog?.loadMore();
    });
    await waitFor(() => expect(curA2Calls).toBe(1));
    await waitFor(() =>
      expect(result.current.catalog?.sessions.map(s => s.id)).toEqual([
        "sess-a1",
        "sess-b1",
        "sess-a2",
      ])
    );

    // Profile default disappears -> signature changes, permanently wiping cur-a2.
    rerender({ sources: withoutDefault });
    await waitFor(() =>
      expect(result.current.catalog?.sessions.map(s => s.id)).toEqual(["sess-b1"])
    );

    // Profile default returns at the EXACT same revision c2 -> cur-a2 MUST NOT resurrect.
    rerender({ sources: bothSources });
    await waitFor(() =>
      expect(result.current.catalog?.sessions.map(s => s.id)).toEqual(["sess-a1"])
    );
    expect(curA2Calls).toBe(1);
    expect(result.current.catalog?.hasMore).toBe(true);
  });

  it("Should flag middle-page (2 of 3) errors, keep failed profile out until fresh page 1 settles, exclude 403 on Retry, and expose mixed zero-healthy facets recovery", async () => {
    mockWindowGroupBy = "project";
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
      ownerOf: () => undefined,
    };
    const profA: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-a",
      profileName: "Prof A",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const profB: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-b",
      profileName: "Prof B",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const profDenied: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-denied",
      profileName: "Denied",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    setWindowLabelView("all", "all-profiles", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );

    let failA2 = false;
    let deniedPageCalls = 0;
    let deniedFacetCalls = 0;
    let failBFacets = true;
    let bFacetCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      if (req.pinned === "only") return makePage([], {}, req);
      if (req.profile === "prof-denied") {
        deniedPageCalls += 1;
        throw new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" });
      }
      if (req.profile === "prof-b") {
        return makePage([], {}, req);
      }
      if (req.profile === "prof-a") {
        if (req.cursor === "cur-2") {
          if (failA2) throw new Error("503 page 2 refresh error");
          return makePage(
            [makeSession("a-p2", "A Page 2", { updated_at: "2026-12-15T11:00:00Z" })],
            {
              page: {
                has_more: true,
                next_cursor: "cur-3",
                limit: 1,
                total: 3,
                working: 0,
                needs_you: 0,
              },
            },
            req
          );
        }
        if (req.cursor === "cur-3") {
          return makePage(
            [makeSession("a-p3", "A Page 3", { updated_at: "2026-12-15T10:00:00Z" })],
            {},
            req
          );
        }
        return makePage(
          [makeSession("a-p1", "A Page 1", { updated_at: "2026-12-15T12:00:00Z" })],
          {
            page: {
              has_more: true,
              next_cursor: "cur-2",
              limit: 1,
              total: 3,
              working: 0,
              needs_you: 0,
            },
          },
          req
        );
      }
      return makePage([], {}, req);
    });

    vi.mocked(fetchSessionFacets).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      if (req.profile === "prof-denied") {
        deniedFacetCalls += 1;
        throw new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" });
      }
      if (req.profile === "prof-b") {
        bFacetCalls += 1;
        if (failBFacets) throw new Error("503 prof-b facets");
        return makeFacets(1, 0, 0, 1, "ws-alpha");
      }
      // Healthy prof-a returns 0 sessions.
      return makeFacets(0, 0, 0, 0);
    });

    const { result } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([profA, profB, profDenied]),
        }),
      { wrapper }
    );

    // Mixed facets failure where healthy prof-a returns 0 MUST expose groupsError (never silent empty).
    await waitFor(() => expect(result.current.groupsError).toBeDefined());
    const deniedFacetsBeforeRetry = deniedFacetCalls;
    failBFacets = false;
    act(() => {
      result.current.groupsError?.retry();
    });
    await waitFor(() => expect(result.current.groupsError).toBeUndefined());
    expect(bFacetCalls).toBeGreaterThanOrEqual(2);
    // Retry must NOT refetch denied 403 prof-denied.
    expect(deniedFacetCalls).toBe(deniedFacetsBeforeRetry);

    // Now test middle-page (2 of 3) failure on flat multi-profile catalog.
    mockWindowGroupBy = "none";
    const { result: flatResult } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([profA, profB, profDenied]),
        }),
      { wrapper }
    );
    await waitFor(() =>
      expect(flatResult.current.catalog?.sessions.map(s => s.id)).toEqual(["a-p1"])
    );
    act(() => {
      flatResult.current.catalog?.loadMore();
    });
    await waitFor(() =>
      expect(flatResult.current.catalog?.sessions.map(s => s.id)).toEqual(["a-p1", "a-p2"])
    );
    act(() => {
      flatResult.current.catalog?.loadMore();
    });
    await waitFor(() =>
      expect(flatResult.current.catalog?.sessions.map(s => s.id)).toEqual(["a-p1", "a-p2", "a-p3"])
    );

    // Page 2 of 3 fails on background refetch: removes prof-a AND sets failed + loadMoreFailed!
    failA2 = true;
    await act(async () => {
      await client.refetchQueries({
        predicate: query => JSON.stringify(query.queryKey).includes("cursor:cur-2"),
      });
    });
    await waitFor(() => expect(flatResult.current.catalog?.failed).toBe(true));
    expect(flatResult.current.catalog?.loadMoreFailed).toBe(true);
    expect(flatResult.current.catalog?.sessions).toEqual([]);

    // Retry rebuilds prof-a cleanly from page 1 and NEVER refetches denied 403 prof-denied.
    const deniedPagesBeforeRetry = deniedPageCalls;
    failA2 = false;
    act(() => {
      flatResult.current.catalog?.retry();
    });
    await waitFor(() => expect(flatResult.current.catalog?.failed).toBe(false));
    await waitFor(() =>
      expect(flatResult.current.catalog?.sessions.map(s => s.id)).toEqual(["a-p1"])
    );
    expect(deniedPageCalls).toBe(deniedPagesBeforeRetry);
  });

  it("Should wire multi-profile Pinned catalog navigation for 101 pins with carried subtrees, sibling failure, exact cursor, and recovery", async () => {
    mockProfileScope = {
      params: { all_profiles: true },
      key: "all-profiles",
      aggregate: true,
      destination: "default",
      scopeLabel: "All profiles",
      ownerOf: () => undefined,
    };
    const defaultSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c2",
      status: "ok",
      groups: [],
      labels: [],
    };
    const personalSource: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "personal",
      profileName: "Personal",
      revision: "c4",
      status: "ok",
      groups: [],
      labels: [],
    };
    setWindowLabelView("all", "all-profiles", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    });

    const page1Pins: SessionPayload[] = Array.from({ length: 100 }, (_, i) =>
      makeSession(`pin-def-${i + 1}`, `Default Pin ${i + 1}`)
    );
    const carriedChild = makeSession("pin-def-1-child", "Child under Pin 1", {
      tree_parent_session_id: "pin-def-1",
      label_root_id: "pin-def-1",
    });
    const pin101 = makeSession("pin-def-101", "Default Pin 101");
    const personalPin = makeSession("pin-per-1", "Personal Pin 1");

    let failPersonalPin = true;
    const pinCalls: (SessionListFilters & { cursor?: string })[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      if (req.pinned !== "only") return makePage([], {}, req);
      pinCalls.push(req);
      if (req.profile === "default") {
        if (req.cursor === "cur-pin-101") {
          return makePage(
            [pin101],
            {
              page: { has_more: false, limit: 100, total: 101, working: 0, needs_you: 0 },
            },
            req
          );
        }
        return makePage(
          [...page1Pins, carriedChild],
          {
            page: {
              has_more: true,
              next_cursor: "cur-pin-101",
              limit: 100,
              total: 101,
              working: 0,
              needs_you: 0,
            },
          },
          req
        );
      }
      if (req.profile === "personal") {
        if (failPersonalPin) throw new Error("503 personal pinned error");
        return makePage([personalPin], {}, req);
      }
      return makePage([], {}, req);
    });
    vi.mocked(fetchSessionFacets).mockResolvedValue(makeFacets(0, 0, 0, 0));

    const { result } = renderHook(
      () =>
        useSessionListView({
          labelSourcesOverride: makeSources([defaultSource, personalSource]),
        }),
      { wrapper: createWrapper() }
    );

    // Partial pinned state: default's 100 pins + carried child visible, catalog exposes hasMore + failed!
    await waitFor(() => expect(result.current.pinned?.sessions).toHaveLength(101));
    await waitFor(() => expect(result.current.pinned?.catalog?.failed).toBe(true));
    expect(result.current.pinned?.catalog).toBeDefined();
    expect(result.current.pinned?.catalog?.hasMore).toBe(true);
    expect(result.current.pinned?.sessions.some(s => s.id === "pin-def-1-child")).toBe(true);

    // Retry recovers ONLY failed personal pinned read without refetching default.
    const defaultPinCallsBeforeRetry = pinCalls.filter(c => c.profile === "default").length;
    failPersonalPin = false;
    act(() => {
      result.current.pinned?.catalog?.retry();
    });
    await waitFor(() => expect(result.current.pinned?.catalog?.failed).toBe(false));
    await waitFor(() => expect(result.current.pinned?.sessions).toHaveLength(102));
    expect(result.current.pinned?.sessions.some(s => s.id === "pin-per-1")).toBe(true);
    expect(pinCalls.filter(c => c.profile === "default")).toHaveLength(defaultPinCallsBeforeRetry);

    // Load more sends exact cursor "cur-pin-101" ONLY to default and appends pin 101.
    act(() => {
      result.current.pinned?.catalog?.loadMore();
    });
    await waitFor(() => expect(result.current.pinned?.sessions).toHaveLength(103));
    expect(result.current.pinned?.sessions.some(s => s.id === "pin-def-101")).toBe(true);
    expect(result.current.pinned?.catalog?.hasMore).toBe(false);
    expect(pinCalls.some(c => c.profile === "default" && c.cursor === "cur-pin-101")).toBe(true);
    expect(pinCalls.some(c => c.all_profiles === true)).toBe(false);
  });

  it("Should discard failed page-2 cursors immediately against background invalidation, clear busy state on repeated retry failure, recover on equal timestamp, and expose per-profile failures/denials/healthyTotal", async () => {
    const profA: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-a",
      profileName: "Prof A",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const profB: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-b",
      profileName: "Prof B",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const profDenied: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-denied",
      profileName: "Denied",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );

    let bPage2Calls = 0;
    let bPage1Mode: "ok1" | "fail" | "ok2" = "ok1";
    let bPage2ShouldFail = true;
    let deniedCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      if (req.profile === "prof-a") {
        return makePage(
          [makeSession("a-1", "A Root 1", { updated_at: "2026-12-15T12:00:00Z" })],
          {
            page: { has_more: false, limit: 50, total: 2, working: 0, needs_you: 0 },
          },
          req
        );
      }
      if (req.profile === "prof-denied") {
        deniedCalls += 1;
        throw new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" });
      }
      if (req.profile === "prof-b") {
        if (req.cursor === "cur-b2") {
          bPage2Calls += 1;
          if (bPage2ShouldFail) throw new Error("503 b page 2 error");
          return makePage(
            [makeSession("b-2", "B Root 2", { updated_at: "2026-12-15T10:00:00Z" })],
            {},
            req
          );
        }
        if (bPage1Mode === "fail") throw new Error("503 b page 1 retry failure");
        // Byte-identical page-1 response (same row, same unchanged cursor "cur-b2", same total)
        // on both initial load and Retry #2 recovery.
        return makePage(
          [makeSession("b-1", "B Root 1", { updated_at: "2026-12-15T11:00:00Z" })],
          {
            page: {
              has_more: true,
              next_cursor: "cur-b2",
              limit: 1,
              total: 3,
              working: 0,
              needs_you: 0,
            },
          },
          req
        );
      }
      return makePage([], {}, req);
    });

    const dateSpy = vi.spyOn(Date, "now").mockReturnValue(1_765_840_000_000);
    try {
      const { result } = renderHook(
        () =>
          useMultiProfileLabelCatalog({
            scope: { kind: "all" },
            computerId: LOCAL_COMPUTER_ID,
            baseFilters: { pinned: "exclude" },
            sort: "last_activity",
            shelf: "active",
            labelView,
            labelSources: makeSources([profA, profB, profDenied]),
            enabled: true,
            skipTotal: false,
          }),
        { wrapper }
      );

      // Initial state: prof-a (total 2) + prof-b (total 3, hasMore) healthy; prof-denied is denied.
      await waitFor(() => expect(result.current.sessions.map(s => s.id)).toEqual(["a-1", "b-1"]));
      expect(result.current.healthyTotal).toBe(5);
      expect(result.current.partialTotal).toBe(true);
      expect(result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-denied"]);
      expect(result.current.failedProfiles).toHaveLength(0);

      // Load page 2 on prof-b -> fails; cursor is discarded IMMEDIATELY (0 active observers).
      act(() => {
        result.current.loadMore();
      });
      await waitFor(() => expect(result.current.failed).toBe(true));
      expect(bPage2Calls).toBe(1);
      expect(result.current.sessions.map(s => s.id)).toEqual(["a-1"]);
      expect(result.current.healthyTotal).toBe(2);
      expect(result.current.failedProfiles.map(f => f.id)).toEqual(["prof-b"]);
      expect(
        result.current.unavailableSpecKeys.has(sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b"))
      ).toBe(true);
      expect(
        result.current.unavailableSpecKeys.has(sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-denied"))
      ).toBe(true);

      const curB2Query = client
        .getQueryCache()
        .findAll({ predicate: q => JSON.stringify(q.queryKey).includes("cursor:cur-b2") })[0];
      expect(curB2Query?.getObserversCount()).toBe(0);

      // Background invalidation while prof-b is failed MUST NOT replay cur-b2 or restore prof-b.
      bPage2ShouldFail = false;
      await act(async () => {
        await client.invalidateQueries();
      });
      expect(bPage2Calls).toBe(1);
      expect(result.current.failed).toBe(true);
      expect(result.current.sessions.map(s => s.id)).toEqual(["a-1"]);

      // Explicit per-profile Retry #1 fails on page 1 -> loading settles to false, Retry stays exposed!
      const deniedBeforeRetry = deniedCalls;
      bPage1Mode = "fail";
      act(() => {
        result.current.failedProfiles[0]?.retry();
      });
      await waitFor(() => expect(result.current.loading).toBe(false));
      await waitFor(() => expect(result.current.failed).toBe(true));
      expect(result.current.failedProfiles.map(f => f.id)).toEqual(["prof-b"]);
      expect(deniedCalls).toBe(deniedBeforeRetry);

      // Explicit Retry #2 returns a byte-identical page 1 with unchanged cursor "cur-b2" and equal
      // Date.now() timestamp -> recovers cleanly without getting stuck!
      bPage1Mode = "ok2";
      act(() => {
        result.current.failedProfiles[0]?.retry();
      });
      await waitFor(() => expect(result.current.failed).toBe(false));
      await waitFor(() => expect(result.current.sessions.map(s => s.id)).toEqual(["a-1", "b-1"]));
      expect(result.current.healthyTotal).toBe(5);
      expect(result.current.hasMore).toBe(true);
      expect(result.current.failedProfiles).toHaveLength(0);
      expect(result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-denied"]);
      expect(deniedCalls).toBe(deniedBeforeRetry);
    } finally {
      dateSpy.mockRestore();
    }
  });

  it("Should retain unavailableSpecKeys across fold with zero reads, reset on signature change, keep never-opened sections lazy, and recover 403 denials only via genuine same-revision network head success", async () => {
    const profA: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-a",
      profileName: "Prof A",
      revision: "r-a1",
      status: "ok",
      groups: [{ id: "g-a", name: "Priority", name_key: "priority", mode: "single", position: 0 }],
      labels: [
        {
          id: "la-hi",
          group_id: "g-a",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const profB: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-b",
      profileName: "Prof B",
      revision: "r-b1",
      status: "ok",
      groups: [{ id: "g-b", name: "Priority", name_key: "priority", mode: "single", position: 0 }],
      labels: [
        {
          id: "lb-hi",
          group_id: "g-b",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const profB2: SessionLabelSourceCatalog = {
      ...profB,
      revision: "r-b2",
    };

    const skA = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-a");
    const skB = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );

    const bPage1Payload = makePage(
      [makeSession("b-1", "B Root 1", { updated_at: "2026-12-15T11:00:00Z" })],
      {
        label_catalog_revision: "r-b1",
        page: {
          has_more: true,
          next_cursor: "cur-b2",
          limit: 1,
          total: 3,
          working: 0,
          needs_you: 0,
        },
      }
    );
    const bPage1Json = JSON.stringify(bPage1Payload);

    let totalRequests = 0;
    let bPage2Calls = 0;
    let bPage1Mode: "ok" | "deny403" | "fail503" = "ok";
    let bPage2Mode: "deny403" | "fail503" | "ok" = "deny403";
    let deferBHead = false;
    let releaseBHead: (() => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      totalRequests += 1;
      const req = filters ?? {};
      if (req.profile === "prof-a") {
        return makePage([makeSession("a-1", "A Root 1", { updated_at: "2026-12-15T12:00:00Z" })], {
          label_catalog_revision: "r-a1",
          page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0 },
        });
      }
      if (req.profile === "prof-b") {
        if (req.cursor === "cur-b2") {
          bPage2Calls += 1;
          if (bPage2Mode === "deny403") {
            throw new SessionApiError("Forbidden", 403, undefined, {
              code: "session_label_forbidden",
            });
          }
          if (bPage2Mode === "fail503") {
            throw new Error("503 page 2 failure");
          }
          return makePage(
            [makeSession("b-2", "B Root 2", { updated_at: "2026-12-15T10:00:00Z" })],
            {
              label_catalog_revision: "r-b1",
              page: { has_more: false, limit: 1, total: 3, working: 0, needs_you: 0 },
            }
          );
        }
        if (deferBHead) {
          await new Promise<void>(resolve => {
            releaseBHead = resolve;
          });
        }
        if (bPage1Mode === "deny403") {
          throw new SessionApiError("Still forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (bPage1Mode === "fail503") {
          throw new Error("503 temporary outage");
        }
        return JSON.parse(bPage1Json);
      }
      return makePage([]);
    });

    // 1. Lazy never-opened section issues zero reads and reports empty unavailableSpecKeys.
    const lazyHook = renderHook(
      () =>
        useMultiProfileLabelCatalog({
          scope: { kind: "all" },
          computerId: LOCAL_COMPUTER_ID,
          baseFilters: { pinned: "exclude" },
          sort: "last_activity",
          shelf: "active",
          labelView,
          labelSources: makeSources([profA, profB]),
          enabled: false,
          skipTotal: false,
        }),
      { wrapper }
    );
    expect(totalRequests).toBe(0);
    expect(lazyHook.result.current.unavailableSpecKeys.size).toBe(0);
    expect(lazyHook.result.current.partialTotal).toBe(false);
    lazyHook.unmount();

    // 2. Open section -> prof-a (2) + prof-b (3, hasMore) healthy -> page-2 403 on prof-b.
    const { result, rerender, unmount } = renderHook(
      ({ enabled, sources }: { enabled: boolean; sources: SessionLabelSourceCatalog[] }) =>
        useMultiProfileLabelCatalog({
          scope: { kind: "all" },
          computerId: LOCAL_COMPUTER_ID,
          baseFilters: { pinned: "exclude" },
          sort: "last_activity",
          shelf: "active",
          labelView,
          labelSources: makeSources(sources),
          enabled,
          skipTotal: false,
        }),
      { initialProps: { enabled: true, sources: [profA, profB] }, wrapper }
    );

    await waitFor(() => expect(result.current.sessions.map(s => s.id)).toEqual(["a-1", "b-1"]));
    expect(result.current.healthyTotal).toBe(5);
    expect(result.current.hasMore).toBe(true);

    act(() => result.current.loadMore());
    await waitFor(() => expect(result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]));
    expect(bPage2Calls).toBe(1);
    expect(result.current.failed).toBe(false);
    expect(result.current.failedProfiles).toHaveLength(0);
    expect(result.current.sessions.map(s => s.id)).toEqual(["a-1"]);
    expect(result.current.healthyTotal).toBe(2);
    expect(result.current.unavailableSpecKeys.has(skB)).toBe(true);
    expect(result.current.unavailableSpecKeys.has(skA)).toBe(false);

    // Failed cursor is unmounted immediately (0 observers) and Retry skips denied profiles.
    const curB2Query = client
      .getQueryCache()
      .findAll({ predicate: q => JSON.stringify(q.queryKey).includes("cursor:cur-b2") })[0];
    expect(curB2Query?.getObserversCount()).toBe(0);
    const reqsBeforeDeniedRetry = totalRequests;
    act(() => result.current.retry());
    expect(totalRequests).toBe(reqsBeforeDeniedRetry);

    // 3. Folding on the same signature retains unavailableSpecKeys & partialTotal with ZERO new reads!
    const reqsBeforeFold = totalRequests;
    rerender({ enabled: false, sources: [profA, profB] });
    expect(totalRequests).toBe(reqsBeforeFold);
    expect(result.current.unavailableSpecKeys.has(skB)).toBe(true);
    expect(result.current.partialTotal).toBe(true);
    expect(result.current.sessions).toEqual([]);
    expect(result.current.healthyTotal).toBeUndefined();

    // 4. Manual setQueryData (while folded and after reopen) MUST NEVER clear the 403 gate.
    const profBHeadQuery = client
      .getQueryCache()
      .getAll()
      .find(
        q =>
          JSON.stringify(q.queryKey).includes('"profile":"prof-b"') &&
          !JSON.stringify(q.queryKey).includes("cursor:cur-b2")
      );
    expect(profBHeadQuery).toBeDefined();
    act(() => {
      client.setQueryData(profBHeadQuery!.queryKey, JSON.parse(bPage1Json));
    });
    expect(result.current.unavailableSpecKeys.has(skB)).toBe(true);

    rerender({ enabled: true, sources: [profA, profB] });
    expect(result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
    expect(result.current.sessions.map(s => s.id)).toEqual(["a-1"]);
    expect(result.current.healthyTotal).toBe(2);
    expect(bPage2Calls).toBe(1);

    act(() => {
      client.setQueryData(profBHeadQuery!.queryKey, JSON.parse(bPage1Json));
    });
    expect(result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
    expect(result.current.sessions.map(s => s.id)).toEqual(["a-1"]);

    // 5. Pending network head refetch + repeated 403 & 503 failures stay denied with NO Retry and 0 page-2 calls.
    deferBHead = true;
    bPage1Mode = "deny403";
    let pendingInvalidate: Promise<void> | undefined;
    act(() => {
      pendingInvalidate = client.invalidateQueries({ queryKey: profBHeadQuery!.queryKey });
    });
    await waitFor(() => expect(releaseBHead).not.toBeNull());
    expect(result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
    expect(result.current.sessions.map(s => s.id)).toEqual(["a-1"]);
    await act(async () => {
      releaseBHead?.();
      await pendingInvalidate;
    });
    expect(result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
    expect(result.current.failed).toBe(false);
    expect(bPage2Calls).toBe(1);

    deferBHead = false;
    bPage1Mode = "fail503";
    await act(async () => {
      await client.invalidateQueries({ queryKey: profBHeadQuery!.queryKey });
    });
    expect(result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
    expect(result.current.failed).toBe(false);
    expect(bPage2Calls).toBe(1);

    // 6. Same-revision reauthorization + genuine network head refetch with byte-identical payload
    // restores ONLY page 1 (0 automatic page-2 replay) and re-enables continuation!
    bPage1Mode = "ok";
    bPage2Mode = "ok";
    await act(async () => {
      await client.invalidateQueries({ queryKey: profBHeadQuery!.queryKey });
    });
    await waitFor(() => expect(result.current.sessions.map(s => s.id)).toEqual(["a-1", "b-1"]));
    expect(result.current.deniedProfiles).toHaveLength(0);
    expect(result.current.unavailableSpecKeys.size).toBe(0);
    expect(result.current.healthyTotal).toBe(5);
    expect(result.current.hasMore).toBe(true);
    expect(bPage2Calls).toBe(1);

    // Continuation works again on demand and loads b-2.
    act(() => result.current.loadMore());
    await waitFor(() =>
      expect(result.current.sessions.map(s => s.id)).toEqual(["a-1", "b-1", "b-2"])
    );
    expect(bPage2Calls).toBe(2);
    unmount();

    // 7. Page-2 503 retains unavailableSpecKeys on fold (zero reads) and clears on signature change while folded.
    const client2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper2 = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client2}>{children}</QueryClientProvider>
    );
    bPage1Mode = "ok";
    bPage2Mode = "fail503";
    const { result: sigResult, rerender: rerenderSig } = renderHook(
      ({ enabled, sources }: { enabled: boolean; sources: SessionLabelSourceCatalog[] }) =>
        useMultiProfileLabelCatalog({
          scope: { kind: "all" },
          computerId: LOCAL_COMPUTER_ID,
          baseFilters: { pinned: "exclude" },
          sort: "last_activity",
          shelf: "active",
          labelView,
          labelSources: makeSources(sources),
          enabled,
          skipTotal: false,
        }),
      { initialProps: { enabled: true, sources: [profA, profB] }, wrapper: wrapper2 }
    );
    await waitFor(() => expect(sigResult.current.hasMore).toBe(true));
    act(() => sigResult.current.loadMore());
    await waitFor(() => expect(sigResult.current.unavailableSpecKeys.has(skB)).toBe(true));
    expect(sigResult.current.failed).toBe(true);

    const reqsBeforeSigFold = totalRequests;
    rerenderSig({ enabled: false, sources: [profA, profB] });
    expect(sigResult.current.unavailableSpecKeys.has(skB)).toBe(true);
    expect(sigResult.current.partialTotal).toBe(true);
    expect(totalRequests).toBe(reqsBeforeSigFold);

    rerenderSig({ enabled: false, sources: [profA, profB2] });
    expect(sigResult.current.unavailableSpecKeys.size).toBe(0);
    expect(sigResult.current.partialTotal).toBe(false);
    expect(totalRequests).toBe(reqsBeforeSigFold);

    // 8. Page-1 403 -> fold retains unavailableSpecKeys -> invalidate while folded does 0 reads -> reopen recovers on same revision.
    const client3 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper3 = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client3}>{children}</QueryClientProvider>
    );
    bPage1Mode = "deny403";
    bPage2Mode = "ok";
    const { result: p1Result, rerender: rerenderP1 } = renderHook(
      ({ enabled }: { enabled: boolean }) =>
        useMultiProfileLabelCatalog({
          scope: { kind: "all" },
          computerId: LOCAL_COMPUTER_ID,
          baseFilters: { pinned: "exclude" },
          sort: "last_activity",
          shelf: "active",
          labelView,
          labelSources: makeSources([profA, profB]),
          enabled,
          skipTotal: false,
        }),
      { initialProps: { enabled: true }, wrapper: wrapper3 }
    );
    await waitFor(() => expect(p1Result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]));
    expect(p1Result.current.unavailableSpecKeys.has(skB)).toBe(true);

    const reqsBeforeP1Fold = totalRequests;
    rerenderP1({ enabled: false });
    expect(p1Result.current.unavailableSpecKeys.has(skB)).toBe(true);
    expect(totalRequests).toBe(reqsBeforeP1Fold);

    // Reauthorize while folded + invalidate: still 0 reads while folded, unavailableSpecKeys preserved.
    bPage1Mode = "ok";
    await act(async () => {
      await client3.invalidateQueries();
    });
    expect(totalRequests).toBe(reqsBeforeP1Fold);
    expect(p1Result.current.unavailableSpecKeys.has(skB)).toBe(true);

    // Reopen triggers stale head refetch and recovers page 1 cleanly on the same revision!
    rerenderP1({ enabled: true });
    await waitFor(() => expect(p1Result.current.sessions.map(s => s.id)).toEqual(["a-1", "b-1"]));
    expect(p1Result.current.deniedProfiles).toHaveLength(0);
    expect(p1Result.current.unavailableSpecKeys.size).toBe(0);
    expect(p1Result.current.healthyTotal).toBe(5);
  });

  it("Should preserve unavailableSpecKeys and partialTotal when disabled (folded) without fetching, and clear on signature change", async () => {
    const profA: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-a",
      profileName: "Profile A",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const profB: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-b",
      profileName: "Profile B",
      revision: "c2",
      status: "ok",
      groups: [],
      labels: [],
    };
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    let fetchCount = 0;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      fetchCount += 1;
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      if (req.profile === "prof-a") {
        return makePage(
          [makeSession("a-1", "A Root 1")],
          {
            page: { has_more: false, limit: 50, total: 2, working: 0, needs_you: 0 },
          },
          req
        );
      }
      throw new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" });
    });

    const profBKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    const wrapper = createWrapper();
    const { result, rerender } = renderHook(
      ({ enabled, sort }: { enabled: boolean; sort: "last_activity" | "created" }) =>
        useMultiProfileLabelCatalog({
          scope: { kind: "all" },
          computerId: LOCAL_COMPUTER_ID,
          baseFilters: { pinned: "exclude" },
          sort,
          shelf: "active",
          labelView,
          labelSources: makeSources([profA, profB]),
          enabled,
          skipTotal: false,
        }),
      {
        initialProps: { enabled: true, sort: "last_activity" as "last_activity" | "created" },
        wrapper,
      }
    );

    await waitFor(() => expect(result.current.unavailableSpecKeys.has(profBKey)).toBe(true));
    expect(result.current.partialTotal).toBe(true);

    // Collapsing (`enabled: false`) preserves unavailableSpecKeys & partialTotal with zero fetches.
    const callsBeforeFold = fetchCount;
    rerender({ enabled: false, sort: "last_activity" });
    expect(result.current.unavailableSpecKeys.has(profBKey)).toBe(true);
    expect(result.current.partialTotal).toBe(true);
    expect(result.current.sessions).toEqual([]);
    expect(fetchCount).toBe(callsBeforeFold);

    // Signature change while folded clears stale unavailability with zero fetches.
    rerender({ enabled: false, sort: "created" });
    expect(result.current.unavailableSpecKeys.size).toBe(0);
    expect(result.current.partialTotal).toBe(false);
    expect(fetchCount).toBe(callsBeforeFold);
  });

  it("Should keep multi-profile page-2 403 gated across unmount/remount, second window, A->B->A filter toggle, manual setQueryData, and pending head refetch on the same QueryClient while preserving healthy profiles", async () => {
    const profA: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-a",
      profileName: "Profile A",
      revision: "c1",
      status: "ok",
      groups: [
        { id: "ag-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "al-urgent",
          group_id: "ag-prio",
          name: "Urgent",
          name_key: "urgent",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const profB: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-b",
      profileName: "Profile B",
      revision: "c2",
      status: "ok",
      groups: [
        { id: "bg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "bl-urgent",
          group_id: "bg-prio",
          name: "Urgent",
          name_key: "urgent",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const filterA: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const filterB: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "prof-b", id: "bl-urgent" }],
    };

    const makeProfBPage1 = () =>
      makePage(
        [
          makeSession("b-p1", "B Page 1", {
            profile_name: "prof-b",
            updated_at: "2026-12-15T12:00:00Z",
          }),
        ],
        {
          label_catalog_revision: "c2",
          page: {
            has_more: true,
            next_cursor: "cur-b2",
            limit: 1,
            total: 3,
            working: 0,
            needs_you: 0,
          },
        }
      );

    let bHeadDenied = false;
    let bPage2Calls = 0;
    let bPage2Mode: "403" | "ok" = "403";
    let deferBHead = false;
    let releaseBHead: (() => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      if (req.profile === "prof-a") {
        return makePage(
          [
            makeSession("a-healthy", "A Healthy", {
              profile_name: "prof-a",
              updated_at: "2026-12-15T10:00:00Z",
            }),
          ],
          {
            label_catalog_revision: "c1",
            page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
          }
        );
      }
      if (req.profile === "prof-b") {
        if (req.label?.includes("bl-urgent")) {
          return makePage(
            [
              makeSession("b-filter-b", "B Filter B", {
                profile_name: "prof-b",
                updated_at: "2026-12-15T11:00:00Z",
              }),
            ],
            {
              label_catalog_revision: "c2",
              page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0 },
            }
          );
        }
        if (req.cursor === "cur-b2") {
          bPage2Calls += 1;
          if (bPage2Mode === "403") {
            bHeadDenied = true;
            throw new SessionApiError("Forbidden", 403, undefined, {
              code: "session_label_forbidden",
            });
          }
          return makePage(
            [
              makeSession("b-p2", "B Page 2", {
                profile_name: "prof-b",
                updated_at: "2026-12-15T09:00:00Z",
              }),
            ],
            {
              label_catalog_revision: "c2",
              page: { has_more: false, limit: 1, total: 3, working: 0, needs_you: 0 },
            }
          );
        }
        if (bHeadDenied) {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (deferBHead) {
          await new Promise<void>(resolve => {
            releaseBHead = resolve;
          });
        }
        return makeProfBPage1();
      }
      return makePage([]);
    });

    const profBKey = sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b");
    const sourcesModel = makeSources([profA, profB]);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    );
    const useMultiHook = (labelView: SessionLabelViewState) =>
      useMultiProfileLabelCatalog({
        scope: { kind: "all" },
        computerId: LOCAL_COMPUTER_ID,
        baseFilters: { pinned: "exclude" },
        sort: "last_activity",
        shelf: "active",
        labelView,
        labelSources: sourcesModel,
        enabled: true,
        skipTotal: false,
      });

    // 1. Page 1 succeeds; page 2 returns 403 -> denies prof-b while preserving prof-a.
    const first = renderHook(({ labelView }) => useMultiHook(labelView), {
      initialProps: { labelView: filterA },
      wrapper,
    });
    await waitFor(() => {
      expect(first.result.current.sessions.map(s => s.id)).toEqual(["b-p1"]);
      expect(first.result.current.hasMore).toBe(true);
    });

    const profBHeadKey = client
      .getQueryCache()
      .getAll()
      .find(q => {
        const key = q.queryKey;
        const f = key[key.length - 2] as SessionListFilters | undefined;
        return key[key.length - 1] === "first-page" && f?.profile === "prof-b";
      })?.queryKey;
    expect(profBHeadKey).toBeDefined();

    act(() => first.result.current.loadMore());
    await waitFor(() => {
      expect(first.result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
      expect(first.result.current.sessions.map(s => s.id)).toEqual(["a-healthy"]);
      expect(first.result.current.healthyTotal).toBe(1);
      expect(first.result.current.unavailableSpecKeys.has(profBKey)).toBe(true);
    });
    const page2CallsAfterDeny = bPage2Calls;

    // 2. Toggle A -> B -> A within <5s: returning to A stays denied with 0 stale rows (under `#846`
    //    denied readers re-check the server on mount while keeping stale rows hidden).
    first.rerender({ labelView: filterB });
    await waitFor(() => {
      expect(first.result.current.sessions.map(s => s.id)).toContain("b-filter-b");
    });
    first.rerender({ labelView: filterA });
    expect(first.result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
    expect(first.result.current.sessions.map(s => s.id)).toEqual(["a-healthy"]);
    expect(first.result.current.healthyTotal).toBe(1);

    // 3. Unmount -> manual setQueryData while unmounted -> immediate remount (<5s) on SAME QueryClient.
    first.unmount();
    act(() => {
      client.setQueryData(profBHeadKey!, makeProfBPage1());
    });
    const remounted = renderHook(() => useMultiHook(filterA), { wrapper });
    expect(remounted.result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
    expect(remounted.result.current.sessions.map(s => s.id)).toEqual(["a-healthy"]);
    expect(remounted.result.current.healthyTotal).toBe(1);

    // 4. Second window on SAME QueryClient + pending authorized head refetch: 0 leaks while pending,
    //    then genuine network head settlement restores page 1 in BOTH windows!
    const secondWindow = renderHook(() => useMultiHook(filterA), { wrapper });
    expect(secondWindow.result.current.deniedProfiles.map(d => d.id)).toEqual(["prof-b"]);
    expect(secondWindow.result.current.sessions.map(s => s.id)).toEqual(["a-healthy"]);
    await waitFor(() => expect(client.isFetching({ queryKey: profBHeadKey! })).toBe(0));

    bHeadDenied = false;
    deferBHead = true;
    bPage2Mode = "ok";
    let pendingInvalidate: Promise<void> | undefined;
    act(() => {
      pendingInvalidate = client.invalidateQueries({ queryKey: profBHeadKey! });
    });
    await waitFor(() => expect(releaseBHead).not.toBeNull());
    expect(remounted.result.current.sessions.map(s => s.id)).toEqual(["a-healthy"]);
    expect(secondWindow.result.current.sessions.map(s => s.id)).toEqual(["a-healthy"]);

    await act(async () => {
      releaseBHead?.();
      releaseBHead = null;
      await pendingInvalidate;
    });
    await waitFor(() => {
      expect(remounted.result.current.deniedProfiles).toEqual([]);
      expect(secondWindow.result.current.deniedProfiles).toEqual([]);
      expect(remounted.result.current.sessions.map(s => s.id)).toEqual(["b-p1"]);
      expect(secondWindow.result.current.sessions.map(s => s.id)).toEqual(["b-p1"]);
      expect(remounted.result.current.healthyTotal).toBe(4);
    });
    expect(bPage2Calls).toBe(page2CallsAfterDeny);

    // 5. Continuation loads page 2 cleanly after genuine recovery.
    act(() => remounted.result.current.loadMore());
    await waitFor(() => {
      expect(remounted.result.current.sessions.map(s => s.id)).toEqual([
        "b-p1",
        "a-healthy",
        "b-p2",
      ]);
    });
    remounted.unmount();
    secondWindow.unmount();
    client.clear();
  });
});

// Invariant (#2471): the multi-profile catalog echoes the `instance_threads` mode only when every
// answered profile applied the same one, so Strip and Drawer never hide agents a daemon kept.
describe("unanimousInstanceThreads", () => {
  const entry = (status: "ok" | "unavailable", mode?: "include" | "exclude" | "only") => ({
    status,
    pages: [mode ? { instance_threads: mode } : {}] as never,
  });

  it("Should echo a mode every answered profile applied, and none otherwise", () => {
    expect(unanimousInstanceThreads([entry("ok", "exclude"), entry("ok", "exclude")])).toBe(
      "exclude"
    );
    // A failed profile has no say; one that predates the parameter keeps the list Inline.
    expect(unanimousInstanceThreads([entry("ok", "exclude"), entry("unavailable")])).toBe(
      "exclude"
    );
    expect(unanimousInstanceThreads([entry("ok", "exclude"), entry("ok")])).toBeUndefined();
    expect(
      unanimousInstanceThreads([entry("ok", "exclude"), entry("ok", "include")])
    ).toBeUndefined();
    expect(unanimousInstanceThreads([])).toBeUndefined();
  });
});
