// Suite: Labeled head-403 offline denial across Together List, Kanban Label columns, and Kanban Status label swimlanes (#714, #717, #721, #722, #724)
// Invariant: A 403 (`session_label_forbidden`) on a `limit: 1` labeled head read keeps that
//            `(computer, profile)` denied (bounded to one entry per `(computer, profile)`) across
//            every label-constrained offline read on all three surfaces while cached section/pane/lane
//            pages and the cached label catalog remain in QueryClient, without affecting ordinary
//            unfiltered offline reads or non-denied sibling profiles, showing a denial notice with
//            no Retry button, and clearing only on a genuine post-denial 200 head for `(computer, profile)`.
// Owning layer: component (systems/session/components)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import {
  LOCAL_COMPUTER,
  makeComputerFixture,
} from "@/systems/computers/mocks/remote-computers-fixtures";
import { primaryWorkspaceFixture } from "@/systems/workspace/mocks/fixtures";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionsBoardView as SessionsBoardModel } from "../../hooks/use-sessions-board";
import type { SessionBoardColumnId, SessionBoardPayload } from "../../lib/session-board-contract";
import {
  getLabeledCatalogGateStore,
  isLabeledCatalogDeniedForOfflineFallback,
} from "../../lib/session-labeled-catalog-gate";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type {
  SessionLabelRef,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import { DEFAULT_SESSION_LABEL_VIEW_STATE } from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import { sessionListViewFixture } from "../../mocks/session-list-view-fixtures";
import { sessionLifecycleActionsFixture } from "../../mocks/session-row-fixtures";
import type { SessionCatalogPageResponse, SessionListFilters, SessionPayload } from "../../types";
import { SessionsBoard, type SessionsBoardLabelConfig } from "../session-board/sessions-board";
import { SessionsBoardLabelColumns } from "../session-board/sessions-board-label-columns";
import { SessionListTogetherLabelSectionsBody } from "../session-list/session-list-together-label-sections";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

vi.mock("@/systems/profiles", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/profiles")>();
  return {
    ...actual,
    useProfileReadScope: () => ({
      params: { profile: "default" },
      key: "profile:default",
      aggregate: false,
      destination: "default",
      scopeLabel: "default",
    }),
  };
});

const PEER_ID = "cmp_peer" as ComputerId;
const EMPTY_SET = new Set<string>();
const GROUP_REF: SessionLabelRef = {
  computerId: LOCAL_COMPUTER_ID,
  profileId: "default",
  id: "lg-prio",
  fallbackGroupName: "Priority",
  fallbackGroupNameKey: "priority",
  fallbackGroupMode: "single",
};

function makePriorityCatalog(options: {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  revision: string;
  status: SessionLabelSourceCatalog["status"];
  prefix: string;
}): SessionLabelSourceCatalog {
  const groupId = `${options.prefix}-prio`;
  return {
    computerId: options.computerId,
    computerName: options.computerName,
    profileId: options.profileId,
    profileName: options.profileId,
    revision: options.revision,
    status: options.status,
    canManage: true,
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: options.revision,
    groups: [{ id: groupId, name: "Priority", name_key: "priority", mode: "single", position: 0 }],
    labels: [
      {
        id: `${options.prefix}-urgent`,
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        group_id: groupId,
        position: 0,
        archived: false,
      },
      {
        id: `${options.prefix}-high`,
        name: "High",
        name_key: "high",
        color: "#F97316",
        group_id: groupId,
        position: 1,
        archived: false,
      },
    ],
  };
}

