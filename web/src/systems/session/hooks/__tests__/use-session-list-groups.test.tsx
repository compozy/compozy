// Suite: session-list grouping, its view model, and workspace working marks
// Invariant: groups, counts, and collapsed signals come from one complete facets read — never a
// loaded page — so an off-page group still shows; each group carries its own scope, lens, and
// (only for one workspace × profile pair) the pair that owns folders and manual order. The view
// model renders an inapplicable stored grouping as none and serves a stored `manual` sort as
// `last_activity` outside one pair, without rewriting either preference. A collapsed group stays
// collapsed when the list remounts (selecting a session remounts the window's content) and opens
// only on the operator's toggle; the window's Archived or Later shelf survives that remount too
// (#1706). Workspace working marks
// read the same all-workspaces aggregate instead of one catalog read per workspace.
// Owning layer: session-list query hooks; session catalog I/O is the mocked boundary.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, renderHook, waitFor } from "@testing-library/react";
import { createElement, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi, type MockInstance } from "vitest";

vi.mock("../../adapters/session-api", () => ({ fetchSessions: vi.fn() }));
vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { createDeferred } from "@/test/event-recorder";
import {
  profilesListOptions,
  resetProfileViews,
  setProfileView,
  useProfileReadScope,
} from "@/systems/profiles";
import { defaultProfileFixture, marketingProfileFixture } from "@/systems/profiles/mocks";
import {
  USER_SCOPE_SELECTOR,
  enableAllProjects,
  setActiveWorkspaceId,
  type DataScope,
} from "@/systems/workspace";

import { fetchSessions } from "../../adapters/session-api";
import { fetchSessionCatalogPage, fetchSessionFacets } from "../../adapters/session-catalog-api";
import { sessionKeys } from "../../lib/query-keys";
import { sessionCatalogOptions, sessionFacetsOptions } from "../../lib/session-catalog-options";
import { useSessionListGroups, type SessionListGroupsInput } from "../use-session-list-groups";
import { sessionListManualSortNote, useSessionListView } from "../use-session-list-view";
import { sessionListShelfStore } from "../../lib/session-list-shelf";
import { useSessionSidebarState } from "../use-session-sidebar-state";
import { useWorkspaceWorkingSessions } from "../use-workspace-working-sessions";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { SessionListLabelSectionsBody } from "../../components/session-list/session-list-label-sections";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";

// The instance row isn't under test here, and these suites count catalog reads.
vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: async () => ({ instances: [], capacity: {} }),
}));

function counts(all: number, working = 0, needsYou = 0) {
  return {
    terminal_approvals: 0,
    instances_needing_attention: 0,
    all,
    needs_you: needsYou,
    working,
    finished: 0,
    idle: all - working - needsYou,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  };
}

function facetsResponse(
  byWorkspace: Array<[string, ReturnType<typeof counts>]> = [],
  byProfile: Array<[string, ReturnType<typeof counts>]> = []
) {
  return {
    facets: counts(0),
    by_workspace: byWorkspace.map(([workspace_id, facets]) => ({ workspace_id, facets })),
    by_profile: byProfile.map(([profile_id, facets]) => ({ profile_id, facets })),
    later: 0,
  };
}

function clientWrapper(
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client }, children);
}

let wrapper = clientWrapper();
beforeEach(() => {
  wrapper = clientWrapper();
});

const ALL: DataScope = { kind: "all" };
const ALPHA: DataScope = { kind: "project", workspaceId: "ws-alpha" };

function groupsInput(overrides: Partial<SessionListGroupsInput> = {}): SessionListGroupsInput {
  return {
    groupBy: "project",
    scope: ALL,
    lens: { profile: "default" },
    workspaces: [
      { id: "ws-beta", name: "Beta" },
      { id: "ws-alpha", name: "Alpha" },
    ],
    shelf: "active",
    enabled: true,
    ...overrides,
  };
}

