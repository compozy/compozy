// Suite: Consumer-only head release, exact offline selector denial, Separate List barrier parity, transition-only head 403s, and transient GC cleanup (#778, #780, #782, #783, #784, #786, #789, #790, #796, #798, #799, #805, #807, #808)
// Invariant: Labeled head 403 denials are recorded only on a transition into denied from a new
//            post-release 403 response event, never from `set()` or repeated 403 polls; released
//            only by explicit consumer validation via `acceptValidatedHead` after source-specific
//            checks (never from raw 200 cache events); enforced consistently across Together List,
//            Separate List (single-profile infinite, single-profile direct, multi-profile), Kanban
//            Label columns, and Kanban Status label swimlanes online and offline; and transient
//            non-denied retryable gate entries release on GC.
// Owning layer: component (systems/session/components)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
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
import { useSessionListGroupCatalog } from "../../hooks/use-session-list-group-catalog";
import type { SessionsBoardView as SessionsBoardModel } from "../../hooks/use-sessions-board";
import type { SessionBoardColumnId, SessionBoardPayload } from "../../lib/session-board-contract";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import { getLabeledCatalogGateStore } from "../../lib/session-labeled-catalog-gate";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import { sessionLabelCatalogOptions } from "../../lib/session-labels-query-options";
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
import type { SessionListSingleBodyProps } from "../session-list/session-list-body";
import { SessionListLabelSectionsBody } from "../session-list/session-list-label-sections";
import { MultiProfileLabelSectionsBody } from "../session-list/session-list-multi-profile-label-sections";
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
const FOLDERS_STUB = {
  loading: false,
  layout: null,
  pendingEdits: [],
  byId: new Map(),
} as unknown as Parameters<typeof SessionListLabelSectionsBody>[0]["folders"];

const PRIO_REF: SessionLabelRef = {
  computerId: LOCAL_COMPUTER_ID,
  profileId: "default",
  id: "lg-prio",
  fallbackGroupName: "Priority",
  fallbackGroupNameKey: "priority",
  fallbackGroupMode: "single",
};

const SCOPE_REF: SessionLabelRef = {
  computerId: LOCAL_COMPUTER_ID,
  profileId: "default",
  id: "lg-scope",
  fallbackGroupName: "Scope",
  fallbackGroupNameKey: "scope",
  fallbackGroupMode: "single",
};

function makeQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 10 * 60 * 1000 } },
  });
}

function makeTwoGroupCatalog(options: {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  revision: string;
  prefix: string;
  status?: "ok" | "offline";
}): SessionLabelSourceCatalog {
  const prioId = `${options.prefix}-prio`;
  const scopeId = `${options.prefix}-scope`;
  return {
    computerId: options.computerId,
    computerName: options.computerName,
    profileId: options.profileId,
    profileName: options.profileId === "default" ? "Default" : "Work",
    revision: options.revision,
    status: options.status ?? "ok",
    canManage: true,
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: options.revision,
    groups: [
      { id: prioId, name: "Priority", name_key: "priority", mode: "single", position: 0 },
      { id: scopeId, name: "Scope", name_key: "scope", mode: "single", position: 1 },
    ],
    labels: [
      {
        id: `${options.prefix}-urgent`,
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        group_id: prioId,
        position: 0,
        archived: false,
      },
      {
        id: `${options.prefix}-high`,
        name: "High",
        name_key: "high",
        color: "#F97316",
        group_id: prioId,
        position: 1,
        archived: false,
      },
      {
        id: `${options.prefix}-backend`,
        name: "Backend",
        name_key: "backend",
        color: "#3B82F6",
        group_id: scopeId,
        position: 0,
        archived: false,
      },
      {
        id: `${options.prefix}-frontend`,
        name: "Frontend",
        name_key: "frontend",
        color: "#10B981",
        group_id: scopeId,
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
  status?: "ok" | "offline";
}): SessionLabelSourceCatalog {
  return {
    computerId: options.computerId,
    computerName: options.computerName,
    profileId: options.profileId,
    profileName: options.profileId === "default" ? "Default" : "Work",
    revision: options.revision,
    status: options.status ?? "ok",
    canManage: true,
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: options.revision,
    groups: [],
    labels: [],
  };
}

function makeLabelSources(sources: SessionLabelSourceCatalog[]): SessionLabelSourcesModel {
  const bySourceKey = new Map(
    sources.map(source => [sourceCatalogKey(source.computerId, source.profileId), source])
  );
  return {
    sources,
    bySourceKey,
    facets: buildSharedLabelFacets(sources),
    isLoading: false,
    hasAnySupportedSource: sources.some(
      source => source.status === "ok" || source.status === "offline"
    ),
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false as const }),
  };
}

function makeLabeledSession(options: {
  id: string;
  name: string;
  profileName: string;
  groupId?: string;
  labelId?: string;
  labelName?: string;
  boardColumn?: SessionBoardColumnId;
}): SessionBoardPayload {
  return {
    ...(primarySessionFixture as SessionBoardPayload),
    id: options.id,
    name: options.name,
    lineage: undefined,
    profile_name: options.profileName,
    board_column: options.boardColumn ?? "working",
    label_root_id: options.id,
    updated_at: "2026-12-16T07:00:00Z",
    session_labels:
      options.groupId && options.labelId
        ? [
            {
              id: options.labelId,
              group_id: options.groupId,
              name: options.labelName ?? options.labelId,
              name_key: (options.labelName ?? options.labelId).toLowerCase(),
              color: "#EF4444",
              position: 0,
              archived: false,
            },
          ]
        : [],
  };
}

function makePageResponse(
  sessions: SessionPayload[],
  revision: string,
  extra?: Partial<SessionCatalogPageResponse>
): SessionCatalogPageResponse {
  const { page: pageExtra, ...rest } = extra ?? {};
  return {
    sessions,
    page: {
      has_more: false,
      limit: 50,
      total: sessions.length,
      working: sessions.length,
      needs_you: 0,
      unit: "thread",
      ...pageExtra,
    },
    label_catalog_revision: revision,
    ...rest,
  };
}

