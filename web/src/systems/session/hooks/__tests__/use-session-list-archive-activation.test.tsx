// Suite: List archive-catalog activation across single, scoped, Together, and Separate consumers.
// Invariant:
//   1. Ordinary List browsing issues zero archived label catalog requests even when a saved
//      Kanban columnGroup is present on the window label view.
//   2. When include or exclude references an archived label ID (including after a same-name
//      replacement active label is created), real List consumers activate revision-verified
//      archived catalog reads for that owner and preserve exact archived IDs without rebinding.
// Owning layer: hooks (systems/session/hooks)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import type {
  SessionLabelCatalogResponse,
  SessionLabelPayload,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelViewKey,
} from "../../lib/session-labels-view-state";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import { useSessionListComputerView } from "../use-session-list-computer-view";
import { useSessionListComputers } from "../use-session-list-computers";
import { useSessionListLabelRead } from "../use-session-list-label-read";
import { sessionSidebarStore } from "../use-session-sidebar-state";

let mockComputerScope = "all";
let mockComputerSources: ComputerSessionsSource[] = [];

// Bind the fixtures at the hook modules. A consumer can reach a barrel through
// the window and workspace imports before a partial mock of that barrel resolves.
vi.mock("@/systems/profiles/hooks/use-profile-read-scope", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles/hooks/use-profile-read-scope")>()),
  useProfileReadScope: () => ({
    params: { profile: "default" },
    key: "profile:default",
    aggregate: false,
    destination: "default",
    scopeLabel: "default",
    ownerOf: () => undefined,
  }),
}));

vi.mock("@/systems/profiles/hooks/use-profiles", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/profiles/hooks/use-profiles")>()),
  useProfiles: () => ({
    data: [{ id: "prof-default", name: "default", archived_at: null }],
    isLoading: false,
    isError: false,
    refetch: vi.fn(),
  }),
}));

vi.mock("@/systems/workspace/hooks/use-active-workspace", () => ({
  useActiveWorkspace: () => ({
    dataScope: { kind: "all" as const },
    registeredWorkspaces: [{ id: "ws-local", name: "Local" }],
  }),
  useDataScope: () => ({ kind: "all" as const }),
}));

vi.mock("@/systems/agent/hooks/use-agent-instances", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/hooks/use-agent-instances")>()),
  useAgentInstances: () => [],
}));

vi.mock("../use-session-window-order", () => ({
  useSessionWindowOrder: () => ({
    sort: "updated" as const,
    groupBy: "none" as const,
    computers: "separate" as const,
    computerScope: mockComputerScope,
    setSort: vi.fn(),
    setGroupBy: vi.fn(),
    alwaysOn: "inline" as const,
    setComputers: vi.fn(),
    setAlwaysOn: vi.fn(),
    setComputerScope: vi.fn(),
  }),
}));

vi.mock("../use-session-computer-scope", () => ({
  useSessionComputerScope: () => ({
    scope: mockComputerScope,
    setScope: vi.fn(),
  }),
}));

vi.mock("../use-computer-sessions-sources", () => ({
  useComputerSessionsSources: () => ({
    sources: mockComputerSources,
    hasRemoteComputers: mockComputerSources.some(s => !s.isLocal),
    loading: false,
  }),
}));

vi.mock("../use-session-folders", () => ({
  useSessionFolders: () => ({
    layout: undefined,
    loading: false,
    loadError: undefined,
    pendingEdits: 0,
  }),
}));

vi.mock("../use-workspace-layout", () => ({
  useProjectFolderGroups: ({ groups }: { groups: unknown[] }) => ({
    groups,
    projectFolders: undefined,
    loadError: undefined,
  }),
}));

const REMOTE_ID = "comp_peer" as ComputerId;

const LOCAL_OLD_ARCHIVED: SessionLabelPayload = {
  id: "ll-local-old-urgent",
  name: "Urgent",
  name_key: "urgent",
  color: "#EF4444",
  group_id: "lg-local-prio",
  position: 0,
  archived: true,
};

const LOCAL_NEW_ACTIVE: SessionLabelPayload = {
  id: "ll-local-new-urgent",
  name: "Urgent",
  name_key: "urgent",
  color: "#EF4444",
  group_id: "lg-local-prio",
  position: 0,
  archived: false,
};