describe("useSessionListGroups", () => {
  beforeEach(() => vi.clearAllMocks());

  it("Should keep a focused remote profile group on the matched workspace and profile", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const computerId = "cmp_profile";
    client.setQueryData(profilesListOptions(true, computerId).queryKey, [defaultProfileFixture]);
    vi.mocked(fetchSessionFacets).mockResolvedValue(
      facetsResponse([["ws-remote-alpha", counts(2)]], [[defaultProfileFixture.id, counts(2)]])
    );
    const { result } = renderHook(
      () =>
        useSessionListGroups(
          groupsInput({
            computerId,
            groupBy: "profile",
            scope: ALPHA,
            lens: { all_profiles: true },
            matchedWorkspaceIds: ["ws-remote-alpha"],
          })
        ),
      { wrapper: clientWrapper(client) }
    );

    await waitFor(() => expect(result.current.groups).toHaveLength(1));
    expect(result.current.groups[0]).toMatchObject({
      scope: { kind: "project", workspaceId: "ws-remote-alpha" },
      matchedWorkspaceIds: ["ws-remote-alpha"],
      lens: { profile: defaultProfileFixture.name },
      pair: {
        computerId,
        workspaceId: "ws-remote-alpha",
        profile: defaultProfileFixture.name,
      },
    });
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining({ workspace_ids: ["ws-remote-alpha"], all_profiles: true }),
      expect.any(AbortSignal),
      computerId
    );
  });

  it("W-09: Should list every project group from facets, with User first then switcher order", async () => {
    // ws-alpha's sessions sit on no loaded page; its group still exists because
    // membership comes from facets, not from whatever page the list has read.
    vi.mocked(fetchSessionFacets).mockResolvedValue(
      facetsResponse([
        ["", counts(2)],
        ["ws-alpha", counts(201, 1, 3)],
        ["ws-gone", counts(1)],
        ["ws-empty", counts(0)],
        ["ws-beta", counts(4, 2)],
      ])
    );
    const { result } = renderHook(() => useSessionListGroups(groupsInput()), { wrapper });

    await waitFor(() => expect(result.current.groups).toHaveLength(4));
    expect(result.current.groups.map(group => group.key)).toEqual([
      "user",
      "project:ws-beta",
      "project:ws-alpha",
      "project:ws-gone",
    ]);
    expect(result.current.groups[2]).toMatchObject({
      kind: "project",
      badge: { kind: "project", name: "Alpha" },
      total: 201,
      working: 1,
      needsYou: 3,
      scope: ALPHA,
      lens: { profile: "default" },
      pair: { workspaceId: "ws-alpha", profile: "default" },
    });
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining({ all_workspaces: true, profile: "default", subagents: "exclude" }),
      expect.any(AbortSignal)
    );
    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
    expect(fetchSessions).not.toHaveBeenCalled();
  });

  it("Should count only a worktree's sessions when the list is restricted to it", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse([["ws-alpha", counts(1)]]));
    const { result } = renderHook(
      () => useSessionListGroups({ ...groupsInput(), worktreeId: "wt-1" }),
      { wrapper }
    );

    await waitFor(() => expect(result.current.groups).toHaveLength(1));
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining({ all_workspaces: true, worktree: "wt-1" }),
      expect.any(AbortSignal)
    );
  });

  it("W-27: Should group sessions outside every project into one User group", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse([["", counts(3, 0, 1)]]));
    const { result } = renderHook(() => useSessionListGroups(groupsInput()), { wrapper });

    await waitFor(() => expect(result.current.groups).toHaveLength(1));
    expect(result.current.groups[0]).toMatchObject({
      key: "user",
      badge: { kind: "user" },
      total: 3,
      needsYou: 1,
      scope: { kind: "user" },
      pair: { workspaceId: USER_SCOPE_SELECTOR, profile: "default" },
    });
  });

  it.each([
    ["a focused project", ALPHA, { workspaceId: "ws-alpha", profile: "marketing" }],
    ["All projects", ALL, null],
  ] as const)(
    "W-10: Should list profile groups from by_profile in %s, pairing only one project",
    async (_case, scope, pair) => {
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      client.setQueryData(profilesListOptions().queryKey, [
        defaultProfileFixture,
        marketingProfileFixture,
      ]);
      vi.mocked(fetchSessionFacets).mockResolvedValue(
        facetsResponse(
          [],
          [
            [marketingProfileFixture.id, counts(2, 1)],
            [defaultProfileFixture.id, counts(0)],
          ]
        )
      );
      const { result } = renderHook(
        () =>
          useSessionListGroups(
            groupsInput({ groupBy: "profile", scope, lens: { all_profiles: true } })
          ),
        { wrapper: clientWrapper(client) }
      );

      await waitFor(() => expect(result.current.groups).toHaveLength(1));
      expect(result.current.groups[0]).toMatchObject({
        key: `profile:${marketingProfileFixture.id}`,
        kind: "profile",
        owner: { id: marketingProfileFixture.id, name: "marketing" },
        total: 2,
        working: 1,
        scope,
        lens: { profile: "marketing" },
        pair,
      });
      expect(fetchSessionFacets).toHaveBeenCalledWith(
        expect.objectContaining({ all_profiles: true }),
        expect.any(AbortSignal)
      );
    }
  );

  it("Should read nothing while the list renders flat", () => {
    const { result } = renderHook(() => useSessionListGroups(groupsInput({ groupBy: "none" })), {
      wrapper,
    });
    expect(result.current).toEqual({ groups: [], loading: false, error: undefined });
    expect(fetchSessionFacets).not.toHaveBeenCalled();
  });

  it("Should scope archived group counts before requesting pages", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse());
    const { result } = renderHook(() => useSessionListGroups(groupsInput({ shelf: "archive" })), {
      wrapper,
    });
    await waitFor(() => expect(result.current.loading).toBe(false));
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining({ archive: "only", profile: "default", all_workspaces: true }),
      expect.any(AbortSignal)
    );
  });

  // UT-W18: counts use the same subagent visibility as the rows they head.
  it("Should exclude subagent sessions from group counts until a search widens them", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse());
    const { rerender } = renderHook(
      ({ search }: { search?: string }) => useSessionListGroups(groupsInput({ search })),
      { wrapper, initialProps: {} }
    );
    rerender({ search: "  " });
    rerender({ search: "review" });
    await waitFor(() =>
      expect(fetchSessionFacets).toHaveBeenCalledWith(
        expect.objectContaining({ subagents: "include" }),
        expect.any(AbortSignal)
      )
    );
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining({ subagents: "exclude", all_workspaces: true }),
      expect.any(AbortSignal)
    );
  });

  // Invariant: the Archived shelf lists archived subagent sessions, since an active parent's
  // subagent list hides them; the active shelf keeps them out. Owner: the list's population.
  it("Should widen subagent sessions on the Archived shelf only", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse());
    const { rerender } = renderHook(
      ({ shelf }: { shelf: SessionListGroupsInput["shelf"] }) =>
        useSessionListGroups(groupsInput({ shelf })),
      { wrapper, initialProps: { shelf: "active" } }
    );
    rerender({ shelf: "archive" });
    await waitFor(() =>
      expect(fetchSessionFacets).toHaveBeenCalledWith(
        expect.objectContaining({ archive: "only", subagents: "include" }),
        expect.any(AbortSignal)
      )
    );
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.not.objectContaining({ archive: "only" }),
      expect.any(AbortSignal)
    );
    for (const [filters] of vi.mocked(fetchSessionFacets).mock.calls) {
      expect(filters).toBeDefined();
      expect(filters!.subagents).toBe(filters!.archive === "only" ? "include" : "exclude");
    }
  });

  it("Should count automation runs only while a search or the window's filter shows them", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse());
    const { rerender } = renderHook(
      ({ search, showAutomation }: { search?: string; showAutomation?: boolean }) =>
        useSessionListGroups(groupsInput({ search, showAutomation })),
      { wrapper, initialProps: {} as { search?: string; showAutomation?: boolean } }
    );
    await waitFor(() =>
      expect(fetchSessionFacets).toHaveBeenLastCalledWith(
        expect.objectContaining({ exclude_automation: true }),
        expect.any(AbortSignal)
      )
    );
    rerender({ search: "nightly" });
    await waitFor(() =>
      expect(fetchSessionFacets).toHaveBeenLastCalledWith(
        expect.not.objectContaining({ exclude_automation: true }),
        expect.any(AbortSignal)
      )
    );
    vi.mocked(fetchSessionFacets).mockClear();
    rerender({ showAutomation: true });
    await waitFor(() =>
      expect(fetchSessionFacets).toHaveBeenLastCalledWith(
        expect.not.objectContaining({ exclude_automation: true }),
        expect.any(AbortSignal)
      )
    );
  });

  it("Should report a failed facets read with one retry that reads it again", async () => {
    vi.mocked(fetchSessionFacets).mockRejectedValueOnce(new Error("facets down"));
    const { result } = renderHook(() => useSessionListGroups(groupsInput()), { wrapper });

    await waitFor(() => expect(result.current.error).toBeDefined());
    expect(result.current.groups).toEqual([]);
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse([["ws-alpha", counts(1)]]));
    result.current.error!.retry();
    await waitFor(() => expect(result.current.groups).toHaveLength(1));
    expect(result.current.error).toBeUndefined();
  });

  // UT-W18: visibility survives normalization into the wire request and the cache key, for both
  // the page and its facet counts, so `exclude` and `include` never share a cache entry.
  it("Should carry subagent visibility into page and facet requests and keys", async () => {
    const page = (subagents: "include" | "exclude") =>
      sessionCatalogOptions({ workspace_id: "ws-alpha", subagents });
    const facets = (subagents: "include" | "exclude") =>
      sessionFacetsOptions({ workspace_id: "ws-alpha", subagents });
    expect(page("exclude").queryKey[6]).toMatchObject({ subagents: "exclude" });
    expect(page("exclude").queryKey).not.toEqual(page("include").queryKey);
    expect(facets("exclude").queryKey).not.toEqual(facets("include").queryKey);

    vi.mocked(fetchSessionCatalogPage).mockResolvedValue({
      sessions: [],
      page: { has_more: false, limit: 100, next_cursor: null },
    } as never);
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    await client.fetchInfiniteQuery(page("exclude"));
    expect(fetchSessionCatalogPage).toHaveBeenCalledWith(
      expect.objectContaining({ subagents: "exclude" }),
      expect.any(AbortSignal)
    );
  });
});