function makeComputerSource(options: {
  computerId: ComputerId;
  name: string;
  read: "ok" | "offline";
}): ComputerSessionsSource {
  const isLocal = options.computerId === LOCAL_COMPUTER_ID;
  return {
    key: options.computerId,
    name: options.name,
    isLocal,
    computer: isLocal
      ? LOCAL_COMPUTER
      : makeComputerFixture({
          id: options.computerId,
          name: options.name,
          status: options.read === "offline" ? "offline" : "connected",
        }),
    read: options.read,
    detail: isLocal ? "This computer" : options.read === "offline" ? "Offline" : "via LAN",
    canOperate: options.read === "ok",
    canCreate: options.read === "ok",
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

function emptyBoardShelf() {
  return {
    sessions: [] as SessionBoardPayload[],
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
    selectionKey: "consumer-release-board",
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

function matchesLabel(f: SessionListFilters, labelId: string): boolean {
  return f.label_bucket === labelId || Boolean(f.label?.includes(labelId));
}

/** Real `useSessionListGroupCatalog` -> `SessionListLabelSectionsBody` harness (infinite `limit: 1` head). */
function SingleProfileListWithGroupCatalogHarness({
  computerId,
  profileId,
  groupRef,
  labelSources,
  testIdPrefix,
}: {
  computerId: ComputerId;
  profileId: string;
  groupRef: SessionLabelRef;
  labelSources: SessionLabelSourcesModel;
  testIdPrefix: string;
}) {
  const labelView: SessionLabelViewState = {
    ...DEFAULT_SESSION_LABEL_VIEW_STATE,
    groupBy: groupRef,
  };
  const baseView = sessionListViewFixture({
    aggregate: true,
    computerId,
    sort: "created",
    groupBy: "project",
    allProjects: true,
    groupFilters: { pinned: "exclude", include_labels: true },
    labelView,
    labelSources,
  });
  const sourceCatalog = labelSources.bySourceKey.get(sourceCatalogKey(computerId, profileId));
  const group = {
    key: `peer:${computerId}:${profileId}`,
    label: "Work",
    total: sourceCatalog?.status === "offline" ? 0 : 1,
    scope: { kind: "all" as const },
    lens: { profile: profileId },
    pair: null,
    computerId,
    matchedWorkspaceIds: undefined,
  };
  const { catalog } = useSessionListGroupCatalog(group, baseView, FOLDERS_STUB, "");
  const view = {
    ...baseView,
    catalog,
  };
  return (
    <SessionListLabelSectionsBody
      embedded={false}
      testIdPrefix={testIdPrefix}
      pinnedSection={null}
      threads={[]}
      folders={FOLDERS_STUB}
      filtering={false}
      normalizedFilter=""
      collapsedThreads={EMPTY_SET}
      subagentThreads={new Map()}
      onThreadBranchChange={vi.fn()}
      onSelectSession={vi.fn()}
      onNewSession={vi.fn()}
      onProjectFolderDialog={vi.fn()}
      sessionActions={sessionLifecycleActionsFixture()}
      view={view}
    />
  );
}

describe("Labeled head consumer-only release, exact offline denial, Separate List parity, transitions, and GC (#778–#808)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should keep Window A offline work cards and Status lanes hidden after Window B Scope 200 releases the profile (#778)", async () => {
    const localUrgent = makeLabeledSession({
      id: "s778-loc-urgent",
      name: "Local Urgent 778",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "lg-urgent",
      labelName: "Urgent",
    });
    const workUrgent = makeLabeledSession({
      id: "s778-work-urgent",
      name: "Peer Work Urgent 778",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const workHigh = makeLabeledSession({
      id: "s778-work-high",
      name: "Peer Work High 778",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-high",
      labelName: "High",
    });
    const localBackend = makeLabeledSession({
      id: "s778-loc-backend",
      name: "Local Backend 778",
      profileName: "default",
      groupId: "lg-scope",
      labelId: "lg-backend",
      labelName: "Backend",
    });
    const workBackend = makeLabeledSession({
      id: "s778-work-backend",
      name: "Peer Work Backend 778",
      profileName: "work",
      groupId: "pw-scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });

    const localPrioBuckets = [
      { label_id: "lg-urgent", total: 1 },
      { label_id: "lg-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const workPrioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 1 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "lg-backend", total: 1 },
      { label_id: "lg-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];
    const workScopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let workPrioMode: "ok" | "403" | "503" = "ok";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const f = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const colOk = !f.board_column || f.board_column.includes("working");
      if (cid === LOCAL_COMPUTER_ID) {
        if (f.label_group_by === "lg-scope") {
          const rows =
            f.limit === 1 || (colOk && matchesLabel(f, "lg-backend")) ? [localBackend] : [];
          return makePageResponse(rows, "c3", { label_buckets: localScopeBuckets });
        }
        const rows = f.limit === 1 || (colOk && matchesLabel(f, "lg-urgent")) ? [localUrgent] : [];
        return makePageResponse(rows, "c3", { label_buckets: localPrioBuckets });
      }
      if (f.label_group_by === "pw-scope") {
        const rows = f.limit === 1 || (colOk && matchesLabel(f, "pw-backend")) ? [workBackend] : [];
        return makePageResponse(rows, "c5", { label_buckets: workScopeBuckets });
      }
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        if (workPrioMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (workPrioMode === "503") {
          throw new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" });
        }
        return makePageResponse([workUrgent], "c5", { label_buckets: workPrioBuckets });
      }
      if (colOk && matchesLabel(f, "pw-urgent")) {
        return makePageResponse([workUrgent], "c5", { label_buckets: workPrioBuckets });
      }
      if (colOk && matchesLabel(f, "pw-high")) {
        return makePageResponse([workHigh], "c5", { label_buckets: workPrioBuckets });
      }
      return makePageResponse([], "c5", { label_buckets: workPrioBuckets });
    });

    // --- Part A: Kanban Label columns ---
    const qcCols = makeQueryClient();
    const buildCols = (peerStatus: "ok" | "offline", mountB: boolean) => {
      const sources = makeLabelSources([
        makeTwoGroupCatalog({
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          revision: "c3",
          prefix: "lg",
        }),
        makeTwoGroupCatalog({
          computerId: PEER_ID,
          computerName: "peer-box",
          profileId: "work",
          revision: "c5",
          prefix: "pw",
          status: peerStatus,
        }),
      ]);
      return (
        <QueryClientProvider client={qcCols}>
          <div data-testid="win-778-cols-a">
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: PRIO_REF }}
              lens={{ profile: "default" }}
              onLabelViewChange={vi.fn()}
              onOpen={vi.fn()}
              onToggleFold={vi.fn()}
              scope={{ kind: "all" }}
              together
              workspaceNameOf={() => null}
            />
          </div>
          {mountB ? (
            <div data-testid="win-778-cols-b">
              <SessionsBoardLabelColumns
                baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
                labelSources={sources}
                labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: SCOPE_REF }}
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
    };

    const colsRender = render(buildCols("ok", false));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-778-cols-a")).getByText("Peer Work Urgent 778")
      ).toBeTruthy();
    });

    // Window A Priority head gets 403.
    workPrioMode = "403";
    await act(async () => {
      await qcCols.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.label_group_by === "pw-prio" && f.limit === 1;
        },
      });
    });
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-778-cols-a")).getByTestId("board-label-source-denied")
      ).toBeTruthy();
    });

    // Window B Scope gets 200 and releases profile denial.
    colsRender.rerender(buildCols("ok", true));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-778-cols-b")).getByText("Peer Work Backend 778")
      ).toBeTruthy();
    });
    const colsGate = getLabeledCatalogGateStore(qcCols)!;
    expect(colsGate.trackedDeniedHeadCount).toBe(0);

    // Window A gets 503 (keeps selector denied), then peer disconnects (offline).
    workPrioMode = "503";
    await act(async () => {
      await qcCols.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.label_group_by === "pw-prio" && f.limit === 1;
        },
      });
    });
    colsRender.rerender(buildCols("offline", true));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-778-cols-a")).getByTestId("board-label-source-denied")
      ).toBeTruthy();
    });
    expect(
      within(screen.getByTestId("win-778-cols-a")).queryByText("Peer Work Urgent 778")
    ).toBeNull();
    expect(
      within(screen.getByTestId("win-778-cols-a")).queryByRole("button", { name: /retry/i })
    ).toBeNull();
    expect(
      within(screen.getByTestId("win-778-cols-b")).getByText("Peer Work Backend 778")
    ).toBeTruthy();
    colsRender.unmount();

    // --- Part B: Kanban Status label swimlanes ---
    workPrioMode = "ok";
    const qcLanes = makeQueryClient();
    const peerWorkLaneCatalog = makeTwoGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    qcLanes.setQueryData(sessionLabelCatalogOptions("work", PEER_ID).queryKey, {
      revision: peerWorkLaneCatalog.revision,
      groups: [...peerWorkLaneCatalog.groups],
      labels: [...peerWorkLaneCatalog.labels],
    });
    const buildLanes = (peerStatus: "ok" | "offline", mountB: boolean) => {
      const sources = makeLabelSources([
        makeTwoGroupCatalog({
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          revision: "c3",
          prefix: "lg",
        }),
        makeTwoGroupCatalog({
          computerId: PEER_ID,
          computerName: "peer-box",
          profileId: "work",
          revision: "c5",
          prefix: "pw",
          status: peerStatus,
        }),
      ]);
      const makeCfg = (groupBy: SessionLabelRef): SessionsBoardLabelConfig => ({
        scope: { kind: "all" },
        lens: { profile: "default" },
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy, columnGroup: null },
        labelSources: sources,
        onLabelViewChange: vi.fn(),
        onToggleFold: vi.fn(),
      });
      const board = makeBoardModel({ labelSources: sources, together: true });
      return (
        <QueryClientProvider client={qcLanes}>
          <div data-testid="win-778-lanes-a">
            <SessionsBoard board={board} labelBoard={makeCfg(PRIO_REF)} onOpen={vi.fn()} />
          </div>
          {mountB ? (
            <div data-testid="win-778-lanes-b">
              <SessionsBoard board={board} labelBoard={makeCfg(SCOPE_REF)} onOpen={vi.fn()} />
            </div>
          ) : null}
        </QueryClientProvider>
      );
    };

    const lanesRender = render(buildLanes("ok", false));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-778-lanes-a")).getByText("Peer Work High 778")
      ).toBeTruthy();
      expect(
        within(screen.getByTestId("win-778-lanes-a")).getByTestId(
          "sessions-board-label-lane-high-count"
        )
      ).toBeTruthy();
    });

    // Window A Priority head gets 403.
    workPrioMode = "403";
    await act(async () => {
      await qcLanes.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.label_group_by === "pw-prio" && f.limit === 1;
        },
      });
    });
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-778-lanes-a")).getByTestId("board-label-lanes-denied")
      ).toBeTruthy();
    });

    // Window B Scope gets 200 -> releases global profile denial.
    lanesRender.rerender(buildLanes("ok", true));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-778-lanes-b")).getByText("Peer Work Backend 778")
      ).toBeTruthy();
      expect(
        within(screen.getByTestId("win-778-lanes-b")).queryByTestId("board-label-lanes-denied")
      ).toBeNull();
    });
    expect(getLabeledCatalogGateStore(qcLanes)!.trackedDeniedHeadCount).toBe(0);

    // Window A gets 503, then peer disconnects (offline): A hides work-only High lane with 0 Retry, B stays available.
    workPrioMode = "503";
    await act(async () => {
      await qcLanes.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.label_group_by === "pw-prio" && f.limit === 1;
        },
      });
    });
    lanesRender.rerender(buildLanes("offline", true));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-778-lanes-a")).getByTestId("board-label-lanes-denied")
      ).toBeTruthy();
    });
    expect(
      within(screen.getByTestId("win-778-lanes-a")).queryByTestId(
        "sessions-board-label-lane-high-count"
      )
    ).toBeNull();
    expect(
      within(screen.getByTestId("win-778-lanes-a")).queryByText("Peer Work High 778")
    ).toBeNull();
    expect(
      within(screen.getByTestId("win-778-lanes-a")).queryByRole("button", { name: /retry/i })
    ).toBeNull();
    expect(
      within(screen.getByTestId("win-778-lanes-b")).getByText("Peer Work Backend 778")
    ).toBeTruthy();
  });

  it("Should keep profile head denial on Multi-profile Separate List when incomplete 200 omits active High (QueryClient seeded via sessionLabelCatalogOptions, no meta) and never reject valid non-head section pages (#780, #783, #799)", async () => {
    const defUnlabeled = makeLabeledSession({
      id: "s780-def-none",
      name: "Default NoAxis 780",
      profileName: "default",
    });
    const workUrgent = makeLabeledSession({
      id: "s780-work-urgent",
      name: "Peer Work Urgent 780",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const workHigh = makeLabeledSession({
      id: "s780-work-high",
      name: "Peer Work High 780",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-high",
      labelName: "High",
    });

    const completeWorkBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 1 },
      { label_id: null, total: 0 },
    ];
    const incompleteWorkBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: null, total: 0 },
    ];

    let workHeadMode: "ok" | "403" | "incomplete-200" = "ok";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, _computerId) => {
      const f = query as SessionListFilters;
      if (f.profile === "default") {
        return makePageResponse([defUnlabeled], "c3", {
          page: {
            has_more: false,
            limit: f.limit ?? 50,
            total: 1,
            working: 1,
            needs_you: 0,
            unit: "thread",
          },
        });
      }
      if (f.limit === 1) {
        if (workHeadMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (workHeadMode === "incomplete-200") {
          return makePageResponse([workUrgent], "c5", { label_buckets: incompleteWorkBuckets });
        }
        return makePageResponse([workUrgent], "c5", { label_buckets: completeWorkBuckets });
      }
      // `#799`: Non-head section page omits active `pw-high` from `label_buckets` (valid generic
      // non-head section page; expected-active-label-IDs check runs ONLY on `limit: 1` heads).
      if (matchesLabel(f, "pw-urgent")) {
        return makePageResponse([workUrgent], "c5", { label_buckets: incompleteWorkBuckets });
      }
      if (matchesLabel(f, "pw-high")) {
        return makePageResponse([workHigh], "c5", { label_buckets: incompleteWorkBuckets });
      }
      return makePageResponse([], "c5", { label_buckets: incompleteWorkBuckets });
    });

    const queryClient = makeQueryClient();
    const peerDefaultCat = makeNoPriorityCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "default",
      revision: "c3",
    });
    const peerWorkCat = makeTwoGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });

    // Seed real active catalog key via sessionLabelCatalogOptions (the extra "active" segment).
    queryClient.setQueryData(sessionLabelCatalogOptions("work", PEER_ID).queryKey, {
      revision: peerWorkCat.revision,
      groups: [...peerWorkCat.groups],
      labels: [...peerWorkCat.labels],
    });

    const peerPrioRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };

    const buildBody = (peerStatus: "ok" | "offline") => {
      const dCat = { ...peerDefaultCat, status: peerStatus };
      const wCat = { ...peerWorkCat, status: peerStatus };
      const sources = makeLabelSources([dCat, wCat]);
      const facet = sources.facets.find(f => f.anchor?.id === "pw-prio");
      const view = sessionListViewFixture({
        aggregate: true,
        sort: "created",
        groupFilters: { pinned: "exclude" },
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: peerPrioRef },
        labelSources: sources,
      });
      const bodyProps: SessionListSingleBodyProps = {
        view,
        threads: [],
        folders: FOLDERS_STUB,
        pinnedSection: null,
        filtering: false,
        normalizedFilter: "",
        collapsedThreads: EMPTY_SET,
        subagentThreads: new Map(),
        onThreadBranchChange: vi.fn(),
        onSelectSession: vi.fn(),
        onNewSession: vi.fn(),
        onProjectFolderDialog: vi.fn(),
        sessionActions: sessionLifecycleActionsFixture(),
        testIdPrefix: "s780",
      };
      return (
        <QueryClientProvider client={queryClient}>
          <MultiProfileLabelSectionsBody
            props={bodyProps}
            dataScope={{ kind: "all" }}
            computerId={PEER_ID}
            groupRef={peerPrioRef}
            labelSources={sources}
            facet={facet}
            containerClass="flex flex-col"
          />
        </QueryClientProvider>
      );
    };

    // 1. Load Priority sections online (also proves #799: valid first section pages without label_buckets succeed).
    const { rerender } = render(buildBody("ok"));
    await waitFor(() => {
      expect(screen.getByText("Default NoAxis 780")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent 780")).toBeTruthy();
      expect(screen.getByText("Peer Work High 780")).toBeTruthy();
    });

    // 2. Work head returns 403.
    workHeadMode = "403";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    await waitFor(() => {
      expect(gateStore.trackedDeniedHeadCount).toBe(1);
    });

    // 3. Work answers incomplete 200 (omitting active pw-high): MUST stay denied, 0 Retry!
    workHeadMode = "incomplete-200";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    await waitFor(() => {
      expect(screen.getByTestId("s780-label-groups-denied")).toBeTruthy();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(1);
    expect(screen.queryByText("Peer Work Urgent 780")).toBeNull();
    expect(screen.queryByText("Peer Work High 780")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // 4. Peer goes offline: still 0 work rows and 0 Retry.
    rerender(buildBody("offline"));
    await waitFor(() => {
      expect(screen.getByTestId("s780-label-groups-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent 780")).toBeNull();
    expect(screen.queryByText("Peer Work High 780")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // 5. Reconnect with complete 200: consumer validates and releases denial; work rows restore.
    workHeadMode = "ok";
    rerender(buildBody("ok"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 780")).toBeTruthy();
      expect(screen.getByText("Peer Work High 780")).toBeTruthy();
      expect(screen.queryByTestId("s780-label-groups-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
  });

  it("Should keep profile head denial after Kanban 403 when Separate List Scope infinite limit=1 head returns incomplete 200, across offline until complete 200 (#782, #783)", async () => {
    const workUrgent = makeLabeledSession({
      id: "s782-work-urgent",
      name: "Peer Work Urgent 782",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const workBackend = makeLabeledSession({
      id: "s782-work-backend",
      name: "Peer Work Backend 782",
      profileName: "work",
      groupId: "pw-scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });

    const prioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const incompleteScopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: null, total: 0 },
    ];
    const completeScopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let kanbanPrioMode: "ok" | "403" = "ok";
    let listScopeMode: "incomplete-200" | "complete-200" = "incomplete-200";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, _computerId) => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-prio") {
        if (f.limit === 1 && kanbanPrioMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse(
          f.limit === 1 || matchesLabel(f, "pw-urgent") ? [workUrgent] : [],
          "c5",
          { label_buckets: prioBuckets }
        );
      }
      if (f.label_group_by === "pw-scope") {
        const buckets =
          listScopeMode === "incomplete-200" ? incompleteScopeBuckets : completeScopeBuckets;
        return makePageResponse(
          f.limit === 1 || matchesLabel(f, "pw-backend") ? [workBackend] : [],
          "c5",
          { label_buckets: buckets }
        );
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const peerPrioRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };
    const peerScopeRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    const buildApp = (mode: "kanban" | "list-online" | "list-offline") => {
      const cat = makeTwoGroupCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        prefix: "pw",
        status: mode === "list-offline" ? "offline" : "ok",
      });
      const sources = makeLabelSources([cat]);
      return (
        <QueryClientProvider client={queryClient}>
          {mode === "kanban" ? (
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={PEER_ID}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: peerPrioRef }}
              lens={{ profile: "work" }}
              onLabelViewChange={vi.fn()}
              onOpen={vi.fn()}
              onToggleFold={vi.fn()}
              scope={{ kind: "all" }}
              together={false}
              workspaceNameOf={() => null}
            />
          ) : (
            <SingleProfileListWithGroupCatalogHarness
              computerId={PEER_ID}
              profileId="work"
              groupRef={peerScopeRef}
              labelSources={sources}
              testIdPrefix="s782"
            />
          )}
        </QueryClientProvider>
      );
    };

    // 1. Preload Priority on Kanban, then trigger Kanban head 403.
    const { rerender } = render(buildApp("kanban"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 782")).toBeTruthy();
    });
    kanbanPrioMode = "403";
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.label_group_by === "pw-prio" && f.limit === 1;
        },
      });
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    await waitFor(() => {
      expect(gateStore.trackedDeniedHeadCount).toBe(1);
    });

    // 2. Open Separate List on Scope (infinite limit=1 query): incomplete 200 omits active pw-frontend.
    //    MUST NOT release profile denial, MUST show denied note and 0 Retry.
    rerender(buildApp("list-online"));
    await waitFor(() => {
      expect(screen.getByTestId("s782-label-groups-denied")).toBeTruthy();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(1);
    expect(screen.queryByText("Peer Work Backend 782")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // 3. Peer goes offline: still denied, 0 work rows, 0 Retry.
    rerender(buildApp("list-offline"));
    await waitFor(() => {
      expect(screen.getByTestId("s782-label-groups-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent 782")).toBeNull();
    expect(screen.queryByText("Peer Work Backend 782")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // 4. Complete 200 on Separate List Scope releases denial and renders Backend section.
    listScopeMode = "complete-200";
    rerender(buildApp("list-online"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Backend 782")).toBeTruthy();
      expect(screen.queryByTestId("s782-label-groups-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
  });

  it("Should block pre-denial cached Priority head on Separate List (1-profile, 2-profile) and keep Kanban + List in agreement across held fetch and 503 until fresh 200 (#784, #796, #798)", async () => {
    const defUrgent = makeLabeledSession({
      id: "s784-def-urgent",
      name: "Default Urgent 784",
      profileName: "default",
      groupId: "pd-prio",
      labelId: "pd-urgent",
      labelName: "Urgent",
    });
    const workUrgent = makeLabeledSession({
      id: "s784-work-urgent",
      name: "Peer Work Urgent 784",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const defBuckets = [
      { label_id: "pd-urgent", total: 1 },
      { label_id: "pd-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const workPrioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];

    let workPrioMode: "ok" | "held-then-503" | "recovered" = "ok";
    let teamAttempts = 0;
    let emptySibling = false;
    const heldRejects: Array<(err: Error) => void> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, _computerId) => {
      const f = query as SessionListFilters;
      if (f.profile === "default") {
        if (emptySibling) return makePageResponse([], "c3");
        return makePageResponse(
          f.limit === 1 || matchesLabel(f, "pd-urgent") ? [defUrgent] : [],
          "c3",
          { label_buckets: defBuckets }
        );
      }
      if (f.label_group_by === "pw-team" && f.limit === 1) {
        teamAttempts += 1;
        if (teamAttempts === 1) {
          return await new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
            heldRejects.push(reject);
          });
        }
      }
      if ((f.label_group_by === "pw-scope" || f.label_group_by === "pw-team") && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        if (workPrioMode === "held-then-503") {
          return await new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
            heldRejects.push(reject);
          });
        }
        return makePageResponse([workUrgent], "c5", { label_buckets: workPrioBuckets });
      }
      return makePageResponse(matchesLabel(f, "pw-urgent") ? [workUrgent] : [], "c5", {
        label_buckets: workPrioBuckets,
      });
    });

    // --- Part A: 1-profile Separate List (useSessionListGroupCatalog -> useSessionCatalog) + Kanban agreement ---
    const qc1 = makeQueryClient();
    const workCat = makeTwoGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources1 = makeLabelSources([workCat]);
    const workPrioRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };
    const workScopeRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    const buildTwoWin = (listGroup: SessionLabelRef, mountKey = 1) => (
      <QueryClientProvider client={qc1}>
        <div data-testid="win-784-list">
          <SingleProfileListWithGroupCatalogHarness
            key={`list-${mountKey}`}
            computerId={PEER_ID}
            profileId="work"
            groupRef={listGroup}
            labelSources={sources1}
            testIdPrefix="s784-one"
          />
        </div>
        <div data-testid="win-784-kanban">
          <SessionsBoardLabelColumns
            key={`kanban-${mountKey}`}
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sources1}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: workPrioRef }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        </div>
      </QueryClientProvider>
    );

    const r1 = render(buildTwoWin(workPrioRef));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-784-list")).getByText("Peer Work Urgent 784")
      ).toBeTruthy();
      expect(
        within(screen.getByTestId("win-784-kanban")).getByText("Peer Work Urgent 784")
      ).toBeTruthy();
    });

    // Switch List to Scope -> 403 denies (PEER_ID, work) and `#825` resets Kanban's active Priority
    // head (held): BOTH List and Kanban hide work with 0 Retry.
    workPrioMode = "held-then-503";
    r1.rerender(buildTwoWin(workScopeRef));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-784-list")).getByTestId("s784-one-label-groups-denied")
      ).toBeTruthy();
      expect(
        within(screen.getByTestId("win-784-kanban")).getByTestId("board-label-source-denied")
      ).toBeTruthy();
    });
    expect(
      within(screen.getByTestId("win-784-kanban")).queryByText("Peer Work Urgent 784")
    ).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // Return List to Priority within 5s with recovery held -> then 503 -> then remount 200.
    const heldBeforeListReturn = heldRejects.length;
    r1.rerender(buildTwoWin(workPrioRef));
    await waitFor(() => {
      expect(heldRejects.length).toBeGreaterThan(heldBeforeListReturn);
    });
    expect(
      within(screen.getByTestId("win-784-list")).getByTestId("s784-one-label-groups-denied")
    ).toBeTruthy();
    expect(
      within(screen.getByTestId("win-784-list")).queryByText("Peer Work Urgent 784")
    ).toBeNull();
    expect(
      within(screen.getByTestId("win-784-kanban")).queryByText("Peer Work Urgent 784")
    ).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    await act(async () => {
      while (heldRejects.length > 0) {
        heldRejects.shift()!(
          new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" })
        );
      }
    });
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-784-list")).getByTestId("s784-one-label-groups-denied")
      ).toBeTruthy();
    });
    expect(
      within(screen.getByTestId("win-784-list")).queryByText("Peer Work Urgent 784")
    ).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // Production remount recovery trigger (zero queryClient.refetchQueries):
    workPrioMode = "recovered";
    r1.rerender(buildTwoWin(workPrioRef, 2));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-784-list")).getByText("Peer Work Urgent 784")
      ).toBeTruthy();
      expect(
        within(screen.getByTestId("win-784-kanban")).getByText("Peer Work Urgent 784")
      ).toBeTruthy();
    });
    r1.unmount();

    // --- Part B: 2-profile Separate List (MultiProfileLabelSectionsBody) ---
    workPrioMode = "ok";
    heldRejects.length = 0;
    const qc2 = makeQueryClient();
    const defCat = makeNoPriorityCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "default",
      revision: "c3",
    });
    emptySibling = true;
    const teamRef: SessionLabelRef = {
      ...workScopeRef,
      id: "pw-team",
      fallbackGroupName: "Team",
      fallbackGroupNameKey: "team",
    };
    const sources2 = makeLabelSources([
      defCat,
      {
        ...workCat,
        groups: [
          ...workCat.groups,
          { id: teamRef.id, name: "Team", name_key: "team", mode: "single", position: 2 },
        ],
        labels: [
          ...workCat.labels,
          {
            ...workCat.labels[0]!,
            id: "pw-alpha",
            group_id: teamRef.id,
            name: "Alpha",
            name_key: "alpha",
          },
        ],
      },
    ]);
    const buildMulti = (groupRef: SessionLabelRef, mountKey = 1) => {
      const facet = sources2.facets.find(f => f.anchor?.id === groupRef.id);
      const view = sessionListViewFixture({
        aggregate: true,
        sort: "created",
        groupFilters: { pinned: "exclude" },
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: groupRef },
        labelSources: sources2,
      });
      return (
        <QueryClientProvider client={qc2}>
          <MultiProfileLabelSectionsBody
            key={mountKey}
            props={{
              view,
              threads: [],
              folders: FOLDERS_STUB,
              pinnedSection: null,
              filtering: false,
              normalizedFilter: "",
              collapsedThreads: EMPTY_SET,
              subagentThreads: new Map(),
              onThreadBranchChange: vi.fn(),
              onSelectSession: vi.fn(),
              onNewSession: vi.fn(),
              onProjectFolderDialog: vi.fn(),
              sessionActions: sessionLifecycleActionsFixture(),
              testIdPrefix: "s784-multi",
            }}
            dataScope={{ kind: "all" }}
            computerId={PEER_ID}
            groupRef={groupRef}
            labelSources={sources2}
            facet={facet}
            containerClass="flex flex-col"
          />
        </QueryClientProvider>
      );
    };

    const r2 = render(buildMulti(workPrioRef));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 784")).toBeTruthy();
    });
    r2.rerender(buildMulti(workScopeRef));
    await waitFor(() => {
      expect(screen.getByTestId("s784-multi-label-groups-denied")).toBeTruthy();
    });
    workPrioMode = "held-then-503";
    r2.rerender(buildMulti(workPrioRef));
    await waitFor(() => {
      expect(heldRejects.length).toBeGreaterThan(0);
    });
    expect(screen.queryByText("Peer Work Urgent 784")).toBeNull();
    expect(screen.getByTestId("s784-multi-label-groups-denied")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    await act(async () => {
      while (heldRejects.length > 0) {
        heldRejects.shift()!(
          new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" })
        );
      }
    });
    await waitFor(() => {
      expect(screen.getByTestId("s784-multi-label-groups-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent 784")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    workPrioMode = "recovered";
    r2.rerender(buildMulti(workPrioRef, 2));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 784")).toBeTruthy();
      expect(screen.queryByTestId("s784-multi-label-groups-denied")).toBeNull();
    });

    // Priority restored profile access. Team has no cached head or selector denial.
    r2.rerender(buildMulti(teamRef, 2));
    await waitFor(() => expect(heldRejects).toHaveLength(1));
    expect(screen.getByTestId("session-list-skeleton")).toBeVisible();
    expect(screen.queryByText(/No matching sessions in Team/i)).toBeNull();
    expect(screen.queryByTestId("s784-multi-label-groups-denied")).toBeNull();
    await act(async () => {
      heldRejects.shift()!(
        new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" })
      );
    });
    const retry = await screen.findByRole("button", { name: /retry/i });
    expect(teamAttempts).toBe(1);
    expect(screen.queryByTestId("s784-multi-label-groups-denied")).toBeNull();
    expect(screen.queryByText("Peer Work Urgent 784")).toBeNull();
    fireEvent.click(retry);
    expect(await screen.findByTestId("s784-multi-label-groups-denied")).toBeTruthy();
    expect(teamAttempts).toBe(2);
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
  });

  it("Should keep healthy Window B visible across 3 repeated 403 poll cycles of already-denied Window A without flicker (#786, #787, #807-2)", async () => {
    const localUrgent = makeLabeledSession({
      id: "s786-loc-urgent",
      name: "Local Urgent 786",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "lg-urgent",
      labelName: "Urgent",
    });
    const localBackend = makeLabeledSession({
      id: "s786-loc-backend",
      name: "Local Backend 786",
      profileName: "default",
      groupId: "lg-scope",
      labelId: "lg-backend",
      labelName: "Backend",
    });
    const workBackend = makeLabeledSession({
      id: "s786-work-backend",
      name: "Peer Work Backend 786",
      profileName: "work",
      groupId: "pw-scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });

    const localPrioBuckets = [
      { label_id: "lg-urgent", total: 1 },
      { label_id: "lg-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "lg-backend", total: 1 },
      { label_id: "lg-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];
    const workScopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let prio403Count = 0;
    let scope200Count = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const f = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (f.label_group_by === "lg-scope") {
          return makePageResponse(
            f.limit === 1 || f.label_bucket === "lg-backend" ? [localBackend] : [],
            "c3",
            { label_buckets: localScopeBuckets }
          );
        }
        return makePageResponse(
          f.limit === 1 || f.label_bucket === "lg-urgent" ? [localUrgent] : [],
          "c3",
          { label_buckets: localPrioBuckets }
        );
      }
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        prio403Count += 1;
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        scope200Count += 1;
        return makePageResponse([workBackend], "c5", { label_buckets: workScopeBuckets });
      }
      return makePageResponse(f.label_bucket === "pw-backend" ? [workBackend] : [], "c5", {
        label_buckets: workScopeBuckets,
      });
    });

    const queryClient = makeQueryClient();
    const sources = makeLabelSources([
      makeTwoGroupCatalog({
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: "default",
        revision: "c3",
        prefix: "lg",
      }),
      makeTwoGroupCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        prefix: "pw",
      }),
    ]);
    const compSources = [
      makeComputerSource({ computerId: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" }),
      makeComputerSource({ computerId: PEER_ID, name: "peer-box", read: "ok" }),
    ];

    const makeView = (groupBy: SessionLabelRef) =>
      sessionListViewFixture({
        sort: "created",
        groupFilters: { pinned: "exclude" },
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy },
        labelSources: sources,
      });

    const buildWindows = (mountB: boolean) => (
      <QueryClientProvider client={queryClient}>
        <div data-testid="win-786-a">
          <SessionListTogetherLabelSectionsBody
            sources={compSources}
            scope={{ kind: "all" }}
            view={makeView(PRIO_REF)}
            selection={undefined}
            collapsedThreads={EMPTY_SET}
            subagentThreads={new Map()}
            onThreadBranchChange={vi.fn()}
            onSelectSession={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            testIdPrefix="s786-a"
          />
        </div>
        {mountB ? (
          <div data-testid="win-786-b">
            <SessionListTogetherLabelSectionsBody
              sources={compSources}
              scope={{ kind: "all" }}
              view={makeView(SCOPE_REF)}
              selection={undefined}
              collapsedThreads={EMPTY_SET}
              subagentThreads={new Map()}
              onThreadBranchChange={vi.fn()}
              onSelectSession={vi.fn()}
              sessionActions={sessionLifecycleActionsFixture()}
              testIdPrefix="s786-b"
            />
          </div>
        ) : null}
      </QueryClientProvider>
    );

    const winA = () => screen.getByTestId("win-786-a");
    const winB = () => screen.getByTestId("win-786-b");
    const gateStore = getLabeledCatalogGateStore(queryClient)!;

    // Cycle 1: A gets 403 FIRST (setting profile denial + barrier), then B mounts and gets 200 (releasing profile).
    const r786 = render(buildWindows(false));
    await waitFor(() => {
      expect(within(winA()).getByTestId("s786-a-label-head-denied")).toBeTruthy();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    r786.rerender(buildWindows(true));
    await waitFor(() => {
      expect(within(winB()).getByText("Peer Work Backend 786")).toBeTruthy();
      expect(within(winB()).queryByTestId("s786-b-label-head-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);

    // Cycles 2 & 3: A polls 403 again BEFORE B polls 200. Check B BETWEEN responses: ZERO flicker!
    for (const cycle of [2, 3]) {
      const prevA = prio403Count;
      await act(async () => {
        await queryClient.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as SessionListFilters | undefined;
            return q.queryKey[1] === PEER_ID && f?.label_group_by === "pw-prio" && f.limit === 1;
          },
        });
      });
      expect(prio403Count).toBeGreaterThan(prevA);
      // Immediately after A's repeated 403 (before B's next 200!): B MUST STILL show work!
      expect(gateStore.trackedDeniedHeadCount).toBe(0);
      expect(within(winB()).getByText("Peer Work Backend 786")).toBeTruthy();
      expect(within(winB()).queryByTestId("s786-b-label-head-denied")).toBeNull();
      expect(within(winA()).getByTestId("s786-a-label-head-denied")).toBeTruthy();
      expect(within(winA()).queryByRole("button", { name: /retry/i })).toBeNull();

      const prevB = scope200Count;
      await act(async () => {
        await queryClient.refetchQueries({
          predicate: q => {
            const f = q.queryKey[6] as SessionListFilters | undefined;
            return q.queryKey[1] === PEER_ID && f?.label_group_by === "pw-scope" && f.limit === 1;
          },
        });
      });
      expect(scope200Count).toBeGreaterThan(prevB);
      expect(within(winB()).getByText("Peer Work Backend 786")).toBeTruthy();
      expect(within(winA()).getByTestId("s786-a-label-head-denied")).toBeTruthy();
      expect(within(winA()).queryByRole("button", { name: /retry/i })).toBeNull();
      expect(cycle).toBeGreaterThanOrEqual(2);
    }
  });

  it("Should not re-record profile head denial when Window A Separate List remounts with cached 403 after Window B Scope 200 released it (#805-1, #807-1)", async () => {
    const workBackend = makeLabeledSession({
      id: "s807-work-backend",
      name: "Peer Work Backend 807",
      profileName: "work",
      groupId: "pw-scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });
    const workScopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let scopeHeadFetches = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, _computerId) => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "pw-scope") {
        if (f.limit === 1) scopeHeadFetches += 1;
        return makePageResponse(
          f.limit === 1 || f.label_bucket === "pw-backend" ? [workBackend] : [],
          "c5",
          { label_buckets: workScopeBuckets }
        );
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const workCat = makeTwoGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([workCat]);
    const workPrioRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };
    const workScopeRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    const buildApp = (listMountKey: number | null, mountKanban: boolean) => (
      <QueryClientProvider client={queryClient}>
        {listMountKey !== null ? (
          <div data-testid="win-807-a">
            <SingleProfileListWithGroupCatalogHarness
              key={listMountKey}
              computerId={PEER_ID}
              profileId="work"
              groupRef={workPrioRef}
              labelSources={sources}
              testIdPrefix="s807-a"
            />
          </div>
        ) : null}
        {mountKanban ? (
          <div data-testid="win-807-b">
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={PEER_ID}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: workScopeRef }}
              lens={{ profile: "work" }}
              onLabelViewChange={vi.fn()}
              onOpen={vi.fn()}
              onToggleFold={vi.fn()}
              scope={{ kind: "all" }}
              together={false}
              workspaceNameOf={() => null}
            />
          </div>
        ) : null}
      </QueryClientProvider>
    );

    // 1. Window A Separate List Priority head gets 403.
    const { rerender } = render(buildApp(1, false));
    await waitFor(() => {
      expect(screen.getByTestId("s807-a-label-groups-denied")).toBeTruthy();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // 2. Unmount Window A; mount Window B Kanban Scope -> valid 200 releases (PEER_ID, work).
    rerender(buildApp(null, true));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-807-b")).getByText("Peer Work Backend 807")
      ).toBeTruthy();
      expect(
        within(screen.getByTestId("win-807-b")).queryByTestId("board-label-source-denied")
      ).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
    const scopeFetchesBeforeRemount = scopeHeadFetches;

    // 3. Remount Window A with its cached 403 (set() runs with stored 403 error):
    //    MUST NOT re-record profile denial; Window B keeps work visible with ZERO refetch!
    rerender(buildApp(2, true));
    await waitFor(() => {
      expect(screen.getByTestId("s807-a-label-groups-denied")).toBeTruthy();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
    expect(scopeHeadFetches).toBe(scopeFetchesBeforeRemount);
    expect(within(screen.getByTestId("win-807-b")).getByText("Peer Work Backend 807")).toBeTruthy();
    expect(
      within(screen.getByTestId("win-807-b")).queryByTestId("board-label-source-denied")
    ).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
  });

  it("Should release transient retryable gate state on GC after incomplete or invalid non-403 populations while retaining real 403 denials (#789)", async () => {
    const queryClient = makeQueryClient();
    const gateStore = getLabeledCatalogGateStore(queryClient)!;

    // 1. Run 3 search populations returning incomplete 200 heads (no 403) + 1 non-403 generic invalid
    //    contract creating a transient retryable gate entry, plus 1 real 403 denial.
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, _computerId) => {
      const f = query as SessionListFilters;
      if (f.q === "denied-pop") {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.q === "invalid-contract-pop") {
        // Missing `label_buckets` on a `label_group_by` page triggers a transient retryable gate.
        return {
          sessions: [],
          page: { has_more: false, limit: 50, total: 0, working: 0, needs_you: 0, unit: "thread" },
          label_catalog_revision: "c5",
        };
      }
      // Incomplete buckets (missing pw-high) on a limit=1 head with no 403.
      return makePageResponse([], "c5", {
        label_buckets: [
          { label_id: "pw-urgent", total: 0 },
          { label_id: null, total: 0 },
        ],
      });
    });

    for (const q of ["search-1", "search-2", "search-3"]) {
      await queryClient.fetchQuery(
        sessionCatalogPageQueryOptions(
          {
            profile: "work",
            q,
            limit: 1,
            label_group_by: "pw-prio",
            label_catalog_revision: "c5",
            label_view: "threads",
          },
          undefined,
          PEER_ID
        )
      );
    }
    await queryClient.fetchQuery(
      sessionCatalogPageQueryOptions(
        {
          profile: "work",
          q: "invalid-contract-pop",
          limit: 50,
          label_group_by: "pw-prio",
          label_catalog_revision: "c5",
          label_view: "threads",
        },
        undefined,
        PEER_ID
      )
    );
    await expect(
      queryClient.fetchQuery(
        sessionCatalogPageQueryOptions(
          {
            profile: "work",
            q: "denied-pop",
            limit: 50,
            label: ["pw-urgent"],
            label_catalog_revision: "c5",
            label_view: "threads",
          },
          undefined,
          PEER_ID
        )
      )
    ).rejects.toThrow();

    // Before GC: both the transient retryable entry and the real 403 denial exist.
    expect(gateStore.trackedEntryCount).toBe(2);
    expect(gateStore.trackedPrefixCount).toBe(2);
    expect(gateStore.trackedErrorCount).toBe(2);

    // 2. GC removes all inactive queries: transient retryable state MUST clear, real 403 stays retained.
    queryClient.removeQueries();
    expect(gateStore.trackedEntryCount).toBe(1);
    expect(gateStore.trackedPrefixCount).toBe(1);
    expect(gateStore.trackedErrorCount).toBe(1);
    expect(
      gateStore.getForFilters(
        {
          profile: "work",
          q: "denied-pop",
          limit: 50,
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
          label_view: "threads",
        },
        PEER_ID
      )?.kind
    ).toBe("denied");
    expect(
      gateStore.getForFilters(
        {
          profile: "work",
          q: "invalid-contract-pop",
          limit: 50,
          label_group_by: "pw-prio",
          label_catalog_revision: "c5",
          label_view: "threads",
        },
        PEER_ID
      )
    ).toBeNull();
  });

  it("Should keep missing-axis peer without Priority denied across 200 omitting page.total and offline until explicit total (including 0) on Together List, Label columns, and Status lanes (#790, #808-2)", async () => {
    const localUrgent = makeLabeledSession({
      id: "s790-loc-urgent",
      name: "Local Urgent 790",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "lg-urgent",
      labelName: "Urgent",
    });
    const workUnlabeled = makeLabeledSession({
      id: "s790-work-none",
      name: "Peer Work NoAxis 790",
      profileName: "work",
    });

    const localPrioBuckets = [
      { label_id: "lg-urgent", total: 1 },
      { label_id: "lg-high", total: 0 },
      { label_id: null, total: 0 },
    ];

    let workHeadMode: "ok-1" | "403" | "missing-total-200" | "ok-0" = "ok-1";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const f = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const colOk = !f.board_column || f.board_column.includes("working");
      if (cid === LOCAL_COMPUTER_ID) {
        return makePageResponse(
          f.limit === 1 || (colOk && matchesLabel(f, "lg-urgent")) ? [localUrgent] : [],
          "c3",
          { label_buckets: localPrioBuckets }
        );
      }
      if (f.limit === 1) {
        if (workHeadMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (workHeadMode === "missing-total-200") {
          return {
            sessions: [],
            page: { has_more: false, limit: 1, working: 0, needs_you: 0, unit: "thread" },
            label_catalog_revision: "c5",
          };
        }
        if (workHeadMode === "ok-0") {
          return {
            sessions: [],
            page: {
              has_more: false,
              limit: 1,
              total: 0,
              working: 0,
              needs_you: 0,
              unit: "thread",
            },
            label_catalog_revision: "c5",
          };
        }
        return makePageResponse([workUnlabeled], "c5", {
          page: { has_more: false, limit: 1, total: 1, working: 1, needs_you: 0, unit: "thread" },
        });
      }
      return makePageResponse(colOk && workHeadMode !== "ok-0" ? [workUnlabeled] : [], "c5");
    });

    // --- Surface 1: Together List ---
    const qcList = makeQueryClient();
    const buildList = (peerStatus: "ok" | "offline") => {
      const sources = makeLabelSources([
        makeTwoGroupCatalog({
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          revision: "c3",
          prefix: "lg",
        }),
        makeNoPriorityCatalog({
          computerId: PEER_ID,
          computerName: "peer-box",
          profileId: "work",
          revision: "c5",
          status: peerStatus,
        }),
      ]);
      return (
        <QueryClientProvider client={qcList}>
          <SessionListTogetherLabelSectionsBody
            sources={[
              makeComputerSource({
                computerId: LOCAL_COMPUTER_ID,
                name: "This computer",
                read: "ok",
              }),
              makeComputerSource({ computerId: PEER_ID, name: "peer-box", read: peerStatus }),
            ]}
            scope={{ kind: "all" }}
            view={sessionListViewFixture({
              sort: "created",
              groupFilters: { pinned: "exclude" },
              labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: PRIO_REF },
              labelSources: sources,
            })}
            selection={undefined}
            collapsedThreads={EMPTY_SET}
            subagentThreads={new Map()}
            onThreadBranchChange={vi.fn()}
            onSelectSession={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            testIdPrefix="s790-list"
          />
        </QueryClientProvider>
      );
    };

    const listRender = render(buildList("ok"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work NoAxis 790")).toBeTruthy();
      expect(screen.getByTestId("s790-list-label-section-count-none").textContent).toBe("1");
    });

    workHeadMode = "403";
    await act(async () => {
      await qcList.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    const listGate = getLabeledCatalogGateStore(qcList)!;
    await waitFor(() => {
      expect(listGate.trackedDeniedHeadCount).toBe(1);
    });

    // 200 omitting page.total MUST NOT release denial (0 work rows, 0 Retry).
    workHeadMode = "missing-total-200";
    await act(async () => {
      await qcList.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    await waitFor(() => {
      expect(screen.getByTestId("s790-list-label-head-denied")).toBeTruthy();
    });
    expect(listGate.trackedDeniedHeadCount).toBe(1);
    expect(screen.queryByText("Peer Work NoAxis 790")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // Offline: still hidden, 0 Retry.
    listRender.rerender(buildList("offline"));
    await waitFor(() => {
      expect(screen.getByTestId("s790-list-label-head-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work NoAxis 790")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // Explicit page.total: 0 releases denial cleanly.
    workHeadMode = "ok-0";
    listRender.rerender(buildList("ok"));
    await waitFor(() => {
      expect(screen.queryByTestId("s790-list-label-head-denied")).toBeNull();
    });
    expect(listGate.trackedDeniedHeadCount).toBe(0);
    listRender.unmount();

    // --- Surface 2: Kanban Label columns missing-total ---
    workHeadMode = "ok-1";
    const qcCols = makeQueryClient();
    const buildCols = (peerStatus: "ok" | "offline") => (
      <QueryClientProvider client={qcCols}>
        <SessionsBoardLabelColumns
          baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
          labelSources={makeLabelSources([
            makeTwoGroupCatalog({
              computerId: LOCAL_COMPUTER_ID,
              computerName: "This computer",
              profileId: "default",
              revision: "c3",
              prefix: "lg",
            }),
            makeNoPriorityCatalog({
              computerId: PEER_ID,
              computerName: "peer-box",
              profileId: "work",
              revision: "c5",
              status: peerStatus,
            }),
          ])}
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: PRIO_REF }}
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
    const colsRender = render(buildCols("ok"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work NoAxis 790")).toBeTruthy();
    });
    workHeadMode = "403";
    await act(async () => {
      await qcCols.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    workHeadMode = "missing-total-200";
    await act(async () => {
      await qcCols.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    expect(getLabeledCatalogGateStore(qcCols)!.trackedDeniedHeadCount).toBe(1);
    expect(screen.queryByText("Peer Work NoAxis 790")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    // Offline while denied -> stays hidden with 0 Retry, then reconnect online with ok-0 (production trigger).
    colsRender.rerender(buildCols("offline"));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work NoAxis 790")).toBeNull();
    workHeadMode = "ok-0";
    colsRender.rerender(buildCols("ok"));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    });
    expect(getLabeledCatalogGateStore(qcCols)!.trackedDeniedHeadCount).toBe(0);
    colsRender.unmount();

    // --- Surface 3: Kanban Status label swimlanes missing-total ---
    workHeadMode = "ok-1";
    const qcLanes = makeQueryClient();
    const buildLanes = (peerStatus: "ok" | "offline" = "ok") => {
      const sources = makeLabelSources([
        makeTwoGroupCatalog({
          computerId: LOCAL_COMPUTER_ID,
          computerName: "This computer",
          profileId: "default",
          revision: "c3",
          prefix: "lg",
        }),
        makeNoPriorityCatalog({
          computerId: PEER_ID,
          computerName: "peer-box",
          profileId: "work",
          revision: "c5",
          status: peerStatus,
        }),
      ]);
      const labelBoard: SessionsBoardLabelConfig = {
        scope: { kind: "all" },
        lens: { profile: "default" },
        labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: PRIO_REF, columnGroup: null },
        labelSources: sources,
        onLabelViewChange: vi.fn(),
        onToggleFold: vi.fn(),
      };
      return (
        <QueryClientProvider client={qcLanes}>
          <SessionsBoard
            board={makeBoardModel({ labelSources: sources, together: true })}
            labelBoard={labelBoard}
            onOpen={vi.fn()}
          />
        </QueryClientProvider>
      );
    };
    const lanesRender = render(buildLanes());
    await waitFor(() => {
      expect(screen.getByTestId("sessions-board-label-lane-none-count").textContent).toBe("1");
    });
    workHeadMode = "403";
    await act(async () => {
      await qcLanes.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    workHeadMode = "missing-total-200";
    await act(async () => {
      await qcLanes.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    await waitFor(() => {
      expect(screen.getByTestId("board-label-lanes-denied")).toBeTruthy();
    });
    expect(getLabeledCatalogGateStore(qcLanes)!.trackedDeniedHeadCount).toBe(1);
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
    lanesRender.rerender(buildLanes("offline"));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-lanes-denied")).toBeTruthy();
    });
    workHeadMode = "ok-0";
    lanesRender.rerender(buildLanes("ok"));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-lanes-denied")).toBeNull();
    });
    expect(getLabeledCatalogGateStore(qcLanes)!.trackedDeniedHeadCount).toBe(0);
    lanesRender.unmount();
  });

  it("Should block fresh pre-denial cached Priority head online on Together List and Kanban Status label swimlanes across held fetch and 503 until fresh 200 (#808-1)", async () => {
    const localUrgent = makeLabeledSession({
      id: "s808-loc-urgent",
      name: "Local Urgent 808",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "lg-urgent",
      labelName: "Urgent",
    });
    const workUrgent = makeLabeledSession({
      id: "s808-work-urgent",
      name: "Peer Work Urgent 808",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const localBackend = makeLabeledSession({
      id: "s808-loc-backend",
      name: "Local Backend 808",
      profileName: "default",
      groupId: "lg-scope",
      labelId: "lg-backend",
      labelName: "Backend",
    });

    const localPrioBuckets = [
      { label_id: "lg-urgent", total: 1 },
      { label_id: "lg-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const workPrioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "lg-backend", total: 1 },
      { label_id: "lg-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let workPrioMode: "ok" | "held-then-503" | "recovered" = "ok";
    let rejectHeld: ((err: Error) => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const f = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      const colOk = !f.board_column || f.board_column.includes("working");
      if (cid === LOCAL_COMPUTER_ID) {
        if (f.label_group_by === "lg-scope") {
          return makePageResponse(
            f.limit === 1 || (colOk && matchesLabel(f, "lg-backend")) ? [localBackend] : [],
            "c3",
            { label_buckets: localScopeBuckets }
          );
        }
        return makePageResponse(
          f.limit === 1 || (colOk && matchesLabel(f, "lg-urgent")) ? [localUrgent] : [],
          "c3",
          { label_buckets: localPrioBuckets }
        );
      }
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        if (workPrioMode === "held-then-503") {
          return await new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
            rejectHeld = reject;
          });
        }
        return makePageResponse([workUrgent], "c5", { label_buckets: workPrioBuckets });
      }
      return makePageResponse(colOk && matchesLabel(f, "pw-urgent") ? [workUrgent] : [], "c5", {
        label_buckets: workPrioBuckets,
      });
    });

    const labelSources = makeLabelSources([
      makeTwoGroupCatalog({
        computerId: LOCAL_COMPUTER_ID,
        computerName: "This computer",
        profileId: "default",
        revision: "c3",
        prefix: "lg",
      }),
      makeTwoGroupCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        prefix: "pw",
      }),
    ]);

    // --- Together List ---
    const qcList = makeQueryClient();
    const compSources = [
      makeComputerSource({ computerId: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" }),
      makeComputerSource({ computerId: PEER_ID, name: "peer-box", read: "ok" }),
    ];
    const buildTogether = (groupBy: SessionLabelRef, mountKey = 1) => (
      <QueryClientProvider client={qcList}>
        <SessionListTogetherLabelSectionsBody
          key={mountKey}
          sources={compSources}
          scope={{ kind: "all" }}
          view={sessionListViewFixture({
            sort: "created",
            groupFilters: { pinned: "exclude" },
            labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy },
            labelSources,
          })}
          selection={undefined}
          collapsedThreads={EMPTY_SET}
          subagentThreads={new Map()}
          onThreadBranchChange={vi.fn()}
          onSelectSession={vi.fn()}
          sessionActions={sessionLifecycleActionsFixture()}
          testIdPrefix="s808-list"
        />
      </QueryClientProvider>
    );

    const listR = render(buildTogether(PRIO_REF));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 808")).toBeTruthy();
      expect(screen.getByTestId("s808-list-label-section-count-lg-urgent").textContent).toBe("2");
    });
    listR.rerender(buildTogether(SCOPE_REF));
    await waitFor(() => {
      expect(screen.getByTestId("s808-list-label-head-denied")).toBeTruthy();
    });
    workPrioMode = "held-then-503";
    listR.rerender(buildTogether(PRIO_REF));
    await waitFor(() => {
      expect(rejectHeld).not.toBeNull();
    });
    expect(screen.queryByText("Peer Work Urgent 808")).toBeNull();
    expect(screen.getByTestId("s808-list-label-section-count-lg-urgent").textContent).toBe("1");
    expect(screen.getByTestId("s808-list-label-head-denied")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    await act(async () => {
      rejectHeld!(new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" }));
    });
    expect(screen.queryByText("Peer Work Urgent 808")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    workPrioMode = "recovered";
    listR.rerender(buildTogether(PRIO_REF, 2));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent 808")).toBeTruthy();
      expect(screen.getByTestId("s808-list-label-section-count-lg-urgent").textContent).toBe("2");
    });
    listR.unmount();

    // --- Kanban Status label swimlanes (`#831-(4)`: assert work card visible/absent/restored) ---
    workPrioMode = "ok";
    rejectHeld = null;
    const qcLanes = makeQueryClient();
    const buildLanes = (groupBy: SessionLabelRef, mountKey = 1) => (
      <QueryClientProvider client={qcLanes}>
        <SessionsBoard
          key={mountKey}
          board={makeBoardModel({ labelSources, together: true })}
          labelBoard={{
            scope: { kind: "all" },
            lens: { profile: "default" },
            labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy, columnGroup: null },
            labelSources,
            onLabelViewChange: vi.fn(),
            onToggleFold: vi.fn(),
          }}
          onOpen={vi.fn()}
        />
      </QueryClientProvider>
    );

    const urgentLaneCount = () =>
      within(screen.getByRole("region", { name: "Urgent" })).getByTestId(
        /sessions-board-label-lane-.*-count$/
      ).textContent;

    const lanesR = render(buildLanes(PRIO_REF));
    await waitFor(() => {
      expect(urgentLaneCount()).toBe("2");
      expect(screen.getByText("Peer Work Urgent 808")).toBeTruthy();
    });
    lanesR.rerender(buildLanes(SCOPE_REF));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-lanes-denied")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent 808")).toBeNull();
    workPrioMode = "held-then-503";
    lanesR.rerender(buildLanes(PRIO_REF));
    await waitFor(() => {
      expect(rejectHeld).not.toBeNull();
    });
    expect(urgentLaneCount()).toBe("1");
    expect(screen.queryByText("Peer Work Urgent 808")).toBeNull();
    expect(screen.getByTestId("board-label-lanes-denied")).toBeTruthy();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    await act(async () => {
      rejectHeld!(new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" }));
    });
    expect(urgentLaneCount()).toBe("1");
    expect(screen.queryByText("Peer Work Urgent 808")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    workPrioMode = "recovered";
    lanesR.rerender(buildLanes(PRIO_REF, 2));
    await waitFor(() => {
      expect(urgentLaneCount()).toBe("2");
      expect(screen.getByText("Peer Work Urgent 808")).toBeTruthy();
      expect(screen.queryByTestId("board-label-lanes-denied")).toBeNull();
    });
  });

  it("Should exclude pre-barrier cached pages offline even after a post-barrier head validates with High=0 on Multi-profile Separate List and Together List (#814, #816)", async () => {
    const defUnlabeled = makeLabeledSession({
      id: "s814-def-none",
      name: "Default NoAxis 814",
      profileName: "default",
    });
    const localUrgent = makeLabeledSession({
      id: "s814-loc-urgent",
      name: "Local Urgent 814",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "lg-urgent",
      labelName: "Urgent",
    });
    const workUrgent = makeLabeledSession({
      id: "s814-work-urgent",
      name: "Peer Work Urgent 814",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    // Exclusive to pre-barrier High page: absent from EVERY response after the 403!
    const workHighPreBarrierOnly = makeLabeledSession({
      id: "s814-work-high-pre-only",
      name: "Peer Work High PreBarrier 814",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-high",
      labelName: "High",
    });

    const localBuckets = [
      { label_id: "lg-urgent", total: 1 },
      { label_id: "lg-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const preBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 1 },
      { label_id: null, total: 0 },
    ];
    const postBucketsHighZero = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];

    let workPhase: "pre" | "403" | "post-head-hold-pages" = "pre";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const f = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        return makePageResponse(
          f.limit === 1 || matchesLabel(f, "lg-urgent") ? [localUrgent] : [],
          "c3",
          { label_buckets: localBuckets }
        );
      }
      if (f.profile === "default") {
        return makePageResponse([defUnlabeled], "c3", {
          page: {
            has_more: false,
            limit: f.limit ?? 50,
            total: 1,
            working: 1,
            needs_you: 0,
            unit: "thread",
          },
        });
      }
      if (f.limit === 1) {
        if (workPhase === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (workPhase === "post-head-hold-pages") {
          return makePageResponse([], "c5", { label_buckets: postBucketsHighZero });
        }
        return makePageResponse([workUrgent], "c5", { label_buckets: preBuckets });
      }
      if (workPhase === "post-head-hold-pages") {
        // Hold page refetches so we go offline BEFORE any work page refetches post-barrier.
        return await new Promise<SessionCatalogPageResponse>(() => undefined);
      }
      if (matchesLabel(f, "pw-urgent")) {
        return makePageResponse([workUrgent], "c5", { label_buckets: preBuckets });
      }
      if (matchesLabel(f, "pw-high")) {
        return makePageResponse([workHighPreBarrierOnly], "c5", { label_buckets: preBuckets });
      }
      return makePageResponse([], "c5", { label_buckets: preBuckets });
    });

    // --- Part A: Multi-profile Separate List (adapting #780) ---
    const qcMulti = makeQueryClient();
    const peerDefaultCat = makeNoPriorityCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "default",
      revision: "c3",
    });
    const peerWorkCat = makeTwoGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    qcMulti.setQueryData(sessionLabelCatalogOptions("work", PEER_ID).queryKey, {
      revision: peerWorkCat.revision,
      groups: [...peerWorkCat.groups],
      labels: [...peerWorkCat.labels],
    });
    const peerPrioRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };
    const buildMulti = (peerStatus: "ok" | "offline", mountKey = 1) => {
      const sources = makeLabelSources([
        { ...peerDefaultCat, status: peerStatus },
        { ...peerWorkCat, status: peerStatus },
      ]);
      const facet = sources.facets.find(f => f.anchor?.id === "pw-prio");
      return (
        <QueryClientProvider client={qcMulti}>
          <MultiProfileLabelSectionsBody
            key={mountKey}
            props={{
              view: sessionListViewFixture({
                aggregate: true,
                sort: "created",
                groupFilters: { pinned: "exclude" },
                labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: peerPrioRef },
                labelSources: sources,
              }),
              threads: [],
              folders: FOLDERS_STUB,
              pinnedSection: null,
              filtering: false,
              normalizedFilter: "",
              collapsedThreads: EMPTY_SET,
              subagentThreads: new Map(),
              onThreadBranchChange: vi.fn(),
              onSelectSession: vi.fn(),
              onNewSession: vi.fn(),
              onProjectFolderDialog: vi.fn(),
              sessionActions: sessionLifecycleActionsFixture(),
              testIdPrefix: "s814-multi",
            }}
            dataScope={{ kind: "all" }}
            computerId={PEER_ID}
            groupRef={peerPrioRef}
            labelSources={sources}
            facet={facet}
            containerClass="flex flex-col"
          />
        </QueryClientProvider>
      );
    };

    const rMulti = render(buildMulti("ok"));
    await waitFor(() => {
      expect(screen.getByText("Default NoAxis 814")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent 814")).toBeTruthy();
      expect(screen.getByText("Peer Work High PreBarrier 814")).toBeTruthy();
    });

    // Priority head gets 403 -> barrier advances.
    workPhase = "403";
    await act(async () => {
      await qcMulti.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    const multiGate = getLabeledCatalogGateStore(qcMulti)!;
    await waitFor(() => {
      expect(multiGate.trackedDeniedHeadCount).toBe(1);
    });

    // Valid post-barrier Priority head returns High=0 via production remount (zero refetchQueries); pages stay held.
    workPhase = "post-head-hold-pages";
    rMulti.rerender(buildMulti("ok", 2));
    await waitFor(() => {
      expect(multiGate.trackedDeniedHeadCount).toBe(0);
    });

    // Go offline BEFORE pages refetch: pre-barrier High row and High section MUST NOT resurface!
    rMulti.rerender(buildMulti("offline"));
    await waitFor(() => {
      expect(screen.getByText("Default NoAxis 814")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work High PreBarrier 814")).toBeNull();
    expect(screen.queryByTestId("s814-multi-label-section-pw-high")).toBeNull();
    expect(screen.queryByText("Peer Work Urgent 814")).toBeNull();
    rMulti.unmount();

    // --- Part B: Together List (hooks/use-session-list-together-label-sections.ts) ---
    workPhase = "pre";
    const qcTogether = makeQueryClient();
    const localCat = makeTwoGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      revision: "c3",
      prefix: "lg",
    });
    const buildTogether = (peerStatus: "ok" | "offline", mountKey = 1) => {
      const sources = makeLabelSources([localCat, { ...peerWorkCat, status: peerStatus }]);
      return (
        <QueryClientProvider client={qcTogether}>
          <SessionListTogetherLabelSectionsBody
            key={mountKey}
            sources={[
              makeComputerSource({
                computerId: LOCAL_COMPUTER_ID,
                name: "This computer",
                read: "ok",
              }),
              makeComputerSource({ computerId: PEER_ID, name: "peer-box", read: peerStatus }),
            ]}
            scope={{ kind: "all" }}
            view={sessionListViewFixture({
              sort: "created",
              groupFilters: { pinned: "exclude" },
              labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: PRIO_REF },
              labelSources: sources,
            })}
            selection={undefined}
            collapsedThreads={EMPTY_SET}
            subagentThreads={new Map()}
            onThreadBranchChange={vi.fn()}
            onSelectSession={vi.fn()}
            sessionActions={sessionLifecycleActionsFixture()}
            testIdPrefix="s814-together"
          />
        </QueryClientProvider>
      );
    };

    const rTogether = render(buildTogether("ok"));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent 814")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent 814")).toBeTruthy();
      expect(screen.getByText("Peer Work High PreBarrier 814")).toBeTruthy();
    });

    workPhase = "403";
    await act(async () => {
      await qcTogether.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.profile === "work" && f.limit === 1;
        },
      });
    });
    const togetherGate = getLabeledCatalogGateStore(qcTogether)!;
    await waitFor(() => {
      expect(togetherGate.trackedDeniedHeadCount).toBe(1);
    });

    workPhase = "post-head-hold-pages";
    rTogether.rerender(buildTogether("ok", 2));
    await waitFor(() => {
      expect(togetherGate.trackedDeniedHeadCount).toBe(0);
    });

    rTogether.rerender(buildTogether("offline"));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent 814")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work High PreBarrier 814")).toBeNull();
    expect(screen.queryByTestId("s814-together-label-section-count-lg-high")).toBeNull();
    expect(screen.queryByText("Peer Work Urgent 814")).toBeNull();
    rTogether.unmount();
  });

  it("Should hide pre-barrier continuation cursor X rows during Load more refetch after Scope 403 and stay absent when fresh X arrives on Separate Multi-profile List and Kanban Label columns (#815, #817)", async () => {
    const defUnlabeled = makeLabeledSession({
      id: "s815-def-none",
      name: "Default NoAxis 815",
      profileName: "default",
    });
    const workUrgentP1 = makeLabeledSession({
      id: "s815-work-urgent-p1",
      name: "Peer Work Urgent P1 815",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    // Exclusive to pre-403 second page (cursor X)!
    const workUrgentP2OldOnly = makeLabeledSession({
      id: "s815-work-urgent-p2-old",
      name: "Peer Work Urgent P2 OldOnly 815",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const workUrgentP2Fresh = makeLabeledSession({
      id: "s815-work-urgent-p2-fresh",
      name: "Peer Work Urgent P2 Fresh 815",
      profileName: "work",
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });

    const workPrioBuckets = [
      { label_id: "pw-urgent", total: 2 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];

    let phase: "pre" | "post-hold-x" = "pre";
    let resolveHeldX: ((res: SessionCatalogPageResponse) => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, _computerId) => {
      const f = query as SessionListFilters & { cursor?: string };
      if (f.profile === "default") {
        return makePageResponse([defUnlabeled], "c3", {
          page: {
            has_more: false,
            limit: f.limit ?? 50,
            total: 1,
            working: 1,
            needs_you: 0,
            unit: "thread",
          },
        });
      }
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        return makePageResponse([workUrgentP1], "c5", { label_buckets: workPrioBuckets });
      }
      if (matchesLabel(f, "pw-urgent")) {
        if (f.cursor === "cursor-X") {
          if (phase === "post-hold-x") {
            return await new Promise<SessionCatalogPageResponse>(resolve => {
              resolveHeldX = resolve;
            });
          }
          return makePageResponse([workUrgentP2OldOnly], "c5", {
            label_buckets: workPrioBuckets,
            page: {
              has_more: false,
              limit: 50,
              total: 2,
              working: 2,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        return makePageResponse([workUrgentP1], "c5", {
          label_buckets: workPrioBuckets,
          page: {
            has_more: true,
            next_cursor: "cursor-X",
            limit: 50,
            total: 2,
            working: 2,
            needs_you: 0,
            unit: "thread",
          },
        });
      }
      return makePageResponse([], "c5", { label_buckets: workPrioBuckets });
    });

    const workPrioRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };
    const workScopeRef: SessionLabelRef = {
      computerId: PEER_ID,
      profileId: "work",
      id: "pw-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    // --- Part A: Separate Multi-profile List ---
    const qcMulti = makeQueryClient();
    const defCat = makeNoPriorityCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "default",
      revision: "c3",
    });
    const workCat = makeTwoGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const multiSources = makeLabelSources([defCat, workCat]);
    const buildMulti = (groupRef: SessionLabelRef) => {
      const facet = multiSources.facets.find(f => f.anchor?.id === groupRef.id);
      return (
        <QueryClientProvider client={qcMulti}>
          <MultiProfileLabelSectionsBody
            props={{
              view: sessionListViewFixture({
                aggregate: true,
                sort: "created",
                groupFilters: { pinned: "exclude" },
                labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: groupRef },
                labelSources: multiSources,
              }),
              threads: [],
              folders: FOLDERS_STUB,
              pinnedSection: null,
              filtering: false,
              normalizedFilter: "",
              collapsedThreads: EMPTY_SET,
              subagentThreads: new Map(),
              onThreadBranchChange: vi.fn(),
              onSelectSession: vi.fn(),
              onNewSession: vi.fn(),
              onProjectFolderDialog: vi.fn(),
              sessionActions: sessionLifecycleActionsFixture(),
              testIdPrefix: "s815-multi",
            }}
            dataScope={{ kind: "all" }}
            computerId={PEER_ID}
            groupRef={groupRef}
            labelSources={multiSources}
            facet={facet}
            containerClass="flex flex-col"
          />
        </QueryClientProvider>
      );
    };

    const rMulti = render(buildMulti(workPrioRef));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent P1 815")).toBeTruthy();
    });
    // Load page 2 (cursor-X) pre-403.
    fireEvent.click(screen.getByRole("button", { name: /load more/i }));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent P2 OldOnly 815")).toBeTruthy();
    });

    // Switch to Scope -> head 403 sets barrier.
    rMulti.rerender(buildMulti(workScopeRef));
    await waitFor(() => {
      expect(screen.getByTestId("s815-multi-label-groups-denied")).toBeTruthy();
    });

    // Return to Priority: valid 200 head + page 1 with the SAME next_cursor "cursor-X".
    phase = "post-hold-x";
    resolveHeldX = null;
    rMulti.rerender(buildMulti(workPrioRef));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent P1 815")).toBeTruthy();
      expect(screen.getByRole("button", { name: /load more/i })).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent P2 OldOnly 815")).toBeNull();

    // Click Load more and HOLD the new 200 for cursor-X: old page-2 row MUST NOT leak while held!
    fireEvent.click(screen.getByRole("button", { name: /load more/i }));
    await waitFor(() => {
      expect(resolveHeldX).not.toBeNull();
    });
    expect(screen.getByText("Peer Work Urgent P1 815")).toBeTruthy();
    expect(screen.queryByText("Peer Work Urgent P2 OldOnly 815")).toBeNull();

    // Resolve cursor-X with fresh page without the old row -> fresh row renders, old row stays absent.
    await act(async () => {
      resolveHeldX!(
        makePageResponse([workUrgentP2Fresh], "c5", {
          label_buckets: workPrioBuckets,
          page: {
            has_more: false,
            limit: 50,
            total: 2,
            working: 2,
            needs_you: 0,
            unit: "thread",
          },
        })
      );
    });
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent P2 Fresh 815")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent P2 OldOnly 815")).toBeNull();
    rMulti.unmount();

    // --- Part B: Kanban Label Columns ---
    phase = "pre";
    resolveHeldX = null;
    const qcBoard = makeQueryClient();
    const boardSources = makeLabelSources([workCat]);
    const buildBoard = (columnGroup: SessionLabelRef) => (
      <QueryClientProvider client={qcBoard}>
        <SessionsBoardLabelColumns
          baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
          computerId={PEER_ID}
          labelSources={boardSources}
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup }}
          lens={{ profile: "work" }}
          onLabelViewChange={vi.fn()}
          onOpen={vi.fn()}
          onToggleFold={vi.fn()}
          scope={{ kind: "all" }}
          together={false}
          workspaceNameOf={() => null}
        />
      </QueryClientProvider>
    );

    const rBoard = render(buildBoard(workPrioRef));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent P1 815")).toBeTruthy();
    });
    fireEvent.click(screen.getByRole("button", { name: /load more/i }));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent P2 OldOnly 815")).toBeTruthy();
    });

    // Switch to Scope -> head 403 sets barrier.
    rBoard.rerender(buildBoard(workScopeRef));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });

    // Return to Priority: valid 200 head + page 1 with the SAME next_cursor "cursor-X".
    phase = "post-hold-x";
    resolveHeldX = null;
    rBoard.rerender(buildBoard(workPrioRef));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent P1 815")).toBeTruthy();
      expect(screen.getByRole("button", { name: /load more/i })).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent P2 OldOnly 815")).toBeNull();

    // Click Load more and HOLD the new 200 for cursor-X: old page-2 card MUST NOT leak while held!
    fireEvent.click(screen.getByRole("button", { name: /load more/i }));
    await waitFor(() => {
      expect(resolveHeldX).not.toBeNull();
    });
    expect(screen.getByText("Peer Work Urgent P1 815")).toBeTruthy();
    expect(screen.queryByText("Peer Work Urgent P2 OldOnly 815")).toBeNull();

    // Resolve cursor-X with fresh page without the old card -> fresh card renders, old card stays absent.
    await act(async () => {
      resolveHeldX!(
        makePageResponse([workUrgentP2Fresh], "c5", {
          label_buckets: workPrioBuckets,
          page: {
            has_more: false,
            limit: 50,
            total: 2,
            working: 2,
            needs_you: 0,
            unit: "thread",
          },
        })
      );
    });
    await waitFor(() => {
      expect(screen.getByText("Peer Work Urgent P2 Fresh 815")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work Urgent P2 OldOnly 815")).toBeNull();
    rBoard.unmount();
  });
});
