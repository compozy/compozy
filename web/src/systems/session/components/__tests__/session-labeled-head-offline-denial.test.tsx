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
import { useSessionsBoardPage } from "../../hooks/use-sessions-board-page";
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
          status: read === "offline" ? "offline" : "connected",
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
        name_key: options.labelName.toLowerCase(),
        color: "#EF4444",
        group_id: options.groupId,
        position: 0,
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
        onLabelViewChange: vi.fn(),
        onToggleFold: vi.fn(),
      };
      const board = makeBoardModel({ labelSources, together: true });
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

  it("Should not advance the profile head-403 epoch on a transient 503 of denied Window A before Window B finishes its valid 200 head (#749 Order 1)", async () => {
    const scopeGroupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    const makeTwoGroupCatalog = (options: {
      computerId: ComputerId;
      computerName: string;
      profileId: string;
      revision: string;
      status: SessionLabelSourceCatalog["status"];
      prefix: string;
    }): SessionLabelSourceCatalog => {
      const base = makePriorityCatalog(options);
      const scopeGroupId = `${options.prefix}-scope`;
      return {
        ...base,
        groups: [
          ...base.groups,
          { id: scopeGroupId, name: "Scope", name_key: "scope", mode: "single", position: 1 },
        ],
        labels: [
          ...base.labels,
          {
            id: `${options.prefix}-backend`,
            name: "Backend",
            name_key: "backend",
            color: "#3B82F6",
            group_id: scopeGroupId,
            position: 0,
            archived: false,
          },
        ],
      };
    };

    const localUrgent = makeLabeledSession({
      id: "sess-749-o1-loc-prio",
      name: "Local Priority O1",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
    });
    const localBackend = makeLabeledSession({
      id: "sess-749-o1-loc-scope",
      name: "Local Backend O1",
      profileName: "default",
      groupId: "lg-scope",
      labelId: "ll-backend",
      labelName: "Backend",
    });
    const workBackend = makeLabeledSession({
      id: "sess-749-o1-work-scope",
      name: "Peer Work Backend O1",
      profileName: "work",
      groupId: "pw-scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });

    const localPrioBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "ll-backend", total: 1 },
      { label_id: null, total: 0 },
    ];
    const workScopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: null, total: 0 },
    ];

    let winAWorkHeadMode: "403" | "503" = "403";
    let winA503Hits = 0;
    let releaseWinBHead: ((value: SessionCatalogPageResponse) => void) | null = null;
    let winBHeadStarted = false;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _cursor, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (filters.label_group_by === "lg-scope") {
          return makePageResponse([localBackend], "c3", {
            label_buckets: localScopeBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        return makePageResponse([localUrgent], "c3", {
          label_buckets: localPrioBuckets,
          page: {
            has_more: false,
            limit: filters.limit ?? 50,
            total: 1,
            working: 1,
            needs_you: 0,
            unit: "thread",
          },
        });
      }
      // Peer profile "work"
      if (filters.label_group_by === "pw-prio" && filters.limit === 1) {
        if (winAWorkHeadMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        winA503Hits += 1;
        throw new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" });
      }
      if (filters.label_group_by === "pw-scope" && filters.limit === 1) {
        winBHeadStarted = true;
        return await new Promise<SessionCatalogPageResponse>(resolve => {
          releaseWinBHead = resolve;
        });
      }
      if (filters.label_group_by === "pw-scope") {
        return makePageResponse(filters.label_bucket === "pw-backend" ? [workBackend] : [], "c5", {
          label_buckets: workScopeBuckets,
        });
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const buildTree = (options: { mountWinB: boolean; peerStatus: "ok" | "offline" }) => {
      const localCatalog = makeTwoGroupCatalog({
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: "default",
        revision: "c3",
        status: "ok",
        prefix: "lg",
      });
      localCatalog.labels[0]!.id = "ll-urgent";
      localCatalog.labels[1]!.id = "ll-high";
      localCatalog.labels[2]!.id = "ll-backend";
      const peerWorkCatalog = makeTwoGroupCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        status: options.peerStatus,
        prefix: "pw",
      });
      const labelSources = makeLabelSources([localCatalog, peerWorkCatalog]);
      const sources = [
        makeComputerSource(LOCAL_COMPUTER_ID, "This computer", "ok"),
        makeComputerSource(PEER_ID, "peer-box", options.peerStatus),
      ];
      const viewA = sessionListViewFixture({
        allProjects: true,
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: GROUP_REF },
        labelSources,
        setLabelView: vi.fn(),
        toggleLabelFold: vi.fn(),
      });
      const viewB = sessionListViewFixture({
        allProjects: true,
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: scopeGroupRef },
        labelSources,
        setLabelView: vi.fn(),
        toggleLabelFold: vi.fn(),
      });
      return (
        <QueryClientProvider client={queryClient}>
          <div data-testid="window-a">
            <SessionListTogetherLabelSectionsBody
              collapsedThreads={EMPTY_SET}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              scope={{ kind: "all" }}
              sessionActions={sessionLifecycleActionsFixture()}
              sources={sources}
              subagentThreads={EMPTY_SET}
              testIdPrefix="winA"
              view={viewA}
            />
          </div>
          {options.mountWinB ? (
            <div data-testid="window-b">
              <SessionListTogetherLabelSectionsBody
                collapsedThreads={EMPTY_SET}
                onSelectSession={vi.fn()}
                onThreadBranchChange={vi.fn()}
                scope={{ kind: "all" }}
                sessionActions={sessionLifecycleActionsFixture()}
                sources={sources}
                subagentThreads={EMPTY_SET}
                testIdPrefix="winB"
                view={viewB}
              />
            </div>
          ) : null}
        </QueryClientProvider>
      );
    };

    // 1. Window A (Priority) gets 403 on peer/work head.
    const { rerender } = render(buildTree({ mountWinB: false, peerStatus: "ok" }));
    await waitFor(() => {
      expect(screen.getByTestId("winA-label-head-denied")).toBeTruthy();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);
    expect(
      within(screen.getByTestId("window-a")).queryByRole("button", { name: /retry/i })
    ).toBeNull();

    // 2. Window B (Scope) starts its peer/work head fetch after A's 403 and pauses in flight.
    rerender(buildTree({ mountWinB: true, peerStatus: "ok" }));
    await waitFor(() => {
      expect(winBHeadStarted).toBe(true);
      expect(releaseWinBHead).not.toBeNull();
    });

    // 3. Window A refetches and hits transient 503 BEFORE Window B resolves (no new 403).
    winAWorkHeadMode = "503";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return (
            q.queryKey[1] === PEER_ID && f?.profile === "work" && f.label_group_by === "pw-prio"
          );
        },
      });
    });
    expect(winA503Hits).toBe(1);
    expect(screen.getByTestId("winA-label-head-denied")).toBeTruthy();
    expect(
      within(screen.getByTestId("window-a")).queryByRole("button", { name: /retry/i })
    ).toBeNull();

    // 4. Window B resolves its valid 200 head: B MUST NOT be discarded as pre-denial; B recovers
    //    online and offline while Window A keeps its local denial with zero Retry.
    await act(async () => {
      releaseWinBHead!(
        makePageResponse([workBackend], "c5", {
          label_buckets: workScopeBuckets,
          page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
        })
      );
    });
    await waitFor(() => {
      expect(screen.getByText("Peer Work Backend O1")).toBeTruthy();
      expect(screen.queryByTestId("winB-label-head-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
    expect(gateStore.isHeadDenied(PEER_ID, "work")).toBe(false);
    expect(screen.getByTestId("winA-label-head-denied")).toBeTruthy();
    expect(
      within(screen.getByTestId("window-a")).queryByRole("button", { name: /retry/i })
    ).toBeNull();

    // Offline after B's 200: Window B's cached work row stays visible, while Window A stays denied.
    rerender(buildTree({ mountWinB: true, peerStatus: "offline" }));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Backend O1")).toBeTruthy();
      expect(screen.getByTestId("winA-label-head-denied")).toBeTruthy();
    });
    expect(screen.queryByTestId("winB-label-head-denied")).toBeNull();
    expect(
      within(screen.getByTestId("window-a")).queryByRole("button", { name: /retry/i })
    ).toBeNull();
  });

  it("Should not recreate the profile head-403 veto when denied Window A fails with 503 after Window B already released it with 200 (#749 Order 2)", async () => {
    const scopeGroupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    const makeTwoGroupCatalog = (options: {
      computerId: ComputerId;
      computerName: string;
      profileId: string;
      revision: string;
      status: SessionLabelSourceCatalog["status"];
      prefix: string;
    }): SessionLabelSourceCatalog => {
      const base = makePriorityCatalog(options);
      const scopeGroupId = `${options.prefix}-scope`;
      return {
        ...base,
        groups: [
          ...base.groups,
          { id: scopeGroupId, name: "Scope", name_key: "scope", mode: "single", position: 1 },
        ],
        labels: [
          ...base.labels,
          {
            id: `${options.prefix}-backend`,
            name: "Backend",
            name_key: "backend",
            color: "#3B82F6",
            group_id: scopeGroupId,
            position: 0,
            archived: false,
          },
        ],
      };
    };

    const localUrgent = makeLabeledSession({
      id: "sess-749-o2-loc-prio",
      name: "Local Priority O2",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
    });
    const localBackend = makeLabeledSession({
      id: "sess-749-o2-loc-scope",
      name: "Local Backend O2",
      profileName: "default",
      groupId: "lg-scope",
      labelId: "ll-backend",
      labelName: "Backend",
    });
    const workBackend = makeLabeledSession({
      id: "sess-749-o2-work-scope",
      name: "Peer Work Backend O2",
      profileName: "work",
      groupId: "pw-scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });

    const localPrioBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "ll-backend", total: 1 },
      { label_id: null, total: 0 },
    ];
    const workScopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: null, total: 0 },
    ];

    let winAWorkHeadMode: "403" | "503" = "403";
    let winA503Hits = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _cursor, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (filters.label_group_by === "lg-scope") {
          return makePageResponse([localBackend], "c3", {
            label_buckets: localScopeBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        return makePageResponse([localUrgent], "c3", {
          label_buckets: localPrioBuckets,
          page: {
            has_more: false,
            limit: filters.limit ?? 50,
            total: 1,
            working: 1,
            needs_you: 0,
            unit: "thread",
          },
        });
      }
      if (filters.label_group_by === "pw-prio" && filters.limit === 1) {
        if (winAWorkHeadMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        winA503Hits += 1;
        throw new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" });
      }
      if (filters.label_group_by === "pw-scope" && filters.limit === 1) {
        return makePageResponse([workBackend], "c5", {
          label_buckets: workScopeBuckets,
          page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
        });
      }
      if (filters.label_group_by === "pw-scope") {
        return makePageResponse(filters.label_bucket === "pw-backend" ? [workBackend] : [], "c5", {
          label_buckets: workScopeBuckets,
        });
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const buildTree = (options: { mountWinB: boolean; peerStatus: "ok" | "offline" }) => {
      const localCatalog = makeTwoGroupCatalog({
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: "default",
        revision: "c3",
        status: "ok",
        prefix: "lg",
      });
      localCatalog.labels[0]!.id = "ll-urgent";
      localCatalog.labels[1]!.id = "ll-high";
      localCatalog.labels[2]!.id = "ll-backend";
      const peerWorkCatalog = makeTwoGroupCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        status: options.peerStatus,
        prefix: "pw",
      });
      const labelSources = makeLabelSources([localCatalog, peerWorkCatalog]);
      const sources = [
        makeComputerSource(LOCAL_COMPUTER_ID, "This computer", "ok"),
        makeComputerSource(PEER_ID, "peer-box", options.peerStatus),
      ];
      const viewA = sessionListViewFixture({
        allProjects: true,
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: GROUP_REF },
        labelSources,
        setLabelView: vi.fn(),
        toggleLabelFold: vi.fn(),
      });
      const viewB = sessionListViewFixture({
        allProjects: true,
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: scopeGroupRef },
        labelSources,
        setLabelView: vi.fn(),
        toggleLabelFold: vi.fn(),
      });
      return (
        <QueryClientProvider client={queryClient}>
          <div data-testid="window-a">
            <SessionListTogetherLabelSectionsBody
              collapsedThreads={EMPTY_SET}
              onSelectSession={vi.fn()}
              onThreadBranchChange={vi.fn()}
              scope={{ kind: "all" }}
              sessionActions={sessionLifecycleActionsFixture()}
              sources={sources}
              subagentThreads={EMPTY_SET}
              testIdPrefix="winA"
              view={viewA}
            />
          </div>
          {options.mountWinB ? (
            <div data-testid="window-b">
              <SessionListTogetherLabelSectionsBody
                collapsedThreads={EMPTY_SET}
                onSelectSession={vi.fn()}
                onThreadBranchChange={vi.fn()}
                scope={{ kind: "all" }}
                sessionActions={sessionLifecycleActionsFixture()}
                sources={sources}
                subagentThreads={EMPTY_SET}
                testIdPrefix="winB"
                view={viewB}
              />
            </div>
          ) : null}
        </QueryClientProvider>
      );
    };

    // 1. Window A gets 403 on peer/work head.
    const { rerender } = render(buildTree({ mountWinB: false, peerStatus: "ok" }));
    await waitFor(() => {
      expect(screen.getByTestId("winA-label-head-denied")).toBeTruthy();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // 2. Window B mounts and completes its valid 200 head, releasing the profile head-403 veto.
    rerender(buildTree({ mountWinB: true, peerStatus: "ok" }));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Backend O2")).toBeTruthy();
      expect(screen.queryByTestId("winB-label-head-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
    expect(gateStore.isHeadDenied(PEER_ID, "work")).toBe(false);

    // 3. Window A refetches and fails with transient 503 AFTER B released the veto (no new 403):
    //    MUST NOT recreate the profile veto, MUST keep Window A denied without Retry.
    winAWorkHeadMode = "503";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return (
            q.queryKey[1] === PEER_ID && f?.profile === "work" && f.label_group_by === "pw-prio"
          );
        },
      });
    });
    expect(winA503Hits).toBe(1);
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
    expect(gateStore.isHeadDenied(PEER_ID, "work")).toBe(false);
    expect(screen.getByTestId("winA-label-head-denied")).toBeTruthy();
    expect(
      within(screen.getByTestId("window-a")).queryByRole("button", { name: /retry/i })
    ).toBeNull();

    // 4. Peer goes offline: Window B's cached work row stays visible (no recreated profile veto),
    //    while Window A remains denied with zero Retry.
    rerender(buildTree({ mountWinB: true, peerStatus: "offline" }));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Backend O2")).toBeTruthy();
      expect(screen.getByTestId("winA-label-head-denied")).toBeTruthy();
    });
    expect(screen.queryByTestId("winB-label-head-denied")).toBeNull();
    expect(
      within(screen.getByTestId("window-a")).queryByRole("button", { name: /retry/i })
    ).toBeNull();
  });

  it("Should not reuse a fresh pre-denial cached head online when switching back to Priority within 5s after Scope head 403, staying denied across held fetch and 503 until fresh 200 (#759)", async () => {
    const scopeGroupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    const makeTwoGroupCatalog = (options: {
      computerId: ComputerId;
      computerName: string;
      profileId: string;
      revision: string;
      prefix: string;
    }): SessionLabelSourceCatalog => {
      const base = makePriorityCatalog({ ...options, status: "ok" });
      const scopeGroupId = `${options.prefix}-scope`;
      return {
        ...base,
        groups: [
          ...base.groups,
          { id: scopeGroupId, name: "Scope", name_key: "scope", mode: "single", position: 1 },
        ],
        labels: [
          ...base.labels,
          {
            id: `${options.prefix}-backend`,
            name: "Backend",
            name_key: "backend",
            color: "#3B82F6",
            group_id: scopeGroupId,
            position: 0,
            archived: false,
          },
        ],
      };
    };

    const localUrgentCard = makeLabeledSession({
      id: "card-759-loc-urgent",
      name: "Local Urgent 759",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
    });
    const peerWorkUrgentCard = makeLabeledSession({
      id: "card-759-work-urgent",
      name: "Peer Work Urgent 759",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const localBackendCard = makeLabeledSession({
      id: "card-759-loc-backend",
      name: "Local Backend 759",
      profileName: "default",
      groupId: "lg-scope",
      labelId: "ll-backend",
      labelName: "Backend",
    });

    const localPrioBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const workPrioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "ll-backend", total: 1 },
      { label_id: null, total: 0 },
    ];

    let workPrioHeadMode: "ok" | "held-then-503" | "ok-recovered" = "ok";
    let heldPrioStarted = false;
    let rejectHeldPrio: ((err: Error) => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _cursor, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (filters.label_group_by === "lg-scope") {
          return makePageResponse([localBackendCard], "c3", {
            label_buckets: localScopeBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        return makePageResponse(
          filters.limit === 1 || filters.label_bucket === "ll-urgent" ? [localUrgentCard] : [],
          "c3",
          {
            label_buckets: localPrioBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          }
        );
      }
      if (filters.label_group_by === "pw-scope" && filters.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (filters.label_group_by === "pw-prio" && filters.limit === 1) {
        if (workPrioHeadMode === "held-then-503") {
          heldPrioStarted = true;
          return await new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
            rejectHeldPrio = reject;
          });
        }
        return makePageResponse([peerWorkUrgentCard], "c5", {
          label_buckets: workPrioBuckets,
          page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
        });
      }
      return makePageResponse(
        filters.label_bucket === "pw-urgent" ? [peerWorkUrgentCard] : [],
        "c5",
        { label_buckets: workPrioBuckets }
      );
    });

    const queryClient = makeQueryClient();
    const localCatalog = makeTwoGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      revision: "c3",
      prefix: "lg",
    });
    localCatalog.labels[0]!.id = "ll-urgent";
    localCatalog.labels[1]!.id = "ll-high";
    localCatalog.labels[2]!.id = "ll-backend";
    const peerWorkCatalog = makeTwoGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const labelSources = makeLabelSources([localCatalog, peerWorkCatalog]);

    const buildBoard = (columnGroup: SessionLabelRef) => (
      <QueryClientProvider client={queryClient}>
        <SessionsBoardLabelColumns
          baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
          labelSources={labelSources}
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup }}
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

    // 1. Load Priority columns: peer/work head & pane succeed (fresh for 5s).
    const { rerender } = render(buildBoard(GROUP_REF));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent 759")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent 759")).toBeTruthy();
      expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("2");
    });

    // 2. Switch to Scope columns: peer/work Scope head returns 403 session_label_forbidden.
    rerender(buildBoard(scopeGroupRef));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // 3. Switch back to Priority within 5s with recovery response held: pre-denial cached 200
    //    MUST NOT show work card or work count, and zero Retry shows while denied.
    workPrioHeadMode = "held-then-503";
    rerender(buildBoard(GROUP_REF));
    await waitFor(() => {
      expect(heldPrioStarted).toBe(true);
      expect(rejectHeldPrio).not.toBeNull();
    });
    expect(screen.queryByText("Peer Work Urgent 759")).toBeNull();
    expect(screen.getByText("Local Urgent 759")).toBeTruthy();
    expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("1");
    expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    expect(screen.queryByTestId("board-label-source-error")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // 4. Held Priority recovery head fails with transient 503: still hidden, still zero Retry.
    await act(async () => {
      rejectHeldPrio!(new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" }));
    });
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent 759")).toBeNull();
    expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("1");
    expect(screen.queryByTestId("board-label-source-error")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // 5. Fresh Priority head returns complete valid 200: work card & count restore.
    workPrioHeadMode = "ok-recovered";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return (
            q.queryKey[1] === PEER_ID && f?.profile === "work" && f.label_group_by === "pw-prio"
          );
        },
      });
    });
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 759")).toBeTruthy();
      expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("2");
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
  });

  it("Should keep profile head-403 denial active when a 200 head omits an active label bucket (or omits missing-axis total), staying denied offline until a complete 200 (#761)", async () => {
    const localUrgent = makeLabeledSession({
      id: "sess-761-loc-urgent",
      name: "Local Urgent 761",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
    });
    const workUrgent = makeLabeledSession({
      id: "sess-761-work-urgent",
      name: "Peer Work Urgent 761",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const workHigh = makeLabeledSession({
      id: "sess-761-work-high",
      name: "Peer Work High 761",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-high",
      labelName: "High",
    });

    const localBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const completeWorkBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 1 },
      { label_id: null, total: 0 },
    ];
    // Incomplete: omits active label pw-high!
    const incompleteWorkBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: null, total: 0 },
    ];

    let workHeadMode: "ok" | "403" | "incomplete-200" = "ok";
    let incomplete200Hits = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _cursor, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        return makePageResponse(
          filters.limit === 1 || filters.label_bucket === "ll-urgent" ? [localUrgent] : [],
          "c3",
          {
            label_buckets: localBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          }
        );
      }
      if (filters.limit === 1) {
        if (workHeadMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (workHeadMode === "incomplete-200") {
          incomplete200Hits += 1;
          return makePageResponse([workUrgent], "c5", {
            label_buckets: incompleteWorkBuckets,
            page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
          });
        }
        return makePageResponse([workUrgent], "c5", {
          label_buckets: completeWorkBuckets,
          page: { has_more: false, limit: 1, total: 2, working: 2, needs_you: 0, unit: "thread" },
        });
      }
      if (filters.label_bucket === "pw-urgent") {
        return makePageResponse([workUrgent], "c5", { label_buckets: completeWorkBuckets });
      }
      if (filters.label_bucket === "pw-high") {
        return makePageResponse([workHigh], "c5", { label_buckets: completeWorkBuckets });
      }
      return makePageResponse([], "c5", { label_buckets: completeWorkBuckets });
    });

    const queryClient = makeQueryClient();
    const buildElement = (peerStatus: "ok" | "offline") => {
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
      const peerWorkCatalog = makePriorityCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        status: peerStatus,
        prefix: "pw",
      });
      const labelSources = makeLabelSources([localCatalog, peerWorkCatalog]);
      const sources = [
        makeComputerSource(LOCAL_COMPUTER_ID, "This computer", "ok"),
        makeComputerSource(PEER_ID, "peer-box", peerStatus),
      ];
      const view = sessionListViewFixture({
        allProjects: true,
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: GROUP_REF },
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
            testIdPrefix="s761"
            view={view}
          />
        </QueryClientProvider>
      );
    };

    // 1. Online 200 populates section pages for peer/work in QueryClient cache.
    const { rerender } = render(buildElement("ok"));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent 761")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent 761")).toBeTruthy();
      expect(screen.getByText("Peer Work High 761")).toBeTruthy();
    });
    expect(screen.getByTestId("s761-label-section-count-ll-urgent").textContent).toBe("2");
    expect(screen.getByTestId("s761-label-section-count-ll-high").textContent).toBe("1");

    // 2. peer/work head returns 403 while section pages stay in cache.
    workHeadMode = "403";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    await waitFor(() => {
      expect(screen.getByTestId("s761-label-head-denied")).toBeTruthy();
      expect(screen.queryByText("Peer Work Urgent 761")).toBeNull();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // 3. Peer answers incomplete 200 (missing active pw-high): denial MUST NOT release!
    workHeadMode = "incomplete-200";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    expect(incomplete200Hits).toBe(1);
    expect(gateStore.trackedDeniedHeadCount).toBe(1);
    expect(gateStore.isHeadDenied(PEER_ID, "work")).toBe(true);
    expect(screen.queryByText("Peer Work Urgent 761")).toBeNull();
    expect(screen.queryByText("Peer Work High 761")).toBeNull();
    expect(screen.getByTestId("s761-label-section-count-ll-urgent").textContent).toBe("1");
    expect(screen.queryByTestId("s761-label-section-ll-high")).toBeNull();
    expect(screen.getByTestId("s761-label-head-denied")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // 4. Peer goes offline with section pages kept in cache: still zero work rows or counts, no Retry.
    rerender(buildElement("offline"));
    await waitFor(() => {
      expect(screen.getByTestId("s761-label-head-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent 761")).toBeNull();
    expect(screen.queryByText("Peer Work High 761")).toBeNull();
    expect(screen.getByTestId("s761-label-section-count-ll-urgent").textContent).toBe("1");
    expect(screen.queryByTestId("s761-label-section-ll-high")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // 5. Peer reconnects and answers complete 200 (with pw-urgent, pw-high, null): work restores.
    workHeadMode = "ok";
    rerender(buildElement("ok"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 761")).toBeTruthy();
      expect(screen.getByText("Peer Work High 761")).toBeTruthy();
      expect(screen.queryByTestId("s761-label-head-denied")).toBeNull();
    });
    expect(screen.getByTestId("s761-label-section-count-ll-urgent").textContent).toBe("2");
    expect(screen.getByTestId("s761-label-section-count-ll-high").textContent).toBe("1");
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
  });

  it("Should return early on no-change set() for a denied non-head labeled page across re-renders without running purgeFamily scans (#770-1)", async () => {
    const queryClient = makeQueryClient();
    const deniedErr = new SessionApiError("session label forbidden", 403, undefined, {
      code: "session_label_forbidden",
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (_filters, _signal, computerId) => {
      if (computerId === PEER_ID) {
        throw deniedErr;
      }
      return makePageResponse([], "c1");
    });

    function BoardPageHarness({
      tick,
      onRetryFromPageOne,
    }: {
      tick: number;
      onRetryFromPageOne: () => void;
    }) {
      const page = useSessionsBoardPage(
        {
          profile: "work",
          label: ["pw-urgent"],
        },
        true,
        PEER_ID,
        { onRetryFromPageOne }
      );
      return (
        <div data-testid="s770-harness" data-tick={String(tick)}>
          {page.denied ? <span data-testid="s770-board-page-denied">Denied</span> : null}
          <span data-testid="s770-board-page-count">{page.sessions.length}</span>
        </div>
      );
    }

    const { rerender } = render(
      <QueryClientProvider client={queryClient}>
        <BoardPageHarness tick={0} onRetryFromPageOne={() => {}} />
      </QueryClientProvider>
    );

    await waitFor(() => {
      expect(screen.getByTestId("s770-board-page-denied")).toBeTruthy();
    });
    expect(screen.getByTestId("s770-board-page-count").textContent).toBe("0");

    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore).not.toBeNull();
    // Ordinary limit: 25 board page is NOT a limit: 1 head read.
    expect(gateStore.trackedDeniedHeadCount).toBe(0);

    const setSpy = vi.spyOn(gateStore, "set");
    const purgesBefore = gateStore.purgeCount;
    const epochBefore = gateStore.currentEventEpoch;

    for (const tick of [1, 2, 3]) {
      rerender(
        <QueryClientProvider client={queryClient}>
          <BoardPageHarness tick={tick} onRetryFromPageOne={() => {}} />
        </QueryClientProvider>
      );
      await waitFor(() => {
        expect(screen.getByTestId("s770-harness").getAttribute("data-tick")).toBe(String(tick));
      });
    }

    // useSessionsBoardPage's effect invoked store.set() on each of the 3 no-change re-renders.
    expect(setSpy).toHaveBeenCalledTimes(3);
    // Each no-change set() must return early at skipNoChange with zero purgeFamily runs or eventEpoch bumps (#770-1, #808-3).
    expect(gateStore.purgeCount).toBe(purgesBefore);
    expect(gateStore.currentEventEpoch).toBe(epochBefore);
    expect(screen.getByTestId("s770-board-page-denied")).toBeTruthy();
    expect(screen.getByTestId("s770-board-page-count").textContent).toBe("0");
  });

  const makeThreeGroupCatalog = (options: {
    computerId: ComputerId;
    computerName: string;
    profileId: string;
    revision: string;
    prefix: string;
  }): SessionLabelSourceCatalog => {
    const base = makePriorityCatalog({ ...options, status: "ok" });
    const scopeGroupId = `${options.prefix}-scope`;
    const teamGroupId = `${options.prefix}-team`;
    return {
      ...base,
      groups: [
        ...base.groups,
        { id: scopeGroupId, name: "Scope", name_key: "scope", mode: "single", position: 1 },
        { id: teamGroupId, name: "Team", name_key: "team", mode: "single", position: 2 },
      ],
      labels: [
        ...base.labels,
        {
          id: `${options.prefix}-backend`,
          name: "Backend",
          name_key: "backend",
          color: "#3B82F6",
          group_id: scopeGroupId,
          position: 0,
          archived: false,
        },
        {
          id: `${options.prefix}-alpha`,
          name: "Alpha",
          name_key: "alpha",
          color: "#22C55E",
          group_id: teamGroupId,
          position: 0,
          archived: false,
        },
      ],
    };
  };

  it("Should keep pre-barrier Priority head and pane hidden after Scope 403 and Team 200 release, across held fetch, 503, and offline until Priority gets its own post-barrier 200 (#776)", async () => {
    const scopeGroupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };
    const teamGroupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-team",
      fallbackGroupNameKey: "team",
      fallbackGroupMode: "single",
    };

    const localUrgentCard = makeLabeledSession({
      id: "card-776-loc-urgent",
      name: "Local Urgent 776",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
    });
    const peerWorkUrgentCard = makeLabeledSession({
      id: "card-776-work-urgent",
      name: "Peer Work Urgent 776",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const localBackendCard = makeLabeledSession({
      id: "card-776-loc-backend",
      name: "Local Backend 776",
      profileName: "default",
      groupId: "lg-scope",
      labelId: "ll-backend",
      labelName: "Backend",
    });
    const localAlphaCard = makeLabeledSession({
      id: "card-776-loc-alpha",
      name: "Local Alpha 776",
      profileName: "default",
      groupId: "lg-team",
      labelId: "ll-alpha",
      labelName: "Alpha",
    });
    const peerWorkAlphaCard = makeLabeledSession({
      id: "card-776-work-alpha",
      name: "Peer Work Alpha 776",
      profileName: "work",
      groupId: "pw-team",
      labelId: "pw-alpha",
      labelName: "Alpha",
    });

    const localPrioBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const workPrioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "ll-backend", total: 1 },
      { label_id: null, total: 0 },
    ];
    const localTeamBuckets = [
      { label_id: "ll-alpha", total: 1 },
      { label_id: null, total: 0 },
    ];
    const workTeamBuckets = [
      { label_id: "pw-alpha", total: 1 },
      { label_id: null, total: 0 },
    ];

    let workPrioHeadMode: "ok" | "held-then-503" | "ok-recovered" = "ok";
    let heldPrioStarted = false;
    let rejectHeldPrio: ((err: Error) => void) | null = null;
    let workPrioPaneFetches = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (filters.label_group_by === "lg-scope") {
          return makePageResponse([localBackendCard], "c3", {
            label_buckets: localScopeBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        if (filters.label_group_by === "lg-team") {
          return makePageResponse([localAlphaCard], "c3", {
            label_buckets: localTeamBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        return makePageResponse(
          filters.limit === 1 || filters.label_bucket === "ll-urgent" ? [localUrgentCard] : [],
          "c3",
          {
            label_buckets: localPrioBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          }
        );
      }
      if (filters.label_group_by === "pw-scope" && filters.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (filters.label_group_by === "pw-team") {
        return makePageResponse(
          filters.limit === 1 || filters.label_bucket === "pw-alpha" ? [peerWorkAlphaCard] : [],
          "c5",
          {
            label_buckets: workTeamBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          }
        );
      }
      if (filters.label_group_by === "pw-prio" && filters.limit === 1) {
        if (workPrioHeadMode === "held-then-503") {
          heldPrioStarted = true;
          return await new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
            rejectHeldPrio = reject;
          });
        }
        return makePageResponse([peerWorkUrgentCard], "c5", {
          label_buckets: workPrioBuckets,
          page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
        });
      }
      if (filters.label_bucket === "pw-urgent") {
        workPrioPaneFetches += 1;
        return makePageResponse([peerWorkUrgentCard], "c5", { label_buckets: workPrioBuckets });
      }
      return makePageResponse([], "c5", { label_buckets: workPrioBuckets });
    });

    const queryClient = makeQueryClient();
    const localCatalog = makeThreeGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      revision: "c3",
      prefix: "lg",
    });
    localCatalog.labels[0]!.id = "ll-urgent";
    localCatalog.labels[1]!.id = "ll-high";
    localCatalog.labels[2]!.id = "ll-backend";
    localCatalog.labels[3]!.id = "ll-alpha";

    const peerWorkCatalog = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });

    const labelSources = makeLabelSources([localCatalog, peerWorkCatalog]);

    const buildBoard = (columnGroup: SessionLabelRef) => (
      <QueryClientProvider client={queryClient}>
        <SessionsBoardLabelColumns
          baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
          labelSources={labelSources}
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup }}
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

    // 1. Load Priority (A): peer/work head & pane succeed (fresh for 5s).
    const { rerender } = render(buildBoard(GROUP_REF));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent 776")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent 776")).toBeTruthy();
      expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("2");
    });
    expect(workPrioPaneFetches).toBe(1);

    // 2. Switch to Scope (B): peer/work Scope head returns 403 session_label_forbidden.
    rerender(buildBoard(scopeGroupRef));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // 3. Switch to Team (C): valid 200 clears active head denial, but MUST keep the barrier.
    rerender(buildBoard(teamGroupRef));
    await waitFor(() => {
      expect(screen.getByText("Local Alpha 776")).toBeTruthy();
      expect(screen.getByText("Peer Work Alpha 776")).toBeTruthy();
      expect(screen.getByTestId("board-label-column-count-ll-alpha").textContent).toBe("2");
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);

    // 4. Switch back to Priority (A) within 5s with A held: pre-barrier cached head & pane
    //    MUST NOT show work card or count, and zero Retry shows.
    workPrioHeadMode = "held-then-503";
    rerender(buildBoard(GROUP_REF));
    await waitFor(() => {
      expect(heldPrioStarted).toBe(true);
      expect(rejectHeldPrio).not.toBeNull();
    });
    expect(screen.queryByText("Peer Work Urgent 776")).toBeNull();
    expect(screen.getByText("Local Urgent 776")).toBeTruthy();
    expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("1");
    expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    expect(screen.queryByTestId("board-label-source-error")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // 5. Held Priority fetch fails with transient 503: still hidden, zero Retry, no recreated denial.
    await act(async () => {
      rejectHeldPrio!(new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" }));
    });
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent 776")).toBeNull();
    expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("1");
    expect(screen.queryByTestId("board-label-source-error")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    expect(gateStore.trackedDeniedHeadCount).toBe(0);

    // Offline check before Priority recovers: Priority (A) is blocked by barrier, Team (C) is allowed.
    expect(
      isLabeledCatalogDeniedForOfflineFallback(
        queryClient,
        {
          profile: "work",
          limit: 1,
          label_group_by: "pw-prio",
          label_catalog_revision: "c5",
          label_view: "threads",
        },
        PEER_ID
      )
    ).toBe(true);
    expect(
      isLabeledCatalogDeniedForOfflineFallback(
        queryClient,
        {
          profile: "work",
          limit: 1,
          label_group_by: "pw-team",
          label_catalog_revision: "c5",
          label_view: "threads",
        },
        PEER_ID
      )
    ).toBe(false);

    // 6. Fresh post-barrier Priority head & pane 200: card and count restore via fresh pane fetch.
    workPrioHeadMode = "ok-recovered";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return (
            q.queryKey[1] === PEER_ID &&
            f?.profile === "work" &&
            f.label_group_by === "pw-prio" &&
            f.limit === 1
          );
        },
      });
    });
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 776")).toBeTruthy();
      expect(screen.getByTestId("board-label-column-count-ll-urgent").textContent).toBe("2");
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    });
    expect(workPrioPaneFetches).toBeGreaterThanOrEqual(2);
  });

  it("Should discard an in-flight pre-barrier Priority 200 that resolves after Scope 403 and Team 200 release, staying hidden with no Retry until a fresh post-barrier 200 (#776 in-flight)", async () => {
    const scopeGroupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };
    const teamGroupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-team",
      fallbackGroupNameKey: "team",
      fallbackGroupMode: "single",
    };

    const localUrgentCard = makeLabeledSession({
      id: "card-776f-loc-urgent",
      name: "Local Urgent 776F",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "ll-urgent",
      labelName: "Urgent",
    });
    const peerWorkUrgentCard = makeLabeledSession({
      id: "card-776f-work-urgent",
      name: "Peer Work Urgent 776F",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const localBackendCard = makeLabeledSession({
      id: "card-776f-loc-backend",
      name: "Local Backend 776F",
      profileName: "default",
      groupId: "lg-scope",
      labelId: "ll-backend",
      labelName: "Backend",
    });
    const localAlphaCard = makeLabeledSession({
      id: "card-776f-loc-alpha",
      name: "Local Alpha 776F",
      profileName: "default",
      groupId: "lg-team",
      labelId: "ll-alpha",
      labelName: "Alpha",
    });
    const peerWorkAlphaCard = makeLabeledSession({
      id: "card-776f-work-alpha",
      name: "Peer Work Alpha 776F",
      profileName: "work",
      groupId: "pw-team",
      labelId: "pw-alpha",
      labelName: "Alpha",
    });

    const localPrioBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const workPrioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "ll-backend", total: 1 },
      { label_id: null, total: 0 },
    ];
    const localTeamBuckets = [
      { label_id: "ll-alpha", total: 1 },
      { label_id: null, total: 0 },
    ];
    const workTeamBuckets = [
      { label_id: "pw-alpha", total: 1 },
      { label_id: null, total: 0 },
    ];

    let resolvePreBarrierPrio: ((res: SessionCatalogPageResponse) => void) | null = null;
    let resolvePostBarrierPrio: ((res: SessionCatalogPageResponse) => void) | null = null;
    let prioHeadCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const filters = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (filters.label_group_by === "lg-scope") {
          return makePageResponse([localBackendCard], "c3", {
            label_buckets: localScopeBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        if (filters.label_group_by === "lg-team") {
          return makePageResponse([localAlphaCard], "c3", {
            label_buckets: localTeamBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        return makePageResponse(
          filters.limit === 1 || filters.label_bucket === "ll-urgent" ? [localUrgentCard] : [],
          "c3",
          {
            label_buckets: localPrioBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          }
        );
      }
      if (filters.label_group_by === "pw-scope" && filters.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (filters.label_group_by === "pw-team") {
        return makePageResponse(
          filters.limit === 1 || filters.label_bucket === "pw-alpha" ? [peerWorkAlphaCard] : [],
          "c5",
          {
            label_buckets: workTeamBuckets,
            page: {
              has_more: false,
              limit: filters.limit ?? 50,
              total: 1,
              working: 1,
              needs_you: 0,
              unit: "thread",
            },
          }
        );
      }
      if (filters.label_group_by === "pw-prio" && filters.limit === 1) {
        prioHeadCalls += 1;
        if (prioHeadCalls === 1) {
          return await new Promise<SessionCatalogPageResponse>(resolve => {
            resolvePreBarrierPrio = resolve;
          });
        }
        return await new Promise<SessionCatalogPageResponse>(resolve => {
          resolvePostBarrierPrio = resolve;
        });
      }
      return makePageResponse(
        filters.label_bucket === "pw-urgent" ? [peerWorkUrgentCard] : [],
        "c5",
        { label_buckets: workPrioBuckets }
      );
    });

    const queryClient = makeQueryClient();
    const localCatalog = makeThreeGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      revision: "c3",
      prefix: "lg",
    });
    localCatalog.labels[0]!.id = "ll-urgent";
    localCatalog.labels[1]!.id = "ll-high";
    localCatalog.labels[2]!.id = "ll-backend";
    localCatalog.labels[3]!.id = "ll-alpha";

    const peerWorkCatalog = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });

    const labelSources = makeLabelSources([localCatalog, peerWorkCatalog]);

    const buildTwoWindows = (secondWindowGroup: SessionLabelRef | null) => (
      <QueryClientProvider client={queryClient}>
        <div data-testid="win-776f-a">
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            labelSources={labelSources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: GROUP_REF }}
            lens={{ profile: "default" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together
            workspaceNameOf={() => null}
          />
        </div>
        {secondWindowGroup ? (
          <div data-testid="win-776f-b">
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              labelSources={labelSources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: secondWindowGroup }}
              lens={{ profile: "default" }}
              onLabelViewChange={vi.fn()}
              onOpen={vi.fn()}
              onToggleFold={vi.fn()}
              scope={{ kind: "all" }}
              together
              workspaceNameOf={() => null}
            />
          </div>
        ) : null}
      </QueryClientProvider>
    );

    // 1. Window A mounts Priority: its head fetch starts and stays in-flight (observer mounted).
    const { rerender } = render(buildTwoWindows(null));
    await waitFor(() => {
      expect(resolvePreBarrierPrio).not.toBeNull();
      expect(screen.getByTestId("board-label-column-heading-ll-urgent")).toBeTruthy();
    });

    // 2. Window B mounts Scope while Window A's fetch is still in-flight: Scope gets 403 (denial + barrier).
    rerender(buildTwoWindows(scopeGroupRef));
    const winB = () => screen.getByTestId("win-776f-b");
    const winA = () => screen.getByTestId("win-776f-a");
    await waitFor(() => {
      expect(within(winB()).getByTestId("board-label-source-denied")).toBeTruthy();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // 3. Window B switches to Team (C): valid 200 clears active denial, MUST keep the barrier.
    rerender(buildTwoWindows(teamGroupRef));
    await waitFor(() => {
      expect(within(winB()).getByText("Peer Work Alpha 776F")).toBeTruthy();
      expect(within(winB()).queryByTestId("board-label-source-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);

    // 4. Window A's pre-barrier in-flight fetch (started before B's 403) now resolves with 200 AFTER
    //    C's release: barrier MUST discard it (no cached data, no work card, count 1, 0 Retry).
    expect(prioHeadCalls).toBe(1);
    await act(async () => {
      resolvePreBarrierPrio!(
        makePageResponse([peerWorkUrgentCard], "c5", {
          label_buckets: workPrioBuckets,
          page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
        })
      );
    });
    await waitFor(() => {
      expect(within(winA()).getByTestId("board-label-source-denied")).toBeTruthy();
      expect(within(winA()).getByText("Local Urgent 776F")).toBeTruthy();
    });
    const prioHeadQuery = queryClient.getQueryCache().findAll({
      predicate: q => {
        const f = q.queryKey[6] as SessionListFilters | undefined;
        return (
          q.queryKey[1] === PEER_ID &&
          f?.profile === "work" &&
          f.label_group_by === "pw-prio" &&
          f.limit === 1
        );
      },
    })[0];
    expect(prioHeadQuery?.state.data).toBeUndefined();
    expect(within(winA()).queryByText("Peer Work Urgent 776F")).toBeNull();
    expect(within(winA()).getByTestId("board-label-column-count-ll-urgent").textContent).toBe("1");
    expect(within(winA()).queryByTestId("board-label-source-error")).toBeNull();
    expect(within(winA()).queryByRole("button", { name: /retry/i })).toBeNull();

    // 5. Fresh post-barrier fetch for Window A starts after the barrier and resolves 200: restores.
    const refetchPromise = queryClient.refetchQueries({
      predicate: q => {
        const f = q.queryKey[6] as SessionListFilters | undefined;
        return (
          q.queryKey[1] === PEER_ID &&
          f?.profile === "work" &&
          f.label_group_by === "pw-prio" &&
          f.limit === 1
        );
      },
    });
    await waitFor(() => {
      expect(prioHeadCalls).toBe(2);
      expect(resolvePostBarrierPrio).not.toBeNull();
    });
    await act(async () => {
      resolvePostBarrierPrio!(
        makePageResponse([peerWorkUrgentCard], "c5", {
          label_buckets: workPrioBuckets,
          page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
        })
      );
      await refetchPromise;
    });
    await waitFor(() => {
      expect(within(winA()).getByText("Peer Work Urgent 776F")).toBeTruthy();
      expect(within(winA()).getByTestId("board-label-column-count-ll-urgent").textContent).toBe(
        "2"
      );
      expect(within(winA()).queryByTestId("board-label-source-denied")).toBeNull();
    });
  });
});