describe("useSessionListView", () => {
  let moveResponse: Promise<Response> | undefined;
  let sessionFolders: unknown[];
  const shell = { sort: "created", group_by: "none" };
  let fetcher: MockInstance<typeof globalThis.fetch>;
  let registered: Array<[string, string]> = [];
  let layout: { folders: unknown[]; placements: unknown[] } = { folders: [], placements: [] };
  let workspaceOrders: unknown[] = [];
  let layoutReads = 0;
  let labelCatalogReady = false;

  beforeEach(() => {
    registered = [["ws-alpha", "Alpha"]];
    labelCatalogReady = false;
    layout = { folders: [], placements: [] };
    workspaceOrders = [];
    layoutReads = 0;
    sessionFolders = [];
    moveResponse = undefined;

    vi.clearAllMocks();
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue({
      sessions: [],
      page: { has_more: false, limit: 100 },
    } as never);
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse([["ws-alpha", counts(1)]]));
    // The daemon's settings and workspace reads are the I/O boundary here.
    fetcher = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
      const request =
        input instanceof Request ? input : new Request(new URL(String(input), "http://localhost"));
      const path = new URL(request.url).pathname;
      const json = (body: unknown) =>
        new Response(JSON.stringify(body), { headers: { "content-type": "application/json" } });
      if (path === "/api/settings/shell" && request.method === "GET") {
        return json({ config: { sessions: { ...shell } } });
      }
      if (path === "/api/workspaces") {
        return json({
          workspaces: registered.map(([id, name]) => ({
            id,
            name,
            root_dir: `/workspace/${id}`,
            add_dirs: [],
            created_at: "2026-10-01T00:00:00Z",
            updated_at: "2026-10-01T00:00:00Z",
          })),
        });
      }
      if (path === "/api/workspaces/ws-alpha/sessions/moving/move" && moveResponse) {
        return moveResponse;
      }
      if (path === "/api/workspaces/ws-alpha/session-folders" && sessionFolders.length > 0) {
        return json({ folders: sessionFolders });
      }
      if (path === "/api/session-labels" && labelCatalogReady) {
        return json({
          revision: "c1",
          groups: [],
          labels: [],
          page: { has_more: false, limit: 100 },
        });
      }
      if (path === "/api/workspace-folders") {
        layoutReads += 1;
        return json(layout);
      }
      if (path === "/api/workspace-order/workspaces" && request.method === "PUT") {
        const body = (await request.json()) as { workspace_ids: string[] };
        workspaceOrders.push(body);
        // The daemon pins the listed order at the head of the root.
        layout = {
          ...layout,
          placements: body.workspace_ids.map((workspace_id, position) => ({
            workspace_id,
            position,
          })),
        };
        return json(layout);
      }
      return new Response(JSON.stringify({ error: "not found" }), { status: 404 });
    });
    setActiveWorkspaceId("ws-alpha");
  });

  afterEach(() => {
    fetcher.mockRestore();
    shell.sort = "created";
    shell.group_by = "none";
  });

  function settingsWrites() {
    return fetcher.mock.calls.filter(([input, init]) => {
      const method = (
        input instanceof Request ? input.method : (init?.method ?? "GET")
      ).toUpperCase();
      return method !== "GET";
    });
  }

  // Invariant: the Later toggle's count rides the active facets read the footer totals make,
  // so the list costs one facets request per catalog wake, never a second `later=only` read.
  it("Should count Later from the active facets read without a Later facets request", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue({
      ...facetsResponse([["ws-alpha", counts(1)]]),
      later: 4,
    });
    const { result } = renderHook(() => useSessionListView(), { wrapper });

    await waitFor(() => expect(result.current.laterCount).toBe(4));
    const facetReads = vi.mocked(fetchSessionFacets).mock.calls.map(([query]) => query);
    expect(facetReads.length).toBeGreaterThan(0);
    expect(facetReads.every(query => query?.later === undefined)).toBe(true);
  });

  // Invariant: a ready label catalog adds `include_labels` to row reads only. The footer totals
  // and the Later count keep one shared facets identity, so one catalog wake costs one facets read.
  it("Should keep one facets read per catalog wake with labels ready and the tray active", async () => {
    labelCatalogReady = true;
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(profilesListOptions().queryKey, [defaultProfileFixture]);
    const { result } = renderHook(
      () => ({
        list: useSessionListView(),
        tray: useWorkspaceWorkingSessions(false, [defaultProfileFixture.id]),
      }),
      { wrapper: clientWrapper(client) }
    );

    await waitFor(() =>
      expect(
        vi.mocked(fetchSessionCatalogPage).mock.calls.some(([query]) => query?.include_labels)
      ).toBe(true)
    );
    await waitFor(() => expect(result.current.list.laterCount).toBe(0));
    expect(result.current.tray.trayWorking).toBe(true);
    const facetKeys = client
      .getQueryCache()
      .findAll({ queryKey: sessionKeys.lists() })
      .filter(query => query.queryKey[5] === "facets" && query.isActive())
      .map(query => query.queryHash);
    expect(facetKeys).toHaveLength(1);

    vi.mocked(fetchSessionFacets).mockClear();
    await act(() => client.invalidateQueries({ queryKey: sessionKeys.lists() }));
    await waitFor(() => expect(fetchSessionFacets).toHaveBeenCalled());
    expect(fetchSessionFacets).toHaveBeenCalledTimes(1);
    expect(vi.mocked(fetchSessionFacets).mock.calls[0]?.[0]?.include_labels).toBeUndefined();
  });

  // Invariant (#1827): the active list reads its pinned sessions apart (`pinned=only`, pin order)
  // and leaves them out of its own page and group counts, while the footer totals and the Later
  // count keep the whole scope; the archive and Later read in place with no Pinned read.
  it("Should read pinned sessions apart and leave them out of the list's own reads", async () => {
    const pinnedRow = { id: "pinned", pinned_at: "2026-11-18T09:00:00Z" };
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async query =>
        (query?.pinned === "only"
          ? { sessions: [pinnedRow], page: { has_more: false, limit: 100 } }
          : { sessions: [], page: { has_more: false, limit: 100 } }) as never
    );
    const { result } = renderHook(() => useSessionListView(), { wrapper });

    await waitFor(() => expect(result.current.pinned?.sessions).toEqual([pinnedRow]));
    expect(result.current.groupFilters).toMatchObject({ pinned: "exclude" });
    const pages = vi.mocked(fetchSessionCatalogPage).mock.calls.map(([query]) => query);
    expect(pages).toContainEqual(expect.objectContaining({ pinned: "only", sort: "pinned" }));
    expect(pages.filter(query => query?.pinned !== "only")).not.toHaveLength(0);
    expect(
      pages.filter(query => query?.pinned !== "only").every(query => query?.pinned === "exclude")
    ).toBe(true);
    const facets = vi.mocked(fetchSessionFacets).mock.calls.map(([query]) => query);
    expect(facets.length).toBeGreaterThan(0);
    expect(facets.every(query => query?.pinned === undefined)).toBe(true);

    act(() => result.current.setShelf("archive"));
    expect(result.current.pinned).toBeUndefined();
    expect(result.current.groupFilters).not.toHaveProperty("pinned");
    // The shelf is the window's (#1706): put it back for the next case.
    act(() => result.current.setShelf("active"));
  });

  // Grouped Pinned shelf (US-001): the shelf reads its rows through the list's own reads with
  // `pinned=only`, here and in a computer's section (whose view reads the same window shelf). The
  // pin read stays for the toolbar's Pinned count (BR-7); a section reads none.
  it("Should read the Pinned shelf's rows with pinned=only, here and in a computer's section", async () => {
    const pinnedRow = { id: "pinned", pinned_at: "2026-11-18T09:00:00Z" };
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async query =>
        (query?.pinned === "only"
          ? { sessions: [pinnedRow], page: { has_more: false, limit: 100 } }
          : { sessions: [], page: { has_more: false, limit: 100 } }) as never
    );
    const scopeId = "w-2136-pinned";
    sessionListShelfStore.trigger.shelfChanged({ scopeId, shelf: "pinned" });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const withClient = clientWrapper(client);
    const inWindow = ({ children }: { children: ReactNode }) =>
      createElement(
        WindowScopeContext,
        { value: scopeId },
        createElement(withClient, null, children)
      );

    const local = renderHook(() => useSessionListView(), { wrapper: inWindow });
    const section = renderHook(
      () =>
        useSessionListView({
          computerId: "cmp_devbox",
          workspaces: [{ id: "ws_r1", name: "Alpha" }],
          multiComputer: true,
          includePinned: false,
        }),
      { wrapper: inWindow }
    );

    await waitFor(() => expect(local.result.current.pinned?.sessions).toEqual([pinnedRow]));
    expect(local.result.current.shelf).toBe("pinned");
    expect(section.result.current.shelf).toBe("pinned");
    expect(section.result.current.pinned).toBeUndefined();
    expect(local.result.current.groupFilters.pinned).toBe("only");
    expect(section.result.current.groupFilters.pinned).toBe("only");
    // The list's own rows are read, never with the Pinned order.
    await waitFor(() => expect(local.result.current.catalog?.sessions).toEqual([pinnedRow]));
    const pages = vi.mocked(fetchSessionCatalogPage).mock.calls;
    expect(pages.every(([query]) => query?.pinned === "only")).toBe(true);
    expect(pages.some(([query]) => query?.sort !== "pinned")).toBe(true);

    act(() => sessionListShelfStore.trigger.shelfChanged({ scopeId, shelf: "active" }));
  });

  it("W-11: Should render a stored project grouping flat inside one project without rewriting it", async () => {
    shell.group_by = "project";
    const { result } = renderHook(() => useSessionListView(), { wrapper });

    await waitFor(() => expect(result.current.storedGroupBy).toBe("project"));
    await waitFor(() => expect(fetchSessionCatalogPage).toHaveBeenCalled());
    expect(result.current.groupBy).toBe("none");
    expect(result.current.groupByOptions).toEqual(["none"]);
    expect(result.current.catalog).toBeDefined();
    // Flat, the list reads no group membership; its one facets read is the totals footer
    // over the focused project alone (#1044).
    expect(result.current.groups).toEqual([]);
    await waitFor(() => expect(vi.mocked(fetchSessionFacets).mock.calls.length).toBeGreaterThan(0));
    for (const [filters] of vi.mocked(fetchSessionFacets).mock.calls) {
      expect(filters).toMatchObject({ workspace_id: "ws-alpha" });
      expect(filters).not.toHaveProperty("all_workspaces");
    }

    // The same stored value applies as soon as the breadth allows it.
    act(() => enableAllProjects());
    await waitFor(() => expect(result.current.groupBy).toBe("project"));
    expect(result.current.groupByOptions).toEqual(["none", "project"]);
    await waitFor(() => expect(result.current.groups).toHaveLength(1));
    expect(result.current.catalog).toBeUndefined();
    expect(settingsWrites()).toEqual([]);
  });

  // #2471 Key Decisions: Strip and Drawer take whole instance threads out of every row and group
  // facets read of the list; the footer totals and the Pinned read keep them. A filter or search
  // suspends the placement, and a daemon that does not echo `instance_threads` renders Inline.
  describe("always-on placement reads", () => {
    const daemon = shell as typeof shell & { always_on?: string };
    afterEach(() => {
      delete daemon.always_on;
    });

    it("UT-021/UT-037: Should exclude instance threads from a flat list's rows under Drawer only", async () => {
      daemon.always_on = "drawer";
      vi.mocked(fetchSessionCatalogPage).mockImplementation(
        async query =>
          ({
            sessions: [],
            page: { has_more: false, limit: 100 },
            ...(query?.instance_threads ? { instance_threads: query.instance_threads } : {}),
          }) as never
      );
      const { result } = renderHook(() => useSessionListView(), { wrapper });

      await waitFor(() => expect(result.current.alwaysOnPlacement).toBe("drawer"));
      const rowReads = vi
        .mocked(fetchSessionCatalogPage)
        .mock.calls.map(([query]) => query)
        .filter(query => query?.pinned !== "only");
      expect(rowReads.at(-1)).toMatchObject({ instance_threads: "exclude" });
      // Pinned rows and the footer totals keep every always-on thread.
      for (const [query] of vi.mocked(fetchSessionCatalogPage).mock.calls) {
        if (query?.pinned === "only") expect(query).not.toHaveProperty("instance_threads");
      }
      for (const [query] of vi.mocked(fetchSessionFacets).mock.calls) {
        expect(query).not.toHaveProperty("instance_threads");
      }
    });

    it.each(["strip", "drawer"])(
      "UT-038: Should read and render Inline while a search suspends the %s placement",
      async placement => {
        daemon.always_on = placement;
        const { result } = renderHook(() => useSessionListView({ search: "docs" }), { wrapper });

        await waitFor(() => expect(fetchSessionCatalogPage).toHaveBeenCalled());
        await waitFor(() => expect(result.current.alwaysOn).toBe(placement));
        expect(result.current.alwaysOnPlacement).toBe("inline");
        expect(result.current.placementParams).toEqual({});
        for (const [query] of vi.mocked(fetchSessionCatalogPage).mock.calls) {
          expect(query).not.toHaveProperty("instance_threads");
        }
        // The messages come from the population of the rows: agents, archived and Later included.
        const [messages] = result.current.messageScopes ?? [];
        expect(messages).toMatchObject({ q: "docs", archive: "include", later: "include" });
        expect(messages).not.toHaveProperty("instance_threads");
      }
    );

    // IT-005 (US-002 AC-6): the Always-on shelf groups its agents as rows under their project,
    // whatever the window's placement; it reads them through the list's groups, not a pin read.
    it("IT-005: Should group the Always-on shelf's agents by project and ignore the Drawer placement", async () => {
      daemon.always_on = "drawer";
      shell.group_by = "project";
      const scopeId = "w-it-005";
      sessionListShelfStore.trigger.shelfChanged({ scopeId, shelf: "always_on" });
      vi.mocked(fetchSessionFacets).mockImplementation(async () =>
        facetsResponse([["ws-alpha", counts(2)]])
      );
      const inWindow = ({ children }: { children: ReactNode }) =>
        createElement(
          WindowScopeContext,
          { value: scopeId },
          createElement(wrapper, null, children)
        );
      const { result } = renderHook(() => useSessionListView(), { wrapper: inWindow });
      act(() => enableAllProjects());

      await waitFor(() => expect(result.current.groups).toHaveLength(1));
      expect(result.current.groupBy).toBe("project");
      expect(result.current.alwaysOnPlacement).toBe("inline");
      expect(result.current.placementParams).toEqual({});
      expect(result.current.groupFilters).toMatchObject({
        kind: ["always_on"],
        exclude_instance_main: false,
      });
      expect(result.current.groupFilters).not.toHaveProperty("instance_threads");
      // No pin read rides the shelf any more.
      expect(result.current.pinned).toBeUndefined();
      for (const [query] of vi.mocked(fetchSessionFacets).mock.calls) {
        expect(query).not.toHaveProperty("instance_threads");
      }

      act(() => sessionListShelfStore.trigger.shelfChanged({ scopeId, shelf: "active" }));
    });

    it("UT-039: Should render Inline when the daemon does not echo instance_threads", async () => {
      daemon.always_on = "drawer";
      const { result } = renderHook(() => useSessionListView(), { wrapper });

      await waitFor(() =>
        expect(result.current.groupFilters).toMatchObject({ instance_threads: "exclude" })
      );
      await waitFor(() => expect(result.current.catalog?.loading).toBe(false));
      expect(result.current.alwaysOnPlacement).toBe("inline");
    });

    it("UT-070: Should read group facets with the rows' placement params, so totals equal rows", async () => {
      daemon.always_on = "strip";
      shell.group_by = "project";
      vi.mocked(fetchSessionFacets).mockImplementation(async query => ({
        ...facetsResponse([["ws-alpha", counts(query?.instance_threads ? 1 : 3)]]),
        ...(query?.instance_threads ? { instance_threads: query.instance_threads } : {}),
      }));
      const { result } = renderHook(() => useSessionListView(), { wrapper });
      act(() => enableAllProjects());

      await waitFor(() => expect(result.current.alwaysOnPlacement).toBe("strip"));
      await waitFor(() => expect(result.current.groups[0]?.total).toBe(1));
      expect(result.current.groupFilters).toMatchObject({ instance_threads: "exclude" });
      // The footer totals read the whole scope, agents included.
      expect(result.current.totals).toBeDefined();
      expect(
        vi
          .mocked(fetchSessionFacets)
          .mock.calls.some(([query]) => query?.instance_threads === undefined)
      ).toBe(true);
    });
  });

  it("W-12: Should serve a stored manual sort as last activity outside one pair, with a note", async () => {
    shell.sort = "manual";
    act(() => enableAllProjects());
    const { result } = renderHook(() => useSessionListView(), { wrapper });

    await waitFor(() => expect(result.current.sortNote).toBe(sessionListManualSortNote("en")));
    expect(result.current.sort).toBe("manual");
    await waitFor(() =>
      expect(fetchSessionCatalogPage).toHaveBeenCalledWith(
        expect.objectContaining({ all_workspaces: true, sort: "last_activity" }),
        expect.any(AbortSignal)
      )
    );
    expect(result.current.layout).toBeUndefined();
    expect(result.current.newFolderUnavailable).toBe(
      "Folders live inside one project and profile. Group by project to add one."
    );

    // One project under one profile is a pair: manual order applies and the note leaves.
    act(() => setActiveWorkspaceId("ws-alpha"));
    await waitFor(() => expect(result.current.sortNote).toBeNull());
    await waitFor(() =>
      expect(fetchSessionCatalogPage).toHaveBeenCalledWith(
        expect.objectContaining({ workspace_id: "ws-alpha", sort: "manual" }),
        expect.any(AbortSignal)
      )
    );
    expect(settingsWrites()).toEqual([]);
  });

  it("Should page and count the root and folder independently and keep Manual on both shelves", async () => {
    sessionFolders = [{ id: "sfold-alpha", name: "Alpha", position: 0, session_count: 101 }];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      if (query?.folder === "@root") {
        return {
          sessions: [{ id: "older-root" }],
          page: { total: 1, has_more: false, limit: 100 },
        } as never;
      }
      if (query?.folder === "sfold-alpha") {
        return (
          query.cursor
            ? {
                sessions: [{ id: "folder-tail" }],
                page: { total: 101, has_more: false, limit: 100 },
              }
            : {
                sessions: Array.from({ length: 100 }, (_, i) => ({ id: `newer-${i}` })),
                page: { total: 101, has_more: true, next_cursor: "folder-cursor", limit: 100 },
              }
        ) as never;
      }
      return { sessions: [], page: { has_more: false, limit: 100 } } as never;
    });
    const { result } = renderHook(() => useSessionListView(), { wrapper });
    await waitFor(() => expect(result.current.catalog?.sessions).toHaveLength(101));
    expect(result.current.partitions?.get("@root")).toMatchObject({
      sessions: [{ id: "older-root" }],
      total: 1,
      hasMore: false,
    });
    expect(result.current.partitions?.get("sfold-alpha")).toMatchObject({
      total: 101,
      hasMore: true,
    });

    // A draft search pauses load-more without adding a footer to the one-page root.
    act(() => result.current.setSearch?.("older"));
    expect(result.current.partitions?.get("@root")).toMatchObject({
      paging: true,
      showNavigation: false,
    });
    expect(result.current.partitions?.get("sfold-alpha")).toMatchObject({
      paging: true,
      hasMore: false,
      showNavigation: true,
    });
    act(() => result.current.setSearch?.(""));

    // Load more appends folder-tail to the existing 100 folder rows instead of replacing them.
    act(() => result.current.partitions?.get("sfold-alpha")?.loadMore());
    await waitFor(() => expect(result.current.catalog?.sessions).toHaveLength(102));
    expect(result.current.partitions?.get("sfold-alpha")).toMatchObject({
      total: 101,
      hasMore: false,
    });
    expect(result.current.partitions?.get("sfold-alpha")?.sessions.at(-1)).toEqual({
      id: "folder-tail",
    });
    expect(result.current.partitions?.get("@root")).toMatchObject({
      total: 1,
      hasMore: false,
    });
    expect(result.current.partitions?.get("@root")?.sessions).toEqual([{ id: "older-root" }]);

    shell.sort = "manual";
    const manual = renderHook(() => useSessionListView(), { wrapper: clientWrapper() });
    for (const shelf of ["archive", "later"] as const) {
      act(() => manual.result.current.setShelf(shelf));
      for (const folder of ["@root", "sfold-alpha"]) {
        await waitFor(() =>
          expect(fetchSessionCatalogPage).toHaveBeenCalledWith(
            expect.objectContaining({
              workspace_id: "ws-alpha",
              folder,
              sort: "manual",
              ...(shelf === "archive" ? { archive: "only" } : { later: "only" }),
            }),
            expect.any(AbortSignal)
          )
        );
      }
      expect(manual.result.current.sort).toBe("manual");
      expect(manual.result.current.sortNote).toBeNull();
    }
    act(() => manual.result.current.setShelf("active"));
    expect(settingsWrites()).toEqual([]);
  });

  it("Should auto-fill an expanded folder partition to at least 10 threads and advance on loadMore", async () => {
    sessionFolders = [{ id: "sfold-alpha", name: "Alpha", position: 0, session_count: 30 }];
    const folderRoots = (start: number, count: number) =>
      Array.from({ length: count }, (_, idx) => {
        const id = `froot-${start + idx}`;
        return [
          { id, folder_id: "sfold-alpha" },
          {
            id: `${id}-child`,
            folder_id: "sfold-alpha",
            lineage: { parent_session_id: id, root_session_id: id, spawn_depth: 1 },
          },
        ];
      }).flat();

    let failCursor3 = true;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      if (query?.folder === "@root") {
        return {
          sessions: [{ id: "root-only" }],
          page: { total: 1, has_more: false, limit: 100 },
        } as never;
      }
      if (query?.folder === "sfold-alpha") {
        if (!query.cursor) {
          return {
            sessions: folderRoots(1, 5),
            page: { total: 30, has_more: true, next_cursor: "fc2", limit: 100 },
          } as never;
        }
        if (query.cursor === "fc2") {
          return {
            sessions: folderRoots(6, 5),
            page: { total: 30, has_more: true, next_cursor: "fc3", limit: 100 },
          } as never;
        }
        if (query.cursor === "fc3") {
          if (failCursor3) {
            failCursor3 = false;
            throw new Error("partition fetch failed");
          }
          return {
            sessions: folderRoots(11, 5),
            page: { total: 30, has_more: false, limit: 100 },
          } as never;
        }
      }
      return { sessions: [], page: { has_more: false, limit: 100 } } as never;
    });

    const { result } = renderHook(() => useSessionListView(), { wrapper });
    // Page 1 (5 threads) auto-continues to fc2 (10 threads total = 20 rows), then stops.
    await waitFor(() =>
      expect(result.current.partitions?.get("sfold-alpha")?.sessions).toHaveLength(20)
    );
    expect(result.current.partitions?.get("sfold-alpha")).toMatchObject({
      hasMore: true,
      failed: false,
      placeholder: false,
    });

    // Debounced draft search marks placeholder=true and pauses loadMore.
    act(() => result.current.setSearch?.("draft"));
    expect(result.current.partitions?.get("sfold-alpha")).toMatchObject({
      placeholder: true,
      hasMore: false,
    });
    act(() => result.current.setSearch?.(""));

    // Explicit loadMore hits transient failure on fc3, retains loaded rows, and retry recovers.
    act(() => result.current.partitions?.get("sfold-alpha")?.loadMore());
    await waitFor(() => expect(result.current.partitions?.get("sfold-alpha")?.failed).toBe(true));
    expect(result.current.partitions?.get("sfold-alpha")?.sessions).toHaveLength(20);

    act(() => result.current.partitions?.get("sfold-alpha")?.retry());
    await waitFor(() =>
      expect(result.current.partitions?.get("sfold-alpha")?.sessions).toHaveLength(30)
    );
    expect(result.current.partitions?.get("sfold-alpha")).toMatchObject({
      hasMore: false,
      failed: false,
    });
  });
  it("Should project a pending move across partitions and restore the old folder if it fails", async () => {
    sessionFolders = [{ id: "sfold-alpha", name: "Alpha", position: 0, session_count: 0 }];
    const response = createDeferred<Response>();
    moveResponse = response.promise;
    const row = { id: "moving" };
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async query =>
        ({
          sessions: query?.folder === "@root" ? [row] : [],
          page: { limit: 100, has_more: false, total: query?.folder === "@root" ? 1 : 0 },
        }) as never
    );
    const { result } = renderHook(() => useSessionListView(), { wrapper });
    await waitFor(() => expect(result.current.folderOf?.get(row.id)).toBeNull());

    act(() => result.current.layout?.moveSession(row.id, "sfold-alpha"));
    await waitFor(() => expect(result.current.folderOf?.get(row.id)).toBe("sfold-alpha"));
    expect(result.current.partitions?.get("@root")).toMatchObject({ total: 1, sessions: [row] });

    response.resolve(new Response("unavailable", { status: 503 }));
    await waitFor(() => expect(result.current.folderOf?.get(row.id)).toBeNull());
  });

  // Invariant (#1926): a collapsed folder reads its count only, and that read carries the
  // daemon's running count so the folder's leading signal needs no rows.
  it("Should carry the running count on a collapsed folder's count-only page", async () => {
    sessionFolders = [{ id: "sfold-alpha", name: "Alpha", position: 0, session_count: 4 }];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async query =>
        ({
          sessions: query?.folder === "@root" ? [{ id: "root-row" }] : [{ id: "filed-row" }],
          page:
            query?.folder === "@root"
              ? { limit: 100, has_more: false, total: 1, working: 0 }
              : { limit: query?.limit ?? 100, has_more: false, total: 4, working: 2 },
        }) as never
    );
    const { result } = renderHook(
      () => ({ view: useSessionListView(), sidebar: useSessionSidebarState() }),
      { wrapper }
    );
    await waitFor(() =>
      expect(result.current.view.partitions?.get("sfold-alpha")).toMatchObject({ total: 4 })
    );

    act(() => result.current.sidebar.toggleFolder("sfold-alpha"));
    await waitFor(() =>
      expect(result.current.view.partitions?.get("sfold-alpha")).toMatchObject({
        countOnly: true,
        sessions: [],
        total: 4,
        working: 2,
      })
    );
    expect(fetchSessionCatalogPage).toHaveBeenCalledWith(
      expect.objectContaining({ folder: "sfold-alpha", limit: 1 }),
      expect.any(AbortSignal)
    );
    // The sidebar fold store outlives the hook; leave the folder open for later cases.
    act(() => result.current.sidebar.toggleFolder("sfold-alpha"));
  });

  // #1085: with empty projects hidden, a reorder of the projects on screen writes the hidden
  // ones back into their slots instead of letting the daemon move them after the listed ones.
  it("Should keep a hidden empty project in its slot when the shown projects reorder", async () => {
    shell.group_by = "project";
    registered = [
      ["ws-alpha", "Alpha"],
      ["ws-beta", "Beta"],
      ["ws-gamma", "Gamma"],
    ];
    layout = {
      folders: [],
      placements: [
        { workspace_id: "ws-gamma", position: 0 },
        { workspace_id: "ws-alpha", position: 1 },
        { workspace_id: "ws-beta", position: 2 },
      ],
    };
    vi.mocked(fetchSessionFacets).mockResolvedValue(
      facetsResponse([
        ["ws-alpha", counts(1)],
        ["ws-beta", counts(2)],
      ])
    );
    act(() => enableAllProjects());
    const { result } = renderHook(() => useSessionListView(), { wrapper });

    await waitFor(() => expect(result.current.projectFolders).toBeDefined());
    await waitFor(() =>
      expect(result.current.groups.map(group => group.key)).toEqual([
        "project:ws-alpha",
        "project:ws-beta",
      ])
    );
    const readsBeforeReorder = layoutReads;
    act(() =>
      result.current.projectFolders!.layout.reorderWorkspaces(null, ["ws-beta", "ws-alpha"])
    );
    await waitFor(() => expect(workspaceOrders).toHaveLength(1));
    expect(workspaceOrders[0]).toEqual({ workspace_ids: ["ws-gamma", "ws-beta", "ws-alpha"] });
    // The write rereads the daemon's layout, and the list shows that order with the hidden
    // project still out.
    await waitFor(() => expect(layoutReads).toBeGreaterThan(readsBeforeReorder));
    await waitFor(() =>
      expect(result.current.groups.map(group => group.key)).toEqual([
        "project:ws-beta",
        "project:ws-alpha",
      ])
    );
  });

  // Issue #903: selecting a session retargets the window, which remounts its content and the
  // list view with it (`SessionPromptRuntimeProvider key={sessionId}`); the collapse is the
  // window's rail state, so the remounted list keeps it while another window keeps its own.
  it("W-13: Should keep a window's collapsed group across a selection remount", async () => {
    shell.group_by = "project";
    act(() => enableAllProjects());
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const inWindow = (scopeId: string) => {
      const withClient = clientWrapper(client);
      return ({ children }: { children: ReactNode }) =>
        createElement(
          WindowScopeContext,
          { value: scopeId },
          createElement(withClient, null, children)
        );
    };
    const other = renderHook(() => useSessionListView(), { wrapper: inWindow("w-903-other") });
    const first = renderHook(() => useSessionListView(), { wrapper: inWindow("w-903-main") });
    await waitFor(() => expect(first.result.current.groups).toHaveLength(1));
    const key = first.result.current.groups[0]!.key;

    act(() => first.result.current.toggleGroup(key));
    expect(first.result.current.collapsedGroupKeys.has(key)).toBe(true);
    first.unmount();

    const remounted = renderHook(() => useSessionListView(), { wrapper: inWindow("w-903-main") });
    await waitFor(() => expect(remounted.result.current.groups).toHaveLength(1));
    expect(remounted.result.current.collapsedGroupKeys.has(key)).toBe(true);
    // The window that was already open keeps its own rail (#843).
    await waitFor(() => expect(other.result.current.groups).toHaveLength(1));
    expect(other.result.current.collapsedGroupKeys.has(key)).toBe(false);

    act(() => remounted.result.current.toggleGroup(key));
    expect(remounted.result.current.collapsedGroupKeys.has(key)).toBe(false);
    expect(settingsWrites()).toEqual([]);
  });

  // Issue #1706: opening a session from the Archived or Later view remounts the list the same way;
  // the shelf is the window's too, so the remounted list keeps reading that population.
  it("Should keep each window's Archived or Later shelf across a selection remount", () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const inWindow = (scopeId: string) => {
      const withClient = clientWrapper(client);
      return ({ children }: { children: ReactNode }) =>
        createElement(
          WindowScopeContext,
          { value: scopeId },
          createElement(withClient, null, children)
        );
    };
    const later = renderHook(() => useSessionListView(), { wrapper: inWindow("w-1706-later") });
    const archive = renderHook(() => useSessionListView(), { wrapper: inWindow("w-1706-archive") });
    act(() => later.result.current.setShelf("later"));
    act(() => archive.result.current.setShelf("archive"));
    later.unmount();
    archive.unmount();

    const laterAgain = renderHook(() => useSessionListView(), {
      wrapper: inWindow("w-1706-later"),
    });
    const archiveAgain = renderHook(() => useSessionListView(), {
      wrapper: inWindow("w-1706-archive"),
    });
    expect(laterAgain.result.current.shelf).toBe("later");
    expect(laterAgain.result.current.groupFilters).toMatchObject({ later: "only" });
    expect(archiveAgain.result.current.shelf).toBe("archive");
    expect(archiveAgain.result.current.groupFilters).toMatchObject({ archive: "only" });

    act(() => laterAgain.result.current.setShelf("active"));
    expect(laterAgain.result.current.groupFilters).not.toHaveProperty("later");
    expect(archiveAgain.result.current.shelf).toBe("archive");
  });

  it("W-15: Should preserve each window's folds when a provisional profile resolves", async () => {
    shell.group_by = "project";
    const profile = { ...marketingProfileFixture, id: "profile-resolving", name: "resolving" };
    act(() => {
      enableAllProjects();
      setProfileView({ kind: "profile", profile: profile.name });
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(profilesListOptions().queryKey, []);
    const inWindow = (scopeId: string) => {
      const withClient = clientWrapper(client);
      return ({ children }: { children: ReactNode }) =>
        createElement(
          WindowScopeContext,
          { value: scopeId },
          createElement(withClient, null, children)
        );
    };
    const other = renderHook(() => useSessionListView(), { wrapper: inWindow("w-resolve-other") });
    const first = renderHook(() => useSessionListView(), { wrapper: inWindow("w-resolve-main") });
    await waitFor(() => expect(first.result.current.groups).toHaveLength(1));
    const key = first.result.current.groups[0]!.key;
    act(() => first.result.current.toggleGroup(key));

    const identity = renderHook(() => useProfileReadScope(), {
      wrapper: inWindow("w-resolve-main"),
    });
    void act(() => client.setQueryData(profilesListOptions().queryKey, [profile]));
    await waitFor(() => expect(identity.result.current.destinationOwner?.id).toBe(profile.id));
    await waitFor(() => expect(first.result.current.collapsedGroupKeys.has(key)).toBe(true));
    expect(other.result.current.collapsedGroupKeys.has(key)).toBe(false);
    const inherited = renderHook(() => useSessionListView(), {
      wrapper: inWindow("w-resolve-new"),
    });
    await waitFor(() => expect(inherited.result.current.collapsedGroupKeys.has(key)).toBe(true));

    act(() => {
      client.setQueryData(profilesListOptions().queryKey, [
        { ...profile, name: "resolved-renamed" },
      ]);
      setProfileView({ kind: "profile", profile: "resolved-renamed" });
    });
    await waitFor(() =>
      expect(identity.result.current.destinationOwner?.name).toBe("resolved-renamed")
    );
    await waitFor(() => expect(first.result.current.collapsedGroupKeys.has(key)).toBe(true));
    expect(other.result.current.collapsedGroupKeys.has(key)).toBe(false);
    act(() => resetProfileViews());
  });

  // A persisted fold names its profile by id, so renaming the profile keeps it.
  it("W-14: Should keep a collapsed group when its profile is renamed", async () => {
    shell.group_by = "project";
    act(() => enableAllProjects());
    void act(() => setProfileView({ kind: "profile", profile: marketingProfileFixture.name }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(profilesListOptions().queryKey, [marketingProfileFixture]);
    const { result } = renderHook(() => useSessionListView(), {
      wrapper: clientWrapper(client),
    });
    await waitFor(() => expect(result.current.groups).toHaveLength(1));
    const key = result.current.groups[0]!.key;
    act(() => result.current.toggleGroup(key));
    expect(result.current.collapsedGroupKeys.has(key)).toBe(true);

    act(() => {
      client.setQueryData(profilesListOptions().queryKey, [
        { ...marketingProfileFixture, name: "growth" },
      ]);
      setProfileView({ kind: "profile", profile: "growth" });
    });
    await waitFor(() => expect(result.current.groups).toHaveLength(1));
    expect(result.current.collapsedGroupKeys.has(key)).toBe(true);

    act(() => result.current.toggleGroup(key));
    resetProfileViews();
  });

  // #1132: a search shows every result, and a click it cannot show does not change the fold.
  it("Should open folded groups during a search and ignore toggles until it clears", async () => {
    shell.group_by = "project";
    act(() => enableAllProjects());
    void act(() => setProfileView({ kind: "profile", profile: marketingProfileFixture.name }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    client.setQueryData(profilesListOptions().queryKey, [marketingProfileFixture]);
    const { result } = renderHook(() => useSessionListView(), {
      wrapper: clientWrapper(client),
    });
    await waitFor(() => expect(result.current.groups.length).toBeGreaterThan(0));
    const key = result.current.groups[0]!.key;
    act(() => result.current.toggleGroup(key));
    expect(result.current.collapsedGroupKeys.has(key)).toBe(true);

    act(() => result.current.setSearch?.("match"));
    await waitFor(() => expect(result.current.collapsedGroupKeys.has(key)).toBe(false));
    act(() => result.current.toggleGroup(key));

    act(() => result.current.setSearch?.(""));
    await waitFor(() => expect(result.current.collapsedGroupKeys.has(key)).toBe(true));
    act(() => result.current.toggleGroup(key));
    expect(result.current.collapsedGroupKeys.has(key)).toBe(false);
    resetProfileViews();
  });

  // Invariant: a text on the active list also finds archived sessions and sessions in Later, in
  // every worktree. On a shelf it stays on that shelf, and an empty field reads the list as before.
  it("Should search every session from the active list and one shelf from a shelf", async () => {
    const { result } = renderHook(() => useSessionListView({ worktreeId: "wt-1" }), { wrapper });
    await waitFor(() => expect(fetchSessionCatalogPage).toHaveBeenCalled());
    const listed = result.current.groupFilters;
    expect(listed).toMatchObject({ worktree: "wt-1" });
    expect(listed.archive).toBeUndefined();
    expect(listed.later).toBeUndefined();

    act(() => result.current.setSearch?.("gateway timeout"));
    await waitFor(() => expect(result.current.groupFilters.q).toBe("gateway timeout"));
    expect(result.current.groupFilters).toMatchObject({ archive: "include", later: "include" });
    expect(result.current.groupFilters.worktree).toBeUndefined();
    const searchReads = () =>
      vi
        .mocked(fetchSessionCatalogPage)
        .mock.calls.flatMap(([query]) => (query?.q === "gateway timeout" ? [query] : []));
    await waitFor(() => expect(searchReads()).not.toHaveLength(0));
    for (const query of searchReads()) {
      expect(query).toMatchObject({ archive: "include", later: "include" });
      expect(query.worktree).toBeUndefined();
    }

    act(() => result.current.setShelf("archive"));
    await waitFor(() => expect(result.current.groupFilters.archive).toBe("only"));
    expect(result.current.groupFilters.q).toBe("gateway timeout");
    expect(result.current.groupFilters.later).toBeUndefined();

    act(() => result.current.setShelf("later"));
    await waitFor(() => expect(result.current.groupFilters.later).toBe("only"));
    expect(result.current.groupFilters.q).toBe("gateway timeout");
    expect(result.current.groupFilters.archive).toBeUndefined();
    expect(result.current.messageScopes).toHaveLength(1);

    // IT-013: the search route takes no pin filter, so the Pinned shelf searches titles alone,
    // through its own `pinned=only` read; the Always-on shelf searches messages in its population.
    act(() => result.current.setShelf("pinned"));
    await waitFor(() => expect(result.current.shelf).toBe("pinned"));
    expect(result.current.groupFilters).toMatchObject({ q: "gateway timeout", pinned: "only" });
    expect(result.current.messageScopes).toBeUndefined();
    await waitFor(() =>
      expect(
        vi
          .mocked(fetchSessionCatalogPage)
          .mock.calls.some(([query]) => query?.pinned === "only" && query.q === "gateway timeout")
      ).toBe(true)
    );
    act(() => result.current.setShelf("always_on"));
    await waitFor(() => expect(result.current.shelf).toBe("always_on"));
    expect(result.current.messageScopes?.[0]).toMatchObject({
      kind: ["always_on"],
      exclude_instance_main: false,
    });

    act(() => result.current.setShelf("active"));
    act(() => result.current.setSearch?.(""));
    await waitFor(() => expect(result.current.groupFilters).toEqual(listed));
  });

  it("Should preserve selected label group while catalog loads and restore prior manual order/folds only after confirmed invalidation (UT-006)", async () => {
    const user = userEvent.setup();
    shell.sort = "manual";
    sessionFolders = [{ id: "sfold-alpha", name: "Alpha", position: 0, session_count: 2 }];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(
      async query =>
        ({
          sessions:
            query?.folder === "@root"
              ? [
                  { id: "manual-root-2", name: "Manual Second" },
                  { id: "manual-root-1", name: "Manual First" },
                ]
              : [{ id: "manual-folder-1", name: "Folded child" }],
          page:
            query?.folder === "@root"
              ? { limit: 100, has_more: false, total: 2, working: 0 }
              : { limit: query?.limit ?? 100, has_more: false, total: 2, working: 0 },
        }) as never
    );

    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const loadingSources = {
      sources: [],
      facets: [],
      bySourceKey: new Map(),
      isLoading: true,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false as const }),
    };
    const invalidatedSources = {
      ...loadingSources,
      isLoading: false,
      confirmedGroupInvalidation: () => ({
        invalid: true as const,
        reason: "Priority was deleted.",
      }),
    };

    const baseFolderProps = {
      folders: [],
      enabled: false,
      loading: false,
      dnd: {
        enabled: false,
        manual: false,
        reorderable: false,
        dragging: null,
        dropTarget: null,
        sessionRow: () => ({}),
        folderRow: () => ({}),
        unfolderedZone: () => ({}),
        clear: vi.fn(),
      },
      moveSession: vi.fn(),
      reorderFolders: vi.fn(),
      reorderSessions: vi.fn(),
      create: vi.fn(),
      rename: vi.fn(),
      remove: vi.fn(),
      dialog: null,
      setDialog: vi.fn(),
    } as unknown as Parameters<typeof SessionListLabelSectionsBody>[0]["folders"];

    function StatefulLabelViewHarness({
      labelSourcesOverride,
    }: {
      labelSourcesOverride: typeof loadingSources | typeof invalidatedSources;
    }) {
      const listView = useSessionListView({ labelSourcesOverride });
      const sidebar = useSessionSidebarState();
      const folderFolded = sidebar.collapsedFolderIds.includes("sfold-alpha");
      return (
        <div>
          <button type="button" onClick={() => sidebar.toggleFolder("sfold-alpha")}>
            Toggle alpha fold
          </button>
          <button
            type="button"
            onClick={() =>
              listView.setLabelView?.({
                ...(listView.labelView ?? DEFAULT_SESSION_LABEL_VIEW_STATE),
                groupBy: groupRef,
                folds: { "list:local:default:lg-prio:ll-urgent": true },
              })
            }
          >
            Enable Priority grouping
          </button>
          <output data-testid="ut006-sort">{listView.sort}</output>
          <output data-testid="ut006-folder-folded">{String(folderFolded)}</output>
          <output data-testid="ut006-label-group">
            {listView.labelView?.groupBy?.id ?? "none"}
          </output>
          <output data-testid="ut006-alpha-count-only">
            {String(listView.partitions?.get("sfold-alpha")?.countOnly ?? false)}
          </output>
          {listView.labelView?.groupBy ? (
            <SessionListLabelSectionsBody
              embedded={false}
              testIdPrefix="test"
              pinnedSection={null}
              threads={[]}
              folders={baseFolderProps}
              filtering={false}
              normalizedFilter=""
              onProjectFolderDialog={vi.fn()}
              collapsedThreads={new Set<string>()}
              subagentThreads={{ has: () => false }}
              onThreadBranchChange={vi.fn()}
              onSelectSession={vi.fn()}
              onNewSession={vi.fn()}
              sessionActions={sessionLifecycleActionsFixture()}
              view={listView}
            />
          ) : (
            <div data-testid="ut006-restored-list">
              {(listView.partitions?.get("@root")?.sessions ?? []).map(session => (
                <span key={session.id} data-testid="ut006-root-item">
                  {session.name}
                </span>
              ))}
            </div>
          )}
        </div>
      );
    }

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const Wrapper = clientWrapper(client);
    const renderHarness = (override: typeof loadingSources | typeof invalidatedSources) => (
      <WindowScopeContext value="w-ut006">
        <Wrapper>
          <StatefulLabelViewHarness labelSourcesOverride={override} />
        </Wrapper>
      </WindowScopeContext>
    );
    const { rerender } = render(renderHarness(loadingSources));

    // 1. Seed manual sort + saved folder fold ("sfold-alpha" collapsed -> countOnly read).
    await waitFor(() => expect(screen.getByTestId("ut006-sort")).toHaveTextContent("manual"));
    await user.click(screen.getByRole("button", { name: "Toggle alpha fold" }));
    expect(screen.getByTestId("ut006-folder-folded")).toHaveTextContent("true");
    await waitFor(() =>
      expect(screen.getByTestId("ut006-alpha-count-only")).toHaveTextContent("true")
    );

    // 2. Switch to label grouping while catalog is loading: preserve groupBy (do NOT prune).
    await user.click(screen.getByRole("button", { name: "Enable Priority grouping" }));
    expect(screen.getByTestId("ut006-label-group")).toHaveTextContent("lg-prio");
    expect(screen.queryByTestId("test-label-group-invalid")).not.toBeInTheDocument();

    // 3. Confirmed invalidation -> shows alert -> Restore grouping clears groupBy AND restores
    //    actual manual sort, manual root order, and collapsed folder fold.
    rerender(renderHarness(invalidatedSources));
    expect(screen.getByTestId("test-label-group-invalid")).toHaveTextContent(
      /Priority was deleted/i
    );
    await user.click(screen.getByRole("button", { name: /Restore grouping/i }));

    expect(screen.getByTestId("ut006-label-group")).toHaveTextContent("none");
    expect(screen.getByTestId("ut006-restored-list")).toBeInTheDocument();
    expect(screen.getByTestId("ut006-sort")).toHaveTextContent("manual");
    expect(screen.getByTestId("ut006-folder-folded")).toHaveTextContent("true");
    expect(screen.getByTestId("ut006-alpha-count-only")).toHaveTextContent("true");
    await waitFor(() =>
      expect(screen.getAllByTestId("ut006-root-item").map(el => el.textContent)).toEqual([
        "Manual Second",
        "Manual First",
      ])
    );
    expect(fetchSessionCatalogPage).toHaveBeenCalledWith(
      expect.objectContaining({
        workspace_id: "ws-alpha",
        folder: "sfold-alpha",
        sort: "manual",
        limit: 1,
      }),
      expect.any(AbortSignal)
    );

    // Leave shared sidebar fold store clean for later tests.
    await user.click(screen.getByRole("button", { name: "Toggle alpha fold" }));
    client.clear();
  });
});

describe("useWorkspaceWorkingSessions", () => {
  beforeEach(() => vi.clearAllMocks());

  const facets = (working: number) => ({
    terminal_approvals: 0,
    instances_needing_attention: 0,
    all: working + 1,
    needs_you: 0,
    working,
    finished: 0,
    idle: 1,
    board: { needs_you: 0, working: 0, waiting: 0, in_review: 0, done: 0 },
  });

  it("Should key working counts by workspace from one cross-workspace facets read", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue({
      facets: facets(3),
      by_profile: [],
      later: 0,
      by_workspace: [
        { workspace_id: "ws-alpha", facets: facets(2) },
        { workspace_id: "ws-beta", facets: facets(0) },
        { workspace_id: "ws-gamma", facets: facets(1) },
      ],
    });
    const { result } = renderHook(() => useWorkspaceWorkingSessions(true), { wrapper });

    await waitFor(() =>
      expect(result.current.workingSessionsByWorkspace).toEqual({ "ws-alpha": 2, "ws-gamma": 1 })
    );
    expect(fetchSessionFacets).toHaveBeenCalledTimes(1);
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining({
        all_workspaces: true,
        subagents: "exclude",
        profile: "default",
      }),
      expect.any(AbortSignal)
    );
    expect(fetchSessions).not.toHaveBeenCalled();
  });

  it("Should update tray activity across workspaces from the summary without a facets read", () => {
    const client = new QueryClient();
    client.setQueryData(profilesListOptions().queryKey, [
      defaultProfileFixture,
      marketingProfileFixture,
    ]);
    const { result, rerender } = renderHook(
      (ids: string[] | undefined) => useWorkspaceWorkingSessions(false, ids),
      { wrapper: clientWrapper(client) }
    );
    expect(result.current.trayWorking).toBe(false);
    rerender([marketingProfileFixture.id]);
    expect(result.current.trayWorking).toBe(false);
    rerender([defaultProfileFixture.id]);
    expect(result.current.trayWorking).toBe(true);
    rerender([marketingProfileFixture.id]);
    try {
      act(() => {
        setProfileView({ kind: "aggregate" });
      });
      expect(result.current.trayWorking).toBe(true);
    } finally {
      act(() => resetProfileViews());
    }
    rerender([]);
    expect(result.current.trayWorking).toBe(false);
    expect(fetchSessionFacets).not.toHaveBeenCalled();
    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
  });

  it("Should use one scoped read for the tray on an older daemon", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse([["ws-other", counts(1, 1)]]));
    const { result } = renderHook(() => useWorkspaceWorkingSessions(false, null), { wrapper });
    await waitFor(() => expect(result.current.trayWorking).toBe(true));
    expect(fetchSessionFacets).toHaveBeenCalledTimes(1);
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      { all_workspaces: true, subagents: "exclude", profile: "default" },
      expect.any(AbortSignal)
    );
  });

  it("Should not read the catalog while no switcher is open", () => {
    const { result } = renderHook(() => useWorkspaceWorkingSessions(false), { wrapper });

    expect(result.current.workingSessionsByWorkspace).toEqual({});
    expect(fetchSessionFacets).not.toHaveBeenCalled();
  });
});