const REMOTE_OLD_ARCHIVED: SessionLabelPayload = {
  id: "ll-remote-old-urgent",
  name: "Urgent",
  name_key: "urgent",
  color: "#EF4444",
  group_id: "lg-remote-prio",
  position: 0,
  archived: true,
};

const REMOTE_NEW_ACTIVE: SessionLabelPayload = {
  id: "ll-remote-new-urgent",
  name: "Urgent",
  name_key: "urgent",
  color: "#EF4444",
  group_id: "lg-remote-prio",
  position: 0,
  archived: false,
};

const LOCAL_ACTIVE_CATALOG: SessionLabelCatalogResponse = {
  revision: "c4",
  groups: [
    { id: "lg-local-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
  ],
  labels: [LOCAL_NEW_ACTIVE],
};

const LOCAL_ARCHIVED_CATALOG: SessionLabelCatalogResponse = {
  revision: "c4",
  groups: [],
  labels: [LOCAL_OLD_ARCHIVED],
  page: { limit: 100, has_more: false },
};

const REMOTE_ACTIVE_CATALOG: SessionLabelCatalogResponse = {
  revision: "cr4",
  groups: [
    { id: "lg-remote-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
  ],
  labels: [REMOTE_NEW_ACTIVE],
};

const REMOTE_ARCHIVED_CATALOG: SessionLabelCatalogResponse = {
  revision: "cr4",
  groups: [],
  labels: [REMOTE_OLD_ARCHIVED],
  page: { limit: 100, has_more: false },
};

function jsonResp(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": "application/json" },
  });
}

const TEST_WINDOW_SCOPE = "win-archive-activation";

function makeWrapper() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <WindowScopeContext value={TEST_WINDOW_SCOPE}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </WindowScopeContext>
  );
}

function setSidebarLabelView(computerScope: string, view: SessionLabelViewState) {
  sessionSidebarStore.trigger.labelViewChanged({
    scopeId: TEST_WINDOW_SCOPE,
    viewKey: sessionLabelViewKey(computerScope, "profile:default"),
    view,
  });
}

function makeSourcesPair(): {
  local: ComputerSessionsSource;
  remote: ComputerSessionsSource;
} {
  const local = {
    key: LOCAL_COMPUTER_ID,
    name: "This computer",
    isLocal: true,
    read: "ok",
    canOperate: true,
    computer: { id: LOCAL_COMPUTER_ID, name: "This computer" },
    workspaces: [{ id: "ws-local", name: "Local" }],
    matchedWorkspaceIds: null,
    profiles: [{ id: "prof-default", name: "default", archived: false }],
    facets: undefined,
  } as unknown as ComputerSessionsSource;

  const remote = {
    key: REMOTE_ID,
    name: "Peer Mac",
    isLocal: false,
    read: "ok",
    canOperate: true,
    computer: { id: REMOTE_ID, name: "Peer Mac", status: "connected" },
    workspaces: [{ id: "ws-remote", name: "Remote" }],
    matchedWorkspaceIds: null,
    profiles: [{ id: "prof-rem-default", name: "default", archived: false }],
    facets: undefined,
  } as unknown as ComputerSessionsSource;

  return { local, remote };
}

function stubDaemonFetch() {
  const labelRequests: { path: string; archived: string | null; profile: string | null }[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
    const rawUrl =
      typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
    const url = new URL(rawUrl, "http://localhost");
    const archived = url.searchParams.get("archived");
    const profile = url.searchParams.get("profile");
    if (url.pathname === "/api/session-labels") {
      labelRequests.push({ path: url.pathname, archived, profile });
      return jsonResp(archived === "true" ? LOCAL_ARCHIVED_CATALOG : LOCAL_ACTIVE_CATALOG);
    }
    if (url.pathname === `/c/${REMOTE_ID}/api/session-labels`) {
      labelRequests.push({ path: url.pathname, archived, profile });
      return jsonResp(archived === "true" ? REMOTE_ARCHIVED_CATALOG : REMOTE_ACTIVE_CATALOG);
    }
    if (url.pathname.endsWith("/api/sessions/facets")) {
      return jsonResp({
        facets: {
          all: 0,
          needs_you: 0,
          working: 0,
          finished: 0,
          idle: 0,
          terminal_approvals: 0,
          instances_needing_attention: 0,
          board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
        },
        by_workspace: [],
        by_profile: [],
        later: 0,
      });
    }
    if (url.pathname.endsWith("/api/sessions")) {
      return jsonResp({
        sessions: [],
        page: { has_more: false, limit: 50, total: 0, working: 0, needs_you: 0 },
      });
    }
    return jsonResp({}, 200);
  });
  return labelRequests;
}