function makeNoPriorityCatalog(options: {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  revision: string;
  status: SessionLabelSourceCatalog["status"];
}): SessionLabelSourceCatalog {
  return {
    computerId: options.computerId,
    computerName: options.computerName,
    profileId: options.profileId,
    profileName: options.profileId,
    revision: options.revision,
    status: options.status,
    canManage: true,
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: options.revision,
    groups: [],
    labels: [],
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
  key: ComputerId,
  name: string,
  read: ComputerSessionsSource["read"]
): ComputerSessionsSource {
  const isLocal = key === LOCAL_COMPUTER_ID;
  return {
    key,
    name,
    isLocal,
    computer: isLocal
      ? LOCAL_COMPUTER
      : makeComputerFixture({
          id: key,
          name,
          status: read === "offline" ? "disconnected" : "connected",
        }),
    read,
    detail: isLocal ? "This computer" : read === "offline" ? "Offline" : "via LAN",
    canOperate: read === "ok",
    canCreate: read === "ok",
    facets: undefined,
    count: 2,
    needsYou: 0,
    working: 0,
    laterCount: 0,
    workspaces: [primaryWorkspaceFixture],
    workspacesLoading: false,
    workspacesError: false,
    matchedWorkspaceIds: [primaryWorkspaceFixture.id],
    retry: vi.fn(),
  };
}

function makeLabeledSession(options: {
  id: string;
  name: string;
  profileName: string;
  groupId: string;
  labelId: string;
  labelName: string;
  boardColumn?: SessionBoardColumnId;
  updatedAt?: string;
}): SessionBoardPayload {
  return {
    ...(primarySessionFixture as SessionBoardPayload),
    id: options.id,
    name: options.name,
    lineage: undefined,
    label_root_id: options.id,
    profile_name: options.profileName,
    board_column: options.boardColumn ?? "working",
    updated_at: options.updatedAt ?? "2026-12-16T07:00:00Z",
    session_labels: [
      {
        id: options.labelId,
        name: options.labelName,
        color: "#EF4444",
        group_id: options.groupId,
        group_name: "Priority",
        group_mode: "single",
        archived: false,
      },
    ],
  };
}

function makePageResponse(
  sessions: SessionPayload[],
  revision: string,
  overrides: Partial<SessionCatalogPageResponse> = {}
): SessionCatalogPageResponse {
  const { page: pageOverrides, ...rest } = overrides;
  return {
    sessions,
    label_catalog_revision: revision,
    page: {
      has_more: false,
      limit: 50,
      total: sessions.length,
      working: sessions.length,
      needs_you: 0,
      unit: "thread",
      ...pageOverrides,
    },
    ...rest,
  };
}

function emptyBoardShelf() {
  return {
    sessions: [],
    loading: false,
    failure: null,
    retrying: false,
    fetching: false,
    hasMore: false,
    loadingMore: false,
    loadMore: vi.fn(),
    retry: vi.fn(),
    total: 0,
    count: 0,
  };
}

function makeBoardModel(overrides: Partial<SessionsBoardModel> = {}): SessionsBoardModel {
  return {
    columns: [],
    lanes: null,
    computerBands: null,
    lanesLoading: false,
    groupBy: "none",
    groupByOptions: ["none", "project"],
    archive: emptyBoardShelf(),
    later: emptyBoardShelf(),
    workspaceNameOf: () => null,
    focusedWorkspaceId: null,
    hideAlwaysOnTop: true,
    selectionKey: "head-offline-denial-board",
    hasRemoteComputers: true,
    writableComputers: new Set([LOCAL_COMPUTER_ID, PEER_ID]),
    labelReadContext: {
      baseFilters: { exclude_instance_main: true, subagents: "exclude" },
      matchedWorkspaceIdsByComputer: new Map(),
      sort: "last_activity",
    },
    ...overrides,
  };
}

function makeQueryClient() {
  return new QueryClient({
    defaultOptions: {
      queries: { retry: false, gcTime: 10 * 60 * 1000 },
    },
  });
}

describe("Labeled head-403 offline denial across grouping surfaces (#714, #721, #724)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should keep peer work denied when offline on Together List Group by label (no label filter), exclude cached rows and counts with no Retry, keep ordinary reads untouched, and restore on reconnect 200 head", async () => {
    const localDefaultSession = makeLabeledSession({
      id: "sess-local-urgent",
      name: "Local Urgent Thread",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
      updatedAt: "2026-12-16T07:03:00Z",
    });
    const peerDefaultSession: SessionBoardPayload = {
      ...(primarySessionFixture as SessionBoardPayload),
      id: "sess-peer-default-none",
      name: "Peer Default No Priority Thread",
      lineage: undefined,
      label_root_id: "sess-peer-default-none",
      profile_name: "default",
      board_column: "working",
      updated_at: "2026-12-16T07:02:00Z",
      session_labels: [],
    };
    const peerWorkUrgent = makeLabeledSession({
      id: "sess-peer-work-urgent",
      name: "Peer Work Urgent Thread",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
      updatedAt: "2026-12-16T07:01:00Z",
    });
    const peerWorkHigh = makeLabeledSession({
      id: "sess-peer-work-high",
      name: "Peer Work High Only Thread",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-high",
      labelName: "High",
      updatedAt: "2026-12-16T07:00:00Z",
    });

    let workHeadMode: "ok" | "forbidden" = "ok";

    const localBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const peerWorkBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 1 },
      { label_id: null, total: 0 },
    ];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _cursor, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (filters.limit === 1) {
          return makePageResponse([localDefaultSession], "c3", {
            label_buckets: localBuckets,
            page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
          });
        }
        return makePageResponse(
          filters.label_bucket === "ll-urgent" ? [localDefaultSession] : [],
          "c3",
          { label_buckets: localBuckets }
        );
      }
      if (filters.profile === "default") {
        if (filters.limit === 1) {
          return makePageResponse([peerDefaultSession], "c4", {
            page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
          });
        }
        return makePageResponse([peerDefaultSession], "c4");
      }
      // Peer profile "work"
      if (filters.limit === 1) {
        if (workHeadMode === "forbidden") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([peerWorkUrgent], "c5", {
          label_buckets: peerWorkBuckets,
          page: { has_more: false, limit: 1, total: 2, working: 2, needs_you: 0, unit: "thread" },
        });
      }
      if (filters.label_bucket === "pw-urgent") {
        return makePageResponse([peerWorkUrgent], "c5", { label_buckets: peerWorkBuckets });
      }
      if (filters.label_bucket === "pw-high") {
        return makePageResponse([peerWorkHigh], "c5", { label_buckets: peerWorkBuckets });
      }
      return makePageResponse([], "c5", { label_buckets: peerWorkBuckets });
    });

    const queryClient = makeQueryClient();
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: GROUP_REF,
    };

    const buildElement = (peerStatus: "ok" | "offline") => {
      const localCatalog = makePriorityCatalog({
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: "default",
        revision: "c3",
        status: "ok",
        prefix: "lg",
      });
      // Align local label ids with ll-* for deterministic test ids
      localCatalog.labels[0]!.id = "ll-urgent";
      localCatalog.labels[1]!.id = "ll-high";
      const peerDefaultCatalog = makeNoPriorityCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "default",
        revision: "c4",
        status: peerStatus,
      });
      const peerWorkCatalog = makePriorityCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        status: peerStatus,
        prefix: "pw",
      });
      const labelSources = makeLabelSources([localCatalog, peerDefaultCatalog, peerWorkCatalog]);
      const sources = [
        makeComputerSource(LOCAL_COMPUTER_ID, "This computer", "ok"),
        makeComputerSource(PEER_ID, "peer-box", peerStatus),
      ];
      const view = sessionListViewFixture({
        allProjects: true,
        labelView,
        labelSources,
        setLabelView: vi.fn(),
        toggleLabelFold: vi.fn(),
      });
      return (
        <QueryClientProvider client={queryClient}>
          <SessionListTogetherLabelSectionsBody
            collapsedThreads={EMPTY_SET}
            onSelectSession={vi.fn()}
            onThreadBranchChange={vi.fn()}
            scope={{ kind: "all" }}
            sessionActions={sessionLifecycleActionsFixture()}
            sources={sources}
            subagentThreads={EMPTY_SET}
            testIdPrefix="sidebar"
            view={view}
          />
        </QueryClientProvider>
      );
    };

    // Phase 1: online 200 populates section pages for peer/work in QueryClient cache
    const { rerender } = render(buildElement("ok"));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent Thread")).toBeTruthy();
      expect(screen.getByText("Peer Default No Priority Thread")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent Thread")).toBeTruthy();
      expect(screen.getByText("Peer Work High Only Thread")).toBeTruthy();
    });
    expect(screen.getByTestId("sidebar-label-section-count-ll-urgent").textContent).toBe("2");
    expect(screen.getByTestId("sidebar-label-section-count-ll-high").textContent).toBe("1");
    expect(screen.getByTestId("sidebar-label-section-count-none").textContent).toBe("1");

    // Verify peer/work section pages are genuinely cached in QueryClient before the 403
    const cachedWorkPages = queryClient
      .getQueryCache()
      .getAll()
      .filter(q => {
        const filters = q.queryKey[6] as SessionListFilters | undefined;
        return (
          q.queryKey[1] === PEER_ID &&
          filters?.profile === "work" &&
          filters.limit !== 1 &&
          q.state.data !== undefined
        );
      });
    expect(cachedWorkPages.length).toBeGreaterThanOrEqual(2);

    // Phase 2: peer/work head returns 403 session_label_forbidden while cached section pages stay
    workHeadMode = "forbidden";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const filters = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && filters?.profile === "work" && filters.limit === 1;
        },
      });
    });

    await waitFor(() => {
      expect(screen.queryByText("Peer Work Urgent Thread")).toBeNull();
      expect(screen.queryByText("Peer Work High Only Thread")).toBeNull();
      expect(screen.getByTestId("sidebar-label-head-denied")).toBeTruthy();
    });
    expect(screen.getByTestId("sidebar-label-section-count-ll-urgent").textContent).toBe("1");
    expect(screen.queryByTestId("sidebar-label-section-ll-high")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // Phase 3: peer goes offline while its label catalogs stay cached (status: "offline", revision !== "")
    rerender(buildElement("offline"));
    await waitFor(() => {
      expect(screen.getByTestId("sidebar-label-head-denied")).toBeTruthy();
    });
    // Zero work rows, zero work cached count, High section does NOT resurface, zero Retry button
    expect(screen.queryByText("Peer Work Urgent Thread")).toBeNull();
    expect(screen.queryByText("Peer Work High Only Thread")).toBeNull();
    expect(screen.queryByTestId("sidebar-label-section-ll-high")).toBeNull();
    // Urgent count = 1 (local online only); work is NOT counted. Peer default cached offline row stays in No Priority
    // (offline cached counts keep a non-denied section visible without inflating live totals).
    expect(screen.getByTestId("sidebar-label-section-count-ll-urgent").textContent).toBe("1");
    expect(screen.getByTestId("sidebar-label-section-none")).toBeTruthy();
    expect(screen.getByText("Peer Default No Priority Thread")).toBeTruthy();
    expect(screen.getByTestId("sidebar-label-section-count-none").textContent).toBe("0");
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // Predicate-free label sort read for (cmp_peer, work) IS vetoed (#724); ordinary unfiltered read is NOT (_spec.md:220)
    expect(
      isLabeledCatalogDeniedForOfflineFallback(
        queryClient,
        {
          profile: "work",
          label_sort_group: "pw-prio",
          label_catalog_revision: "c5",
          label_view: "threads",
        },
        PEER_ID
      )
    ).toBe(true);
    expect(
      isLabeledCatalogDeniedForOfflineFallback(
        queryClient,
        { profile: "work", all_workspaces: true },
        PEER_ID
      )
    ).toBe(false);

    // Phase 4: peer reconnects and peer/work head returns 200 -> work rows and counts restore
    workHeadMode = "ok";
    rerender(buildElement("ok"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent Thread")).toBeTruthy();
      expect(screen.getByText("Peer Work High Only Thread")).toBeTruthy();
      expect(screen.queryByTestId("sidebar-label-head-denied")).toBeNull();
    });
    expect(screen.getByTestId("sidebar-label-section-count-ll-urgent").textContent).toBe("2");
    expect(screen.getByTestId("sidebar-label-section-count-ll-high").textContent).toBe("1");
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
  });

  it("Should keep peer work denied when offline on Kanban Label columns (no label filter), hide cached cards and counts with no Retry, and restore on reconnect 200 head", async () => {
    const localUrgentCard = makeLabeledSession({
      id: "card-local-urgent",
      name: "Local Urgent Card",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
      updatedAt: "2026-12-16T07:03:00Z",
    });
    const peerDefaultNoneCard: SessionBoardPayload = {
      ...(primarySessionFixture as SessionBoardPayload),
      id: "card-peer-default-none",
      name: "Peer Default No Priority Card",
      lineage: undefined,
      label_root_id: "card-peer-default-none",
      profile_name: "default",
      board_column: "working",
      updated_at: "2026-12-16T07:02:00Z",
      session_labels: [],
    };
    const peerWorkUrgentCard = makeLabeledSession({
      id: "card-peer-work-urgent",
      name: "Peer Work Urgent Card",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
      updatedAt: "2026-12-16T07:01:00Z",
    });

    let workHeadMode: "ok" | "forbidden" = "ok";

    const localBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const peerWorkBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _cursor, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (filters.limit === 1) {
          return makePageResponse([localUrgentCard], "c3", {
            label_buckets: localBuckets,
            page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
          });
        }
        return makePageResponse(
          filters.label_bucket === "ll-urgent" ? [localUrgentCard] : [],
          "c3",
          { label_buckets: localBuckets }
        );
      }
      if (filters.profile === "default") {
        if (filters.limit === 1) {
          return makePageResponse([peerDefaultNoneCard], "c4", {
            page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
          });
        }
        return makePageResponse([peerDefaultNoneCard], "c4");
      }
      if (filters.limit === 1) {
        if (workHeadMode === "forbidden") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([peerWorkUrgentCard], "c5", {
          label_buckets: peerWorkBuckets,
          page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
        });
      }
      return makePageResponse(
        filters.label_bucket === "pw-urgent" ? [peerWorkUrgentCard] : [],
        "c5",
        { label_buckets: peerWorkBuckets }
      );
    });

    const queryClient = makeQueryClient();
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      columnGroup: GROUP_REF,
    };

    const buildBoard = (peerStatus: "ok" | "offline") => {
      const localCatalog = makePriorityCatalog({
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: "default",
        revision: "c3",
        status: "ok",
        prefix: "lg",
      });
      localCatalog.labels[0]!.id = "ll-urgent";
      localCatalog.labels[1]!.id = "ll-high";
      const peerDefaultCatalog = makeNoPriorityCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "default",
        revision: "c4",
        status: peerStatus,
      });
      const peerWorkCatalog = makePriorityCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        status: peerStatus,
        prefix: "pw",
      });
      const labelSources = makeLabelSources([localCatalog, peerDefaultCatalog, peerWorkCatalog]);
      return (
        <QueryClientProvider client={queryClient}>
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            labelSources={labelSources}
            labelView={labelView}
            lens={{ profile: "default" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together
            workspaceNameOf={() => null}
          />
        </QueryClientProvider>
      );
    };

    // Phase 1: online 200 loads peer/work pane cards into QueryClient cache
    const { rerender } = render(buildBoard("ok"));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent Card")).toBeTruthy();
      expect(screen.getByText("Peer Default No Priority Card")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent Card")).toBeTruthy();
    });
    const urgentColumn = screen.getByTestId("board-label-column-ll-urgent");
    expect(within(urgentColumn).getByTestId("board-label-column-count-ll-urgent").textContent).toBe(
      "2"
    );

    // Confirm peer/work pane page is cached
    const cachedWorkPanes = queryClient
      .getQueryCache()
      .getAll()
      .filter(q => {
        const filters = q.queryKey[6] as SessionListFilters | undefined;
        return (
          q.queryKey[1] === PEER_ID &&
          filters?.profile === "work" &&
          filters.limit !== 1 &&
          q.state.data !== undefined
        );
      });
    expect(cachedWorkPanes.length).toBeGreaterThanOrEqual(1);

    // Phase 2: peer/work head returns 403 session_label_forbidden while pane page stays cached
    workHeadMode = "forbidden";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const filters = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && filters?.profile === "work" && filters.limit === 1;
        },
      });
    });

    await waitFor(() => {
      expect(screen.queryByText("Peer Work Urgent Card")).toBeNull();
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    expect(screen.queryByTestId("board-label-source-error")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // Phase 3: peer goes offline while its label catalogs stay cached (status: "offline", revision !== "")
    rerender(buildBoard("offline"));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    // Zero work cards, zero work count (only local online count = 1), peer default stays visible in No Priority, no Retry
    expect(screen.queryByText("Peer Work Urgent Card")).toBeNull();
    expect(screen.getByText("Peer Default No Priority Card")).toBeTruthy();
    expect(screen.getByText("Local Urgent Card")).toBeTruthy();
    expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("1");
    expect(screen.queryByTestId("board-label-source-error")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // Phase 4: peer reconnects and peer/work head returns 200 -> work cards & count restore
    workHeadMode = "ok";
    rerender(buildBoard("ok"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent Card")).toBeTruthy();
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    });
    expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("2");
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
  });

  it("Should keep peer work denied when offline on Kanban Status label swimlanes (no label filter), hide work lanes and cards with no Retry, and restore on reconnect 200 head (#721)", async () => {
    const localUrgentLaneCard = makeLabeledSession({
      id: "lane-local-urgent",
      name: "Local Urgent Lane Card",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
      boardColumn: "working",
      updatedAt: "2026-12-16T07:03:00Z",
    });
    const peerDefaultNoneLaneCard: SessionBoardPayload = {
      ...(primarySessionFixture as SessionBoardPayload),
      id: "lane-peer-default-none",
      name: "Peer Default No Priority Lane Card",
      lineage: undefined,
      label_root_id: "lane-peer-default-none",
      profile_name: "default",
      board_column: "working",
      updated_at: "2026-12-16T07:02:00Z",
      session_labels: [],
    };
    const peerWorkUrgentLaneCard = makeLabeledSession({
      id: "lane-peer-work-urgent",
      name: "Peer Work Urgent Lane Card",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
      boardColumn: "working",
      updatedAt: "2026-12-16T07:01:00Z",
    });
    const peerWorkHighOnlyCard = makeLabeledSession({
      id: "lane-peer-work-high",
      name: "Peer Work High Only Lane Card",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-high",
      labelName: "High",
      boardColumn: "working",
      updatedAt: "2026-12-16T07:00:00Z",
    });

    let workHeadMode: "ok" | "forbidden" = "ok";

    const localBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const peerWorkBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 1 },
      { label_id: null, total: 0 },
    ];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _cursor, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const isWorkingCol = filters.board_column?.includes("working") ?? false;
      if (cid === LOCAL_COMPUTER_ID) {
        if (filters.limit === 1) {
          return makePageResponse([localUrgentLaneCard], "c3", {
            label_buckets: localBuckets,
            page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
          });
        }
        return makePageResponse(
          isWorkingCol && filters.label_bucket === "ll-urgent" ? [localUrgentLaneCard] : [],
          "c3",
          {
            label_buckets: localBuckets,
            page: {
              has_more: false,
              limit: 50,
              total: isWorkingCol && filters.label_bucket === "ll-urgent" ? 1 : 0,
              working: 0,
              needs_you: 0,
              unit: "row",
            },
          }
        );
      }
      if (filters.profile === "default") {
        if (filters.limit === 1) {
          return makePageResponse([peerDefaultNoneLaneCard], "c4", {
            page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
          });
        }
        return makePageResponse(isWorkingCol ? [peerDefaultNoneLaneCard] : [], "c4", {
          page: {
            has_more: false,
            limit: 50,
            total: isWorkingCol ? 1 : 0,
            working: 0,
            needs_you: 0,
            unit: "row",
          },
        });
      }
      // Peer profile "work"
      if (filters.limit === 1) {
        if (workHeadMode === "forbidden") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([peerWorkUrgentLaneCard], "c5", {
          label_buckets: peerWorkBuckets,
          page: { has_more: false, limit: 1, total: 2, working: 2, needs_you: 0, unit: "thread" },
        });
      }
      const rows = !isWorkingCol
        ? []
        : filters.label_bucket === "pw-urgent"
          ? [peerWorkUrgentLaneCard]
          : filters.label_bucket === "pw-high"
            ? [peerWorkHighOnlyCard]
            : [];
      return makePageResponse(rows, "c5", {
        label_buckets: peerWorkBuckets,
        page: {
          has_more: false,
          limit: 50,
          total: rows.length,
          working: rows.length,
          needs_you: 0,
          unit: "row",
        },
      });
    });

    const queryClient = makeQueryClient();
    const labelView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      groupBy: GROUP_REF,
      columnGroup: null,
    };

    const buildLanes = (peerStatus: "ok" | "offline") => {
      const localCatalog = makePriorityCatalog({
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: "default",
        revision: "c3",
        status: "ok",
        prefix: "lg",
      });
      localCatalog.labels[0]!.id = "ll-urgent";
      localCatalog.labels[1]!.id = "ll-high";
      const peerDefaultCatalog = makeNoPriorityCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "default",
        revision: "c4",
        status: peerStatus,
      });
      const peerWorkCatalog = makePriorityCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        status: peerStatus,
        prefix: "pw",
      });
      const labelSources = makeLabelSources([localCatalog, peerDefaultCatalog, peerWorkCatalog]);
      const labelBoard: SessionsBoardLabelConfig = {
        scope: { kind: "all" },
        lens: { profile: "default" },
        labelView,
        labelSources,
        together: true,
        onLabelViewChange: vi.fn(),
        onToggleFold: vi.fn(),
      };
      const board = makeBoardModel({ labelSources });
      return (
        <QueryClientProvider client={queryClient}>
          <SessionsBoard board={board} labelBoard={labelBoard} onOpen={vi.fn()} />
        </QueryClientProvider>
      );
    };

    // Phase 1: online 200 loads Urgent, High, and No Priority lanes + lane pages for peer/work into cache
    const { rerender } = render(buildLanes("ok"));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent Lane Card")).toBeTruthy();
      expect(screen.getByText("Peer Default No Priority Lane Card")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent Lane Card")).toBeTruthy();
      expect(screen.getByText("Peer Work High Only Lane Card")).toBeTruthy();
    });
    expect(screen.getByTestId("sessions-board-label-lane-urgent-count").textContent).toBe("2");
    expect(screen.getByTestId("sessions-board-label-lane-high-count").textContent).toBe("1");

    // Verify peer/work lane column pages are cached in QueryClient before the 403
    const cachedWorkLanePages = queryClient
      .getQueryCache()
      .getAll()
      .filter(q => {
        const filters = q.queryKey[6] as SessionListFilters | undefined;
        return (
          q.queryKey[1] === PEER_ID &&
          filters?.profile === "work" &&
          filters.limit !== 1 &&
          q.state.data !== undefined
        );
      });
    expect(cachedWorkLanePages.length).toBeGreaterThanOrEqual(2);

    // Phase 2: peer/work head returns 403 session_label_forbidden while cached lane pages stay
    workHeadMode = "forbidden";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const filters = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && filters?.profile === "work" && filters.limit === 1;
        },
      });
    });

    await waitFor(() => {
      expect(screen.queryByText("Peer Work Urgent Lane Card")).toBeNull();
      expect(screen.queryByText("Peer Work High Only Lane Card")).toBeNull();
      expect(screen.queryByRole("region", { name: "High" })).toBeNull();
      expect(screen.getByTestId("board-label-lanes-denied")).toBeTruthy();
    });
    const deniedUrgentLane = screen.getByRole("region", { name: "Urgent" });
    expect(
      within(deniedUrgentLane).getByTestId(/sessions-board-label-lane-.*-count$/).textContent
    ).toBe("1");
    expect(screen.queryByTestId("board-label-lanes-error")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // Phase 3: peer goes offline while its label catalogs stay cached (status: "offline", revision !== "")
    rerender(buildLanes("offline"));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-lanes-denied")).toBeTruthy();
    });
    // Zero work lanes (High does NOT resurface), zero work cards, Urgent count excludes work, zero Retry
    expect(screen.queryByRole("region", { name: "High" })).toBeNull();
    expect(screen.queryByText("Peer Work Urgent Lane Card")).toBeNull();
    expect(screen.queryByText("Peer Work High Only Lane Card")).toBeNull();
    expect(screen.getByText("Local Urgent Lane Card")).toBeTruthy();
    expect(screen.getByText("Peer Default No Priority Lane Card")).toBeTruthy();
    const offlineUrgentLane = screen.getByRole("region", { name: "Urgent" });
    expect(
      within(offlineUrgentLane).getByTestId(/sessions-board-label-lane-.*-count$/).textContent
    ).toBe("1");
    expect(screen.queryByTestId("board-label-lanes-error")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // Phase 4: peer reconnects and peer/work head returns 200 -> High lane + work cards & counts restore
    workHeadMode = "ok";
    rerender(buildLanes("ok"));
    await waitFor(() => {
      expect(screen.getByRole("region", { name: "High" })).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent Lane Card")).toBeTruthy();
      expect(screen.getByText("Peer Work High Only Lane Card")).toBeTruthy();
      expect(screen.queryByTestId("board-label-lanes-denied")).toBeNull();
    });
    expect(screen.getByTestId("sessions-board-label-lane-urgent-count").textContent).toBe("2");
    expect(screen.getByTestId("sessions-board-label-lane-high-count").textContent).toBe("1");
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
  });
});