describe("remote computer session-list pipeline (T-F5)", () => {
  beforeEach(() => vi.clearAllMocks());

  it("Should route remote facets through computerId with all_profiles, population filters and resolved project names", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(
      facetsResponse([
        ["ws_remote_known", counts(4, 1, 1)],
        ["ws_remote_unmapped", counts(2, 0, 0)],
      ])
    );
    const { result } = renderHook(
      () =>
        useSessionListGroups(
          groupsInput({
            computerId: "cmp_devbox",
            lens: { all_profiles: true },
            workspaces: [{ id: "ws_remote_known", name: "compozy" }],
          })
        ),
      { wrapper }
    );

    await waitFor(() => expect(result.current.groups).toHaveLength(2));
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining({
        all_workspaces: true,
        all_profiles: true,
        subagents: "exclude",
        exclude_automation: true,
      }),
      expect.any(AbortSignal),
      "cmp_devbox"
    );
    expect(result.current.groups[0]).toMatchObject({
      computerId: "cmp_devbox",
      badge: { kind: "project", name: "compozy" },
      total: 4,
    });
    // Unmapped remote workspace id must never render as raw `ws_…` (P1).
    expect(result.current.groups[1]?.badge).toEqual({
      kind: "unknown",
      name: "Unknown project",
    });
  });

  it("Should narrow remote facets by matched workspace_ids under a focused project (Q5) and skip when unmatched", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse([["ws_r1", counts(3)]]));
    const { result: matched } = renderHook(
      () =>
        useSessionListGroups(
          groupsInput({
            computerId: "cmp_devbox",
            scope: ALPHA,
            lens: { all_profiles: true },
            workspaces: [{ id: "ws_r1", name: "Alpha" }],
            matchedWorkspaceIds: ["ws_r1"],
          })
        ),
      { wrapper }
    );

    await waitFor(() => expect(matched.current.groups).toHaveLength(1));
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining({
        all_workspaces: true,
        workspace_ids: ["ws_r1"],
        all_profiles: true,
      }),
      expect.any(AbortSignal),
      "cmp_devbox"
    );

    vi.clearAllMocks();
    const { result: unmatched } = renderHook(
      () =>
        useSessionListGroups(
          groupsInput({
            computerId: "cmp_devbox",
            scope: ALPHA,
            lens: { all_profiles: true },
            workspaces: [],
            matchedWorkspaceIds: [],
          })
        ),
      { wrapper }
    );
    expect(unmatched.current.groups).toEqual([]);
    expect(fetchSessionFacets).not.toHaveBeenCalled();
  });

  // Invariant: a local Project chip names local workspaces. A remote grouped read drops it and
  // keeps its own breadth; a local grouped read applies it.
  it("Should keep a local Project filter out of a remote computer's grouped reads", async () => {
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse([["ws_r1", counts(3)]]));
    const filterParams = { workspace_ids: ["ws-alpha"], workspace_match: "is_not" as const };
    const { result: remote } = renderHook(
      () =>
        useSessionListGroups(
          groupsInput({
            computerId: "cmp_devbox",
            lens: { all_profiles: true },
            workspaces: [{ id: "ws_r1", name: "Remote" }],
            filterParams,
          })
        ),
      { wrapper }
    );

    await waitFor(() => expect(remote.current.groups).toHaveLength(1));
    const remoteParams = vi.mocked(fetchSessionFacets).mock.calls[0]?.[0];
    expect(remoteParams).toMatchObject({ all_workspaces: true });
    expect(remoteParams).not.toHaveProperty("workspace_ids");
    expect(remoteParams).not.toHaveProperty("workspace_match");

    vi.clearAllMocks();
    vi.mocked(fetchSessionFacets).mockResolvedValue(facetsResponse([["ws-beta", counts(3)]]));
    const { result: local } = renderHook(
      () => useSessionListGroups(groupsInput({ filterParams })),
      { wrapper: clientWrapper() }
    );

    await waitFor(() => expect(local.current.groups.length).toBeGreaterThan(0));
    expect(fetchSessionFacets).toHaveBeenCalledWith(
      expect.objectContaining(filterParams),
      expect.any(AbortSignal)
    );
  });
});
