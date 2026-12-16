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
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";

import type { DataScope } from "@/systems/workspace";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import {
  sessionCatalogPageQueryOptions,
  SESSION_BOARD_PAGE_SIZE,
} from "../../lib/session-catalog-options";
import { sessionListShelfFilters } from "../../lib/session-list-shelf";
import { sessionRowKey } from "../../lib/session-row-ref";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { ComputerSessionsSource } from "../use-computer-sessions-sources";
import {
  boardFilterSpecsForSource,
  boardFiltersForSource,
  summarizeMultiQuerySlots,
  useMultiComputerBoardShelf,
} from "../use-sessions-board-multi-pages";
import { useTogetherBoardColumns } from "../use-together-board-columns";
import { SessionsBoardLabelColumns } from "../../components/session-board/sessions-board-label-columns";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { compileLabelReadForSource } from "../../lib/session-labels-query-model";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";

function wrap(client: QueryClient) {
  return ({ children }: { children: ReactNode }) =>
    createElement(QueryClientProvider, { client }, children);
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

  it("Should send sort=label with per-source permutations in Status Together mode and advance only the limiting cursor (UT-009)", () => {
    const localCat = mkCatalog("lc3", {
      groups: [
        { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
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
      ],
    });
    const remoteCat = mkCatalog("rc3", {
      computerId: "cmp_omarchy",
      computerName: "omarchy",
      groups: [
        { id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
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
      ],
    });
    const facets = buildSharedLabelFacets([localCat, remoteCat]);
    const labelSources = {
      sources: [localCat, remoteCat],
      facets,
      bySourceKey: new Map([
        [sourceCatalogKey("local", "default"), localCat],
        [sourceCatalogKey("cmp_omarchy", "default"), remoteCat],
      ]),
      hasAnySupportedSource: true,
    };
    const labelView = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      sortGroup: { computerId: LOCAL_COMPUTER_ID, profileId: "default", id: "lg-prio" },
    };

    const localSource = makeSource({ key: LOCAL_COMPUTER_ID, name: "This computer" });
    const remoteSource = makeSource({ key: "cmp_omarchy", name: "omarchy" });
    const localSpecs = boardFilterSpecsForSource(
      localSource,
      { kind: "all" },
      { sort: "last_activity" },
      { profile: "default" },
      labelView,
      labelSources,
      true
    );
    const remoteSpecs = boardFilterSpecsForSource(
      remoteSource,
      { kind: "all" },
      { sort: "last_activity" },
      { profile: "default" },
      labelView,
      labelSources,
      true
    );

    expect(localSpecs).toHaveLength(1);
    expect(remoteSpecs).toHaveLength(1);
    expect(localSpecs[0]?.filters.sort).toBe("label");
    expect(localSpecs[0]?.filters.label_sort_group).toBe("lg-prio");
    expect(localSpecs[0]?.filters.label_sort_order).toEqual(["ll-urgent", "ll-high"]);
    expect(remoteSpecs[0]?.filters.sort).toBe("label");
    expect(remoteSpecs[0]?.filters.label_sort_group).toBe("og-prio");
    // Remote's opposing stored order [High, Urgent] is permuted to common order [Urgent, High].
    expect(remoteSpecs[0]?.filters.label_sort_order).toEqual(["ol-urgent", "ol-high"]);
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

    const refetch = vi.fn(async () => ({}));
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
});
