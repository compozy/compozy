// Suite: Multi-computer Kanban columns, shelves, and project-scoped remote filters (Opus 4, Opus 5, Astra 9, Astra 10)
// Invariant: Project-scoped remote boards pass matched `workspace_ids` and skip reads on 0 matches;
//            Together + None merges per-computer column pages sorted by window sort, sums `facets.board`,
//            and records computer provenance keyed by qualified `sessionRowKey` only; multi-computer
//            shelves page forward via cursor `loadMore`.
// Owning layer: hooks (systems/session/hooks)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, renderHook, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createElement, type ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { UIProvider } from "@compozy/ui";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { ScopedComputerBoardFailureStrip } from "@/systems/computers";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import type { DataScope } from "@/systems/workspace";
import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import { sessionKeys } from "../../lib/query-keys";
import {
  sessionCatalogPageQueryOptions,
  SESSION_BOARD_PAGE_SIZE,
} from "../../lib/session-catalog-options";
import { sessionListShelfFilters } from "../../lib/session-list-shelf";
import { sessionRowKey } from "../../lib/session-row-ref";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import {
  boardFiltersForSource,
  summarizeMultiQuerySlots,
  useMultiComputerBoardShelf,
} from "../use-sessions-board-multi-pages";
import { computerCatalogReads } from "../../lib/all-computers-catalog";
import { buildTogetherColumnSlots } from "../../lib/session-board-multi-specs";
import { buildBoardBaseAndMultiFilters } from "../../lib/session-board-view-helpers";
import { sessionWindowFilterParams } from "../../lib/session-window-search";
import { resolveBoardLabelActiveSources } from "../../lib/session-board-label-owners";
import { buildRemoteSource } from "../../lib/computer-sessions-source-helpers";
import {
  hasPendingTogetherDiscovery,
  resolveTogetherWorkspaceMatchState,
} from "../../lib/session-together-frontier";
import { resolveTogetherBoardFailures } from "../use-sessions-board-computers";
import { useBoardLabelColumnPaneData } from "../use-sessions-board-label-column-pane";
import { useSessionsBoardStatusLane, useTogetherBoardColumns } from "../use-together-board-columns";
import { SessionsBoardLabelColumns } from "../../components/session-board/sessions-board-label-columns";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { compileLabelReadForSource } from "../../lib/session-labels-query-model";
import type {
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import type { SessionListFilters } from "../../types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client }, children);
}

function makeSession(id: string, updatedAt: string) {
  return {
    ...primarySessionFixture,
    id,
    name: id,
    created_at: updatedAt,
    updated_at: updatedAt,
  };
}

function makeSource(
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
    count: 2,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: null,
    retry: vi.fn(),
    ...overrides,
  };
}

describe("Multi-computer Kanban columns, shelves, and project-scoped filters", () => {
  beforeEach(() => vi.clearAllMocks());

  it("Should pass matched workspace_ids on remote project match and skip reads when no remote workspace matches (Opus 5 / Astra 10)", () => {
    const matchedRemote = makeSource({
      key: "cmp_devbox",
      name: "devbox",
      matchedWorkspaceIds: ["ws_remote_a", "ws_remote_b"],
    });
    const matchedSpec = boardFiltersForSource(
      matchedRemote,
      { kind: "project", workspaceId: "ws_local_1" },
      { sort: "last_activity" },
      { profile: "default" }
    );
    expect(matchedSpec.emptyRemoteMatch).toBe(false);
    expect(matchedSpec.filters.workspace_ids).toEqual(["ws_remote_a", "ws_remote_b"]);
    expect(matchedSpec.filters.all_workspaces).toBe(true);

    const unmatchedRemote = makeSource({
      key: "cmp_studio",
      name: "studio",
      matchedWorkspaceIds: [],
    });
    const unmatchedSpec = boardFiltersForSource(
      unmatchedRemote,
      { kind: "project", workspaceId: "ws_local_1" },
      { sort: "last_activity" },
      { profile: "default" }
    );
    expect(unmatchedSpec.emptyRemoteMatch).toBe(true);

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(
      () =>
        useMultiComputerBoardShelf(
          [unmatchedRemote],
          { kind: "project", workspaceId: "ws_local_1" },
          { sort: "last_activity" },
          { profile: "default" },
          "archive",
          true
        ),
      { wrapper: wrap(client) }
    );
    expect(result.current?.sessions).toEqual([]);
    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
  });

  // Invariant: the board and the map send the same filters of the window to a computer. The Project
  // filter names projects of this computer, so another one does not get it.
  it.each([
    { computer: "this computer", key: LOCAL_COMPUTER_ID, projects: ["ws_local_1"] },
    { computer: "a linked computer", key: "cmp_studio", projects: undefined },
  ])(
    "Should read $computer with the filters and the search of the window on the board and on the map",
    ({ key, projects }) => {
      const is = (...values: string[]) => ({ match: "is" as const, values });
      const filterParams = sessionWindowFilterParams(
        {
          type: is("always_on"),
          agent: { match: "is_not", values: ["claude"] },
          model: is("openai/*"),
          project: is("ws_local_1"),
          automation: false,
        },
        " fix "
      );
      const source = makeSource({ key, name: key });
      const scope: DataScope = { kind: "all" };
      const lens = { profile: "default" };
      const { multiShared } = buildBoardBaseAndMultiFilters({
        scope,
        computerScope: "all",
        aggregate: false,
        groupBy: "none",
        sort: "last_activity",
        hideChildren: true,
        showAutomation: false,
        filterParams,
      });
      const board = boardFiltersForSource(source, scope, multiShared, lens).filters;
      const [map] = computerCatalogReads({
        sources: [source],
        scope,
        lens,
        showAutomation: false,
        filterParams,
        labels: null,
      });
      const expected = {
        q: "fix",
        search_fields: "title_agent",
        kind: ["always_on"],
        agents: ["claude"],
        agents_match: "is_not",
        model: ["openai/*"],
        subagents: "include",
      };
      expect(board).toMatchObject(expected);
      expect(map?.filters).toMatchObject(expected);
      expect(board.workspace_ids).toEqual(projects);
      expect(map?.filters.workspace_ids).toEqual(projects);
      // The Type filter alone decides which kinds of sessions the board shows.
      expect(board.children).toBeUndefined();
    }
  );

  it("Should exclude cached archive rows and totals when the remote repository does not match", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const remote = makeSource({ key: "cmp_studio", name: "studio", matchedWorkspaceIds: [] });
    const row = { ...primarySessionFixture, id: "remote-archived" };
    const all: DataScope = { kind: "all" };
    const lens = { all_profiles: true } as const;
    const filters = {
      ...boardFiltersForSource(remote, all, {}, lens).filters,
      ...sessionListShelfFilters("archive"),
      limit: SESSION_BOARD_PAGE_SIZE,
      skip_total: false,
    };
    const cached = {
      sessions: [row],
      page: { total: 9, has_more: true, next_cursor: "other", limit: 50 },
    };
    client.setQueryData(
      sessionCatalogPageQueryOptions(filters, undefined, remote.key).queryKey,
      cached
    );
    vi.mocked(fetchSessionCatalogPage).mockResolvedValue(cached);
    const { result, rerender } = renderHook<
      ReturnType<typeof useMultiComputerBoardShelf>,
      { scope: DataScope }
    >(({ scope }) => useMultiComputerBoardShelf([remote], scope, {}, lens, "archive", true), {
      initialProps: { scope: all },
      wrapper: wrap(client),
    });

    await waitFor(() =>
      expect(result.current?.sessions.map(session => session.id)).toEqual([row.id])
    );
    expect(result.current?.total).toBe(9);
    rerender({ scope: { kind: "project", workspaceId: "ws-unmatched" } });
    expect(result.current?.sessions).toEqual([]);
    expect(result.current?.total).toBeUndefined();
    expect(result.current?.hasMore).toBe(false);
    expect(result.current?.failure).toBeNull();
  });

  it("Should merge Together + None columns, sum facets.board, qualify computer provenance, and page loadMore (Opus 4 / Astra 9 / Opus 11)", async () => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const col = filters?.board_column?.[0];
      if (col !== "working") {
        return { sessions: [], page: { has_more: false, next_cursor: "", limit: 50 } };
      }
      if (computerId === "cmp_devbox") {
        if (filters?.cursor === "cur_dev_2") {
          return {
            sessions: [
              {
                ...primarySessionFixture,
                id: "dev_page_2",
                name: "Devbox page 2",
                board_column: "working",
                badge: "running",
                updated_at: "2026-04-10T07:00:00.000Z",
              },
            ],
            page: { has_more: false, next_cursor: "", limit: 50 },
          };
        }
        return {
          sessions: [
            {
              ...primarySessionFixture,
              id: "shared_card",
              name: "Devbox working",
              board_column: "working",
              badge: "running",
              updated_at: "2026-04-10T09:00:00.000Z",
            },
          ],
          page: { has_more: true, next_cursor: "cur_dev_2", limit: 50 },
        };
      }
      return {
        sessions: [
          {
            ...primarySessionFixture,
            id: "shared_card",
            name: "Local working",
            board_column: "working",
            badge: "running",
            updated_at: "2026-04-10T11:00:00.000Z",
          },
        ],
        page: { has_more: false, next_cursor: "", limit: 50 },
      };
    });

    const local = makeSource({
      key: LOCAL_COMPUTER_ID,
      name: "MacBook Pro",
      facets: {
        facets: {
          all: 3,
          needs_you: 1,
          working: 1,
          idle: 1,
          board: { needs_you: 1, working: 1, waiting: 0, in_review: 0, done: 1 },
        } as never,
        by_workspace: [],
        by_profile: [],
        later: 0,
      },
    });
    const devbox = makeSource({
      key: "cmp_devbox",
      name: "devbox",
      facets: {
        facets: {
          all: 4,
          needs_you: 0,
          working: 2,
          idle: 2,
          board: { needs_you: 0, working: 2, waiting: 1, in_review: 0, done: 1 },
        } as never,
        by_workspace: [],
        by_profile: [],
        later: 0,
      },
    });

    const { result } = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [local, devbox],
          scope: { kind: "all" },
          shared: { sort: "last_activity" },
          localLens: { all_profiles: true },
          sort: "last_activity",
          enabled: true,
        }),
      { wrapper: wrap(client) }
    );

    await waitFor(() => {
      const working = result.current.columns?.find(col => col.id === "working");
      expect(working?.sessions).toHaveLength(2);
    });

    const working = result.current.columns!.find(col => col.id === "working")!;
    expect(working.count).toBe(3);
    expect(working.sessions.map(session => session.name)).toEqual([
      "Local working",
      "Devbox working",
    ]);
    expect(working.hasMore).toBe(true);

    // Qualified key only — bare `shared_card` is never stored so local cards never inherit remote labels.
    expect(
      result.current.computerBySessionId.get(
        sessionRowKey({ computerId: "cmp_devbox", sessionId: "shared_card" })
      )?.name
    ).toBe("devbox");
    expect(result.current.computerBySessionId.has("shared_card")).toBe(false);

    act(() => {
      working.loadMore();
    });
    await waitFor(() => {
      const updated = result.current.columns?.find(col => col.id === "working");
      expect(updated?.sessions).toHaveLength(3);
      expect(updated?.hasMore).toBe(false);
    });
  });
});