describe("List archive-catalog activation across real consumers", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockComputerScope = "all";
    mockComputerSources = [];
    setSidebarLabelView("all", DEFAULT_SESSION_LABEL_VIEW_STATE);
    setSidebarLabelView(REMOTE_ID, DEFAULT_SESSION_LABEL_VIEW_STATE);
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  // Operator decision Q3a: the daemon refuses `pinned=only` with a label sort, so the Pinned shelf
  // reads in the window's sort; a change made there keeps the label sort the other shelves use.
  it("Should read the Pinned shelf without a label sort and keep the stored sort for other shelves", async () => {
    stubDaemonFetch();
    const sortGroup = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-local-prio" };
    setSidebarLabelView("all", { ...DEFAULT_SESSION_LABEL_VIEW_STATE, sortGroup });
    const read = (shelf?: "pinned") =>
      useSessionListLabelRead({
        computerScope: "all",
        profileKey: "profile:default",
        computerId: LOCAL_COMPUTER_ID,
        lens: { profile: "default" },
        aggregate: false,
        enabled: true,
        shelf,
      });

    const { result: pinned } = renderHook(() => read("pinned"), { wrapper: makeWrapper() });
    await waitFor(() => expect(pinned.current.labelSources.isLoading).toBe(false));
    expect(pinned.current.labelState.view.sortGroup).toBeNull();
    expect(pinned.current.mainCompiled.params.label_sort_group).toBeUndefined();
    expect(pinned.current.mergeMainFilters({}).sort).toBeUndefined();

    act(() =>
      pinned.current.labelState.setView({ ...pinned.current.labelState.view, unlabeled: true })
    );
    const { result: active } = renderHook(() => read(), { wrapper: makeWrapper() });
    await waitFor(() =>
      expect(active.current.mainCompiled.params.label_sort_group).toBe("lg-local-prio")
    );
    expect(active.current.labelState.view).toMatchObject({ sortGroup, unlabeled: true });
    expect(active.current.mergeMainFilters({}).sort).toBe("label");
  });

  it("Should issue zero archived catalog requests during ordinary browsing even when a saved Kanban columnGroup is set", async () => {
    const requests = stubDaemonFetch();
    const { local, remote } = makeSourcesPair();
    mockComputerSources = [local, remote];

    const savedColumnView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      columnGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-local-prio" },
    };
    setSidebarLabelView("all", savedColumnView);

    // 1. Single local List consumer (`useSessionListLabelRead`).
    const { result: single } = renderHook(
      () =>
        useSessionListLabelRead({
          computerScope: "all",
          profileKey: "profile:default",
          computerId: LOCAL_COMPUTER_ID,
          lens: { profile: "default" },
          aggregate: false,
          enabled: true,
        }),
      { wrapper: makeWrapper() }
    );
    await waitFor(() => expect(single.current.labelSources.isLoading).toBe(false));
    expect(single.current.labelSources.sources[0]?.revision).toBe("c4");

    // 2. Together / multi-computer List consumer (`useSessionListComputers`).
    const { result: multi } = renderHook(
      () =>
        useSessionListComputers(
          sessionListViewFixture({
            labelView: savedColumnView,
          })
        ),
      { wrapper: makeWrapper() }
    );
    await waitFor(() => expect(multi.current.multiLabelSources.isLoading).toBe(false));

    // 3. Separate / scoped remote List consumer (`useSessionListComputerView`).
    const { result: separate } = renderHook(
      () =>
        useSessionListComputerView({
          source: remote,
          search: "",
          scoped: false,
        }),
      { wrapper: makeWrapper() }
    );
    await waitFor(() => expect(separate.current.computerView.labelSources?.isLoading).toBe(false));

    expect(requests.length).toBeGreaterThanOrEqual(3);
    expect(requests.some(req => req.archived === "true")).toBe(false);
  });

  it("Should activate verified archived reads on single List when include or exclude targets an archived label with a same-name replacement", async () => {
    const requests = stubDaemonFetch();
    const archivedRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: LOCAL_OLD_ARCHIVED.id,
      fallbackName: "Urgent",
      fallbackNameKey: "urgent",
    };

    // Include archived ID while same-name active replacement exists in active catalog.
    setSidebarLabelView("all", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [archivedRef],
    });

    const { result: incResult } = renderHook(
      () =>
        useSessionListLabelRead({
          computerScope: "all",
          profileKey: "profile:default",
          computerId: LOCAL_COMPUTER_ID,
          lens: { profile: "default" },
          aggregate: false,
          enabled: true,
        }),
      { wrapper: makeWrapper() }
    );

    await waitFor(() =>
      expect(incResult.current.mainCompiled.params.label).toEqual([LOCAL_OLD_ARCHIVED.id])
    );
    expect(incResult.current.mainCompiled.impossible).toBe(false);
    expect(incResult.current.mainCompiled.params.label).not.toContain(LOCAL_NEW_ACTIVE.id);
    expect(
      requests.some(req => req.path === "/api/session-labels" && req.archived === "true")
    ).toBe(true);

    // Exclude archived ID while same-name active replacement exists.
    setSidebarLabelView("all", {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      exclude: [archivedRef],
    });
    const { result: excResult } = renderHook(
      () =>
        useSessionListLabelRead({
          computerScope: "all",
          profileKey: "profile:default",
          computerId: LOCAL_COMPUTER_ID,
          lens: { profile: "default" },
          aggregate: false,
          enabled: true,
        }),
      { wrapper: makeWrapper() }
    );
    await waitFor(() =>
      expect(excResult.current.mainCompiled.params.exclude_label).toEqual([LOCAL_OLD_ARCHIVED.id])
    );
    expect(excResult.current.mainCompiled.params.exclude_label).not.toContain(LOCAL_NEW_ACTIVE.id);
  });

  it("Should activate verified archived reads only for the matching remote owner in Together and Separate/scoped List views", async () => {
    const requests = stubDaemonFetch();
    const { local, remote } = makeSourcesPair();
    mockComputerSources = [local, remote];

    const remoteArchivedRef = {
      computerId: REMOTE_ID,
      profileId: "default",
      id: REMOTE_OLD_ARCHIVED.id,
      fallbackName: "Urgent",
      fallbackNameKey: "urgent",
    };
    const remoteFilterView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [remoteArchivedRef],
      columnGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-local-prio" },
    };

    // 1. Together (`useSessionListComputers`): activates archived read ONLY for remote owner.
    const { result: multi } = renderHook(
      () =>
        useSessionListComputers(
          sessionListViewFixture({
            labelView: remoteFilterView,
          })
        ),
      { wrapper: makeWrapper() }
    );
    await waitFor(() =>
      expect(
        multi.current.multiLabelSources.sources.find(s => s.computerId === REMOTE_ID)
          ?.archivedLabelsStatus
      ).toBe("verified")
    );
    expect(
      requests.some(
        req => req.path === `/c/${REMOTE_ID}/api/session-labels` && req.archived === "true"
      )
    ).toBe(true);
    // Local owner had no archived ref -> zero archived catalog fetches for local.
    expect(
      requests.some(req => req.path === "/api/session-labels" && req.archived === "true")
    ).toBe(false);

    // 2. Scoped remote (`useSessionListComputerView`): compiles exact archived ID without rebinding.
    mockComputerScope = REMOTE_ID;
    setSidebarLabelView(REMOTE_ID, remoteFilterView);
    const { result: scopedRemote } = renderHook(
      () =>
        useSessionListComputerView({
          source: remote,
          search: "",
          scoped: true,
        }),
      { wrapper: makeWrapper() }
    );
    await waitFor(() =>
      expect(scopedRemote.current.computerView.groupFilters.label).toEqual([REMOTE_OLD_ARCHIVED.id])
    );
    expect(scopedRemote.current.computerView.groupFilters.label).not.toContain(
      REMOTE_NEW_ACTIVE.id
    );
  });
});