describe("Kanban label columns multi-page isolation, stale revision guard and ambiguous groups (UT-009)", () => {
  const mkCatalog = (
    revision: string,
    overrides?: Partial<SessionLabelSourceCatalog>
  ): SessionLabelSourceCatalog => ({
    computerId: LOCAL_COMPUTER_ID,
    computerName: "This computer",
    profileId: "default",
    profileName: "Default",
    revision,
    status: "ok",
    canManage: true,
    groups: [
      { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      { id: "lg-area", name: "Area", name_key: "area", mode: "multiple", position: 1 },
    ],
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
    archivedLabels: [],
    ...overrides,
  });

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should isolate per-column pagination buffers and ignore stale revision responses after reorder/reconnect (UT-009)", async () => {
    const user = userEvent.setup();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const c1 = mkCatalog("c1");
    const c2 = mkCatalog("c2", {
      labels: [
        { ...c1.labels[1]!, position: 0 },
        { ...c1.labels[0]!, position: 1 },
      ],
    });

    let resolveStaleC1!: (value: Awaited<ReturnType<typeof fetchSessionCatalogPage>>) => void;
    const staleC1Promise = new Promise<Awaited<ReturnType<typeof fetchSessionCatalogPage>>>(
      resolve => {
        resolveStaleC1 = resolve;
      }
    );

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const rev = filters?.label_catalog_revision ?? "c1";
      // Simulate slow/stale c1 response for High column that resolves AFTER c2 reorder.
      if (rev === "c1" && filters?.label_bucket === "ll-high") {
        return staleC1Promise;
      }
      if (filters?.label_bucket === "ll-urgent" && !filters.cursor) {
        return {
          sessions: [
            {
              ...primarySessionFixture,
              id: "u1",
              name: "Urgent page 1",
              label_root_id: "u1",
              session_labels: [c1.labels[0]!],
            },
          ],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: true, next_cursor: "cur-u2", limit: 50, total: 2, unit: "thread" },
          label_buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 1 },
            { label_id: null, total: 0 },
          ],
        };
      }
      if (filters?.label_bucket === "ll-urgent" && filters.cursor === "cur-u2") {
        return {
          sessions: [
            {
              ...primarySessionFixture,
              id: "u2",
              name: "Urgent page 2",
              label_root_id: "u2",
              session_labels: [c1.labels[0]!],
            },
          ],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 2, unit: "thread" },
          label_buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 1 },
            { label_id: null, total: 0 },
          ],
        };
      }
      if (rev === "c2" && filters?.label_bucket === "ll-high") {
        return {
          sessions: [
            {
              ...primarySessionFixture,
              id: "h-fresh",
              name: "High fresh c2",
              label_root_id: "h-fresh",
              session_labels: [c2.labels[0]!],
            },
          ],
          ancestors: [],
          label_catalog_revision: "c2",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
          label_buckets: [
            { label_id: "ll-urgent", total: 2 },
            { label_id: "ll-high", total: 1 },
            { label_id: null, total: 0 },
          ],
        };
      }
      return {
        sessions: [],
        ancestors: [],
        label_catalog_revision: rev,
        page: { has_more: false, next_cursor: "", limit: 50, total: 0, unit: "thread" },
        label_buckets: [
          { label_id: "ll-urgent", total: 2 },
          { label_id: "ll-high", total: 1 },
          { label_id: null, total: 0 },
        ],
      };
    });

    const renderBoard = (catalog: SessionLabelSourceCatalog) => {
      const facets = buildSharedLabelFacets([catalog]);
      return (
        <QueryClientProvider client={client}>
          <UIProvider reducedMotion="never" skipAnimations>
            <SessionsBoardLabelColumns
              scope={{ kind: "all" }}
              lens={{ profile: "default" }}
              computerId={LOCAL_COMPUTER_ID}
              labelView={{
                ...DEFAULT_SESSION_LABEL_VIEW_STATE,
                columnGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
              }}
              labelSources={{
                sources: [catalog],
                facets,
                bySourceKey: new Map([[sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), catalog]]),
                isLoading: false,
                hasAnySupportedSource: true,
                allUnsupported: false,
                confirmedGroupInvalidation: () => ({ invalid: false }),
              }}
              onLabelViewChange={vi.fn()}
              onToggleFold={vi.fn()}
              workspaceNameOf={() => null}
              onOpen={vi.fn()}
            />
          </UIProvider>
        </QueryClientProvider>
      );
    };

    const { rerender } = render(renderBoard(c1));

    // Urgent column loads page 1 with Load more; High is still loading its slow c1 request.
    expect(await screen.findByText("Urgent page 1")).toBeInTheDocument();
    const loadMoreBtn = await screen.findByRole("button", { name: /^Load more$/i });
    await user.click(loadMoreBtn);
    expect(await screen.findByText("Urgent page 2")).toBeInTheDocument();
    expect(screen.getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent("2");

    // Reorder/reconnect bumps catalog revision from c1 -> c2.
    rerender(renderBoard(c2));
    expect(await screen.findByText("High fresh c2")).toBeInTheDocument();

    // Now the stale c1 response arrives late: it MUST NOT overwrite the fresh c2 column buffer.
    await act(async () => {
      resolveStaleC1({
        sessions: [
          {
            ...primarySessionFixture,
            id: "h-stale",
            name: "High stale c1",
            label_root_id: "h-stale",
            session_labels: [c1.labels[1]!],
          },
        ],
        ancestors: [],
        page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
      });
    });
    expect(screen.getByText("High fresh c2")).toBeInTheDocument();
    expect(screen.queryByText("High stale c1")).not.toBeInTheDocument();
    client.clear();
  });

  it("Should split renamed or mode-divergent source groups and send only source-owned IDs (UT-009)", () => {
    const localCat = mkCatalog("c1");
    const remoteCat = mkCatalog("rc4", {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      groups: [
        // Priority renamed to Urgency on remote -> splits into a separate facet.
        { id: "og-urg", name: "Urgency", name_key: "urgency", mode: "single", position: 0 },
        // Same name "Area" but different mode ("single" vs local "multiple") -> must NOT merge!
        { id: "og-area-s", name: "Area", name_key: "area", mode: "single", position: 1 },
      ],
      labels: [
        {
          id: "ol-urg",
          name: "Urgent",
          name_key: "urgent",
          color: "#DC2626",
          group_id: "og-urg",
          position: 0,
          archived: false,
        },
        {
          id: "ol-web",
          name: "Web",
          name_key: "web",
          color: "#2563EB",
          group_id: "og-area-s",
          position: 0,
          archived: false,
        },
      ],
    });

    const facets = buildSharedLabelFacets([localCat, remoteCat]);
    // Area (multiple) and Area (single) remain distinct facets (never merged across incompatible modes).
    const areaFacets = facets.filter(f => f.group?.name_key === "area");
    expect(areaFacets).toHaveLength(2);
    expect(areaFacets.map(f => f.group?.mode).sort()).toEqual(["multiple", "single"]);

    // Priority (local) and Urgency (remote renamed) remain distinct facets.
    expect(facets.some(f => f.group?.name_key === "priority")).toBe(true);
    expect(facets.some(f => f.group?.name_key === "urgency")).toBe(true);

    // Compiling a Priority filter for remoteCat emits impossible (never leaks local ID `ll-urgent` to remote).
    const compiledRemote = compileLabelReadForSource({
      view: {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-urgent" }],
      },
      facets,
      source: remoteCat,
      mode: "board",
      useCommonSortOrder: false,
    });
    expect(compiledRemote.impossible).toBe(true);
    expect(compiledRemote.params.label ?? []).not.toContain("ll-urgent");
  });

  it("Should keep peer-scoped Status and label-column sort in peer order while Together uses common local-first order across page boundaries (#344)", async () => {
    const localCat = mkCatalog("lc3", {
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "lg-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
      ],
      labels: [
        {
          id: "ll-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#DC2626",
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
        {
          id: "ll-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "lg-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const remoteWorkCat = mkCatalog("rc-work", {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "work",
      profileName: "Work",
      groups: [
        { id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "og-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
      ],
      labels: [
        {
          id: "ol-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "og-prio",
          position: 0,
          archived: false,
        },
        {
          id: "ol-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#DC2626",
          group_id: "og-prio",
          position: 1,
          archived: false,
        },
        {
          id: "ol-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "og-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    // Second peer profile has NO Priority and NO Stage: must NOT count toward common sort order.
    const remotePersonalCat = mkCatalog("rc-personal", {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "personal",
      profileName: "Personal",
      groups: [],
      labels: [],
    });

    // Global facets put local first ([Urgent, High]); peer Work has opposing stored order [High, Urgent].
    const allFacets = buildSharedLabelFacets([localCat, remoteWorkCat, remotePersonalCat]);
    const globalLabelSources = {
      sources: [localCat, remoteWorkCat, remotePersonalCat],
      facets: allFacets,
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat],
        [sourceCatalogKey("cmp_omarchy", "work"), remoteWorkCat],
        [sourceCatalogKey("cmp_omarchy", "personal"), remotePersonalCat],
      ]),
      hasAnySupportedSource: true,
    };
    const sortGroupRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single" as const,
    };
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: sortGroupRef,
    };

    const localSource = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const remoteSource = makeSource({ key: "cmp_omarchy", name: "omarchy" });

    // 1. Peer-scoped buildTogetherColumnSlots (even with global local-first facets):
    //    Work is the ONLY peer profile defining Priority, so NO label_sort_order is sent.
    const peerSlots = buildTogetherColumnSlots({
      answered: [remoteSource],
      scope: { kind: "all" },
      shared: { sort: "last_activity" },
      localLens: { profile: "default" },
      labelView,
      labelSources: globalLabelSources,
      activeCursors: {},
      activeFailed: {},
    }).filter(slot => slot.columnId === "working");
    expect(peerSlots).toHaveLength(2);
    const peerWorkSlot = peerSlots.find(slot => slot.profileId === "work");
    const peerPersonalSlot = peerSlots.find(slot => slot.profileId === "personal");
    expect(peerWorkSlot?.filters.sort).toBe("label");
    expect(peerWorkSlot?.filters.label_sort_group).toBe("og-prio");
    expect(peerWorkSlot?.filters.label_sort_order).toBeUndefined();
    expect(peerPersonalSlot?.filters.sort).toBe("label");
    expect(peerPersonalSlot?.filters.label_sort_group).toBe("none");
    expect(peerPersonalSlot?.filters.label_sort_order).toBeUndefined();

    // 2. Peer with TWO profiles defining Priority (Work: [High, Urgent], Ops: [Urgent, High])
    //    keeps them as distinct qualified groups on that computer (`ambiguousOnComputer: true`):
    //    selecting Work's Priority sorts Work in its own stored order (never local's) while Ops
    //    and Personal send label_sort_group="none", and vice versa for Ops's Priority.
    const remoteOpsCat = mkCatalog("rc-ops", {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      profileId: "ops",
      profileName: "Ops",
      groups: [
        { id: "oo-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ool-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#DC2626",
          group_id: "oo-prio",
          position: 0,
          archived: false,
        },
        {
          id: "ool-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "oo-prio",
          position: 1,
          archived: false,
        },
      ],
    });
    const peerTwoPrioSources = {
      sources: [localCat, remoteWorkCat, remoteOpsCat, remotePersonalCat],
      facets: buildSharedLabelFacets([localCat, remoteWorkCat, remoteOpsCat, remotePersonalCat]),
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat],
        [sourceCatalogKey("cmp_omarchy", "work"), remoteWorkCat],
        [sourceCatalogKey("cmp_omarchy", "ops"), remoteOpsCat],
        [sourceCatalogKey("cmp_omarchy", "personal"), remotePersonalCat],
      ]),
      hasAnySupportedSource: true,
    };
    const peerWorkOnlyView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: {
        computerId: "cmp_omarchy",
        profileId: "work",
        id: "og-prio",
        fallbackGroupName: "Priority",
        fallbackGroupNameKey: "priority",
        fallbackGroupMode: "single",
      },
    };
    const peerTwoPrioSlots = buildTogetherColumnSlots({
      answered: [remoteSource],
      scope: { kind: "all" },
      shared: { sort: "last_activity" },
      localLens: { profile: "default" },
      labelView: peerWorkOnlyView,
      labelSources: peerTwoPrioSources,
      activeCursors: {},
      activeFailed: {},
    }).filter(slot => slot.columnId === "working");
    expect(peerTwoPrioSlots.find(s => s.profileId === "work")?.filters.label_sort_group).toBe(
      "og-prio"
    );
    expect(
      peerTwoPrioSlots.find(s => s.profileId === "work")?.filters.label_sort_order
    ).toBeUndefined();
    expect(peerTwoPrioSlots.find(s => s.profileId === "ops")?.filters.label_sort_group).toBe(
      "none"
    );
    expect(
      peerTwoPrioSlots.find(s => s.profileId === "ops")?.filters.label_sort_order
    ).toBeUndefined();
    expect(peerTwoPrioSlots.find(s => s.profileId === "personal")?.filters.label_sort_group).toBe(
      "none"
    );

    // 3. Together buildTogetherColumnSlots (Local + Peer Work + Peer Personal):
    //    Common order starts at Urgent (local first); Personal stays label_sort_group="none".
    const togetherSlots = buildTogetherColumnSlots({
      answered: [localSource, remoteSource],
      scope: { kind: "all" },
      shared: { sort: "last_activity" },
      localLens: { profile: "default" },
      labelView,
      labelSources: globalLabelSources,
      activeCursors: {},
      activeFailed: {},
    }).filter(slot => slot.columnId === "working");
    expect(togetherSlots.find(s => s.source.isLocal)?.filters.label_sort_order).toEqual([
      "ll-urgent",
      "ll-high",
    ]);
    expect(
      togetherSlots.find(s => !s.source.isLocal && s.profileId === "work")?.filters.label_sort_order
    ).toEqual(["ol-urgent", "ol-high"]);
    expect(
      togetherSlots.find(s => !s.source.isLocal && s.profileId === "personal")?.filters
        .label_sort_group
    ).toBe("none");

    // 4. Live paging with 1 open slot per page:
    //    - Peer scope starts at High ("s-peer-high"), then page 2 advances to Urgent ("s-peer-urgent") + Personal.
    //    - Together starts at Urgent ("s-local-urgent", "s-peer-urgent"), then page 2 advances to High.
    const mkLabeledRow = (
      id: string,
      createdAt: string,
      sortKey: { value_id: string | null; position: number | null },
      profileId: string
    ) => ({
      ...makeSession(id, createdAt),
      profile_id: profileId,
      profile_name: profileId,
      board_column: "working" as const,
      label_root_id: id,
      label_sort_key: {
        root_id: id,
        value_id: sortKey.value_id,
        archived: false,
        position: sortKey.position,
        created_at: createdAt,
      },
    });
    const localUrgentRow = mkLabeledRow(
      "s-local-urgent",
      "2026-12-15T12:00:00Z",
      { value_id: "ll-urgent", position: 0 },
      "default"
    );
    const localHighRow = mkLabeledRow(
      "s-local-high",
      "2026-12-15T11:00:00Z",
      { value_id: "ll-high", position: 1 },
      "default"
    );
    const peerHighRow = mkLabeledRow(
      "s-peer-high",
      "2026-12-15T12:00:00Z",
      { value_id: "ol-high", position: 0 },
      "work"
    );
    const peerUrgentRow = mkLabeledRow(
      "s-peer-urgent",
      "2026-12-15T11:00:00Z",
      { value_id: "ol-urgent", position: 1 },
      "work"
    );
    const peerPersonalRow = mkLabeledRow(
      "s-peer-personal",
      "2026-12-15T13:00:00Z",
      { value_id: null, position: null },
      "personal"
    );

    const mockFetch = vi.mocked(fetchSessionCatalogPage);
    const recordedCalls: Array<{
      computerId: string;
      profile?: string;
      sortGroup?: string;
      sortOrder?: readonly string[];
      cursor?: string;
      bucket?: string;
    }> = [];

    mockFetch.mockImplementation(async (filters, _signal, computerId) => {
      const f = filters ?? {};
      const cursor = f.cursor;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const col = f.board_column?.[0];
      const bucket = f.label_bucket;
      if (col && col !== "working") {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: f.label_catalog_revision ?? "lc3",
          page: { has_more: false, limit: 1, total: 0, unit: "row" },
        };
      }
      recordedCalls.push({
        computerId: cid,
        profile: f.profile,
        sortGroup: f.label_sort_group,
        sortOrder: f.label_sort_order,
        cursor,
        bucket,
      });
      const isThreads = f.label_view === "threads";
      const unit = isThreads ? "thread" : "row";
      const bucketsForStage =
        cid === LOCAL_COMPUTER_ID
          ? [
              { label_id: "ll-open", total: 0 },
              { label_id: null, total: 2 },
            ]
          : f.profile === "work"
            ? [
                { label_id: "ol-open", total: 0 },
                { label_id: null, total: 2 },
              ]
            : [];
      const stageMeta = f.label_group_by ? { label_buckets: bucketsForStage } : {};

      if (cid === LOCAL_COMPUTER_ID) {
        const ordered =
          f.label_sort_order?.[0] === "ll-high"
            ? [localHighRow, localUrgentRow]
            : [localUrgentRow, localHighRow];
        const pageRows = cursor === "cur-local-2" ? [ordered[1]!] : [ordered[0]!];
        return {
          sessions: pageRows,
          ancestors: [],
          label_catalog_revision: "lc3",
          ...stageMeta,
          page: {
            has_more: cursor !== "cur-local-2",
            next_cursor: cursor !== "cur-local-2" ? "cur-local-2" : undefined,
            limit: 1,
            total: 2,
            unit,
          },
        };
      }
      if (f.profile === "work") {
        // Server obeys label_sort_order if sent, otherwise uses Work's stored order [High, Urgent].
        const ordered =
          f.label_sort_order?.[0] === "ol-urgent"
            ? [peerUrgentRow, peerHighRow]
            : [peerHighRow, peerUrgentRow];
        const pageRows = cursor === "cur-work-2" ? [ordered[1]!] : [ordered[0]!];
        return {
          sessions: pageRows,
          ancestors: [],
          label_catalog_revision: "rc-work",
          ...stageMeta,
          page: {
            has_more: cursor !== "cur-work-2",
            next_cursor: cursor !== "cur-work-2" ? "cur-work-2" : undefined,
            limit: 1,
            total: 2,
            unit,
          },
        };
      }
      return {
        sessions: [peerPersonalRow],
        ancestors: [],
        label_catalog_revision: "rc-personal",
        ...stageMeta,
        page: { has_more: false, limit: 1, total: 1, unit },
      };
    });

    // 4a. Peer-scoped Status board (one open slot per page -> starts at High, next page brings Urgent + Personal).
    const peerQc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const peerHook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [remoteSource],
          scope: { kind: "all" },
          shared: { sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView,
          labelSources: globalLabelSources,
        }),
      { wrapper: wrap(peerQc) }
    );
    await waitFor(() => {
      const working = peerHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["s-peer-high"]);
      expect(working?.hasMore).toBe(true);
    });
    expect(
      recordedCalls.find(c => c.computerId === "cmp_omarchy" && c.profile === "work")
    ).toMatchObject({
      sortGroup: "og-prio",
      sortOrder: undefined,
      cursor: undefined,
    });

    act(() => {
      peerHook.result.current.columns?.find(c => c.id === "working")?.loadMore();
    });
    await waitFor(() => {
      const working = peerHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual([
        "s-peer-high",
        "s-peer-urgent",
        "s-peer-personal",
      ]);
      expect(working?.hasMore).toBe(false);
    });
    expect(
      recordedCalls.some(
        c => c.computerId === "cmp_omarchy" && c.profile === "work" && c.cursor === "cur-work-2"
      )
    ).toBe(true);
    peerHook.unmount();
    peerQc.clear();

    // 4b. Together Status board (one open slot per page -> starts at Urgent with local-first IDs, next page brings High).
    recordedCalls.length = 0;
    const togetherQc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const togetherHook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [localSource, remoteSource],
          scope: { kind: "all" },
          shared: { sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView,
          labelSources: globalLabelSources,
        }),
      { wrapper: wrap(togetherQc) }
    );
    await waitFor(() => {
      const working = togetherHook.result.current.columns?.find(c => c.id === "working");
      // Local's incomplete page-1 boundary (Urgent @ 12:00) holds back older peer Urgent (11:00)
      // until local's next page confirms no earlier Urgent card exists (ADR-002 frontier).
      expect(working?.sessions.map(s => s.id)).toEqual(["s-local-urgent"]);
      expect(working?.hasMore).toBe(true);
    });
    expect(recordedCalls.find(c => c.computerId === LOCAL_COMPUTER_ID)).toMatchObject({
      sortGroup: "lg-prio",
      sortOrder: ["ll-urgent", "ll-high"],
    });
    expect(
      recordedCalls.find(c => c.computerId === "cmp_omarchy" && c.profile === "work")
    ).toMatchObject({
      sortGroup: "og-prio",
      sortOrder: ["ol-urgent", "ol-high"],
    });

    act(() => {
      togetherHook.result.current.columns?.find(c => c.id === "working")?.loadMore();
    });
    await waitFor(() => {
      const working = togetherHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["s-local-urgent", "s-peer-urgent"]);
      expect(working?.hasMore).toBe(true);
    });
    expect(
      recordedCalls.some(c => c.computerId === LOCAL_COMPUTER_ID && c.cursor === "cur-local-2")
    ).toBe(true);
    act(() => {
      togetherHook.result.current.columns?.find(c => c.id === "working")?.loadMore();
    });
    await waitFor(() => {
      const working = togetherHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual([
        "s-local-urgent",
        "s-peer-urgent",
        "s-peer-high",
        "s-local-high",
        "s-peer-personal",
      ]);
      expect(working?.hasMore).toBe(false);
    });
    expect(
      recordedCalls.some(
        c => c.computerId === "cmp_omarchy" && c.profile === "work" && c.cursor === "cur-work-2"
      )
    ).toBe(true);
    togetherHook.unmount();
    togetherQc.clear();

    // 4c. Label columns grouped by another group (No Stage) + Sort by Priority:
    //     Both peer profiles (Work with Priority, Personal without Stage/Priority) participate in the pane.
    //     Peer-scoped pane keeps peer order (High first, no local permutation), while Together starts at Urgent.
    recordedCalls.length = 0;
    const stageColumnRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-stage",
      fallbackGroupName: "Stage",
      fallbackGroupNameKey: "stage",
      fallbackGroupMode: "single" as const,
    };
    const stageLabelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      columnGroup: stageColumnRef,
      sortGroup: sortGroupRef,
    };
    const noStageColumn = {
      kind: "label" as const,
      groupRef: stageColumnRef,
      key: "none",
      bucketId: null,
      label: "No Stage",
      nameKey: "none",
      color: null,
      archived: false,
      count: 3,
      sourceLabelId: new Map<string, string | null>(),
    };
    const paneQc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const paneHook = renderHook(
      ({ activeSources }: { activeSources: SessionLabelSourceCatalog[] }) =>
        useBoardLabelColumnPaneData({
          column: noStageColumn,
          collapsed: false,
          scope: { kind: "all" },
          sourceCatalog: activeSources[0],
          activeSources,
          labelView: stageLabelView,
          labelSources: {
            ...globalLabelSources,
            isLoading: false,
            allUnsupported: false,
            retrySource: () => undefined,
            confirmedGroupInvalidation: () => ({ invalid: false }),
          },
          baseFilters: {},
          boardSort: "last_activity",
          together: activeSources.length > 2,
        }),
      {
        initialProps: { activeSources: [remoteWorkCat, remotePersonalCat] },
        wrapper: wrap(paneQc),
      }
    );

    await waitFor(() => {
      expect(paneHook.result.current.roots.map(s => s.id)).toEqual(["s-peer-high"]);
      expect(paneHook.result.current.nextTarget).not.toBeNull();
    });
    expect(
      recordedCalls.find(c => c.computerId === "cmp_omarchy" && c.profile === "work")
    ).toMatchObject({
      bucket: "none",
      sortGroup: "og-prio",
      sortOrder: undefined,
    });
    act(() => {
      paneHook.result.current.fetchNextPage();
    });
    await waitFor(() => {
      expect(paneHook.result.current.roots.map(s => s.id)).toEqual([
        "s-peer-high",
        "s-peer-urgent",
        "s-peer-personal",
      ]);
      expect(paneHook.result.current.nextTarget).toBeNull();
    });

    recordedCalls.length = 0;
    paneHook.rerender({ activeSources: [localCat, remoteWorkCat, remotePersonalCat] });
    await waitFor(() => {
      expect(paneHook.result.current.roots.map(s => s.id)).toEqual(["s-local-urgent"]);
      expect(paneHook.result.current.nextTarget?.cursor).toBe("cur-local-2");
    });
    expect(
      recordedCalls.find(c => c.computerId === "cmp_omarchy" && c.profile === "work")
    ).toMatchObject({
      bucket: "none",
      sortGroup: "og-prio",
      sortOrder: ["ol-urgent", "ol-high"],
    });
    act(() => {
      paneHook.result.current.fetchNextPage();
    });
    await waitFor(() => {
      expect(paneHook.result.current.roots.map(s => s.id)).toEqual([
        "s-local-urgent",
        "s-peer-urgent",
      ]);
      expect(paneHook.result.current.nextTarget?.cursor).toBe("cur-work-2");
    });
    act(() => {
      paneHook.result.current.fetchNextPage();
    });
    await waitFor(() => {
      expect(paneHook.result.current.roots.map(s => s.id)).toEqual([
        "s-local-urgent",
        "s-peer-urgent",
        "s-peer-high",
        "s-local-high",
        "s-peer-personal",
      ]);
      expect(paneHook.result.current.nextTarget).toBeNull();
    });
    paneHook.unmount();
    paneQc.clear();
  });

  it("Should rank Kanban label merge with the full participating catalog order even when the first source has an empty bucket (#430 R10)", async () => {
    const catA = mkCatalog("ra-1", {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      groups: [
        { id: "ag-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "ag-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
      ],
      labels: [
        {
          id: "a-low",
          name: "Low",
          name_key: "low",
          color: "#64748B",
          group_id: "ag-prio",
          position: 0,
          archived: false,
        },
        {
          id: "a-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "ag-prio",
          position: 1,
          archived: false,
        },
        {
          id: "a-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "ag-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const catB = mkCatalog("rb-1", {
      computerId: "cmp_peer_b",
      computerName: "Peer B",
      profileId: "default",
      profileName: "Default",
      groups: [
        { id: "bg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "bg-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
      ],
      labels: [
        {
          id: "b-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "bg-prio",
          position: 0,
          archived: false,
        },
        {
          id: "b-low",
          name: "Low",
          name_key: "low",
          color: "#64748B",
          group_id: "bg-prio",
          position: 1,
          archived: false,
        },
        {
          id: "b-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "bg-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const catC = mkCatalog("rc-1", {
      computerId: "cmp_peer_c",
      computerName: "Peer C",
      profileId: "default",
      profileName: "Default",
      groups: [
        { id: "cg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "cg-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
      ],
      labels: [
        {
          id: "c-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "cg-prio",
          position: 0,
          archived: false,
        },
        {
          id: "c-low",
          name: "Low",
          name_key: "low",
          color: "#64748B",
          group_id: "cg-prio",
          position: 1,
          archived: false,
        },
        {
          id: "c-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "cg-stage",
          position: 0,
          archived: false,
        },
      ],
    });

    const threeSources = [catA, catB, catC];
    const facets = buildSharedLabelFacets(threeSources);
    const labelSources = {
      sources: threeSources,
      facets,
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), catA],
        [sourceCatalogKey("cmp_peer_b", "default"), catB],
        [sourceCatalogKey("cmp_peer_c", "default"), catC],
      ]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      retrySource: () => undefined,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const prioRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "ag-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single" as const,
    };
    const stageRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "ag-stage",
      fallbackGroupName: "Stage",
      fallbackGroupNameKey: "stage",
      fallbackGroupMode: "single" as const,
    };

    const mkRow = (id: string, createdAt: string, valueId: string, position: number) => ({
      ...makeSession(id, createdAt),
      profile_id: "default",
      profile_name: "default",
      board_column: "working" as const,
      label_root_id: id,
      label_sort_key: {
        root_id: id,
        value_id: valueId,
        archived: false,
        position,
        created_at: createdAt,
      },
    });
    const bLow1 = mkRow("b-low-1", "2026-12-15T12:00:00Z", "b-low", 1);
    const bHigh2 = mkRow("b-high-2", "2026-12-15T11:00:00Z", "b-high", 0);
    const cLow1 = mkRow("c-low-1", "2026-12-15T13:00:00Z", "c-low", 1);
    const cHigh1 = mkRow("c-high-1", "2026-12-15T14:00:00Z", "c-high", 0);

    const sentOrders: Array<{ computerId: string; order?: readonly string[]; cursor?: string }> =
      [];
    let gatePeerBPage2 = true;
    let releasePeerBPage2: (() => void) | null = null;
    const mockFetch = vi.mocked(fetchSessionCatalogPage);
    mockFetch.mockImplementation(async (filters, _signal, computerId) => {
      const f = filters ?? {};
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const col = f.board_column?.[0];
      const unit = f.label_view === "threads" ? "thread" : "row";
      if (col && col !== "working") {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: f.label_catalog_revision ?? "ra-1",
          page: { has_more: false, limit: 1, total: 0, unit },
        };
      }
      sentOrders.push({ computerId: cid, order: f.label_sort_order, cursor: f.cursor });
      if (cid === LOCAL_COMPUTER_ID) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: "ra-1",
          ...(f.label_group_by
            ? {
                label_buckets: [
                  { label_id: "a-open", total: 0 },
                  { label_id: null, total: 0 },
                ],
              }
            : {}),
          page: { has_more: false, limit: 1, total: 0, unit },
        };
      }
      if (cid === "cmp_peer_b") {
        if (f.cursor === "cur-b-2" && gatePeerBPage2) {
          await new Promise<void>(resolve => {
            releasePeerBPage2 = resolve;
          });
        }
        // Daemon obeys A-first label_sort_order [b-low, b-high] across 2 pages.
        const ordered = f.label_sort_order?.[0] === "b-low" ? [bLow1, bHigh2] : [bHigh2, bLow1];
        const rows = f.cursor === "cur-b-2" ? [ordered[1]!] : [ordered[0]!];
        return {
          sessions: rows,
          ancestors: [],
          label_catalog_revision: "rb-1",
          ...(f.label_group_by
            ? {
                label_buckets: [
                  { label_id: "b-open", total: 2 },
                  { label_id: null, total: 0 },
                ],
              }
            : {}),
          page: {
            has_more: f.cursor !== "cur-b-2",
            next_cursor: f.cursor !== "cur-b-2" ? "cur-b-2" : undefined,
            limit: 1,
            total: 2,
            unit,
          },
        };
      }
      // Peer C obeys A-first label_sort_order [c-low, c-high].
      const ordered = f.label_sort_order?.[0] === "c-low" ? [cLow1, cHigh1] : [cHigh1, cLow1];
      return {
        sessions: ordered,
        ancestors: [],
        label_catalog_revision: "rc-1",
        ...(f.label_group_by
          ? {
              label_buckets: [
                { label_id: "c-open", total: 2 },
                { label_id: null, total: 0 },
              ],
            }
          : {}),
        page: { has_more: false, limit: 2, total: 2, unit },
      };
    });

    // 1. Label column pane: source A has a confirmed-zero Open bucket (omitted from merge entries),
    //    so only B and C carry data, yet merge MUST keep A-first [Low, High] order across page 1 -> page 2.
    const openColumn = {
      kind: "label" as const,
      groupRef: stageRef,
      key: `${LOCAL_COMPUTER_ID}:default:a-open`,
      bucketId: "a-open",
      label: "Open",
      nameKey: "open",
      color: "#2563EB",
      archived: false,
      count: 4,
      sourceLabelId: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), "a-open"],
        [sourceCatalogKey("cmp_peer_b", "default"), "b-open"],
        [sourceCatalogKey("cmp_peer_c", "default"), "c-open"],
      ]),
    };
    const headStatusBySource = new Map([
      [
        sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [
            { label_id: "a-open", total: 0 },
            { label_id: null, total: 0 },
          ],
        },
      ],
      [
        sourceCatalogKey("cmp_peer_b", "default"),
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [
            { label_id: "b-open", total: 2 },
            { label_id: null, total: 0 },
          ],
        },
      ],
      [
        sourceCatalogKey("cmp_peer_c", "default"),
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [
            { label_id: "c-open", total: 2 },
            { label_id: null, total: 0 },
          ],
        },
      ],
    ]);

    const paneQc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const paneHook = renderHook(
      () =>
        useBoardLabelColumnPaneData({
          column: openColumn,
          collapsed: false,
          scope: { kind: "all" },
          sourceCatalog: catA,
          activeSources: threeSources,
          labelView: {
            ...DEFAULT_SESSION_LABEL_VIEW_STATE,
            columnGroup: stageRef,
            sortGroup: prioRef,
          },
          labelSources,
          baseFilters: {},
          headStatusBySource,
          boardSort: "last_activity",
          together: true,
        }),
      { wrapper: wrap(paneQc) }
    );

    let page1Ids: string[] = [];
    await waitFor(() => {
      page1Ids = paneHook.result.current.roots.map(s => s.id);
      expect(page1Ids).toEqual(["c-low-1", "b-low-1"]);
      expect(paneHook.result.current.nextTarget).toMatchObject({
        computerId: "cmp_peer_b",
        cursor: "cur-b-2",
      });
    });
    expect(sentOrders.some(c => c.computerId === LOCAL_COMPUTER_ID)).toBe(false);
    expect(sentOrders.find(c => c.computerId === "cmp_peer_b")?.order).toEqual(["b-low", "b-high"]);
    expect(sentOrders.find(c => c.computerId === "cmp_peer_c")?.order).toEqual(["c-low", "c-high"]);

    act(() => {
      paneHook.result.current.fetchNextPage();
    });
    await waitFor(() => {
      expect(releasePeerBPage2).not.toBeNull();
      expect(paneHook.result.current.isFetchingNextPage).toBe(true);
    });
    // During in-flight page 2, peer B's page 1 boundary stays intact: c-high-1 remains hidden
    // and duplicate fetchNextPage calls send zero extra requests.
    expect(paneHook.result.current.roots.map(s => s.id)).toEqual(["c-low-1", "b-low-1"]);
    expect(paneHook.result.current.nextTarget).toMatchObject({
      computerId: "cmp_peer_b",
      cursor: "cur-b-2",
    });
    act(() => {
      paneHook.result.current.fetchNextPage();
    });
    expect(
      sentOrders.filter(c => c.computerId === "cmp_peer_b" && c.cursor === "cur-b-2")
    ).toHaveLength(1);

    await act(async () => {
      releasePeerBPage2?.();
      releasePeerBPage2 = null;
    });
    await waitFor(() => {
      const page2Ids = paneHook.result.current.roots.map(s => s.id);
      expect(page2Ids).toEqual(["c-low-1", "b-low-1", "c-high-1", "b-high-2"]);
      // Previously visible rows stay at the exact same prefix: no later row sorted above them.
      expect(page2Ids.slice(0, page1Ids.length)).toEqual(page1Ids);
      expect(paneHook.result.current.isFetchingNextPage).toBe(false);
      expect(paneHook.result.current.nextTarget).toBeNull();
    });
    gatePeerBPage2 = false;
    paneHook.unmount();
    paneQc.clear();

    // 2. Status Together columns: A returns 0 rows while B (2 pages) and C (1 page) return rows;
    //    merge MUST keep A-first [Low, High] order matching the sent label_sort_order.
    sentOrders.length = 0;
    const statusQc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const srcA = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const srcB = makeSource({ key: "cmp_peer_b", name: "Peer B" });
    const srcC = makeSource({ key: "cmp_peer_c", name: "Peer C" });
    const statusHook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [srcA, srcB, srcC],
          scope: { kind: "all" },
          shared: { sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, sortGroup: prioRef },
          labelSources,
        }),
      { wrapper: wrap(statusQc) }
    );

    let statusPage1Ids: string[] = [];
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      statusPage1Ids = working?.sessions.map(s => s.id) ?? [];
      expect(statusPage1Ids).toEqual(["c-low-1", "b-low-1"]);
      expect(working?.hasMore).toBe(true);
    });
    expect(sentOrders.find(c => c.computerId === "cmp_peer_b")?.order).toEqual(["b-low", "b-high"]);
    expect(sentOrders.find(c => c.computerId === "cmp_peer_c")?.order).toEqual(["c-low", "c-high"]);

    act(() => {
      statusHook.result.current.columns?.find(c => c.id === "working")?.loadMore();
    });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      const statusPage2Ids = working?.sessions.map(s => s.id) ?? [];
      expect(statusPage2Ids).toEqual(["c-low-1", "b-low-1", "c-high-1", "b-high-2"]);
      expect(statusPage2Ids.slice(0, statusPage1Ids.length)).toEqual(statusPage1Ids);
      expect(working?.hasMore).toBe(false);
    });
    statusHook.unmount();
    statusQc.clear();
  });

  it("Should drop failed label profiles from merge/counts, rebuild from page 1 on retry, and never retry denied/excluded slots", () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const peerTransient = makeSource({ key: "cmp_peer_a", name: "peer-a" });
    const peerDenied = makeSource({ key: "cmp_peer_b", name: "peer-b" });
    const peerExcluded = makeSource({ key: "cmp_peer_c", name: "peer-c", matchedWorkspaceIds: [] });

    const mkPage = (
      id: string,
      rev: string,
      unit = "thread",
      hasMore = false,
      nextCursor = ""
    ) => ({
      sessions: [{ ...primarySessionFixture, id, label_root_id: id }],
      ancestors: [],
      label_catalog_revision: rev,
      page: { has_more: hasMore, next_cursor: nextCursor, limit: 1, total: 2, unit },
    });

    const slots = [
      // 0: local healthy
      {
        specKey: "local:default",
        source: localSrc,
        sourceIndex: 0,
        filters: { label_view: "threads" as const, label_catalog_revision: "c1" },
        emptyRemoteMatch: false,
        cursor: undefined,
      },
      // 1: peer-a page 1 healthy
      {
        specKey: "peer-a:default",
        source: peerTransient,
        sourceIndex: 1,
        filters: { label_view: "threads" as const, label_catalog_revision: "c1" },
        emptyRemoteMatch: false,
        cursor: undefined,
      },
      // 2: peer-a page 2 transient 503 with stale cached data -> preserve page 1 prefix, retry index 2 ONLY
      {
        specKey: "peer-a:default",
        source: peerTransient,
        sourceIndex: 1,
        filters: { label_view: "threads" as const, label_catalog_revision: "c1" },
        emptyRemoteMatch: false,
        cursor: "cur-a2",
      },
      // 3: peer-b page 1 succeeded earlier
      {
        specKey: "peer-b:default",
        source: peerDenied,
        sourceIndex: 2,
        filters: { label_view: "threads" as const, label_catalog_revision: "c1" },
        emptyRemoteMatch: false,
        cursor: undefined,
      },
      // 4: peer-b page 2 returned 403 -> purge peer-b page 1 rows and never retry
      {
        specKey: "peer-b:default",
        source: peerDenied,
        sourceIndex: 2,
        filters: { label_view: "threads" as const, label_catalog_revision: "c1" },
        emptyRemoteMatch: false,
        cursor: "cur-b2",
      },
      // 5: peer-c unmatched project workspace -> disabled, never retried
      {
        specKey: "peer-c:default",
        source: peerExcluded,
        sourceIndex: 3,
        filters: { label_view: "threads" as const, label_catalog_revision: "c1" },
        emptyRemoteMatch: true,
        cursor: undefined,
      },
    ];

    const refetch = vi.fn(async () => ({ isError: false }));
    const summary = summarizeMultiQuerySlots(slots, [
      {
        data: mkPage("local-1", "c1"),
        isLoading: false,
        isFetching: false,
        isError: false,
        refetch,
      },
      {
        data: mkPage("peer-a-1", "c1", "thread", true, "cur-a2"),
        isLoading: false,
        isFetching: false,
        isError: false,
        refetch,
      },
      {
        data: mkPage("stale-a-2", "c1"),
        error: Object.assign(new Error("503"), { status: 503 }),
        isLoading: false,
        isFetching: false,
        isError: true,
        refetch,
      },
      {
        data: mkPage("peer-b-1", "c1", "thread", true, "cur-b2"),
        isLoading: false,
        isFetching: false,
        isError: false,
        refetch,
      },
      {
        data: mkPage("stale-b-2", "c1"),
        error: Object.assign(new Error("Forbidden"), { status: 403 }),
        isLoading: false,
        isFetching: false,
        isError: true,
        refetch,
      },
      {
        data: undefined,
        error: new Error("should not retry"),
        isLoading: false,
        isFetching: false,
        isError: true,
        refetch,
      },
    ]);

    expect(summary.sessionsBySpec.get("local:default")?.map(s => s.id)).toEqual(["local-1"]);
    // Failed label continuation removes peer-a from live merge & counts and rebuilds from page 1 (index 1).
    expect(summary.sessionsBySpec.has("peer-a:default")).toBe(false);
    expect(summary.lastPageBySpec.has("peer-a:default")).toBe(false);
    expect(summary.firstPageTotal).toBe(2);
    expect(summary.resetSpecsOnRetry.has("peer-a:default")).toBe(true);
    // Peer-b (403) has ALL rows purged (including earlier page-1 row!) and is marked denied.
    expect(summary.sessionsBySpec.has("peer-b:default")).toBe(false);
    expect(summary.sessionsBySource.has("cmp_peer_b")).toBe(false);
    expect(summary.deniedSpecs.has("peer-b:default")).toBe(true);
    // ONLY the failed retryable profile's page-1 slot (index 1) is retried — never the failed cursor (index 2) or denied/excluded slots.
    expect(summary.retryableSlotIndices).toEqual([1]);
  });

  it("Should accept label_view=rows label-sorted pages without page.unit in Status Together and Later shelves (empty, root, and child row)", async () => {
    const localSrc = makeSource({ key: "local", isLocal: true, name: "This computer" });
    const peerSrc = makeSource({ key: "cmp_peer", isLocal: false, name: "Peer" });
    const localCat = {
      computerId: "local" as const,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      revision: "c5",
      status: "ok" as const,
      groups: [
        {
          id: "lg-prio",
          name: "Priority",
          name_key: "priority",
          mode: "single" as const,
          position: 0,
        },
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
      ],
    };
    const peerCat = {
      computerId: "cmp_peer" as const,
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      revision: "c7",
      status: "ok" as const,
      groups: [
        {
          id: "pg-prio",
          name: "Priority",
          name_key: "priority",
          mode: "single" as const,
          position: 0,
        },
      ],
      labels: [
        {
          id: "pl-high",
          group_id: "pg-prio",
          name: "High",
          name_key: "high",
          color: "#EF4444",
          position: 0,
          archived: false,
        },
      ],
    };
    const labelSources = {
      sources: [localCat, peerCat],
      facets: buildSharedLabelFacets([localCat, peerCat]),
      bySourceKey: new Map<string, SessionLabelSourceCatalog>([
        [sourceCatalogKey("local", "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), peerCat],
      ]),
      hasAnySupportedSource: true,
    };
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: "local", profileId: "default", id: "lg-prio" },
    };

    const localRoot = {
      ...makeSession("local-high", "2026-04-01T12:00:00Z"),
      label_root_id: "local-high",
      label_sort_key: {
        value_id: "ll-high",
        archived: false,
        position: 0,
        created_at: "2026-04-01T12:00:00Z",
        root_id: "local-high",
      },
    };
    const peerRoot = {
      ...makeSession("peer-root", "2026-04-01T11:00:00Z"),
      label_root_id: "peer-root",
      label_sort_key: {
        value_id: "pl-high",
        archived: false,
        position: 0,
        created_at: "2026-04-01T11:00:00Z",
        root_id: "peer-root",
      },
    };
    const peerChild = {
      ...makeSession("peer-child", "2026-04-01T11:30:00Z"),
      tree_parent_session_id: "peer-root",
      label_root_id: "peer-root",
      label_sort_key: {
        value_id: "pl-high",
        archived: false,
        position: 0,
        created_at: "2026-04-01T11:00:00Z",
        root_id: "peer-root",
      },
    };

    // Go omits page.unit on label_view=rows even with sort=label.
    const seenQueries: Array<{ cid: string; filters: SessionListFilters }> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      seenQueries.push({ cid: cid ?? "local", filters: filters ?? {} });
      const rev = filters?.label_catalog_revision ?? (cid === "cmp_peer" ? "c7" : "c5");
      if (filters?.later === "only") {
        // Later shelf: local populated root, peer empty rows page (both omit page.unit).
        return cid === "cmp_peer"
          ? {
              sessions: [],
              ancestors: [],
              label_catalog_revision: rev,
              page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
            }
          : {
              sessions: [localRoot],
              ancestors: [],
              label_catalog_revision: rev,
              page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
            };
      }
      if (filters?.board_column?.[0] === "working") {
        // Status Together working column: local root + peer individual child row with contextual root in ancestors.
        return cid === "cmp_peer"
          ? {
              sessions: [peerChild],
              ancestors: [peerRoot],
              label_catalog_revision: rev,
              page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
            }
          : {
              sessions: [localRoot],
              ancestors: [],
              label_catalog_revision: rev,
              page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
            };
      }
      // Empty status columns also omit page.unit and must NOT fail or trigger retry.
      return {
        sessions: [],
        ancestors: [],
        label_catalog_revision: rev,
        page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    );

    const { result } = renderHook(
      () => ({
        columns: useTogetherBoardColumns({
          sources: [localSrc, peerSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true, sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView,
          labelSources,
        }),
        later: useMultiComputerBoardShelf(
          [localSrc, peerSrc],
          { kind: "all" },
          { exclude_instance_main: true, sort: "last_activity" },
          { profile: "default" },
          "later",
          true,
          labelView,
          labelSources
        ),
      }),
      { wrapper }
    );

    await waitFor(() => {
      const working = result.current.columns.columns?.find(col => col.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-high", "peer-child"]);
      expect(working?.count).toBe(2);
      expect(working?.failure).toBeNull();
      const done = result.current.columns.columns?.find(col => col.id === "done");
      expect(done?.sessions).toEqual([]);
      expect(done?.count).toBe(0);
      expect(done?.failure).toBeNull();
      expect(result.current.later?.sessions.map(s => s.id)).toEqual(["local-high"]);
      expect(result.current.later?.total).toBe(1);
      expect(result.current.later?.failure).toBeNull();
    });

    expect(
      seenQueries.every(
        entry => entry.filters.label_view === "rows" && entry.filters.sort === "label"
      )
    ).toBe(true);

    // summarizeMultiQuerySlots still rejects thread queries missing page.unit while accepting rows without page.unit.
    const refetch = vi.fn(async () => ({ isError: false }));
    const threadSlotSummary = summarizeMultiQuerySlots(
      [
        {
          specKey: "local::default",
          source: localSrc,
          sourceIndex: 0,
          filters: {
            label_view: "threads",
            sort: "label",
            label_sort_group: "lg-prio",
            label_catalog_revision: "c5",
          },
          emptyRemoteMatch: false,
          cursor: undefined,
        },
      ],
      [
        {
          data: {
            sessions: [localRoot],
            ancestors: [],
            label_catalog_revision: "c5",
            page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
          },
          isLoading: false,
          isFetching: false,
          isError: false,
          refetch,
        },
      ]
    );
    expect(threadSlotSummary.anyFirstFailed).toBe(true);
    expect(threadSlotSummary.sessionsBySpec.size).toBe(0);
  });

  it("Should permanently clear cursors across A->B->A transitions, unmount failed page-2 cursors, gate deferred Retry, and recover on byte-identical page-1 data", async () => {
    const localSrc = makeSource({ key: "local", isLocal: true, name: "This computer" });
    const peerSrc = makeSource({ key: "cmp_peer", isLocal: false, name: "Peer" });
    const localCat = {
      computerId: "local" as const,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      revision: "c1",
      status: "ok" as const,
      groups: [],
      labels: [],
    };
    const peerCat = {
      computerId: "cmp_peer" as const,
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      revision: "c1",
      status: "ok" as const,
      groups: [],
      labels: [],
    };
    const labelSources = {
      sources: [localCat, peerCat],
      facets: buildSharedLabelFacets([localCat, peerCat]),
      bySourceKey: new Map<string, SessionLabelSourceCatalog>([
        [sourceCatalogKey("local", "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), peerCat],
      ]),
      hasAnySupportedSource: true,
    };
    const viewA: SessionLabelViewState = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, unlabeled: true };
    const viewB: SessionLabelViewState = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, unlabeled: false };

    let failPeerPage1 = false;
    let failPeerPage2 = true;
    let deferPeerRetry: (() => void) | null = null;
    let failDeferredRetry = false;
    let peerPage2Requests = 0;

    const peerPage1Json = JSON.stringify({
      sessions: [{ ...makeSession("peer-1", "2026-04-01T11:00:00Z"), label_root_id: "peer-1" }],
      ancestors: [],
      label_catalog_revision: "c1",
      page: { has_more: true, next_cursor: "cur-peer-2", limit: 50, total: 2 },
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const rev = filters?.label_catalog_revision ?? "c1";
      if (cid !== "cmp_peer") {
        return {
          sessions: [
            { ...makeSession("local-1", "2026-04-01T12:00:00Z"), label_root_id: "local-1" },
          ],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        };
      }
      if (filters?.cursor === "cur-peer-2") {
        peerPage2Requests += 1;
        if (failPeerPage2) {
          throw Object.assign(new Error("Temporary outage"), { status: 503 });
        }
        return {
          sessions: [{ ...makeSession("peer-2", "2026-04-01T10:00:00Z"), label_root_id: "peer-2" }],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 2 },
        };
      }
      if (deferPeerRetry) {
        await new Promise<void>(resolve => {
          deferPeerRetry = resolve;
        });
        if (failDeferredRetry) {
          throw Object.assign(new Error("Still failing"), { status: 503 });
        }
      }
      if (failPeerPage1) {
        throw Object.assign(new Error("Still unavailable"), { status: 503 });
      }
      // Return byte-identical JSON so TanStack Query structuralSharing keeps the exact same data reference.
      return JSON.parse(peerPage1Json);
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const wrapper = ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    );

    const { result, rerender } = renderHook(
      ({ labelView }: { labelView: SessionLabelViewState }) =>
        useMultiComputerBoardShelf(
          [localSrc, peerSrc],
          { kind: "all" },
          { exclude_instance_main: true, sort: "last_activity" },
          { profile: "default" },
          "archive",
          true,
          labelView,
          labelSources
        ),
      { initialProps: { labelView: viewA }, wrapper }
    );

    await waitFor(() => {
      expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1", "peer-1"]);
      expect(result.current?.total).toBe(3);
      expect(result.current?.hasMore).toBe(true);
    });

    // 1. Trigger page-2 load on peer -> 503 drops peer from rows/counts and unmounts cur-peer-2 immediately.
    act(() => result.current?.loadMore());
    await waitFor(() => {
      expect(result.current?.failure).toBe("more");
      expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1"]);
      expect(result.current?.total).toBe(1);
    });
    const requestsAfterPage2Fail = peerPage2Requests;

    // Manual setQueryData with stale page-1 payload must NEVER clear the gated failure.
    const peerHeadQuery = qc
      .getQueryCache()
      .getAll()
      .find(
        q =>
          JSON.stringify(q.queryKey).includes("cmp_peer") &&
          !JSON.stringify(q.queryKey).includes("cur-peer-2")
      );
    expect(peerHeadQuery).toBeDefined();
    act(() => {
      qc.setQueryData(peerHeadQuery!.queryKey, JSON.parse(peerPage1Json));
    });
    expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1"]);
    expect(result.current?.total).toBe(1);

    // Background invalidateQueries while peer is still failing MUST NOT replay unmounted cur-peer-2 or leak peer-1.
    failPeerPage1 = true;
    await act(async () => {
      await qc.invalidateQueries();
    });
    failPeerPage1 = false;
    expect(peerPage2Requests).toBe(requestsAfterPage2Fail);
    const failedCursorQueries = qc
      .getQueryCache()
      .getAll()
      .filter(q => JSON.stringify(q.queryKey).includes("cur-peer-2"));
    expect(failedCursorQueries.every(q => q.getObserversCount() === 0)).toBe(true);
    // Peer must stay excluded (no stale page-1 card leak) until Retry settles with a fresh valid page 1.
    expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1"]);
    expect(result.current?.total).toBe(1);

    // 2. Deferred Retry hitting a second 503 keeps peer excluded with zero stale leakage.
    let releaseFirstRetry: (() => void) | null = null;
    deferPeerRetry = () => {};
    failDeferredRetry = true;
    const origMock = vi.mocked(fetchSessionCatalogPage).getMockImplementation()!;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, signal, cid) => {
      if (cid === "cmp_peer" && !filters?.cursor && deferPeerRetry) {
        await new Promise<void>(resolve => {
          releaseFirstRetry = resolve;
        });
        if (failDeferredRetry) {
          throw Object.assign(new Error("Still failing"), { status: 503 });
        }
        return JSON.parse(peerPage1Json);
      }
      return origMock(filters, signal, cid);
    });

    act(() => result.current?.retry());
    await waitFor(() => expect(releaseFirstRetry).not.toBeNull());
    // While Retry is still pending, stale cached peer-1 MUST NOT leak back into rows or totals.
    expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1"]);
    expect(result.current?.total).toBe(1);

    act(() => releaseFirstRetry?.());
    await waitFor(() => {
      expect(result.current?.failure).toBe("refresh");
      expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1"]);
      expect(result.current?.total).toBe(1);
    });

    // 3. Second Retry resolves with byte-identical page-1 JSON -> cleanly recovers peer-1 & count!
    releaseFirstRetry = null;
    failDeferredRetry = false;
    act(() => result.current?.retry());
    await waitFor(() => expect(releaseFirstRetry).not.toBeNull());
    expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1"]);
    act(() => releaseFirstRetry?.());
    await waitFor(() => {
      expect(result.current?.failure).toBeNull();
      expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1", "peer-1"]);
      expect(result.current?.total).toBe(3);
    });

    // 4. Load page-2 cleanly, then transition A -> B -> A (same catalog revision) -> cur-peer-2 must NEVER resurrect.
    failPeerPage2 = false;
    deferPeerRetry = null;
    act(() => result.current?.loadMore());
    await waitFor(() => {
      expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1", "peer-1", "peer-2"]);
    });
    const page2CountBeforeFlip = peerPage2Requests;
    rerender({ labelView: viewB });
    rerender({ labelView: viewA });
    await waitFor(() => {
      expect(result.current?.sessions.map(s => s.id)).toEqual(["local-1", "peer-1"]);
    });
    expect(peerPage2Requests).toBe(page2CountBeforeFlip);
  });

  it("Should preserve independent per-profile cursors without crossing under No labels + Last activity in Status Together, Archive, and Later", async () => {
    const peerSrc = makeSource({ key: "cmp_peer", isLocal: false, name: "Peer" });
    const profA = {
      computerId: "cmp_peer" as const,
      computerName: "Peer",
      profileId: "alpha",
      profileName: "Alpha",
      revision: "ca1",
      status: "ok" as const,
      groups: [],
      labels: [],
    };
    const profB = {
      computerId: "cmp_peer" as const,
      computerName: "Peer",
      profileId: "beta",
      profileName: "Beta",
      revision: "cb1",
      status: "ok" as const,
      groups: [],
      labels: [],
    };
    const labelSources = {
      sources: [profA, profB],
      facets: buildSharedLabelFacets([profA, profB]),
      bySourceKey: new Map<string, SessionLabelSourceCatalog>([
        [sourceCatalogKey("cmp_peer", "alpha"), profA],
        [sourceCatalogKey("cmp_peer", "beta"), profB],
      ]),
      hasAnySupportedSource: true,
    };
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    // Case 1: Profile A has cursor cur-a2, Profile B finishes on page 1 -> cur-a2 must stay reachable and never be sent to B.
    let betaHasPage2 = false;
    const cursorRequests: Array<{ profile: string; cursor: string | undefined; shelf: string }> =
      [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const profile = filters?.profile ?? "";
      const rev = filters?.label_catalog_revision ?? (profile === "alpha" ? "ca1" : "cb1");
      const shelf =
        filters?.archive === "only"
          ? "archive"
          : filters?.later === "only"
            ? "later"
            : (filters?.board_column?.[0] ?? "other");
      cursorRequests.push({ profile, cursor: filters?.cursor, shelf });
      if (shelf !== "working" && shelf !== "archive" && shelf !== "later") {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
        };
      }
      if (profile === "alpha") {
        if (filters?.cursor === "cur-a2") {
          return {
            sessions: [
              {
                ...makeSession(`${shelf}-a2`, "2026-04-01T10:00:00Z"),
                profile_name: "alpha",
                label_root_id: `${shelf}-a2`,
              },
            ],
            ancestors: [],
            label_catalog_revision: rev,
            page: { has_more: false, next_cursor: "", limit: 50, total: 2 },
          };
        }
        return {
          sessions: [
            {
              ...makeSession(`${shelf}-a1`, "2026-04-01T12:00:00Z"),
              profile_name: "alpha",
              label_root_id: `${shelf}-a1`,
            },
          ],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: true, next_cursor: "cur-a2", limit: 50, total: 2 },
        };
      }
      if (filters?.cursor === "cur-b2") {
        return {
          sessions: [
            {
              ...makeSession(`${shelf}-b2`, "2026-04-01T09:00:00Z"),
              profile_name: "beta",
              label_root_id: `${shelf}-b2`,
            },
          ],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 2 },
        };
      }
      return {
        sessions: [
          {
            ...makeSession(`${shelf}-b1`, "2026-04-01T11:00:00Z"),
            profile_name: "beta",
            label_root_id: `${shelf}-b1`,
          },
        ],
        ancestors: [],
        label_catalog_revision: rev,
        page: {
          has_more: betaHasPage2,
          next_cursor: betaHasPage2 ? "cur-b2" : "",
          limit: 50,
          total: betaHasPage2 ? 2 : 1,
        },
      };
    });

    const qc1 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result: res1, unmount: unmount1 } = renderHook(
      () => ({
        columns: useTogetherBoardColumns({
          sources: [peerSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true, sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: unlabeledView,
          labelSources,
        }),
        archive: useMultiComputerBoardShelf(
          [peerSrc],
          { kind: "all" },
          { exclude_instance_main: true, sort: "last_activity" },
          { profile: "default" },
          "archive",
          true,
          unlabeledView,
          labelSources
        ),
        later: useMultiComputerBoardShelf(
          [peerSrc],
          { kind: "all" },
          { exclude_instance_main: true, sort: "last_activity" },
          { profile: "default" },
          "later",
          true,
          unlabeledView,
          labelSources
        ),
      }),
      { wrapper: wrap(qc1) }
    );

    await waitFor(() => {
      const working = res1.current.columns.columns?.find(c => c.id === "working");
      expect(working?.hasMore).toBe(true);
      expect(working?.sessions.map(s => s.id)).toEqual(["working-a1"]);
      expect(res1.current.archive?.hasMore).toBe(true);
      expect(res1.current.later?.hasMore).toBe(true);
    });

    act(() => {
      res1.current.columns.columns?.find(c => c.id === "working")?.loadMore();
      res1.current.archive?.loadMore();
      res1.current.later?.loadMore();
    });

    await waitFor(() => {
      const working = res1.current.columns.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["working-a1", "working-b1", "working-a2"]);
      expect(working?.hasMore).toBe(false);
      expect(res1.current.archive?.sessions.map(s => s.id)).toEqual([
        "archive-a1",
        "archive-b1",
        "archive-a2",
      ]);
      expect(res1.current.later?.sessions.map(s => s.id)).toEqual([
        "later-a1",
        "later-b1",
        "later-a2",
      ]);
    });
    expect(cursorRequests.some(req => req.profile === "beta" && req.cursor === "cur-a2")).toBe(
      false
    );
    unmount1();

    // Case 2: Both profiles have distinct cursors (cur-a2 and cur-b2) -> zero crossing across profiles.
    betaHasPage2 = true;
    cursorRequests.length = 0;
    const qc2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result: res2 } = renderHook(
      () => ({
        columns: useTogetherBoardColumns({
          sources: [peerSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true, sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: unlabeledView,
          labelSources,
        }),
        archive: useMultiComputerBoardShelf(
          [peerSrc],
          { kind: "all" },
          { exclude_instance_main: true, sort: "last_activity" },
          { profile: "default" },
          "archive",
          true,
          unlabeledView,
          labelSources
        ),
      }),
      { wrapper: wrap(qc2) }
    );

    await waitFor(() => {
      const working = res2.current.columns.columns?.find(c => c.id === "working");
      expect(working?.hasMore).toBe(true);
      expect(res2.current.archive?.hasMore).toBe(true);
    });

    // First loadMore advances alpha (limiting boundary 12:00 > beta 11:00 -> alpha is earlier frontier).
    act(() => {
      res2.current.columns.columns?.find(c => c.id === "working")?.loadMore();
      res2.current.archive?.loadMore();
    });
    await waitFor(() => {
      expect(
        res2.current.columns.columns?.find(c => c.id === "working")?.sessions.map(s => s.id)
      ).toEqual(["working-a1", "working-b1"]);
      expect(res2.current.archive?.sessions.map(s => s.id)).toEqual(["archive-a1", "archive-b1"]);
    });

    // Second loadMore advances beta (now limiting boundary 11:00 > alpha 10:00).
    act(() => {
      res2.current.columns.columns?.find(c => c.id === "working")?.loadMore();
      res2.current.archive?.loadMore();
    });
    await waitFor(() => {
      const working = res2.current.columns.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual([
        "working-a1",
        "working-b1",
        "working-a2",
        "working-b2",
      ]);
      expect(working?.hasMore).toBe(false);
      expect(res2.current.archive?.sessions.map(s => s.id)).toEqual([
        "archive-a1",
        "archive-b1",
        "archive-a2",
        "archive-b2",
      ]);
      expect(res2.current.archive?.hasMore).toBe(false);
    });

    // Verify strict cursor isolation: alpha never receives cur-b2, beta never receives cur-a2.
    expect(cursorRequests.some(req => req.profile === "alpha" && req.cursor === "cur-b2")).toBe(
      false
    );
    expect(cursorRequests.some(req => req.profile === "beta" && req.cursor === "cur-a2")).toBe(
      false
    );
  });

  it("Should count only filtered healthy online heads in Status Together (10 unfiltered vs 1 match, partial loss, true zero vs unavailable) and exclude offline/unfiltered Later totals", async () => {
    const localSrc = makeSource({
      key: "local",
      isLocal: true,
      name: "This computer",
      laterCount: 9,
      facets: {
        facets: {
          all: 10,
          working: 10,
          needs_you: 0,
          board: { needs_you: 0, working: 10, waiting: 0, in_review: 0, done: 0 },
        },
        later: 9,
      } as ComputerSessionsSource["facets"],
    });
    const peerSrc = makeSource({
      key: "cmp_peer",
      isLocal: false,
      name: "Peer",
      laterCount: 7,
      facets: {
        facets: {
          all: 5,
          working: 5,
          needs_you: 0,
          board: { needs_you: 0, working: 5, waiting: 0, in_review: 0, done: 0 },
        },
        later: 7,
      } as ComputerSessionsSource["facets"],
    });
    const localCat: SessionLabelSourceCatalog = {
      computerId: "local",
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const peerCat: SessionLabelSourceCatalog = {
      computerId: "cmp_peer",
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      revision: "c1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const labelSources = {
      sources: [localCat, peerCat],
      facets: buildSharedLabelFacets([localCat, peerCat]),
      bySourceKey: new Map<string, SessionLabelSourceCatalog>([
        [sourceCatalogKey("local", "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), peerCat],
      ]),
      hasAnySupportedSource: true,
    };
    const unlabeledView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    let peerFails = false;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const isLocal = !cid || cid === "local";
      const rev = filters?.label_catalog_revision ?? "c1";
      if (!isLocal && peerFails) {
        throw Object.assign(new Error("Peer offline"), { status: 503 });
      }
      if (filters?.board_column?.[0] === "working") {
        if (isLocal) {
          return {
            sessions: [
              { ...makeSession("local-1", "2026-04-01T12:00:00Z"), label_root_id: "local-1" },
            ],
            ancestors: [],
            label_catalog_revision: rev,
            page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
          };
        }
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
        };
      }
      if (filters?.later === "only" && isLocal) {
        return {
          sessions: [
            { ...makeSession("local-later", "2026-04-01T12:00:00Z"), label_root_id: "local-later" },
          ],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        };
      }
      return {
        sessions: [],
        ancestors: [],
        label_catalog_revision: rev,
        page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // Seed cached offline Later page on peer with total=4 so we prove scoped reads do NOT add offline cached totals.
    const offlinePeerFilters: SessionListFilters = {
      all_workspaces: true,
      profile: "default",
      exclude_instance_main: true,
      include_labels: true,
      label_catalog_revision: "c1",
      label_view: "rows",
      unlabeled: true,
      later: "only",
      archive: "exclude",
      sort: "last_activity",
      limit: SESSION_BOARD_PAGE_SIZE,
      skip_total: false,
    };
    qc.setQueryData(
      sessionCatalogPageQueryOptions(offlinePeerFilters, undefined, "cmp_peer").queryKey,
      {
        sessions: [
          {
            ...makeSession("peer-cached-later", "2026-04-01T11:00:00Z"),
            label_root_id: "peer-cached-later",
          },
        ],
        ancestors: [],
        label_catalog_revision: "c1",
        page: { has_more: false, next_cursor: "", limit: 50, total: 4 },
      }
    );

    const { result, rerender } = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) => ({
        columns: useTogetherBoardColumns({
          sources,
          scope: { kind: "all" },
          shared: { exclude_instance_main: true, sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: unlabeledView,
          labelSources,
        }),
        later: useMultiComputerBoardShelf(
          sources,
          { kind: "all" },
          { exclude_instance_main: true, sort: "last_activity" },
          { profile: "default" },
          "later",
          true,
          unlabeledView,
          labelSources
        ),
      }),
      { initialProps: { sources: [localSrc, peerSrc] }, wrapper: wrap(qc) }
    );

    // 1. Healthy: working shows filtered count 1 (NOT unfiltered facet 10+5=15), done shows true zero 0, Later shows 1 (NOT 9+7=16).
    await waitFor(() => {
      expect(result.current.columns.columns?.find(c => c.id === "working")?.count).toBe(1);
      expect(result.current.columns.columns?.find(c => c.id === "done")?.count).toBe(0);
      expect(result.current.later?.total).toBe(1);
    });

    // 2. Peer becomes offline with cached Later rows: Later keeps healthy total 1 (excludes cached total 4 and laterCount 7!).
    const offlinePeerSrc = { ...peerSrc, read: "offline" as const };
    rerender({ sources: [localSrc, offlinePeerSrc] });
    await waitFor(() => {
      expect(result.current.later?.total).toBe(1);
      expect(result.current.columns.columns?.find(c => c.id === "working")?.count).toBe(1);
    });

    // 3. All sources offline / unavailable: totals are undefined (never 0 and never cached total 4 or laterCount 7!).
    rerender({ sources: [offlinePeerSrc] });
    await waitFor(() => {
      expect(result.current.later?.total).toBeUndefined();
      expect(result.current.columns.columns?.find(c => c.id === "working")?.count).toBeUndefined();
    });

    // 4. Failing single peer also yields unavailable count (undefined), never 0.
    peerFails = true;
    const qcFail = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result: failRes } = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [peerSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true, sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: unlabeledView,
          labelSources,
        }),
      { wrapper: wrap(qcFail) }
    );
    await waitFor(() => {
      const working = failRes.current.columns?.find(c => c.id === "working");
      expect(working?.failure).toBe("initial");
      expect(working?.count).toBeUndefined();
    });
  });

  it("Should read per-lane Status columns via useSessionsBoardStatusLane with label_view=rows, bucket filtering, missing-axis inclusion, and exact totals", async () => {
    const localSrc = makeSource({ key: "local", isLocal: true, name: "This computer" });
    const peerSrc = makeSource({ key: "cmp_peer", isLocal: false, name: "Peer" });
    const localCat: SessionLabelSourceCatalog = {
      computerId: "local",
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      revision: "c2",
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
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const peerMissingAxisCat: SessionLabelSourceCatalog = {
      computerId: "cmp_peer",
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      revision: "c3",
      status: "ok",
      groups: [],
      labels: [],
    };
    const labelSources = {
      sources: [localCat, peerMissingAxisCat],
      facets: buildSharedLabelFacets([localCat, peerMissingAxisCat]),
      bySourceKey: new Map<string, SessionLabelSourceCatalog>([
        [sourceCatalogKey("local", "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), peerMissingAxisCat],
      ]),
      hasAnySupportedSource: true,
    };
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: groupRef,
    };

    const requests: Array<{ cid: string; filters: SessionListFilters }> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const isLocal = !cid || cid === "local";
      requests.push({ cid: isLocal ? "local" : cid, filters: filters ?? {} });
      const rev = filters?.label_catalog_revision ?? "c2";
      if (filters?.board_column?.[0] === "working") {
        if (isLocal && filters?.label_bucket === "ll-high") {
          return {
            sessions: [
              { ...makeSession("local-high", "2026-04-01T12:00:00Z"), label_root_id: "local-high" },
            ],
            ancestors: [],
            label_catalog_revision: rev,
            label_buckets: [
              { label_id: "ll-high", total: 1 },
              { label_id: null, total: 1 },
            ],
            page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
          };
        }
        if (isLocal && filters?.label_bucket === "none") {
          return {
            sessions: [
              { ...makeSession("local-none", "2026-04-01T11:00:00Z"), label_root_id: "local-none" },
            ],
            ancestors: [],
            label_catalog_revision: rev,
            label_buckets: [
              { label_id: "ll-high", total: 1 },
              { label_id: null, total: 1 },
            ],
            page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
          };
        }
        if (!isLocal) {
          return {
            sessions: [
              {
                ...makeSession("peer-unaxis", "2026-04-01T10:00:00Z"),
                label_root_id: "peer-unaxis",
              },
            ],
            ancestors: [],
            label_catalog_revision: rev,
            page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
          };
        }
      }
      return {
        sessions: [],
        ancestors: [],
        label_catalog_revision: rev,
        ...(filters?.label_group_by
          ? {
              label_buckets: [
                { label_id: "ll-high", total: 0 },
                { label_id: null, total: 0 },
              ],
            }
          : {}),
        page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result } = renderHook(
      () => ({
        highLane: useSessionsBoardStatusLane({
          sources: [localSrc, peerSrc],
          scope: { kind: "all" },
          baseFilters: { exclude_instance_main: true, children: "exclude" },
          localLens: { profile: "default" },
          sort: "last_activity",
          labelView,
          labelSources,
          bucket: {
            key: "local:default:ll-high",
            isMissing: false,
            labelIdBySource: new Map([[sourceCatalogKey("local", "default"), "ll-high"]]),
          },
          enabled: true,
        }),
        missingLane: useSessionsBoardStatusLane({
          sources: [localSrc, peerSrc],
          scope: { kind: "all" },
          baseFilters: { exclude_instance_main: true, children: "exclude" },
          localLens: { profile: "default" },
          sort: "last_activity",
          labelView,
          labelSources,
          bucket: {
            key: "none",
            isMissing: true,
            labelIdBySource: new Map([
              [sourceCatalogKey("local", "default"), null],
              [sourceCatalogKey("cmp_peer", "default"), null],
            ]),
          },
          enabled: true,
        }),
      }),
      { wrapper: wrap(qc) }
    );

    await waitFor(() => {
      const highWorking = result.current.highLane.columns?.find(c => c.id === "working");
      expect(highWorking?.sessions.map(s => s.id)).toEqual(["local-high"]);
      expect(highWorking?.count).toBe(1);
      const missingWorking = result.current.missingLane.columns?.find(c => c.id === "working");
      expect(missingWorking?.sessions.map(s => s.id)).toEqual(["local-none", "peer-unaxis"]);
      expect(missingWorking?.count).toBe(2);
    });

    expect(
      requests.every(req => req.filters.label_view === "rows" && req.filters.children === "exclude")
    ).toBe(true);
    // Peer lacking Priority group is NEVER queried for the High lane, only for No Priority without label_group_by.
    expect(
      requests
        .filter(req => req.cid === "cmp_peer")
        .every(req => req.filters.label_group_by === undefined)
    ).toBe(true);
  });

  it("Should keep page-2-only 403 gated across manual setQueryData, pending, and repeated failures, then recover page 1 only on same-revision network head refetch in Status Together and Shelves", async () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", isLocal: true });
    const peerSrc = makeSource({ key: "cmp_peer", name: "peer-box", isLocal: false });
    const localCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [],
      labels: [
        {
          id: "ll-bug",
          group_id: null,
          name: "Bug",
          name_key: "bug",
          color: "#EF4444",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c1",
    };
    const peerCat: SessionLabelSourceCatalog = {
      ...localCat,
      computerId: "cmp_peer",
      computerName: "peer-box",
      revision: "c7",
      archivedLabelsRevision: "c7",
      labels: [{ ...localCat.labels[0]!, id: "pl-bug" }],
    };
    const labelSources = {
      sources: [localCat, peerCat],
      facets: buildSharedLabelFacets([localCat, peerCat]),
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), peerCat],
      ]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-bug" }],
    };

    const peerPage1Json = JSON.stringify({
      sessions: [{ ...makeSession("peer-1", "2026-04-01T11:00:00Z"), label_root_id: "peer-1" }],
      ancestors: [],
      label_catalog_revision: "c7",
      page: { has_more: true, next_cursor: "cur-peer-2", limit: 50, total: 2 },
    });

    let peerHeadMode: "ok" | "deny403" | "fail503" = "ok";
    let peerPage2Mode: "deny403" | "ok" = "deny403";
    let deferPeerHead = false;
    let releasePeerHead: (() => void) | null = null;
    let peerPage2Requests = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const isRemote = cid === "cmp_peer";
      const rev = isRemote ? "c7" : "c1";
      const matchesColumn = !filters?.board_column || filters.board_column.includes("working");
      if (!matchesColumn) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
        };
      }
      if (!isRemote) {
        return {
          sessions: [
            { ...makeSession("local-1", "2026-04-01T12:00:00Z"), label_root_id: "local-1" },
          ],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        };
      }
      if (filters?.cursor === "cur-peer-2") {
        peerPage2Requests += 1;
        if (peerPage2Mode === "deny403") {
          throw Object.assign(new Error("Forbidden"), {
            status: 403,
            code: "session_label_forbidden",
          });
        }
        return {
          sessions: [{ ...makeSession("peer-2", "2026-04-01T10:00:00Z"), label_root_id: "peer-2" }],
          ancestors: [],
          label_catalog_revision: "c7",
          page: { has_more: false, next_cursor: "", limit: 50, total: 2 },
        };
      }
      if (deferPeerHead) {
        await new Promise<void>(resolve => {
          releasePeerHead = resolve;
        });
      }
      if (peerHeadMode === "deny403") {
        throw Object.assign(new Error("Still forbidden"), {
          status: 403,
          code: "session_label_forbidden",
        });
      }
      if (peerHeadMode === "fail503") {
        throw Object.assign(new Error("Temporary outage"), { status: 503 });
      }
      // Byte-identical JSON so TanStack Query structuralSharing preserves referential equality.
      return JSON.parse(peerPage1Json);
    });

    // Exercise both Status Together (useTogetherBoardColumns) and Shelf (useMultiComputerBoardShelf).
    for (const mode of ["columns", "shelf"] as const) {
      peerHeadMode = "ok";
      peerPage2Mode = "deny403";
      deferPeerHead = false;
      releasePeerHead = null;
      peerPage2Requests = 0;

      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const { result, unmount } = renderHook(
        () =>
          mode === "columns"
            ? useTogetherBoardColumns({
                sources: [localSrc, peerSrc],
                scope: { kind: "all" },
                shared: { exclude_instance_main: true },
                localLens: { profile: "default" },
                sort: "last_activity",
                enabled: true,
                labelView,
                labelSources,
              })
            : useMultiComputerBoardShelf(
                [localSrc, peerSrc],
                { kind: "all" },
                { exclude_instance_main: true, sort: "last_activity" },
                { profile: "default" },
                "later",
                true,
                labelView,
                labelSources
              ),
        { wrapper: wrap(qc) }
      );

      const currentSlice = () => {
        if (mode === "columns") {
          const out = result.current as ReturnType<typeof useTogetherBoardColumns>;
          const col = out.columns?.find(c => c.id === "working");
          return {
            sessions: col?.sessions.map(s => s.id) ?? [],
            total: col?.total,
            failure: col?.failure ?? null,
            hasMore: col?.hasMore ?? false,
            loadMore: () => col?.loadMore(),
            denied: out.deniedSpecs.has(sourceCatalogKey("cmp_peer", "default")),
          };
        }
        const shelf = result.current as ReturnType<typeof useMultiComputerBoardShelf>;
        return {
          sessions: shelf?.sessions.map(s => s.id) ?? [],
          total: shelf?.total,
          failure: shelf?.failure ?? null,
          hasMore: shelf?.hasMore ?? false,
          loadMore: () => shelf?.loadMore(),
          denied: null as boolean | null,
        };
      };

      await waitFor(() => {
        expect(currentSlice().sessions).toEqual(["local-1", "peer-1"]);
        expect(currentSlice().total).toBe(3);
        expect(currentSlice().hasMore).toBe(true);
      });

      // 1. Page 2 returns 403 -> peer excluded from rows & counts, Retry absent (failure === null), healthy sibling stays.
      act(() => currentSlice().loadMore());
      await waitFor(() => {
        if (mode === "columns") expect(currentSlice().denied).toBe(true);
        expect(currentSlice().failure).toBeNull();
        expect(currentSlice().sessions).toEqual(["local-1"]);
        expect(currentSlice().total).toBe(1);
        expect(currentSlice().hasMore).toBe(false);
      });
      const page2CallsAfterDeny = peerPage2Requests;
      const cursorQueries = qc
        .getQueryCache()
        .getAll()
        .filter(q => JSON.stringify(q.queryKey).includes("cur-peer-2"));
      expect(cursorQueries.every(q => q.getObserversCount() === 0)).toBe(true);

      // 2. Manual setQueryData with byte-identical page 1 MUST NOT clear the 403 gate.
      const peerHeadQuery = qc
        .getQueryCache()
        .getAll()
        .find(
          q =>
            JSON.stringify(q.queryKey).includes("cmp_peer") &&
            !JSON.stringify(q.queryKey).includes("cur-peer-2") &&
            (mode === "shelf" || JSON.stringify(q.queryKey).includes('"working"'))
        );
      expect(peerHeadQuery).toBeDefined();
      act(() => {
        qc.setQueryData(peerHeadQuery!.queryKey, JSON.parse(peerPage1Json));
      });
      if (mode === "columns") expect(currentSlice().denied).toBe(true);
      expect(currentSlice().sessions).toEqual(["local-1"]);
      expect(currentSlice().total).toBe(1);

      // 3. Pending network head refetch + repeated 403 / 503 failures keep peer gated with zero page-2 replays.
      deferPeerHead = true;
      peerHeadMode = "deny403";
      let invalidatePromise: Promise<void> | undefined;
      act(() => {
        invalidatePromise = qc.invalidateQueries({ queryKey: peerHeadQuery!.queryKey });
      });
      await waitFor(() => expect(releasePeerHead).not.toBeNull());
      expect(currentSlice().sessions).toEqual(["local-1"]);
      expect(currentSlice().total).toBe(1);
      await act(async () => {
        releasePeerHead?.();
        await invalidatePromise;
      });
      if (mode === "columns") expect(currentSlice().denied).toBe(true);
      expect(currentSlice().sessions).toEqual(["local-1"]);
      expect(currentSlice().total).toBe(1);
      expect(peerPage2Requests).toBe(page2CallsAfterDeny);

      deferPeerHead = false;
      peerHeadMode = "fail503";
      await act(async () => {
        await qc.invalidateQueries({ queryKey: peerHeadQuery!.queryKey });
      });
      expect(currentSlice().sessions).toEqual(["local-1"]);
      expect(currentSlice().total).toBe(1);
      expect(peerPage2Requests).toBe(page2CallsAfterDeny);

      // 4. Same-revision reauthorization + genuine network head refetch with byte-identical JSON
      // restores page 1 ONLY (no cursor replay) and re-enables continuation!
      peerHeadMode = "ok";
      peerPage2Mode = "ok";
      await act(async () => {
        await qc.invalidateQueries({ queryKey: peerHeadQuery!.queryKey });
      });
      await waitFor(() => {
        if (mode === "columns") expect(currentSlice().denied).toBe(false);
        expect(currentSlice().sessions).toEqual(["local-1", "peer-1"]);
        expect(currentSlice().total).toBe(3);
        expect(currentSlice().hasMore).toBe(true);
      });
      expect(peerPage2Requests).toBe(page2CallsAfterDeny);

      // 5. Continuation works again on demand and loads peer-2.
      act(() => currentSlice().loadMore());
      await waitFor(() => {
        expect(currentSlice().sessions).toEqual(["local-1", "peer-1", "peer-2"]);
        expect(currentSlice().hasMore).toBe(false);
      });
      expect(peerPage2Requests).toBe(page2CallsAfterDeny + 1);

      unmount();
      qc.clear();
    }
  });

  it("Should preserve Go label-page row ordering across Status columns, Status label swimlanes, and Archive/Later shelves under plain sorts (Last activity rename, Name, cursor frontier, no child grouping)", async () => {
    const localSource = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const remoteSource = makeSource({ key: "cmp_peer", name: "Studio" });
    const localCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      status: "ok",
      revision: "rev-l",
      groups: [
        {
          id: "g-prio-l",
          name: "Priority",
          name_key: "priority",
          mode: "single",
          position: 0,
        },
      ],
      labels: [
        {
          id: "l-high-l",
          group_id: "g-prio-l",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const remoteCat: SessionLabelSourceCatalog = {
      computerId: "cmp_peer",
      computerName: "Studio",
      profileId: "default",
      profileName: "Default",
      status: "ok",
      revision: "rev-r",
      groups: [
        {
          id: "g-prio-r",
          name: "Priority",
          name_key: "priority",
          mode: "single",
          position: 0,
        },
      ],
      labels: [
        {
          id: "l-high-r",
          group_id: "g-prio-r",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const facets = buildSharedLabelFacets([localCat, remoteCat]);
    const labelSources = {
      sources: [localCat, remoteCat],
      facets,
      bySourceKey: new Map<string, SessionLabelSourceCatalog>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), remoteCat],
      ]),
      hasAnySupportedSource: true,
    };

    // Real two-source response shape with exact rename case:
    // Local page 1 (limit=2): A (label_last_activity_at 12h, updated_at 12h), B (10h, renamed at 13h), hasMore=true -> cur-local-2.
    // Local page 2: A2 (09h30, updated_at 09h30), hasMore=false.
    // Remote page 1 (limit=2): R1 (11h, child of root-other — must stay ungrouped in Status), R2 (09h, renamed at 14h), hasMore=false.
    const rowA = {
      ...primarySessionFixture,
      id: "sess-a",
      name: "Alpha",
      board_column: "working" as const,
      badge: "running" as const,
      label_root_id: "sess-a",
      label_last_activity_at: "2026-12-15T12:00:00Z",
      updated_at: "2026-12-15T12:00:00Z",
      created_at: "2026-12-15T08:00:00Z",
    };
    const rowB = {
      ...primarySessionFixture,
      id: "sess-b",
      name: "Bravo (renamed)",
      board_column: "working" as const,
      badge: "running" as const,
      label_root_id: "sess-b",
      label_last_activity_at: "2026-12-15T10:00:00Z",
      updated_at: "2026-12-15T13:00:00Z",
      created_at: "2026-12-15T08:00:00Z",
    };
    const rowA2 = {
      ...primarySessionFixture,
      id: "sess-a2",
      name: "Alpha page 2",
      board_column: "working" as const,
      badge: "running" as const,
      label_root_id: "sess-a2",
      label_last_activity_at: "2026-12-15T09:30:00Z",
      updated_at: "2026-12-15T09:30:00Z",
      created_at: "2026-12-15T08:00:00Z",
    };
    const rowR1 = {
      ...primarySessionFixture,
      id: "sess-r1",
      name: "Remote child 11h",
      board_column: "working" as const,
      badge: "running" as const,
      label_root_id: "sess-r2",
      tree_parent_session_id: "sess-r2",
      label_last_activity_at: "2026-12-15T11:00:00Z",
      updated_at: "2026-12-15T11:00:00Z",
      created_at: "2026-12-15T08:00:00Z",
    };
    const rowR2 = {
      ...primarySessionFixture,
      id: "sess-r2",
      name: "Remote parent 09h (renamed)",
      board_column: "working" as const,
      badge: "running" as const,
      label_root_id: "sess-r2",
      label_last_activity_at: "2026-12-15T09:00:00Z",
      updated_at: "2026-12-15T14:00:00Z",
      created_at: "2026-12-15T08:00:00Z",
    };

    // Name-sorted shelf fixtures (distinct from updated_at order to prove Name does not fall back to Last activity!).
    const shelfLocalZulu = {
      ...primarySessionFixture,
      id: "shelf-zulu",
      name: "Zulu",
      label_root_id: "shelf-zulu",
      label_last_activity_at: "2026-12-15T15:00:00Z",
      updated_at: "2026-12-15T15:00:00Z",
      created_at: "2026-12-15T10:00:00Z",
    };
    const shelfLocalAlpha = {
      ...primarySessionFixture,
      id: "shelf-alpha",
      name: "Alpha",
      label_root_id: "shelf-alpha",
      label_last_activity_at: "2026-12-15T09:00:00Z",
      updated_at: "2026-12-15T09:00:00Z",
      created_at: "2026-12-15T09:00:00Z",
    };
    const shelfRemoteBravo = {
      ...primarySessionFixture,
      id: "shelf-bravo",
      name: "bravo",
      label_root_id: "shelf-bravo",
      label_last_activity_at: "2026-12-15T12:00:00Z",
      updated_at: "2026-12-15T12:00:00Z",
      created_at: "2026-12-15T09:00:00Z",
    };
    const shelfRemoteAlvaro = {
      ...primarySessionFixture,
      id: "shelf-alvaro",
      name: "Álvaro",
      label_root_id: "shelf-alvaro",
      label_last_activity_at: "2026-12-15T16:00:00Z",
      updated_at: "2026-12-15T16:00:00Z",
      created_at: "2026-12-15T09:00:00Z",
    };

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const rev = computerId === "cmp_peer" ? "rev-r" : "rev-l";
      if (filters?.archive === "only" || filters?.later === "only") {
        if (computerId === "cmp_peer") {
          return {
            sessions: [shelfRemoteBravo, shelfRemoteAlvaro],
            label_catalog_revision: rev,
            page: { has_more: false, limit: 50, total: 2 },
          };
        }
        if (filters.cursor === "cur-shelf-local-2") {
          return {
            sessions: [shelfLocalZulu],
            label_catalog_revision: rev,
            page: { has_more: false, limit: 50, total: 2 },
          };
        }
        return {
          sessions: [shelfLocalAlpha],
          label_catalog_revision: rev,
          page: { has_more: true, next_cursor: "cur-shelf-local-2", limit: 50, total: 2 },
        };
      }
      const labelBuckets = filters?.label_group_by
        ? {
            label_buckets: [
              { label_id: computerId === "cmp_peer" ? "l-high-r" : "l-high-l", total: 2 },
              { label_id: null, total: 0 },
            ],
          }
        : {};
      if (filters?.board_column?.[0] !== "working") {
        return {
          sessions: [],
          label_catalog_revision: rev,
          ...labelBuckets,
          page: { has_more: false, limit: 50, total: 0 },
        };
      }
      if (computerId === "cmp_peer") {
        return {
          sessions: [rowR1, rowR2],
          label_catalog_revision: rev,
          ...labelBuckets,
          page: { has_more: false, limit: 50, total: 2 },
        };
      }
      if (filters.cursor === "cur-local-2") {
        return {
          sessions: [rowA2],
          label_catalog_revision: rev,
          ...labelBuckets,
          page: { has_more: false, limit: 50, total: 3 },
        };
      }
      return {
        sessions: [rowA, rowB],
        label_catalog_revision: rev,
        ...labelBuckets,
        page: { has_more: true, next_cursor: "cur-local-2", limit: 50, total: 3 },
      };
    });

    const noLabelsView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };

    // 1. Kanban Status (No labels + Last activity): A (12h) -> R1 (11h) -> B (10h, renamed 13h),
    //    holding R2 (09h, renamed 14h) behind local's cursor frontier; page 2 reveals A2 (09h30) -> R2 (09h).
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const { result: statusCols, unmount: unmountCols } = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [localSource, remoteSource],
          scope: { kind: "all" },
          shared: { sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: noLabelsView,
          labelSources,
        }),
      { wrapper: wrap(qc) }
    );

    await waitFor(() => {
      const working = statusCols.current.columns?.find(col => col.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["sess-a", "sess-r1", "sess-b"]);
      expect(working?.hasMore).toBe(true);
    });
    act(() => statusCols.current.columns?.find(col => col.id === "working")?.loadMore());
    await waitFor(() => {
      const working = statusCols.current.columns?.find(col => col.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual([
        "sess-a",
        "sess-r1",
        "sess-b",
        "sess-a2",
        "sess-r2",
      ]);
      expect(working?.hasMore).toBe(false);
    });
    unmountCols();

    // 2. Status label swimlane (`useSessionsBoardStatusLane` + Last activity): same exact Go row order!
    const highBucket = {
      key: `${LOCAL_COMPUTER_ID}:default:l-high-l`,
      isMissing: false,
      labelIdBySource: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), "l-high-l"],
        [sourceCatalogKey("cmp_peer", "default"), "l-high-r"],
      ]),
    };
    const { result: laneCols, unmount: unmountLane } = renderHook(
      () =>
        useSessionsBoardStatusLane({
          sources: [localSource, remoteSource],
          scope: { kind: "all" },
          baseFilters: { sort: "last_activity" },
          localLens: { profile: "default" },
          sort: "last_activity",
          labelView: {
            ...DEFAULT_SESSION_LABEL_VIEW_STATE,
            groupBy: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "g-prio-l" },
          },
          labelSources,
          bucket: highBucket,
          enabled: true,
        }),
      { wrapper: wrap(qc) }
    );
    await waitFor(() => {
      const working = laneCols.current.columns?.find(col => col.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["sess-a", "sess-r1", "sess-b"]);
      expect(working?.hasMore).toBe(true);
    });
    unmountLane();

    // 3. Archive & Later shelves under Name sort: uses Go Unicode code-point Name order + cursor frontier,
    //    never falling back to Last activity!
    for (const shelf of ["archive", "later"] as const) {
      const shelfClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const { result: shelfHook, unmount: unmountShelf } = renderHook(
        () =>
          useMultiComputerBoardShelf(
            [localSource, remoteSource],
            { kind: "all" },
            { sort: "name" },
            { profile: "default" },
            shelf,
            true,
            noLabelsView,
            labelSources
          ),
        { wrapper: wrap(shelfClient) }
      );
      // Local page 1 tail is "alpha" (cur-shelf-local-2); remote "bravo" & "álvaro" sit after "alpha" so they wait!
      await waitFor(() => {
        expect(shelfHook.current?.sessions.map(s => s.id)).toEqual(["shelf-alpha"]);
        expect(shelfHook.current?.hasMore).toBe(true);
      });
      act(() => shelfHook.current?.loadMore());
      // Full merged Go Name order: "alpha" < "bravo" < "zulu" < "álvaro" (U+00E1).
      await waitFor(() => {
        expect(shelfHook.current?.sessions.map(s => s.id)).toEqual([
          "shelf-alpha",
          "shelf-bravo",
          "shelf-zulu",
          "shelf-alvaro",
        ]);
        expect(shelfHook.current?.hasMore).toBe(false);
      });
      unmountShelf();
      shelfClient.clear();
    }

    qc.clear();
  });

  it("Should keep 403 continuation denied across filter toggle A->B->A, remount, second window, and pending authorized head in Status Together, Archive/Later shelves, and Label Columns on the same QueryClient (#340)", async () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", isLocal: true });
    const peerSrc = makeSource({ key: "cmp_peer", name: "peer-box", isLocal: false });
    const localCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
        {
          id: "ll-bug",
          group_id: null,
          name: "Bug",
          name_key: "bug",
          color: "#EF4444",
          position: 1,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c1",
    };
    const peerCat: SessionLabelSourceCatalog = {
      ...localCat,
      computerId: "cmp_peer",
      computerName: "peer-box",
      revision: "c7",
      archivedLabelsRevision: "c7",
      groups: [{ ...localCat.groups[0]!, id: "pg-prio" }],
      labels: [
        { ...localCat.labels[0]!, id: "pl-high", group_id: "pg-prio" },
        { ...localCat.labels[1]!, id: "pl-bug" },
      ],
    };
    const labelSources = {
      sources: [localCat, peerCat],
      facets: buildSharedLabelFacets([localCat, peerCat]),
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), peerCat],
      ]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const viewNoLabels: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      unlabeled: true,
    };
    const viewBug: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-bug" }],
    };

    let peerHeadDeferred = false;
    let releasePeerHeads: Array<() => void> = [];
    let peerNoLabelsHeadCalls = 0;
    let peerBugColumnHeadCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const isRemote = cid === "cmp_peer";
      const rev = isRemote ? "c7" : "c1";
      const isThreads = filters?.label_view === "threads";
      const matchesColumn =
        isThreads || !filters?.board_column || filters.board_column.includes("working");
      if (!matchesColumn) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: {
            has_more: false,
            next_cursor: "",
            limit: 50,
            total: 0,
            ...(isThreads ? { unit: "thread" as const } : {}),
          },
        };
      }
      const bucketsFor = (highId: string, total: number) =>
        filters?.label_group_by
          ? {
              label_buckets: [
                { label_id: highId, total },
                { label_id: null, total: 0 },
              ],
            }
          : {};
      if (!isRemote) {
        return {
          sessions: [
            { ...makeSession("local-1", "2026-04-01T12:00:00Z"), label_root_id: "local-1" },
          ],
          ancestors: [],
          label_catalog_revision: "c1",
          ...bucketsFor("ll-high", 1),
          page: {
            has_more: false,
            next_cursor: "",
            limit: 50,
            total: 1,
            ...(isThreads ? { unit: "thread" as const } : {}),
          },
        };
      }
      if (filters?.cursor === "cur-peer-2") {
        throw Object.assign(new Error("Forbidden"), {
          status: 403,
          code: "session_label_forbidden",
        });
      }
      if (filters?.unlabeled) peerNoLabelsHeadCalls += 1;
      if (isThreads && filters?.label?.includes("pl-bug")) peerBugColumnHeadCalls += 1;
      if (peerHeadDeferred) {
        await new Promise<void>(resolve => {
          releasePeerHeads.push(resolve);
        });
      }
      const id = filters?.label?.includes("pl-bug") && !isThreads ? "peer-bug-1" : "peer-1";
      return {
        sessions: [{ ...makeSession(id, "2026-04-01T11:00:00Z"), label_root_id: id }],
        ancestors: [],
        label_catalog_revision: "c7",
        ...bucketsFor("pl-high", 2),
        page: {
          has_more: true,
          next_cursor: "cur-peer-2",
          limit: 50,
          total: 2,
          ...(isThreads ? { unit: "thread" as const } : {}),
        },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });

    // 1. Status Together + Archive/Later shelves on the same QueryClient.
    for (const mode of ["columns", "archive", "later"] as const) {
      peerHeadDeferred = false;
      releasePeerHeads = [];
      peerNoLabelsHeadCalls = 0;

      const renderSurface = (lv: SessionLabelViewState) =>
        renderHook(
          ({ activeView }: { activeView: SessionLabelViewState }) =>
            mode === "columns"
              ? useTogetherBoardColumns({
                  sources: [localSrc, peerSrc],
                  scope: { kind: "all" },
                  shared: { exclude_instance_main: true },
                  localLens: { profile: "default" },
                  sort: "last_activity",
                  enabled: true,
                  labelView: activeView,
                  labelSources,
                })
              : useMultiComputerBoardShelf(
                  [localSrc, peerSrc],
                  { kind: "all" },
                  { exclude_instance_main: true, sort: "last_activity" },
                  { profile: "default" },
                  mode,
                  true,
                  activeView,
                  labelSources
                ),
          { initialProps: { activeView: lv }, wrapper: wrap(qc) }
        );

      const readSlice = (value: ReturnType<typeof renderSurface>["result"]["current"]) => {
        if (mode === "columns") {
          const out = value as ReturnType<typeof useTogetherBoardColumns>;
          const col = out.columns?.find(c => c.id === "working");
          return {
            sessions: col?.sessions.map(s => s.id) ?? [],
            total: col?.total,
            failure: col?.failure ?? null,
            hasMore: col?.hasMore ?? false,
            loadMore: () => col?.loadMore(),
            denied: out.deniedSpecs.has(sourceCatalogKey("cmp_peer", "default")),
          };
        }
        const shelf = value as ReturnType<typeof useMultiComputerBoardShelf>;
        return {
          sessions: shelf?.sessions.map(s => s.id) ?? [],
          total: shelf?.total,
          failure: shelf?.failure ?? null,
          hasMore: shelf?.hasMore ?? false,
          loadMore: () => shelf?.loadMore(),
          denied: null as boolean | null,
        };
      };

      const win1 = renderSurface(viewNoLabels);
      await waitFor(() => {
        expect(readSlice(win1.result.current).sessions).toEqual(["local-1", "peer-1"]);
        expect(readSlice(win1.result.current).total).toBe(3);
      });

      // Trigger page-2 403 on peer.
      act(() => readSlice(win1.result.current).loadMore());
      await waitFor(() => {
        expect(readSlice(win1.result.current).sessions).toEqual(["local-1"]);
        expect(readSlice(win1.result.current).total).toBe(1);
        expect(readSlice(win1.result.current).failure).toBeNull();
        if (mode === "columns") expect(readSlice(win1.result.current).denied).toBe(true);
      });
      const peerHeadsAtDenial = peerNoLabelsHeadCalls;

      // Toggle filter A -> B -> A (`#846`: denied keeps main recovery triggers; while the recovery
      // head is pending, both windows stay blocked with zero old rows and recover on 200).
      win1.rerender({ activeView: viewBug });
      await waitFor(() => {
        expect(readSlice(win1.result.current).sessions).toEqual(["local-1", "peer-bug-1"]);
      });
      peerHeadDeferred = true;
      win1.rerender({ activeView: viewNoLabels });
      expect(readSlice(win1.result.current).sessions).toEqual(["local-1"]);
      expect(readSlice(win1.result.current).total).toBe(1);
      if (mode === "columns") expect(readSlice(win1.result.current).denied).toBe(true);

      // Unmount + remount AND open a second window on the same QueryClient while head is pending.
      win1.unmount();
      const remounted = renderSurface(viewNoLabels);
      const win2 = renderSurface(viewNoLabels);
      await waitFor(() => expect(releasePeerHeads.length).toBeGreaterThan(0));
      expect(readSlice(remounted.result.current).sessions).toEqual(["local-1"]);
      expect(readSlice(remounted.result.current).total).toBe(1);
      expect(readSlice(win2.result.current).sessions).toEqual(["local-1"]);
      expect(readSlice(win2.result.current).total).toBe(1);
      expect(peerNoLabelsHeadCalls).toBeGreaterThan(peerHeadsAtDenial);

      // Release genuine authorized 200 head -> both windows recover cleanly!
      await act(async () => {
        const pending = releasePeerHeads;
        releasePeerHeads = [];
        for (const release of pending) release();
      });
      await waitFor(() => {
        expect(readSlice(remounted.result.current).sessions).toEqual(["local-1", "peer-1"]);
        expect(readSlice(remounted.result.current).total).toBe(3);
        expect(readSlice(win2.result.current).sessions).toEqual(["local-1", "peer-1"]);
        expect(readSlice(win2.result.current).total).toBe(3);
      });

      remounted.unmount();
      win2.unmount();
    }

    // 2. Kanban Label Columns (`useBoardLabelColumnPaneData`) on the SAME QueryClient.
    peerHeadDeferred = false;
    releasePeerHeads = [];
    peerBugColumnHeadCalls = 0;

    const columnGroupRef = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };
    const colViewA: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      columnGroup: columnGroupRef,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-bug" }],
    };
    const colViewB: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      columnGroup: columnGroupRef,
    };
    const highColumn = {
      kind: "label" as const,
      groupRef: columnGroupRef,
      key: "high",
      bucketId: "ll-high",
      label: "High",
      color: "#F97316",
      archived: false,
      sourceLabelId: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), "ll-high"],
        [sourceCatalogKey("cmp_peer", "default"), "pl-high"],
      ]),
      count: undefined,
    };
    const renderColumnPane = (lv: SessionLabelViewState) =>
      renderHook(
        ({ activeView }: { activeView: SessionLabelViewState }) =>
          useBoardLabelColumnPaneData({
            column: highColumn,
            collapsed: false,
            scope: { kind: "all" },
            sourceCatalog: localCat,
            activeSources: [localCat, peerCat],
            labelView: activeView,
            labelSources,
            baseFilters: { exclude_instance_main: true },
            boardSort: "last_activity",
            together: true,
          }),
        { initialProps: { activeView: lv }, wrapper: wrap(qc) }
      );

    const colWin1 = renderColumnPane(colViewA);
    await waitFor(() => {
      expect(colWin1.result.current.roots.map(s => s.id)).toEqual(["local-1", "peer-1"]);
      expect(colWin1.result.current.totalCount).toBe(3);
      expect(colWin1.result.current.nextTarget?.cursor).toBe("cur-peer-2");
    });

    // Continuation 403 -> peer excluded, deniedSources populated, Retry disabled.
    act(() => colWin1.result.current.fetchNextPage());
    await waitFor(() => {
      expect(colWin1.result.current.roots.map(s => s.id)).toEqual(["local-1"]);
      expect(colWin1.result.current.totalCount).toBe(1);
      expect(colWin1.result.current.deniedSources.map(s => s.sk)).toEqual([
        sourceCatalogKey("cmp_peer", "default"),
      ]);
      expect(colWin1.result.current.canRetry).toBe(false);
    });
    const colCallsAtDenial = peerBugColumnHeadCalls;

    // Filter toggle A -> B -> A (`#846`: denied keeps main recovery triggers; while recovery head is
    // pending, remount + second window stay blocked with zero old rows and recover on 200).
    colWin1.rerender({ activeView: colViewB });
    await waitFor(() => {
      expect(colWin1.result.current.roots.map(s => s.id)).toEqual(["local-1", "peer-1"]);
    });
    peerHeadDeferred = true;
    colWin1.rerender({ activeView: colViewA });
    expect(colWin1.result.current.roots.map(s => s.id)).toEqual(["local-1"]);
    expect(colWin1.result.current.totalCount).toBe(1);
    expect(colWin1.result.current.deniedSources.map(s => s.sk)).toEqual([
      sourceCatalogKey("cmp_peer", "default"),
    ]);

    // Remount + second window while authorized head refetch is pending.
    colWin1.unmount();
    const colRemount = renderColumnPane(colViewA);
    const colWin2 = renderColumnPane(colViewA);
    await waitFor(() => expect(releasePeerHeads.length).toBeGreaterThan(0));
    expect(colRemount.result.current.roots.map(s => s.id)).toEqual(["local-1"]);
    expect(colWin2.result.current.roots.map(s => s.id)).toEqual(["local-1"]);
    expect(peerBugColumnHeadCalls).toBeGreaterThan(colCallsAtDenial);

    await act(async () => {
      const pending = releasePeerHeads;
      releasePeerHeads = [];
      for (const release of pending) release();
    });
    await waitFor(() => {
      expect(colRemount.result.current.roots.map(s => s.id)).toEqual(["local-1", "peer-1"]);
      expect(colRemount.result.current.totalCount).toBe(3);
      expect(colWin2.result.current.roots.map(s => s.id)).toEqual(["local-1", "peer-1"]);
      expect(colWin2.result.current.totalCount).toBe(3);
    });

    colRemount.unmount();
    colWin2.unmount();
    qc.clear();
  });

  it("Should hold back local High cards until a delayed online peer's Urgent first page settles, and release local as partial on real peer failure (#414)", async () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const peerSrc = makeSource({ key: "cmp_peer", name: "peer-box", read: "ok" });
    const localCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-urgent",
          group_id: "lg-prio",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          position: 0,
          archived: false,
        },
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 1,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c1",
    };
    const peerCat: SessionLabelSourceCatalog = {
      ...localCat,
      computerId: "cmp_peer",
      computerName: "peer-box",
      revision: "c2",
      archivedLabelsRevision: "c2",
      groups: [{ ...localCat.groups[0]!, id: "pg-prio" }],
      labels: [
        { ...localCat.labels[0]!, id: "pl-urgent", group_id: "pg-prio" },
        { ...localCat.labels[1]!, id: "pl-high", group_id: "pg-prio" },
      ],
    };
    const labelSources = {
      sources: [localCat, peerCat],
      facets: buildSharedLabelFacets([localCat, peerCat]),
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), peerCat],
      ]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const prioGroupRef = { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" };
    const statusSortView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: prioGroupRef,
    };
    const localHighSession = {
      ...makeSession("local-high", "2026-04-01T12:00:00Z"),
      label_root_id: "local-high",
      label_sort_key: {
        value_id: "ll-high",
        position: 1,
        archived: false,
        created_at: "2026-04-01T12:00:00Z",
        root_id: "local-high",
      },
    };
    const peerUrgentSession = {
      ...makeSession("peer-urgent", "2026-04-01T11:00:00Z"),
      label_root_id: "peer-urgent",
      label_sort_key: {
        value_id: "pl-urgent",
        position: 0,
        archived: false,
        created_at: "2026-04-01T11:00:00Z",
        root_id: "peer-urgent",
      },
    };

    let releasePeer: Array<(fail?: boolean) => void> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const isRemote = cid === "cmp_peer";
      const rev = isRemote ? "c2" : "c1";
      const isThreads = filters?.label_view === "threads";
      const isWorking =
        isThreads || !filters?.board_column || filters.board_column.includes("working");
      const buckets = filters?.label_group_by
        ? {
            label_buckets: [
              { label_id: isRemote ? "pl-urgent" : "ll-urgent", total: isRemote ? 1 : 0 },
              { label_id: isRemote ? "pl-high" : "ll-high", total: isRemote ? 0 : 1 },
              { label_id: null, total: 0 },
            ],
          }
        : {};
      if (!isWorking) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          ...buckets,
          page: {
            has_more: false,
            next_cursor: "",
            limit: 50,
            total: 0,
            ...(isThreads ? { unit: "thread" as const } : {}),
          },
        };
      }
      if (!isRemote) {
        return {
          sessions: [localHighSession],
          ancestors: [],
          label_catalog_revision: "c1",
          ...buckets,
          page: {
            has_more: false,
            next_cursor: "",
            limit: 50,
            total: 1,
            ...(isThreads ? { unit: "thread" as const } : {}),
          },
        };
      }
      const shouldFail = await new Promise<boolean>(resolve => {
        releasePeer.push(fail => resolve(Boolean(fail)));
      });
      if (shouldFail) {
        throw Object.assign(new Error("Peer unavailable"), { status: 503 });
      }
      return {
        sessions: [peerUrgentSession],
        ancestors: [],
        label_catalog_revision: "c2",
        ...buckets,
        page: {
          has_more: false,
          next_cursor: "",
          limit: 50,
          total: 1,
          ...(isThreads ? { unit: "thread" as const } : {}),
        },
      };
    });

    // 1. Status Together: local High settles first, peer Urgent is delayed -> no High card until Urgent arrives.
    const qc1 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const statusHook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [localSrc, peerSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: statusSortView,
          labelSources,
        }),
      { wrapper: wrap(qc1) }
    );
    await waitFor(() => expect(releasePeer.length).toBeGreaterThan(0));
    const workingWhilePending = statusHook.result.current.columns?.find(c => c.id === "working");
    expect(workingWhilePending?.sessions).toEqual([]);
    expect(workingWhilePending?.loading).toBe(true);
    expect(workingWhilePending?.total).toBeUndefined();

    await act(async () => {
      const pending = releasePeer;
      releasePeer = [];
      for (const done of pending) done(false);
    });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["peer-urgent", "local-high"]);
      expect(working?.total).toBe(2);
      expect(working?.loading).toBe(false);
    });
    statusHook.unmount();
    qc1.clear();

    // 2. Real failure on delayed peer releases local High as partial with failure indicator.
    releasePeer = [];
    const qc2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const statusFailHook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [localSrc, peerSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: statusSortView,
          labelSources,
        }),
      { wrapper: wrap(qc2) }
    );
    await waitFor(() => expect(releasePeer.length).toBeGreaterThan(0));
    expect(statusFailHook.result.current.columns?.find(c => c.id === "working")?.sessions).toEqual(
      []
    );
    await act(async () => {
      const pending = releasePeer;
      releasePeer = [];
      for (const done of pending) done(true);
    });
    await waitFor(() => {
      const working = statusFailHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-high"]);
      expect(working?.total).toBe(1);
      expect(working?.failure).toBe("refresh");
    });
    statusFailHook.unmount();
    qc2.clear();

    // 3. Label Column pane: same frontier holdback until peer settles, then exact order.
    releasePeer = [];
    const qc3 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const colView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      columnGroup: prioGroupRef,
      sortGroup: prioGroupRef,
    };
    const missingColumn = {
      kind: "label" as const,
      groupRef: prioGroupRef,
      key: "none",
      bucketId: null,
      label: "No Priority",
      color: null,
      archived: false,
      sourceLabelId: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), null],
        [sourceCatalogKey("cmp_peer", "default"), null],
      ]),
      count: undefined,
    };
    const colHook = renderHook(
      () =>
        useBoardLabelColumnPaneData({
          column: missingColumn,
          collapsed: false,
          scope: { kind: "all" },
          sourceCatalog: localCat,
          activeSources: [localCat, peerCat],
          labelView: colView,
          labelSources,
          baseFilters: { exclude_instance_main: true },
          boardSort: "last_activity",
          together: true,
        }),
      { wrapper: wrap(qc3) }
    );
    await waitFor(() => expect(releasePeer.length).toBeGreaterThan(0));
    expect(colHook.result.current.roots).toEqual([]);
    expect(colHook.result.current.isLoading).toBe(true);
    expect(colHook.result.current.totalCount).toBeUndefined();

    await act(async () => {
      const pending = releasePeer;
      releasePeer = [];
      for (const done of pending) done(false);
    });
    await waitFor(() => {
      expect(colHook.result.current.roots.map(s => s.id)).toEqual(["peer-urgent", "local-high"]);
      expect(colHook.result.current.totalCount).toBe(2);
      expect(colHook.result.current.isLoading).toBe(false);
    });
    colHook.unmount();
    qc3.clear();
  });

  it("Should drop stale continuation cursors on refresh when a membership change shifts page 1 next_cursor and rebuild without losing the boundary root (#417)", async () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const localCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c1",
    };
    const labelSources = {
      sources: [localCat],
      facets: buildSharedLabelFacets([localCat]),
      bySourceKey: new Map([[sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat]]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };
    const highView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-high" }],
    };

    const row = (id: string, createdAt: string) => ({
      ...makeSession(id, createdAt),
      created_at: createdAt,
      label_root_id: id,
    });
    const xRow = row("X", "2026-04-01T15:00:00Z");
    const r1 = row("R1", "2026-04-01T14:00:00Z");
    const r2 = row("R2", "2026-04-01T13:00:00Z");
    const r3 = row("R3", "2026-04-01T12:00:00Z");
    const r4 = row("R4", "2026-04-01T11:00:00Z");

    let xAssigned = false;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      if (!filters?.board_column?.includes("working")) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: false, next_cursor: "", limit: 2, total: 0 },
        };
      }
      // Same catalog revision "c1" before and after X gets High; both old and new cursors return 200.
      if (!xAssigned) {
        if (!filters.cursor) {
          return {
            sessions: [r1, r2],
            ancestors: [],
            label_catalog_revision: "c1",
            page: { has_more: true, next_cursor: "cur-R2", limit: 2, total: 4 },
          };
        }
        return {
          sessions: [r3, r4],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: false, next_cursor: "", limit: 2, total: 4 },
        };
      }
      if (!filters.cursor) {
        return {
          sessions: [xRow, r1],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: true, next_cursor: "cur-R1", limit: 2, total: 5 },
        };
      }
      if (filters.cursor === "cur-R2") {
        // Stale cursor returns R3, R4 (which would drop R2 if concatenated!).
        return {
          sessions: [r3, r4],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: false, next_cursor: "", limit: 2, total: 5 },
        };
      }
      if (filters.cursor === "cur-R1") {
        return {
          sessions: [r2, r3],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: true, next_cursor: "cur-R3", limit: 2, total: 5 },
        };
      }
      return {
        sessions: [r4],
        ancestors: [],
        label_catalog_revision: "c1",
        page: { has_more: false, next_cursor: "", limit: 2, total: 5 },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const hook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [localSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "created",
          enabled: true,
          labelView: highView,
          labelSources,
        }),
      { wrapper: wrap(qc) }
    );

    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["R1", "R2"]);
      expect(working?.hasMore).toBe(true);
    });

    act(() => hook.result.current.columns?.find(c => c.id === "working")?.loadMore());
    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["R1", "R2", "R3", "R4"]);
      expect(working?.total).toBe(4);
      expect(working?.hasMore).toBe(false);
    });

    // Assign High to newer root X without changing catalog revision, then refresh all loaded pages.
    xAssigned = true;
    act(() => {
      void qc.invalidateQueries({ queryKey: ["computer", LOCAL_COMPUTER_ID, "sessions", "list"] });
    });

    // Stale cur-R2 tail is dropped and automatically rebuilt from cur-R1 -> R2 is present, hasMore is true!
    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["X", "R1", "R2", "R3"]);
      expect(working?.total).toBe(5);
      expect(working?.hasMore).toBe(true);
    });

    // Advance rebuilt chain to final page -> every root appears once and count equals total 5!
    act(() => hook.result.current.columns?.find(c => c.id === "working")?.loadMore());
    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["X", "R1", "R2", "R3", "R4"]);
      expect(working?.sessions.length).toBe(working?.total);
      expect(new Set(working?.sessions.map(s => s.id)).size).toBe(5);
      expect(working?.hasMore).toBe(false);
    });

    hook.unmount();
    qc.clear();
  });

  it("Should keep a 403 labeled read blocked across sort changes, offline cache fallback, and pending reconnection until the first authorized 200 in Kanban Together (#421)", async () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const peerOnlineSrc = makeSource({ key: "cmp_peer", name: "peer-box", read: "ok" });
    const peerOfflineSrc = makeSource({ key: "cmp_peer", name: "peer-box", read: "offline" });
    const localCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
        {
          id: "ll-bug",
          group_id: null,
          name: "Bug",
          name_key: "bug",
          color: "#EF4444",
          position: 1,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c1",
    };
    const peerCatOnline: SessionLabelSourceCatalog = {
      ...localCat,
      computerId: "cmp_peer",
      computerName: "peer-box",
      revision: "c7",
      archivedLabelsRevision: "c7",
      groups: [{ ...localCat.groups[0]!, id: "pg-prio" }],
      labels: [
        { ...localCat.labels[0]!, id: "pl-high", group_id: "pg-prio" },
        { ...localCat.labels[1]!, id: "pl-bug" },
      ],
    };
    const peerCatOffline: SessionLabelSourceCatalog = { ...peerCatOnline, status: "offline" };

    const makeLookup = (peerCat: SessionLabelSourceCatalog) => ({
      sources: [localCat, peerCat],
      facets: buildSharedLabelFacets([localCat, peerCat]),
      bySourceKey: new Map([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat],
        [sourceCatalogKey("cmp_peer", "default"), peerCat],
      ]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    });

    const viewHigh: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-high" }],
    };
    const viewBug: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-bug" }],
    };

    const peerHighRow = {
      ...makeSession("peer-high-1", "2026-04-01T11:00:00Z"),
      label_root_id: "peer-high-1",
      session_labels: [peerCatOnline.labels[0]!],
    };
    const peerBugRow = {
      ...makeSession("peer-bug-1", "2026-04-01T10:30:00Z"),
      label_root_id: "peer-bug-1",
      session_labels: [peerCatOnline.labels[1]!],
    };

    let deferPeerHead = false;
    let releasePeerHeads: Array<() => void> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const isRemote = cid === "cmp_peer";
      const rev = isRemote ? "c7" : "c1";
      if (!filters?.board_column?.includes("working")) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
        };
      }
      if (!isRemote) {
        return {
          sessions: [
            { ...makeSession("local-1", "2026-04-01T12:00:00Z"), label_root_id: "local-1" },
          ],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        };
      }
      if (filters.cursor === "cur-peer-2") {
        throw Object.assign(new Error("Forbidden"), {
          status: 403,
          code: "session_label_forbidden",
        });
      }
      if (deferPeerHead) {
        await new Promise<void>(resolve => {
          releasePeerHeads.push(resolve);
        });
      }
      const isBug = Boolean(filters.label?.includes("pl-bug"));
      return {
        sessions: [isBug ? peerBugRow : peerHighRow],
        ancestors: [],
        label_catalog_revision: "c7",
        page: {
          has_more: !isBug,
          next_cursor: isBug ? "" : "cur-peer-2",
          limit: 50,
          total: isBug ? 1 : 2,
        },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // Seed peer's cached label catalog and compatible unfiltered working-column cache on cmp_peer.
    qc.setQueryData(sessionKeys.forComputer("cmp_peer").labelCatalog("default", false), {
      revision: "c7",
      groups: peerCatOnline.groups,
      labels: peerCatOnline.labels,
    });
    qc.setQueryData(
      sessionCatalogPageQueryOptions(
        {
          exclude_instance_main: true,
          all_workspaces: true,
          profile: "default",
          board_column: ["working"],
          limit: SESSION_BOARD_PAGE_SIZE,
          skip_total: false,
        },
        undefined,
        "cmp_peer"
      ).queryKey,
      {
        sessions: [peerHighRow, peerBugRow],
        ancestors: [],
        page: { has_more: false, next_cursor: "", limit: 50, total: 2 },
      }
    );

    const hook = renderHook(
      ({
        peerSrc,
        peerCat,
        sort,
        labelView,
      }: {
        peerSrc: ComputerSessionsSource;
        peerCat: SessionLabelSourceCatalog;
        sort: "created" | "last_activity";
        labelView: SessionLabelViewState;
      }) =>
        useTogetherBoardColumns({
          sources: [localSrc, peerSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort,
          enabled: true,
          labelView,
          labelSources: makeLookup(peerCat),
        }),
      {
        initialProps: {
          peerSrc: peerOnlineSrc,
          peerCat: peerCatOnline,
          sort: "created" as "created" | "last_activity",
          labelView: viewHigh,
        },
        wrapper: wrap(qc),
      }
    );

    // 1. Load High by Created (caches Created page), then switch to Last activity and load page 1.
    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-1", "peer-high-1"]);
      expect(working?.total).toBe(3);
    });
    hook.rerender({
      peerSrc: peerOnlineSrc,
      peerCat: peerCatOnline,
      sort: "last_activity",
      labelView: viewHigh,
    });
    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-1", "peer-high-1"]);
      expect(working?.hasMore).toBe(true);
    });

    // 2. Page 2 of Last activity returns 403 -> peer excluded and denied.
    act(() => hook.result.current.columns?.find(c => c.id === "working")?.loadMore());
    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-1"]);
      expect(working?.total).toBe(1);
      expect(working?.failure).toBeNull();
      expect(hook.result.current.deniedSpecs.has(sourceCatalogKey("cmp_peer", "default"))).toBe(
        true
      );
    });

    // 3. Peer goes offline & sort switches to Created -> offline cache MUST NOT resurrect peer-high-1!
    hook.rerender({
      peerSrc: peerOfflineSrc,
      peerCat: peerCatOffline,
      sort: "created",
      labelView: viewHigh,
    });
    const offlineHigh = hook.result.current.columns?.find(c => c.id === "working");
    expect(offlineHigh?.sessions.map(s => s.id)).toEqual(["local-1"]);
    expect(offlineHigh?.total).toBe(1);
    expect(offlineHigh?.hasMore).toBe(false);
    expect(hook.result.current.deniedSpecs.has(sourceCatalogKey("cmp_peer", "default"))).toBe(true);

    // Unrelated authorized selector (Bug) on the same offline peer is NOT blocked!
    hook.rerender({
      peerSrc: peerOfflineSrc,
      peerCat: peerCatOffline,
      sort: "created",
      labelView: viewBug,
    });
    await waitFor(() => {
      const offlineBug = hook.result.current.columns?.find(c => c.id === "working");
      expect(offlineBug?.sessions.map(s => s.id)).toEqual(["local-1", "peer-bug-1"]);
      expect(hook.result.current.deniedSpecs.size).toBe(0);
    });

    // 4. Switch back to High and reconnect peer with head refetch PENDING -> still blocked until 200!
    deferPeerHead = true;
    releasePeerHeads = [];
    hook.rerender({
      peerSrc: peerOnlineSrc,
      peerCat: peerCatOnline,
      sort: "created",
      labelView: viewHigh,
    });
    act(() => {
      void qc.invalidateQueries({ queryKey: ["computer", "cmp_peer", "sessions", "list"] });
    });
    await waitFor(() => expect(releasePeerHeads.length).toBeGreaterThan(0));
    const pendingReconnect = hook.result.current.columns?.find(c => c.id === "working");
    expect(pendingReconnect?.sessions.map(s => s.id)).toEqual(["local-1"]);
    expect(pendingReconnect?.total).toBe(1);
    expect(hook.result.current.deniedSpecs.has(sourceCatalogKey("cmp_peer", "default"))).toBe(true);

    // 5. First authorized 200 head arrives -> peer recovers cleanly!
    await act(async () => {
      const pending = releasePeerHeads;
      releasePeerHeads = [];
      for (const release of pending) release();
    });
    await waitFor(() => {
      const recovered = hook.result.current.columns?.find(c => c.id === "working");
      expect(recovered?.sessions.map(s => s.id)).toEqual(["local-1", "peer-high-1"]);
      expect(recovered?.total).toBe(3);
      expect(hook.result.current.deniedSpecs.size).toBe(0);
    });

    hook.unmount();
    qc.clear();
  });

  it("Should drop a stale continuation chain and restart from page 1 on HTTP 409 session_label_stale without current_revision in Kanban Together (#437)", async () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const localCat: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c1",
      status: "ok",
      canManage: true,
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      ],
      labels: [
        {
          id: "ll-high",
          group_id: "lg-prio",
          name: "High",
          name_key: "high",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c1",
    };
    const labelSources = {
      sources: [localCat],
      facets: buildSharedLabelFacets([localCat]),
      bySourceKey: new Map([[sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), localCat]]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };
    const highView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [{ computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "ll-high" }],
    };

    let headCalls = 0;
    let staleCursorCalls = 0;
    let releaseRestartHead: (() => void) | null = null;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      if (!filters?.board_column?.includes("working")) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: false, next_cursor: "", limit: 50, total: 0 },
        };
      }
      if (filters.cursor === "cur-stale-overflow") {
        staleCursorCalls += 1;
        // HTTP 409 session_label_stale WITHOUT current_revision (#435/#437).
        throw Object.assign(new Error("Cursor displacement limit exceeded"), {
          status: 409,
          code: "session_label_stale",
        });
      }
      if (filters.cursor === "cur-fresh-2") {
        return {
          sessions: [
            { ...makeSession("fresh-2", "2026-04-01T11:00:00Z"), label_root_id: "fresh-2" },
          ],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: false, next_cursor: "", limit: 50, total: 2 },
        };
      }
      headCalls += 1;
      if (headCalls === 1) {
        return {
          sessions: [{ ...makeSession("old-1", "2026-04-01T12:00:00Z"), label_root_id: "old-1" }],
          ancestors: [],
          label_catalog_revision: "c1",
          page: { has_more: true, next_cursor: "cur-stale-overflow", limit: 50, total: 2 },
        };
      }
      await new Promise<void>(resolve => {
        releaseRestartHead = resolve;
      });
      return {
        sessions: [{ ...makeSession("fresh-1", "2026-04-01T13:00:00Z"), label_root_id: "fresh-1" }],
        ancestors: [],
        label_catalog_revision: "c1",
        page: { has_more: true, next_cursor: "cur-fresh-2", limit: 50, total: 2 },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const hook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [localSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: highView,
          labelSources,
        }),
      { wrapper: wrap(qc) }
    );

    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["old-1"]);
      expect(working?.hasMore).toBe(true);
    });

    // Continuation returns 409 session_label_stale (no current_revision) -> drops stale chain and
    // automatically restarts at page 1 without surfacing a raw failure!
    act(() => hook.result.current.columns?.find(c => c.id === "working")?.loadMore());
    await waitFor(() => expect(releaseRestartHead).not.toBeNull());
    const restarting = hook.result.current.columns?.find(c => c.id === "working");
    expect(restarting?.failure).toBeNull();
    expect(restarting?.loading).toBe(true);
    expect(restarting?.sessions).toEqual([]);
    expect(hook.result.current.failedSpecs.size).toBe(0);
    expect(hook.result.current.deniedSpecs.size).toBe(0);
    expect(staleCursorCalls).toBe(1);

    // Restarted page 1 settles -> fresh page 1 + fresh cursor work cleanly without replaying stale cursor!
    await act(async () => {
      releaseRestartHead?.();
      releaseRestartHead = null;
    });
    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["fresh-1"]);
      expect(working?.total).toBe(2);
      expect(working?.hasMore).toBe(true);
      expect(working?.failure).toBeNull();
    });

    act(() => hook.result.current.columns?.find(c => c.id === "working")?.loadMore());
    await waitFor(() => {
      const working = hook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["fresh-1", "fresh-2"]);
      expect(working?.hasMore).toBe(false);
    });
    expect(staleCursorCalls).toBe(1);

    hook.unmount();
    qc.clear();
  });

  it("preserves Together label column boundary while load-more and automatic tail-rebuild continuation pages are in flight (#460)", async () => {
    const localCat = mkCatalog("rl-1", {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      groups: [{ id: "lg-stage", name: "Stage", name_key: "stage", mode: "single", position: 0 }],
      labels: [
        {
          id: "l-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "lg-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const peerCat = mkCatalog("rp-1", {
      computerId: "cmp_peer_b",
      computerName: "Peer B",
      profileId: "default",
      profileName: "Default",
      groups: [{ id: "pg-stage", name: "Stage", name_key: "stage", mode: "single", position: 0 }],
      labels: [
        {
          id: "p-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "pg-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const activeSources = [localCat, peerCat];
    const stageRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-stage",
      fallbackGroupName: "Stage",
      fallbackGroupNameKey: "stage",
      fallbackGroupMode: "single" as const,
    };
    const labelSources = {
      sources: activeSources,
      bySourceKey: new Map(
        activeSources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
      ),
      facets: buildSharedLabelFacets(activeSources),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      retrySource: () => undefined,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };
    const openColumn = {
      kind: "label" as const,
      groupRef: stageRef,
      key: `${LOCAL_COMPUTER_ID}:default:l-open`,
      bucketId: "l-open",
      label: "Open",
      nameKey: "open",
      color: "#2563EB",
      archived: false,
      count: 3,
      sourceLabelId: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), "l-open"],
        [sourceCatalogKey("cmp_peer_b", "default"), "p-open"],
      ]),
    };
    const headStatusBySource = new Map([
      [
        sourceCatalogKey(LOCAL_COMPUTER_ID, "default"),
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [{ label_id: "l-open", total: 1 }],
        },
      ],
      [
        sourceCatalogKey("cmp_peer_b", "default"),
        {
          settled: true,
          error: false,
          missingAxis: false,
          buckets: [{ label_id: "p-open", total: 2 }],
        },
      ],
    ]);

    const mkCreatedRow = (id: string, createdAt: string) => ({
      ...makeSession(id, createdAt),
      profile_id: "default",
      profile_name: "default",
      label_root_id: id,
    });
    const local10h = mkCreatedRow("local-10h", "2026-12-15T10:00:00Z");
    const peer11h = mkCreatedRow("peer-11h", "2026-12-15T11:00:00Z");
    const peer12h = mkCreatedRow("peer-12h", "2026-12-15T12:00:00Z");
    const peer13h = mkCreatedRow("peer-13h", "2026-12-15T13:00:00Z");

    let peerRebuildPhase = false;
    let peerPage2Calls = 0;
    let peerRebuiltPage2Calls = 0;
    let releasePage2: (() => void) | null = null;
    let releaseRebuiltPage2: (() => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const f = filters ?? {};
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const unit = f.label_view === "threads" ? "thread" : "row";
      if (cid === LOCAL_COMPUTER_ID) {
        return {
          sessions: [local10h],
          ancestors: [],
          label_catalog_revision: "rl-1",
          ...(f.label_group_by
            ? {
                label_buckets: [
                  { label_id: "l-open", total: 1 },
                  { label_id: null, total: 0 },
                ],
              }
            : {}),
          page: { has_more: false, limit: 1, total: 1, unit },
        };
      }
      if (f.cursor === "cur-peer-2") {
        peerPage2Calls += 1;
        await new Promise<void>(resolve => {
          releasePage2 = resolve;
        });
        return {
          sessions: [peer11h],
          ancestors: [],
          label_catalog_revision: "rp-1",
          ...(f.label_group_by
            ? {
                label_buckets: [
                  { label_id: "p-open", total: 2 },
                  { label_id: null, total: 0 },
                ],
              }
            : {}),
          page: { has_more: false, limit: 1, total: 2, unit },
        };
      }
      if (f.cursor === "cur-peer-rebuilt-2") {
        peerRebuiltPage2Calls += 1;
        await new Promise<void>(resolve => {
          releaseRebuiltPage2 = resolve;
        });
        return {
          sessions: [peer11h],
          ancestors: [],
          label_catalog_revision: "rp-1",
          ...(f.label_group_by
            ? {
                label_buckets: [
                  { label_id: "p-open", total: 3 },
                  { label_id: null, total: 0 },
                ],
              }
            : {}),
          page: { has_more: false, limit: 2, total: 3, unit },
        };
      }
      if (peerRebuildPhase) {
        return {
          sessions: [peer13h, peer12h],
          ancestors: [],
          label_catalog_revision: "rp-1",
          ...(f.label_group_by
            ? {
                label_buckets: [
                  { label_id: "p-open", total: 3 },
                  { label_id: null, total: 0 },
                ],
              }
            : {}),
          page: { has_more: true, next_cursor: "cur-peer-rebuilt-2", limit: 2, total: 3, unit },
        };
      }
      return {
        sessions: [peer12h],
        ancestors: [],
        label_catalog_revision: "rp-1",
        ...(f.label_group_by
          ? {
              label_buckets: [
                { label_id: "p-open", total: 2 },
                { label_id: null, total: 0 },
              ],
            }
          : {}),
        page: { has_more: true, next_cursor: "cur-peer-2", limit: 1, total: 2, unit },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const hook = renderHook(
      () =>
        useBoardLabelColumnPaneData({
          column: openColumn,
          collapsed: false,
          scope: { kind: "all" },
          sourceCatalog: localCat,
          activeSources,
          labelView: {
            ...DEFAULT_SESSION_LABEL_VIEW_STATE,
            columnGroup: stageRef,
          },
          labelSources,
          baseFilters: {},
          headStatusBySource,
          boardSort: "created",
          together: true,
        }),
      { wrapper: wrap(qc) }
    );

    // 1. Load more: before (10h hidden) -> during (10h STILL hidden, no duplicate request) -> after (11h above 10h).
    await waitFor(() => {
      expect(hook.result.current.roots.map(s => s.id)).toEqual(["peer-12h"]);
      expect(hook.result.current.nextTarget).toMatchObject({
        computerId: "cmp_peer_b",
        cursor: "cur-peer-2",
      });
      expect(hook.result.current.isFetchingNextPage).toBe(false);
    });

    act(() => {
      hook.result.current.fetchNextPage();
    });
    await waitFor(() => {
      expect(releasePage2).not.toBeNull();
      expect(hook.result.current.isFetchingNextPage).toBe(true);
    });
    expect(hook.result.current.roots.map(s => s.id)).toEqual(["peer-12h"]);
    expect(hook.result.current.nextTarget).toMatchObject({
      computerId: "cmp_peer_b",
      cursor: "cur-peer-2",
    });
    act(() => {
      hook.result.current.fetchNextPage();
    });
    expect(peerPage2Calls).toBe(1);

    await act(async () => {
      releasePage2?.();
      releasePage2 = null;
    });
    await waitFor(() => {
      expect(hook.result.current.roots.map(s => s.id)).toEqual([
        "peer-12h",
        "peer-11h",
        "local-10h",
      ]);
      expect(hook.result.current.isFetchingNextPage).toBe(false);
      expect(hook.result.current.nextTarget).toBeNull();
    });

    // 2. Automatic tail rebuild: refreshed page 1 shifts cursor to cur-peer-rebuilt-2 ->
    //    during rebuild in flight, 10h stays hidden and no duplicate request fires ->
    //    after rebuild settles, peer-11h lands above local-10h.
    peerRebuildPhase = true;
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      expect(releaseRebuiltPage2).not.toBeNull();
      expect(hook.result.current.isFetchingNextPage).toBe(true);
    });
    expect(hook.result.current.roots.map(s => s.id)).toEqual(["peer-13h", "peer-12h"]);
    expect(hook.result.current.nextTarget).toMatchObject({
      computerId: "cmp_peer_b",
      cursor: "cur-peer-rebuilt-2",
    });
    act(() => {
      hook.result.current.fetchNextPage();
    });
    expect(peerRebuiltPage2Calls).toBe(1);

    await act(async () => {
      releaseRebuiltPage2?.();
      releaseRebuiltPage2 = null;
    });
    await waitFor(() => {
      expect(hook.result.current.roots.map(s => s.id)).toEqual([
        "peer-13h",
        "peer-12h",
        "peer-11h",
        "local-10h",
      ]);
      expect(hook.result.current.isFetchingNextPage).toBe(false);
      expect(hook.result.current.nextTarget).toBeNull();
    });

    hook.unmount();
    qc.clear();
  });

  it("holds back Together Status and Label Columns while a connected peer's initial facets or label catalog discovery is pending (#462)", async () => {
    const localCat = mkCatalog("rl-1", {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "lg-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
      ],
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
        {
          id: "l-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "lg-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const peerLoadingCat: SessionLabelSourceCatalog = {
      computerId: "cmp_peer_disc",
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "loading",
      canManage: false,
    };
    const peerReadyCat = mkCatalog("rp-1", {
      computerId: "cmp_peer_disc",
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      groups: [
        { id: "pg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "pg-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
      ],
      labels: [
        {
          id: "pl-urgent",
          name: "Urgent",
          name_key: "urgent",
          color: "#EF4444",
          group_id: "pg-prio",
          position: 0,
          archived: false,
        },
        {
          id: "pl-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pg-prio",
          position: 1,
          archived: false,
        },
        {
          id: "p-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "pg-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const prioRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single" as const,
    };
    const stageRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-stage",
      fallbackGroupName: "Stage",
      fallbackGroupNameKey: "stage",
      fallbackGroupMode: "single" as const,
    };

    const localHigh = {
      ...makeSession("local-high", "2026-12-15T10:00:00Z"),
      profile_id: "default",
      profile_name: "default",
      board_column: "working" as const,
      label_root_id: "local-high",
      label_sort_key: {
        root_id: "local-high",
        value_id: "ll-high",
        archived: false,
        position: 1,
        created_at: "2026-12-15T10:00:00Z",
      },
    };
    const peerUrgent = {
      ...makeSession("peer-urgent", "2026-12-15T12:00:00Z"),
      profile_id: "default",
      profile_name: "default",
      board_column: "working" as const,
      label_root_id: "peer-urgent",
      label_sort_key: {
        root_id: "peer-urgent",
        value_id: "pl-urgent",
        archived: false,
        position: 0,
        created_at: "2026-12-15T12:00:00Z",
      },
    };

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const f = filters ?? {};
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const col = f.board_column?.[0];
      const unit = f.label_view === "threads" ? "thread" : "row";
      if (col && col !== "working") {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: cid === LOCAL_COMPUTER_ID ? "rl-1" : "rp-1",
          page: { has_more: false, limit: 10, total: 0, unit },
        };
      }
      if (cid === LOCAL_COMPUTER_ID) {
        return {
          sessions: [localHigh],
          ancestors: [],
          label_catalog_revision: "rl-1",
          ...(f.label_group_by
            ? {
                label_buckets: [
                  { label_id: "l-open", total: 1 },
                  { label_id: null, total: 0 },
                ],
              }
            : {}),
          page: { has_more: false, limit: 10, total: 1, unit },
        };
      }
      return {
        sessions: [peerUrgent],
        ancestors: [],
        label_catalog_revision: "rp-1",
        ...(f.label_group_by
          ? {
              label_buckets: [
                { label_id: "p-open", total: 1 },
                { label_id: null, total: 0 },
              ],
            }
          : {}),
        page: { has_more: false, limit: 10, total: 1, unit },
      };
    });

    // 1. Status Together with connected peer whose initial facets are pending (read: "connecting").
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const peerConnectingSrc = makeSource({
      key: "cmp_peer_disc",
      name: "Peer",
      read: "connecting",
    });
    const peerReadySrc = makeSource({ key: "cmp_peer_disc", name: "Peer", read: "ok" });

    const mkLabelSources = (catalogs: SessionLabelSourceCatalog[]) => ({
      sources: catalogs,
      facets: buildSharedLabelFacets(catalogs),
      bySourceKey: new Map(
        catalogs.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
      ),
      isLoading: catalogs.some(src => src.status === "loading"),
      hasAnySupportedSource: true,
      allUnsupported: false,
      retrySource: () => undefined,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    });

    const qc1 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const statusHook = renderHook(
      ({
        sources,
        catalogs,
      }: {
        sources: ComputerSessionsSource[];
        catalogs: SessionLabelSourceCatalog[];
      }) =>
        useTogetherBoardColumns({
          sources,
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, sortGroup: prioRef },
          labelSources: mkLabelSources(catalogs),
        }),
      {
        initialProps: {
          sources: [localSrc, peerConnectingSrc],
          catalogs: [localCat, peerLoadingCat],
        },
        wrapper: wrap(qc1),
      }
    );

    // Local query settles, yet connected peer with pending facets holds back High!
    await waitFor(() => {
      expect(vi.mocked(fetchSessionCatalogPage)).toHaveBeenCalled();
    });
    const heldWorking = statusHook.result.current.columns?.find(c => c.id === "working");
    expect(heldWorking?.sessions).toEqual([]);
    expect(heldWorking?.loading).toBe(true);
    expect(heldWorking?.total).toBeUndefined();

    // Peer discovery settles -> Urgent appears above High!
    statusHook.rerender({
      sources: [localSrc, peerReadySrc],
      catalogs: [localCat, peerReadyCat],
    });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["peer-urgent", "local-high"]);
      expect(working?.total).toBe(2);
      expect(working?.loading).toBe(false);
    });
    statusHook.unmount();
    qc1.clear();

    // 2. Shared Label Column by Created with remote label catalog pending:
    //    resolveBoardLabelActiveSources keeps the loading catalog so the pane holds back local-high
    //    until peerReadyCat settles.
    const activeWhileLoading = resolveBoardLabelActiveSources({
      sources: [localCat, peerLoadingCat],
      computerId: LOCAL_COMPUTER_ID,
      lens: { profile: "default" },
      together: true,
    });
    expect(activeWhileLoading.map(s => `${s.computerId}:${s.status}`)).toEqual([
      `${LOCAL_COMPUTER_ID}:ok`,
      "cmp_peer_disc:loading",
    ]);

    const qc2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const mkOpenCol = (catalogs: SessionLabelSourceCatalog[]) => ({
      kind: "label" as const,
      groupRef: stageRef,
      key: `${LOCAL_COMPUTER_ID}:default:l-open`,
      bucketId: "l-open",
      label: "Open",
      nameKey: "open",
      color: "#2563EB",
      archived: false,
      count: catalogs.some(c => c.computerId === "cmp_peer_disc" && c.status === "ok") ? 2 : 1,
      sourceLabelId: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), "l-open"],
        ...(catalogs.some(c => c.computerId === "cmp_peer_disc" && c.status === "ok")
          ? ([[sourceCatalogKey("cmp_peer_disc", "default"), "p-open"]] as const)
          : []),
      ]),
    });

    const colHook = renderHook(
      ({ catalogs }: { catalogs: SessionLabelSourceCatalog[] }) => {
        const active = resolveBoardLabelActiveSources({
          sources: catalogs,
          computerId: LOCAL_COMPUTER_ID,
          lens: { profile: "default" },
          together: true,
        });
        return useBoardLabelColumnPaneData({
          column: mkOpenCol(catalogs),
          collapsed: false,
          scope: { kind: "all" },
          sourceCatalog: localCat,
          activeSources: active,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: stageRef },
          labelSources: mkLabelSources(catalogs),
          baseFilters: {},
          boardSort: "created",
          together: true,
        });
      },
      {
        initialProps: { catalogs: [localCat, peerLoadingCat] },
        wrapper: wrap(qc2),
      }
    );

    await waitFor(() => {
      expect(colHook.result.current.isLoading).toBe(true);
    });
    expect(colHook.result.current.roots).toEqual([]);
    expect(colHook.result.current.totalCount).toBeUndefined();

    colHook.rerender({ catalogs: [localCat, peerReadyCat] });
    await waitFor(() => {
      expect(colHook.result.current.roots.map(s => s.id)).toEqual(["peer-urgent", "local-high"]);
      expect(colHook.result.current.totalCount).toBe(2);
      expect(colHook.result.current.isLoading).toBe(false);
    });
    colHook.unmount();
    qc2.clear();
  });

  it("keeps ordinary unfiltered Together Status and Shelves immediate while peer page 1 is pending and preserves cached rows on transient refetch error (#474)", async () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const peerSrc = makeSource({ key: "cmp_peer_plain", name: "Peer", read: "ok" });
    const localRow = {
      ...makeSession("local-plain-1", "2026-12-15T10:00:00Z"),
      board_column: "working" as const,
    };
    const peerRow = {
      ...makeSession("peer-plain-1", "2026-12-15T12:00:00Z"),
      board_column: "working" as const,
    };

    let releasePeerFirst: (() => void) | null = null;
    let peerMode: "ok" | "503" | "403" = "ok";
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const f = filters ?? {};
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const col = f.board_column?.[0];
      if (cid !== LOCAL_COMPUTER_ID && peerMode === "403") {
        throw new SessionApiError("forbidden", 403, "remote_scope_denied");
      }
      if (cid !== LOCAL_COMPUTER_ID && peerMode === "503") {
        throw new SessionApiError("unavailable", 503, "unavailable");
      }
      if (col && col !== "working") {
        return {
          sessions: [],
          ancestors: [],
          page: { has_more: false, limit: 10, total: 0 },
        };
      }
      if (cid === LOCAL_COMPUTER_ID) {
        return {
          sessions: [localRow],
          ancestors: [],
          page: { has_more: false, limit: 10, total: 1 },
        };
      }
      if (releasePeerFirst === null) {
        await new Promise<void>(resolve => {
          releasePeerFirst = resolve;
        });
      }
      return {
        sessions: [peerRow],
        ancestors: [],
        page: { has_more: false, limit: 10, total: 1 },
      };
    });

    const peerOfflineSrc = makeSource({ key: "cmp_peer_plain", name: "Peer", read: "offline" });
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const statusHook = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) =>
        useTogetherBoardColumns({
          sources,
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
        }),
      { initialProps: { sources: [localSrc, peerSrc] }, wrapper: wrap(qc) }
    );

    // 1. Peer page 1 is pending, yet ordinary unfiltered Together shows local rows immediately!
    await waitFor(() => {
      expect(releasePeerFirst).not.toBeNull();
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-plain-1"]);
    });

    // Peer settles -> both visible.
    await act(async () => {
      releasePeerFirst?.();
    });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["peer-plain-1", "local-plain-1"]);
    });

    // 2. Plain 200 -> 503 (no intermediate 403): peer row stays visible with Retry!
    peerMode = "503";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["peer-plain-1", "local-plain-1"]);
      expect(working?.failure).toBe("refresh");
    });

    // 2b. #519 Unlabeled 200 -> 403 -> 503 -> offline -> 200 on Status Together:
    //     403 purges cached peer rows, later 503 and offline MUST NOT bring peer back,
    //     no Retry for the denied peer, local stays, and only a new authorized 200 restores it.
    peerMode = "403";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-plain-1"]);
      expect(working?.failure).toBeNull();
      expect(statusHook.result.current.deniedSpecs.has("cmp_peer_plain")).toBe(true);
    });

    peerMode = "503";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-plain-1"]);
      expect(working?.failure).toBeNull();
      expect(statusHook.result.current.deniedSpecs.has("cmp_peer_plain")).toBe(true);
    });

    statusHook.rerender({ sources: [localSrc, peerOfflineSrc] });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-plain-1"]);
    });

    peerMode = "ok";
    statusHook.rerender({ sources: [localSrc, peerSrc] });
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["peer-plain-1", "local-plain-1"]);
      expect(statusHook.result.current.deniedSpecs.has("cmp_peer_plain")).toBe(false);
    });

    statusHook.unmount();
    qc.clear();

    // 3. Ordinary unfiltered Archive shelf: immediate local rows + #519 200 -> 403 -> 503 -> offline -> 200.
    peerMode = "ok";
    releasePeerFirst = null;
    const shelfQc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const shelfHook = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) =>
        useMultiComputerBoardShelf(
          sources,
          { kind: "all" },
          { sort: "last_activity" },
          { profile: "default" },
          "archive",
          true
        ),
      { initialProps: { sources: [localSrc, peerSrc] }, wrapper: wrap(shelfQc) }
    );
    await waitFor(() => {
      expect(releasePeerFirst).not.toBeNull();
      expect(shelfHook.result.current?.sessions.map(s => s.id)).toEqual(["local-plain-1"]);
    });
    await act(async () => {
      releasePeerFirst?.();
    });
    await waitFor(() => {
      expect(shelfHook.result.current?.sessions.map(s => s.id)).toEqual([
        "peer-plain-1",
        "local-plain-1",
      ]);
    });

    peerMode = "403";
    await act(async () => {
      await shelfQc.invalidateQueries();
    });
    await waitFor(() => {
      expect(shelfHook.result.current?.sessions.map(s => s.id)).toEqual(["local-plain-1"]);
      expect(shelfHook.result.current?.failure).toBeNull();
    });

    peerMode = "503";
    await act(async () => {
      await shelfQc.invalidateQueries();
    });
    await waitFor(() => {
      expect(shelfHook.result.current?.sessions.map(s => s.id)).toEqual(["local-plain-1"]);
      expect(shelfHook.result.current?.failure).toBeNull();
    });

    shelfHook.rerender({ sources: [localSrc, peerOfflineSrc] });
    await waitFor(() => {
      expect(shelfHook.result.current?.sessions.map(s => s.id)).toEqual(["local-plain-1"]);
    });

    peerMode = "ok";
    shelfHook.rerender({ sources: [localSrc, peerSrc] });
    await act(async () => {
      await shelfQc.invalidateQueries();
    });
    await waitFor(() => {
      expect(shelfHook.result.current?.sessions.map(s => s.id)).toEqual([
        "peer-plain-1",
        "local-plain-1",
      ]);
    });
    shelfHook.unmount();
    shelfQc.clear();
  });

  it("excludes denied remote sources from unlabeled Status and Later totals and renders a denial notice without Retry (#540)", async () => {
    const localSrc = makeSource({
      key: LOCAL_COMPUTER_ID,
      isLocal: true,
      name: "This computer",
      read: "ok",
      laterCount: 0,
      facets: {
        facets: {
          all: 10,
          working: 10,
          needs_you: 0,
          board: { needs_you: 0, working: 10, waiting: 0, in_review: 0, done: 0 },
        },
        later: 0,
      } as ComputerSessionsSource["facets"],
    });
    const peerFacets = {
      facets: {
        all: 5,
        working: 5,
        needs_you: 0,
        board: { needs_you: 0, working: 5, waiting: 0, in_review: 0, done: 0 },
      },
      later: 7,
    } as ComputerSessionsSource["facets"];
    const peerSrc = makeSource({
      key: "cmp_peer_totals",
      isLocal: false,
      name: "Peer",
      read: "ok",
      laterCount: 7,
      facets: peerFacets,
    });
    const peerOfflineSrc = makeSource({
      key: "cmp_peer_totals",
      isLocal: false,
      name: "Peer",
      read: "offline",
      laterCount: 7,
      facets: peerFacets,
    });
    const localWorkingRow = {
      ...makeSession("local-working-540", "2026-12-15T10:00:00Z"),
      board_column: "working" as const,
    };
    const peerWorkingRow = {
      ...makeSession("peer-working-540", "2026-12-15T12:00:00Z"),
      board_column: "working" as const,
    };
    const peerLaterRow = {
      ...makeSession("peer-later-540", "2026-12-15T11:00:00Z"),
      board_column: "waiting" as const,
    };

    let peerMode: "ok" | "403" | "503" = "ok";
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const f = filters ?? {};
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid !== LOCAL_COMPUTER_ID && peerMode === "403") {
        throw new SessionApiError("forbidden", 403, "remote_scope_denied");
      }
      if (cid !== LOCAL_COMPUTER_ID && peerMode === "503") {
        throw new SessionApiError("unavailable", 503, "unavailable");
      }
      if (f.later === "only") {
        if (cid === LOCAL_COMPUTER_ID) {
          return {
            sessions: [],
            ancestors: [],
            page: { has_more: false, limit: 10, total: 0 },
          };
        }
        return {
          sessions: [peerLaterRow],
          ancestors: [],
          page: { has_more: false, limit: 10, total: 7 },
        };
      }
      if (f.board_column?.[0] === "working") {
        if (cid === LOCAL_COMPUTER_ID) {
          return {
            sessions: [localWorkingRow],
            ancestors: [],
            page: { has_more: false, limit: 10, total: 10 },
          };
        }
        return {
          sessions: [peerWorkingRow],
          ancestors: [],
          page: { has_more: false, limit: 10, total: 5 },
        };
      }
      return {
        sessions: [],
        ancestors: [],
        page: { has_more: false, limit: 10, total: 0 },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const hook = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) => ({
        status: useTogetherBoardColumns({
          sources,
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
        }),
        later: useMultiComputerBoardShelf(
          sources,
          { kind: "all" },
          { sort: "last_activity" },
          { profile: "default" },
          "later",
          true
        ),
      }),
      { initialProps: { sources: [localSrc, peerSrc] }, wrapper: wrap(qc) }
    );

    // 1. Authorized baseline: Status Working sums 10 + 5 = 15, Later sums 0 + 7 = 7.
    await waitFor(() => {
      const working = hook.result.current.status.columns?.find(c => c.id === "working");
      expect(working?.count).toBe(15);
      expect(working?.sessions.map(s => s.id)).toEqual(["peer-working-540", "local-working-540"]);
      expect(hook.result.current.later?.count).toBe(7);
      expect(hook.result.current.later?.sessions.map(s => s.id)).toEqual(["peer-later-540"]);
      expect(hook.result.current.status.deniedSpecs.size).toBe(0);
    });

    // 2. Deny /api/sessions on remote (403) while registry and facets remain ok:
    //    Working must drop to 10, Later must drop to 0, no Retry failure, deniedSpecs marks peer.
    peerMode = "403";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      const working = hook.result.current.status.columns?.find(c => c.id === "working");
      expect(working?.count).toBe(10);
      expect(working?.sessions.map(s => s.id)).toEqual(["local-working-540"]);
      expect(working?.failure).toBeNull();
      expect(hook.result.current.status.deniedSpecs.has("cmp_peer_totals")).toBe(true);
      expect(hook.result.current.later?.count).toBe(0);
      expect(hook.result.current.later?.sessions).toEqual([]);
      expect(hook.result.current.later?.failure).toBeNull();
      expect(hook.result.current.later?.deniedSpecs?.has("cmp_peer_totals")).toBe(true);
    });

    // 3. Subsequent 503 must NOT re-add stale facet totals (5 or 7) or surface Retry.
    peerMode = "503";
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      const working = hook.result.current.status.columns?.find(c => c.id === "working");
      expect(working?.count).toBe(10);
      expect(working?.sessions.map(s => s.id)).toEqual(["local-working-540"]);
      expect(working?.failure).toBeNull();
      expect(hook.result.current.status.deniedSpecs.has("cmp_peer_totals")).toBe(true);
      expect(hook.result.current.later?.count).toBe(0);
      expect(hook.result.current.later?.sessions).toEqual([]);
      expect(hook.result.current.later?.failure).toBeNull();
      expect(hook.result.current.later?.deniedSpecs?.has("cmp_peer_totals")).toBe(true);
    });

    // 4. Offline fallback after 403 must also keep remote facet/later totals excluded.
    hook.rerender({ sources: [localSrc, peerOfflineSrc] });
    await waitFor(() => {
      const working = hook.result.current.status.columns?.find(c => c.id === "working");
      expect(working?.count).toBe(10);
      expect(working?.sessions.map(s => s.id)).toEqual(["local-working-540"]);
      expect(hook.result.current.later?.count).toBe(0);
      expect(hook.result.current.later?.sessions).toEqual([]);
    });

    // 5. Board unavailability strip receives denied peer from resolveTogetherBoardFailures
    //    (without Retry) while transient read:"failed" sources keep Retry.
    const transientSrc = makeSource({
      key: "cmp_peer_transient",
      isLocal: false,
      name: "Transient",
      read: "failed",
    });
    const boardFailures = resolveTogetherBoardFailures({
      together: true,
      sources: [localSrc, peerSrc, transientSrc],
      deniedSpecSets: [
        hook.result.current.status.deniedSpecs,
        hook.result.current.later?.deniedSpecs,
      ],
    });
    expect(boardFailures.map(f => ({ id: f.id, denied: Boolean(f.denied) }))).toEqual([
      { id: "cmp_peer_totals", denied: true },
      { id: "cmp_peer_transient", denied: false },
    ]);
    const strip = render(
      <UIProvider>
        <ScopedComputerBoardFailureStrip failures={boardFailures} />
      </UIProvider>
    );
    const deniedRow = screen.getByTestId("computer-load-denied-cmp_peer_totals");
    expect(deniedRow).toHaveAttribute("role", "status");
    expect(deniedRow).toHaveTextContent("Access to sessions on Peer was denied.");
    expect(deniedRow.querySelector("button")).toBeNull();
    const transientRow = screen.getByTestId("computer-load-error-cmp_peer_transient");
    expect(transientRow).toHaveAttribute("role", "alert");
    expect(transientRow).toHaveTextContent("Couldn't load sessions from Transient");
    expect(transientRow.querySelector("button")).toHaveTextContent("Retry");
    strip.unmount();

    // 5b. #546 facets 403 via buildRemoteSource yields read:"denied" -> no Retry even without
    //     /api/sessions deniedSpecs, while transport 503 facets stays read:"failed" with Retry.
    const freshQc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const facetsDeniedPeer = buildRemoteSource({
      computer: makeComputerFixture({
        id: "cmp_peer_403",
        name: "Locked Peer",
        status: "connected",
      }),
      facetsQuery: {
        status: "error",
        isError: true,
        error: new SessionApiError("forbidden", 403, "remote_scope_denied"),
        data: undefined,
        refetch: vi.fn(),
      } as unknown as Parameters<typeof buildRemoteSource>[0]["facetsQuery"],
      wsQuery: undefined,
      profilesQuery: undefined,
      includeProfiles: false,
      scope: { kind: "all" },
      focusedRepoKey: null,
      queryClient: freshQc,
    });
    const facets503Peer = buildRemoteSource({
      computer: makeComputerFixture({
        id: "cmp_peer_503",
        name: "Flaky Peer",
        status: "connected",
      }),
      facetsQuery: {
        status: "error",
        isError: true,
        error: new SessionApiError("unavailable", 503, "unavailable"),
        data: undefined,
        refetch: vi.fn(),
      } as unknown as Parameters<typeof buildRemoteSource>[0]["facetsQuery"],
      wsQuery: undefined,
      profilesQuery: undefined,
      includeProfiles: false,
      scope: { kind: "all" },
      focusedRepoKey: null,
      queryClient: freshQc,
    });
    expect(facetsDeniedPeer.read).toBe("denied");
    expect(facets503Peer.read).toBe("failed");
    const facetsBoardFailures = resolveTogetherBoardFailures({
      together: true,
      sources: [localSrc, facetsDeniedPeer, facets503Peer],
      deniedSpecSets: [],
    });
    expect(facetsBoardFailures.map(f => ({ id: f.id, denied: Boolean(f.denied) }))).toEqual([
      { id: "cmp_peer_403", denied: true },
      { id: "cmp_peer_503", denied: false },
    ]);
    const facetsStrip = render(
      <UIProvider>
        <ScopedComputerBoardFailureStrip failures={facetsBoardFailures} />
      </UIProvider>
    );
    const facetsDeniedRow = screen.getByTestId("computer-load-denied-cmp_peer_403");
    expect(facetsDeniedRow).toHaveAttribute("role", "status");
    expect(facetsDeniedRow).toHaveTextContent("Access to sessions on Locked Peer was denied.");
    expect(facetsDeniedRow.querySelector("button")).toBeNull();
    const facets503Row = screen.getByTestId("computer-load-error-cmp_peer_503");
    expect(facets503Row).toHaveAttribute("role", "alert");
    expect(facets503Row.querySelector("button")).toHaveTextContent("Retry");
    facetsStrip.unmount();
    freshQc.clear();

    // 6. Authorized 200 restores full totals (Working = 15, Later = 7) and clears deniedSpecs.
    peerMode = "ok";
    hook.rerender({ sources: [localSrc, peerSrc] });
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      const working = hook.result.current.status.columns?.find(c => c.id === "working");
      expect(working?.count).toBe(15);
      expect(working?.sessions.map(s => s.id)).toEqual(["peer-working-540", "local-working-540"]);
      expect(hook.result.current.status.deniedSpecs.has("cmp_peer_totals")).toBe(false);
      expect(hook.result.current.later?.count).toBe(7);
      expect(hook.result.current.later?.sessions.map(s => s.id)).toEqual(["peer-later-540"]);
      expect(hook.result.current.later?.deniedSpecs?.has("cmp_peer_totals")).toBe(false);
    });

    hook.unmount();
    qc.clear();
  });

  it("distinguishes pending remote workspace discovery from confirmed-empty matches in project-scoped Together Label Columns, Status, and Shelves (#489, #494)", async () => {
    const localCat = mkCatalog("rl-1", {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      profileName: "Default",
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "lg-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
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
        {
          id: "l-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "lg-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const peerLoadingCat: SessionLabelSourceCatalog = {
      computerId: "cmp_peer_proj",
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      revision: "",
      groups: [],
      labels: [],
      archivedLabels: undefined,
      archivedLabelsRevision: undefined,
      archivedLabelsStatus: "idle",
      status: "loading",
      canManage: false,
    };
    const peerReadyCat = mkCatalog("rp-1", {
      computerId: "cmp_peer_proj",
      computerName: "Peer",
      profileId: "default",
      profileName: "Default",
      groups: [
        { id: "pg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
        { id: "pg-stage", name: "Stage", name_key: "stage", mode: "single", position: 1 },
      ],
      labels: [
        {
          id: "pl-high",
          name: "High",
          name_key: "high",
          color: "#F97316",
          group_id: "pg-prio",
          position: 0,
          archived: false,
        },
        {
          id: "p-open",
          name: "Open",
          name_key: "open",
          color: "#2563EB",
          group_id: "pg-stage",
          position: 0,
          archived: false,
        },
      ],
    });
    const prioRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single" as const,
    };
    const stageRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-stage",
      fallbackGroupName: "Stage",
      fallbackGroupNameKey: "stage",
      fallbackGroupMode: "single" as const,
    };
    const projectScope: DataScope = { kind: "project", workspaceId: "ws_local_1" };

    const local10h = {
      ...makeSession("local-10h", "2026-12-15T10:00:00Z"),
      workspace_id: "ws_local_1",
      profile_id: "default",
      profile_name: "default",
      board_column: "working" as const,
      label_root_id: "local-10h",
      label_sort_key: {
        root_id: "local-10h",
        value_id: "ll-high",
        archived: false,
        position: 0,
        created_at: "2026-12-15T10:00:00Z",
      },
    };
    const peer11h = {
      ...makeSession("peer-11h", "2026-12-15T11:00:00Z"),
      workspace_id: "ws_peer_1",
      profile_id: "default",
      profile_name: "default",
      board_column: "working" as const,
      label_root_id: "peer-11h",
      label_sort_key: {
        root_id: "peer-11h",
        value_id: "pl-high",
        archived: false,
        position: 0,
        created_at: "2026-12-15T11:00:00Z",
      },
    };

    const remoteCalls: Array<readonly string[] | undefined> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const f = filters ?? {};
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const col = f.board_column?.[0];
      const unit = f.label_view === "threads" ? "thread" : "row";
      if (col && col !== "working") {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: cid === LOCAL_COMPUTER_ID ? "rl-1" : "rp-1",
          page: { has_more: false, limit: 10, total: 0, unit },
        };
      }
      if (cid === LOCAL_COMPUTER_ID) {
        return {
          sessions: [local10h],
          ancestors: [],
          label_catalog_revision: "rl-1",
          ...(f.label_group_by
            ? {
                label_buckets: [
                  { label_id: "l-open", total: 1 },
                  { label_id: null, total: 0 },
                ],
              }
            : {}),
          page: { has_more: false, limit: 10, total: 1, unit },
        };
      }
      remoteCalls.push(f.workspace_ids);
      return {
        sessions: [peer11h],
        ancestors: [],
        label_catalog_revision: "rp-1",
        ...(f.label_group_by
          ? {
              label_buckets: [
                { label_id: "p-open", total: 1 },
                { label_id: null, total: 0 },
              ],
            }
          : {}),
        page: { has_more: false, limit: 10, total: 1, unit },
      };
    });

    const mkLabelSources = (catalogs: SessionLabelSourceCatalog[]) => ({
      sources: catalogs,
      facets: buildSharedLabelFacets(catalogs),
      bySourceKey: new Map(
        catalogs.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
      ),
      isLoading: catalogs.some(src => src.status === "loading"),
      hasAnySupportedSource: true,
      allUnsupported: false,
      retrySource: () => undefined,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    });
    const mkOpenCol = (catalogs: SessionLabelSourceCatalog[]) => ({
      kind: "label" as const,
      groupRef: stageRef,
      key: `${LOCAL_COMPUTER_ID}:default:l-open`,
      bucketId: "l-open",
      label: "Open",
      nameKey: "open",
      color: "#2563EB",
      archived: false,
      count: catalogs.some(c => c.computerId === "cmp_peer_proj" && c.status === "ok") ? 2 : 1,
      sourceLabelId: new Map<string, string | null>([
        [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), "l-open"],
        ...(catalogs.some(c => c.computerId === "cmp_peer_proj" && c.status === "ok")
          ? ([[sourceCatalogKey("cmp_peer_proj", "default"), "p-open"]] as const)
          : []),
      ]),
    });

    // 1. #489 Label column, project scope, pending remote workspace discovery -> later match:
    //    local-10h is held back AND zero remote calls fire until matched workspace IDs arrive.
    const qc1 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const pendingHook = renderHook(
      ({
        catalogs,
        matched,
      }: {
        catalogs: SessionLabelSourceCatalog[];
        matched: ReadonlyMap<string, readonly string[] | undefined>;
      }) =>
        useBoardLabelColumnPaneData({
          column: mkOpenCol(catalogs),
          collapsed: false,
          scope: projectScope,
          sourceCatalog: localCat,
          activeSources: resolveBoardLabelActiveSources({
            sources: catalogs,
            computerId: LOCAL_COMPUTER_ID,
            lens: { profile: "default" },
            together: true,
          }),
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: stageRef },
          labelSources: mkLabelSources(catalogs),
          baseFilters: {},
          matchedWorkspaceIdsByComputer: matched,
          boardSort: "created",
          together: true,
        }),
      {
        initialProps: {
          catalogs: [localCat, peerLoadingCat],
          matched: new Map<string, readonly string[] | undefined>([["cmp_peer_proj", undefined]]),
        },
        wrapper: wrap(qc1),
      }
    );

    await waitFor(() => {
      expect(pendingHook.result.current.isLoading).toBe(true);
    });
    expect(pendingHook.result.current.roots).toEqual([]);
    expect(pendingHook.result.current.totalCount).toBeUndefined();
    expect(remoteCalls).toHaveLength(0);

    // Peer workspaces settle with a match -> remote read fires with workspace_ids and peer-11h lands above local-10h.
    pendingHook.rerender({
      catalogs: [localCat, peerReadyCat],
      matched: new Map<string, readonly string[] | undefined>([["cmp_peer_proj", ["ws_peer_1"]]]),
    });
    await waitFor(() => {
      expect(pendingHook.result.current.roots.map(s => s.id)).toEqual(["peer-11h", "local-10h"]);
      expect(pendingHook.result.current.totalCount).toBe(2);
      expect(pendingHook.result.current.isLoading).toBe(false);
    });
    expect(remoteCalls).toEqual([["ws_peer_1"]]);
    pendingHook.unmount();
    qc1.clear();

    // 2. #489 / #494 Confirmed-empty workspace match ([]):
    //    even while peer catalog is still loading, confirmed-empty leaves the merge immediately
    //    so local-10h renders at once with zero remote reads!
    remoteCalls.length = 0;
    const qc2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const confirmedEmptyCol = renderHook(
      () =>
        useBoardLabelColumnPaneData({
          column: mkOpenCol([localCat, peerLoadingCat]),
          collapsed: false,
          scope: projectScope,
          sourceCatalog: localCat,
          activeSources: resolveBoardLabelActiveSources({
            sources: [localCat, peerLoadingCat],
            computerId: LOCAL_COMPUTER_ID,
            lens: { profile: "default" },
            together: true,
          }),
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: stageRef },
          labelSources: mkLabelSources([localCat, peerLoadingCat]),
          baseFilters: {},
          matchedWorkspaceIdsByComputer: new Map<string, readonly string[] | undefined>([
            ["cmp_peer_proj", []],
          ]),
          boardSort: "created",
          together: true,
        }),
      { wrapper: wrap(qc2) }
    );
    await waitFor(() => {
      expect(confirmedEmptyCol.result.current.roots.map(s => s.id)).toEqual(["local-10h"]);
      expect(confirmedEmptyCol.result.current.isLoading).toBe(false);
    });
    expect(remoteCalls).toHaveLength(0);
    confirmedEmptyCol.unmount();
    qc2.clear();

    // 2b. #516 Offline project-scope cache isolation: an offline peer with an undefined workspace
    //     match map and an All-projects cache entry from project B MUST emit 0 remote roots in
    //     project A, and emit project B's root ONLY when its workspace ID is in the confirmed match.
    const peerOfflineCat: SessionLabelSourceCatalog = {
      ...peerReadyCat,
      status: "offline",
    };
    const peerBCard = {
      ...makeSession("peer-b-11h", "2026-12-15T11:30:00Z"),
      workspace_id: "ws_peer_b",
      profile_id: "default",
      profile_name: "default",
      label_root_id: "peer-b-11h",
      session_labels: [peerReadyCat.labels[1]!],
    };
    const qcOffline = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const peerAllCacheOpts = sessionCatalogPageQueryOptions(
      { all_workspaces: true, profile: "default", include_labels: true, sort: "created" },
      undefined,
      "cmp_peer_proj"
    );
    const peerProjectBCacheOpts = sessionCatalogPageQueryOptions(
      {
        all_workspaces: true,
        workspace_ids: ["ws_peer_b"],
        profile: "default",
        include_labels: true,
        sort: "created",
      },
      undefined,
      "cmp_peer_proj"
    );
    qcOffline.setQueryData(peerAllCacheOpts.queryKey, {
      sessions: [
        {
          ...peerBCard,
          id: "peer-b-from-all",
          name: "peer-b-from-all",
          label_root_id: "peer-b-from-all",
        },
      ],
      ancestors: [],
      label_catalog_revision: "rp-1",
      page: { has_more: false, limit: 50, total: 1 },
    });
    qcOffline.setQueryData(peerProjectBCacheOpts.queryKey, {
      sessions: [peerBCard],
      ancestors: [],
      label_catalog_revision: "rp-1",
      page: { has_more: false, limit: 50, total: 1 },
    });
    const offlineCol = renderHook(
      ({ matched }: { matched: ReadonlyMap<string, readonly string[] | undefined> }) =>
        useBoardLabelColumnPaneData({
          column: {
            kind: "label" as const,
            groupRef: stageRef,
            key: `${LOCAL_COMPUTER_ID}:default:l-open`,
            bucketId: "l-open",
            label: "Open",
            nameKey: "open",
            color: "#2563EB",
            archived: false,
            count: 1,
            sourceLabelId: new Map<string, string | null>([
              [sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), "l-open"],
              [sourceCatalogKey("cmp_peer_proj", "default"), "p-open"],
            ]),
          },
          collapsed: false,
          scope: projectScope,
          sourceCatalog: localCat,
          activeSources: resolveBoardLabelActiveSources({
            sources: [localCat, peerOfflineCat],
            computerId: LOCAL_COMPUTER_ID,
            lens: { profile: "default" },
            together: true,
          }),
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: stageRef },
          labelSources: mkLabelSources([localCat, peerOfflineCat]),
          baseFilters: {},
          matchedWorkspaceIdsByComputer: matched,
          boardSort: "created",
          together: true,
        }),
      {
        initialProps: {
          matched: new Map<string, readonly string[] | undefined>([["cmp_peer_proj", undefined]]),
        },
        wrapper: wrap(qcOffline),
      }
    );
    await waitFor(() => {
      expect(offlineCol.result.current.roots.map(s => s.id)).toEqual(["local-10h"]);
      expect(offlineCol.result.current.isLoading).toBe(false);
    });
    offlineCol.rerender({
      matched: new Map<string, readonly string[] | undefined>([["cmp_peer_proj", ["ws_peer_b"]]]),
    });
    await waitFor(() => {
      expect(offlineCol.result.current.roots.map(s => s.id)).toEqual(["peer-b-11h", "local-10h"]);
    });
    offlineCol.unmount();
    qcOffline.clear();

    // 2c. R13 (#524/#525): connected peer previously resolved with zero workspace match, then its
    //     workspaces refetch fails once while keeping cached workspace data -> stays confirmed_empty
    //     (read: "ok", NOT "connecting"/"pending") so local rows stay visible in List and Kanban!
    const qcR13 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const peerFixture = makeComputerFixture({
      id: "cmp_peer_proj",
      name: "Peer",
      status: "connected",
    });
    const peerCachedNoMatchRefetchError = buildRemoteSource({
      computer: peerFixture,
      facetsQuery: undefined,
      wsQuery: {
        data: [
          {
            id: "ws_peer_other",
            name: "other-repo",
            root_dir: "/srv/other-repo",
            repository_key: "github.com/acme/other-repo",
          },
        ],
        isSuccess: false,
        isError: true,
        isLoading: false,
        refetch: vi.fn(),
      } as never,
      profilesQuery: undefined,
      includeProfiles: false,
      scope: projectScope,
      focusedRepoKey: "github.com/acme/local-repo",
      queryClient: qcR13,
    });
    expect(peerCachedNoMatchRefetchError.read).toBe("ok");
    expect(peerCachedNoMatchRefetchError.matchedWorkspaceIds).toEqual([]);
    expect(peerCachedNoMatchRefetchError.workspacesError).toBe(true);
    expect(resolveTogetherWorkspaceMatchState(peerCachedNoMatchRefetchError, true)).toBe(
      "confirmed_empty"
    );
    expect(
      hasPendingTogetherDiscovery({
        sources: [
          makeSource({
            key: LOCAL_COMPUTER_ID,
            name: "This computer",
            read: "ok",
            matchedWorkspaceIds: ["ws_local_1"],
          }),
          peerCachedNoMatchRefetchError,
        ],
        labelCatalogs: [localCat, peerLoadingCat],
        projectScoped: true,
      })
    ).toBe(false);

    // Initial workspace fetch failure with NO cached data marks peer "failed" (releases healthy sources).
    const peerInitialWsError = buildRemoteSource({
      computer: peerFixture,
      facetsQuery: undefined,
      wsQuery: {
        data: undefined,
        isSuccess: false,
        isError: true,
        isLoading: false,
        refetch: vi.fn(),
      } as never,
      profilesQuery: undefined,
      includeProfiles: false,
      scope: projectScope,
      focusedRepoKey: "github.com/acme/local-repo",
      queryClient: qcR13,
    });
    expect(peerInitialWsError.read).toBe("failed");
    expect(
      hasPendingTogetherDiscovery({
        sources: [
          makeSource({
            key: LOCAL_COMPUTER_ID,
            name: "This computer",
            read: "ok",
            matchedWorkspaceIds: ["ws_local_1"],
          }),
          peerInitialWsError,
        ],
        labelCatalogs: [localCat, peerLoadingCat],
        projectScoped: true,
      })
    ).toBe(false);

    // Verify Kanban Status keeps local-10h visible under R13 failed workspace refetch with cached data.
    const r13StatusHook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [
            makeSource({
              key: LOCAL_COMPUTER_ID,
              name: "This computer",
              read: "ok",
              matchedWorkspaceIds: ["ws_local_1"],
            }),
            peerCachedNoMatchRefetchError,
          ],
          scope: projectScope,
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, sortGroup: prioRef },
          labelSources: mkLabelSources([localCat, peerLoadingCat]),
        }),
      { wrapper: wrap(qcR13) }
    );
    await waitFor(() => {
      const working = r13StatusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-10h"]);
      expect(working?.loading).toBe(false);
    });
    r13StatusHook.unmount();
    qcR13.clear();

    // 3. #494 Status Together & Archive shelf with label sort under project scope:
    //    confirmed-empty peer with pending profiles/catalog does NOT hold back local-10h,
    //    while pending workspace discovery DOES hold back local-10h.
    const localSrc = makeSource({
      key: LOCAL_COMPUTER_ID,
      name: "This computer",
      read: "ok",
      matchedWorkspaceIds: ["ws_local_1"],
    });
    const peerConfirmedEmptySrc = makeSource({
      key: "cmp_peer_proj",
      name: "Peer",
      read: "ok",
      matchedWorkspaceIds: [],
      workspacesLoading: false,
      workspacesError: false,
      profilesStatus: "loading",
    });
    const peerWsPendingSrc = makeSource({
      key: "cmp_peer_proj",
      name: "Peer",
      read: "connecting",
      matchedWorkspaceIds: [],
      workspacesLoading: true,
      workspacesError: false,
      profilesStatus: "loading",
    });
    expect(resolveTogetherWorkspaceMatchState(peerConfirmedEmptySrc, true)).toBe("confirmed_empty");
    expect(resolveTogetherWorkspaceMatchState(peerWsPendingSrc, true)).toBe("pending");

    const qc3 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const statusHook = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) =>
        useTogetherBoardColumns({
          sources,
          scope: projectScope,
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
          labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, sortGroup: prioRef },
          labelSources: mkLabelSources([localCat, peerLoadingCat]),
        }),
      { initialProps: { sources: [localSrc, peerWsPendingSrc] }, wrapper: wrap(qc3) }
    );
    await waitFor(() => {
      expect(vi.mocked(fetchSessionCatalogPage)).toHaveBeenCalled();
    });
    expect(statusHook.result.current.columns?.find(c => c.id === "working")?.sessions).toEqual([]);
    expect(statusHook.result.current.columns?.find(c => c.id === "working")?.loading).toBe(true);

    // Workspaces settle with zero matches while profiles & catalog stay pending -> local shows at once!
    statusHook.rerender({ sources: [localSrc, peerConfirmedEmptySrc] });
    await waitFor(() => {
      const working = statusHook.result.current.columns?.find(c => c.id === "working");
      expect(working?.sessions.map(s => s.id)).toEqual(["local-10h"]);
      expect(working?.loading).toBe(false);
    });
    statusHook.unmount();
    qc3.clear();

    const qc4 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const shelfHook = renderHook(
      ({ sources }: { sources: ComputerSessionsSource[] }) =>
        useMultiComputerBoardShelf(
          sources,
          projectScope,
          { sort: "last_activity" },
          { profile: "default" },
          "archive",
          true,
          { ...DEFAULT_SESSION_LABEL_VIEW_STATE, sortGroup: prioRef },
          mkLabelSources([localCat, peerLoadingCat])
        ),
      { initialProps: { sources: [localSrc, peerWsPendingSrc] }, wrapper: wrap(qc4) }
    );
    expect(shelfHook.result.current?.sessions).toEqual([]);
    shelfHook.rerender({ sources: [localSrc, peerConfirmedEmptySrc] });
    await waitFor(() => {
      expect(shelfHook.result.current?.sessions.map(s => s.id)).toEqual(["local-10h"]);
    });
    shelfHook.unmount();
    qc4.clear();
  });

  it("skips cursor-chain truncation for ordinary unfiltered Together Kanban reads when head refetch shifts next_cursor (R12/#493)", async () => {
    const localSrc = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" });
    const peerSrc = makeSource({ key: "cmp_peer_r12", name: "Peer", read: "ok" });
    const mkBoardRow = (id: string, ts: string) => ({
      ...makeSession(id, ts),
      board_column: "working" as const,
    });
    const local10 = mkBoardRow("local-10", "2026-12-15T10:00:00Z");
    const peer0 = mkBoardRow("peer-0", "2026-12-15T16:00:00Z");
    const peer1 = mkBoardRow("peer-1", "2026-12-15T15:00:00Z");
    const peer2 = mkBoardRow("peer-2", "2026-12-15T14:00:00Z");
    const peer3 = mkBoardRow("peer-3", "2026-12-15T13:00:00Z");

    let headShifted = false;
    const peerCursorsRequested: Array<string | undefined> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const f = filters ?? {};
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const col = f.board_column?.[0];
      if (col && col !== "working") {
        return { sessions: [], ancestors: [], page: { has_more: false, limit: 1, total: 0 } };
      }
      if (cid === LOCAL_COMPUTER_ID) {
        return {
          sessions: [local10],
          ancestors: [],
          page: { has_more: false, limit: 1, total: 1 },
        };
      }
      peerCursorsRequested.push(f.cursor);
      if (f.cursor === "cur-2") {
        return {
          sessions: [peer2],
          ancestors: [],
          page: { has_more: true, next_cursor: "cur-3", limit: 1, total: 3 },
        };
      }
      if (f.cursor === "cur-3") {
        return {
          sessions: [peer3],
          ancestors: [],
          page: { has_more: false, limit: 1, total: 3 },
        };
      }
      if (headShifted) {
        return {
          sessions: [peer0, peer1],
          ancestors: [],
          page: { has_more: true, next_cursor: "cur-2-shifted", limit: 2, total: 4 },
        };
      }
      return {
        sessions: [peer1],
        ancestors: [],
        page: { has_more: true, next_cursor: "cur-2", limit: 1, total: 3 },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const hook = renderHook(
      () =>
        useTogetherBoardColumns({
          sources: [localSrc, peerSrc],
          scope: { kind: "all" },
          shared: { exclude_instance_main: true },
          localLens: { profile: "default" },
          sort: "last_activity",
          enabled: true,
        }),
      { wrapper: wrap(qc) }
    );

    await waitFor(() => {
      expect(
        hook.result.current.columns?.find(c => c.id === "working")?.sessions.map(s => s.id)
      ).toEqual(["peer-1"]);
    });
    act(() => hook.result.current.columns?.find(c => c.id === "working")?.loadMore());
    await waitFor(() => {
      expect(
        hook.result.current.columns?.find(c => c.id === "working")?.sessions.map(s => s.id)
      ).toEqual(["peer-1", "peer-2"]);
    });
    act(() => hook.result.current.columns?.find(c => c.id === "working")?.loadMore());
    await waitFor(() => {
      expect(
        hook.result.current.columns?.find(c => c.id === "working")?.sessions.map(s => s.id)
      ).toEqual(["peer-1", "peer-2", "peer-3", "local-10"]);
    });

    // Head refetches with a shifted next_cursor: ordinary unfiltered read keeps pages 2 & 3 visible
    // without truncating or auto-requesting cur-2-shifted!
    headShifted = true;
    await act(async () => {
      await qc.invalidateQueries();
    });
    await waitFor(() => {
      expect(
        hook.result.current.columns?.find(c => c.id === "working")?.sessions.map(s => s.id)
      ).toEqual(["peer-0", "peer-1", "peer-2", "peer-3", "local-10"]);
    });
    expect(peerCursorsRequested).not.toContain("cur-2-shifted");

    hook.unmount();
    qc.clear();
  });
});
