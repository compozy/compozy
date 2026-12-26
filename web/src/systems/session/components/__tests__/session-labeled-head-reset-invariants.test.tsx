// Suite: Head-403 cancel+reset invariants, explicit head markers, late-success drop, and local recovery (#819, #820, #822, #823, #824, #825, #827, #828, #831, #835, #838)
// Invariant: Transitioning (computer, profile) from NOT-denied to denied on an explicit `#785` head
//            reader records denial/barrier epoch first, then cancels+resets every non-denied
//            label-constrained query of that (computer, profile) without touching unlabeled queries
//            (`#823`) or repeating resets while already denied (`#838-(2)`). Late pre-denial `200`s
//            are dropped (`#825` Rule 2), closed-folder `limit: 1` probes are never treated as heads
//            (`#828`), consumer-accepted heads stamp release with accepted fetch start (`#838-(1)`),
//            offline single-profile Separate List checks its consumed infinite head hash (`#824`),
//            and single-profile Separate List never combines `view.catalog` and `bucketHead` (`#827`).
// Owning layer: component (systems/session/components)
import { InfiniteQueryObserver, QueryClient, QueryClientProvider } from "@tanstack/react-query";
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
import {
  fetchSessionFolders,
  moveSessionToFolder,
  reorderPinnedSessions,
} from "../../adapters/session-folders-api";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import { useMultiComputerPinned } from "../../hooks/use-multi-computer-pinned";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { useSessionCatalog } from "../../hooks/use-session-catalog";
import { useSessionFolders } from "../../hooks/use-session-folders";
import { useSessionListGroupCatalog } from "../../hooks/use-session-list-group-catalog";
import { useSessionListPartitions } from "../../hooks/use-session-list-partitions";
import { useSessionListTogetherFlatPages } from "../../hooks/use-session-list-together-flat-pages";
import { useSessionPinnedOrder } from "../../hooks/use-session-pinned-order";
import { useMultiComputerBoardShelf } from "../../hooks/use-sessions-board-multi-pages";
import { useSessionsBoardPage } from "../../hooks/use-sessions-board-page";
import { useTogetherBoardColumns } from "../../hooks/use-together-board-columns";
import {
  sessionCatalogOptions,
  sessionCatalogPageQueryOptions,
} from "../../lib/session-catalog-options";
import { readCachedOfflineThreadsForComputer } from "../../lib/session-offline-catalog";
import { getLabeledCatalogGateStore } from "../../lib/session-labeled-catalog-gate";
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
import type {
  SessionCatalogPageResponse,
  SessionFolderPayload,
  SessionListFilters,
  SessionPayload,
  SessionsQuery,
} from "../../types";
import { SessionsBoardLabelColumns } from "../session-board/sessions-board-label-columns";
import type { SessionListSingleBodyProps } from "../session-list/session-list-body";
import { SessionListStatus } from "../session-list/session-list-status";
import { SessionListLabelSectionsBody } from "../session-list/session-list-label-sections";
import { SessionListTogetherLabelSectionsBody } from "../session-list/session-list-together-label-sections";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

vi.mock("../../adapters/session-folders-api", () => ({
  fetchSessionFolders: vi.fn(),
  moveSessionToFolder: vi.fn(),
  reorderPinnedSessions: vi.fn(),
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

vi.mock("@/systems/workspace", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/workspace")>();
  return {
    ...actual,
    useActiveWorkspace: () => ({
      dataScope: { kind: "all" as const },
      activeWorkspace: null,
      workspaces: [primaryWorkspaceFixture],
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

const WORK_PRIO_REF: SessionLabelRef = {
  computerId: PEER_ID,
  profileId: "work",
  id: "pw-prio",
  fallbackGroupName: "Priority",
  fallbackGroupNameKey: "priority",
  fallbackGroupMode: "single",
};

const WORK_SCOPE_REF: SessionLabelRef = {
  computerId: PEER_ID,
  profileId: "work",
  id: "pw-scope",
  fallbackGroupName: "Scope",
  fallbackGroupNameKey: "scope",
  fallbackGroupMode: "single",
};

const WORK_TEAM_REF: SessionLabelRef = {
  computerId: PEER_ID,
  profileId: "work",
  id: "pw-team",
  fallbackGroupName: "Team",
  fallbackGroupNameKey: "team",
  fallbackGroupMode: "single",
};

function makeQueryClient() {
  return new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 60_000 } },
  });
}

function makeThreeGroupCatalog(input: {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  revision: string;
  status?: SessionLabelSourceCatalog["status"];
  prefix: string;
}): SessionLabelSourceCatalog {
  const p = input.prefix;
  return {
    computerId: input.computerId,
    computerName: input.computerName,
    profileId: input.profileId,
    profileName: input.profileId === "default" ? "Default" : "Work",
    revision: input.revision,
    status: input.status ?? "ok",
    canManage: true,
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: input.revision,
    groups: [
      { id: `${p}-prio`, name: "Priority", name_key: "priority", mode: "single", position: 0 },
      { id: `${p}-scope`, name: "Scope", name_key: "scope", mode: "single", position: 1 },
      { id: `${p}-team`, name: "Team", name_key: "team", mode: "single", position: 2 },
    ],
    labels: [
      {
        id: `${p}-urgent`,
        group_id: `${p}-prio`,
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        position: 0,
        archived: false,
      },
      {
        id: `${p}-high`,
        group_id: `${p}-prio`,
        name: "High",
        name_key: "high",
        color: "#F97316",
        position: 1,
        archived: false,
      },
      {
        id: `${p}-backend`,
        group_id: `${p}-scope`,
        name: "Backend",
        name_key: "backend",
        color: "#3B82F6",
        position: 0,
        archived: false,
      },
      {
        id: `${p}-frontend`,
        group_id: `${p}-scope`,
        name: "Frontend",
        name_key: "frontend",
        color: "#10B981",
        position: 1,
        archived: false,
      },
      {
        id: `${p}-alpha`,
        group_id: `${p}-team`,
        name: "Alpha",
        name_key: "alpha",
        color: "#8B5CF6",
        position: 0,
        archived: false,
      },
    ],
  };
}

function makeNoPriorityCatalog(input: {
  computerId: ComputerId;
  computerName: string;
  profileId: string;
  revision: string;
  status?: SessionLabelSourceCatalog["status"];
  prefix?: string;
}): SessionLabelSourceCatalog {
  const p = input.prefix ?? "pw";
  return {
    computerId: input.computerId,
    computerName: input.computerName,
    profileId: input.profileId,
    profileName: input.profileId === "default" ? "Default" : "Work",
    revision: input.revision,
    status: input.status ?? "ok",
    canManage: true,
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: input.revision,
    groups: [{ id: `${p}-scope`, name: "Scope", name_key: "scope", mode: "single", position: 0 }],
    labels: [
      {
        id: `${p}-backend`,
        group_id: `${p}-scope`,
        name: "Backend",
        name_key: "backend",
        color: "#3B82F6",
        position: 0,
        archived: false,
      },
    ],
  };
}

function makeLabelSources(sources: SessionLabelSourceCatalog[]): SessionLabelSourcesModel {
  const bySourceKey = new Map(
    sources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
  );
  return {
    sources,
    bySourceKey,
    facets: buildSharedLabelFacets(sources),
    isLoading: false,
    hasAnySupportedSource: sources.some(src => src.status === "ok" || src.status === "offline"),
    allUnsupported: false,
    confirmedGroupInvalidation: () => ({ invalid: false as const }),
  };
}

function makeComputerSource(input: {
  computerId: ComputerId;
  name: string;
  read: ComputerSessionsSource["read"];
}): ComputerSessionsSource {
  const isLocal = input.computerId === LOCAL_COMPUTER_ID;
  return {
    key: input.computerId,
    name: input.name,
    isLocal,
    computer: isLocal
      ? LOCAL_COMPUTER
      : makeComputerFixture({
          id: input.computerId,
          name: input.name,
          status: input.read === "offline" ? "offline" : "connected",
        }),
    read: input.read,
    detail: isLocal ? "This computer" : input.read === "offline" ? "Offline" : "via LAN",
    canOperate: input.read === "ok",
    canCreate: input.read === "ok",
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

function makeLabeledSession(input: {
  id: string;
  name: string;
  profileName: string;
  computerId?: ComputerId;
  groupId?: string;
  groupName?: string;
  labelId?: string;
  labelName?: string;
  folderId?: string;
  pinned?: boolean;
  workspaceId?: string;
}): SessionPayload {
  return {
    ...primarySessionFixture,
    id: input.id,
    name: input.name,
    ...(input.workspaceId ? { workspace_id: input.workspaceId } : {}),
    lineage: undefined,
    profile_name: input.profileName,
    state: "active",
    board_column: "working",
    label_root_id: input.id,
    updated_at: "2026-12-16T07:00:00Z",
    ...(input.folderId !== undefined ? { folder_id: input.folderId } : {}),
    ...(input.pinned ? { pinned: true } : {}),
    ...(input.computerId ? { computer_id: input.computerId } : {}),
    session_labels:
      input.groupId && input.labelId
        ? [
            {
              id: input.labelId,
              group_id: input.groupId,
              name: input.labelName ?? "Urgent",
              name_key: (input.labelName ?? "Urgent").toLowerCase(),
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

function matchesLabel(f: SessionListFilters, labelId: string): boolean {
  return f.label_bucket === labelId || Boolean(f.label?.includes(labelId));
}

function SingleProfileListWithGroupCatalogHarness({
  computerId,
  profileId,
  groupRef,
  labelSources,
  testIdPrefix,
  search = "",
}: {
  computerId: ComputerId;
  profileId: string;
  groupRef: SessionLabelRef;
  labelSources: SessionLabelSourcesModel;
  testIdPrefix: string;
  search?: string;
}) {
  const labelView: SessionLabelViewState = {
    ...DEFAULT_SESSION_LABEL_VIEW_STATE,
    groupBy: groupRef,
  };
  const baseView = sessionListViewFixture({
    computerId,
    aggregate: true,
    allProjects: true,
    sort: "created",
    groupFilters: { pinned: "exclude", include_labels: true, ...(search ? { q: search } : {}) },
    labelView,
    labelSources,
  });
  const sourceCatalog = labelSources.bySourceKey.get(sourceCatalogKey(computerId, profileId));
  const { catalog } = useSessionListGroupCatalog(
    {
      scope: { kind: "all" },
      lens: { profile: profileId },
      pair: null,
      computerId,
      total: sourceCatalog?.status === "offline" ? 0 : 1,
    },
    baseView,
    FOLDERS_STUB,
    search
  );
  const props: SessionListSingleBodyProps = {
    view: {
      ...baseView,
      catalog,
    },
    threads: [],
    folders: FOLDERS_STUB,
    pinnedSection: null,
    filtering: Boolean(search),
    normalizedFilter: search.toLowerCase(),
    collapsedThreads: EMPTY_SET,
    subagentThreads: new Map(),
    onThreadBranchChange: vi.fn(),
    onSelectSession: vi.fn(),
    onNewSession: vi.fn(),
    onProjectFolderDialog: vi.fn(),
    sessionActions: sessionLifecycleActionsFixture(),
    testIdPrefix,
  };
  return (
    <>
      <SessionListStatus disconnected={false} view={props.view} />
      <SessionListLabelSectionsBody {...props} />
    </>
  );
}

describe("Head-403 cancel+reset invariants, explicit head markers, late-success drop, and local recovery (#819–#838)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should reset Kanban Status + Archive/Later continuations on head 403 so Load more fetches fresh cursor X after recovery (#819)", async () => {
    const preColP1 = makeLabeledSession({
      id: "s819-col-p1-pre",
      name: "Col Page1 Pre 819",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const preColP2 = makeLabeledSession({
      id: "s819-col-p2-pre",
      name: "Col Page2 Pre 819",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const postColP1 = makeLabeledSession({
      id: "s819-col-p1-post",
      name: "Col Page1 Post 819",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const postColP2 = makeLabeledSession({
      id: "s819-col-p2-post",
      name: "Col Page2 Post 819",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const preArchP1 = makeLabeledSession({
      id: "s819-arch-p1-pre",
      name: "Archive Page1 Pre 819",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const preArchP2 = makeLabeledSession({
      id: "s819-arch-p2-pre",
      name: "Archive Page2 Pre 819",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const postArchP1 = makeLabeledSession({
      id: "s819-arch-p1-post",
      name: "Archive Page1 Post 819",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const postArchP2 = makeLabeledSession({
      id: "s819-arch-p2-post",
      name: "Archive Page2 Post 819",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const scopeBuckets = [
      { label_id: "pw-backend", total: 0 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let phase: "pre" | "post" = "pre";
    let scopeMode: "403" | "200" = "403";
    let colCursorCalls = 0;
    let archCursorCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionsQuery;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        if (scopeMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5", { label_buckets: scopeBuckets });
      }
      if (f.archive === "only") {
        if (f.cursor === "cur-arch-819") {
          archCursorCalls += 1;
          return makePageResponse(phase === "pre" ? [preArchP2] : [postArchP2], "c5", {
            page: {
              has_more: false,
              limit: 50,
              total: 2,
              working: 0,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        return makePageResponse(phase === "pre" ? [preArchP1] : [postArchP1], "c5", {
          page: {
            has_more: true,
            next_cursor: "cur-arch-819",
            limit: 50,
            total: 2,
            working: 0,
            needs_you: 0,
            unit: "thread",
          },
        });
      }
      if (f.board_column?.includes("working")) {
        if (f.cursor === "cur-col-819") {
          colCursorCalls += 1;
          return makePageResponse(phase === "pre" ? [preColP2] : [postColP2], "c5", {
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
        return makePageResponse(phase === "pre" ? [preColP1] : [postColP1], "c5", {
          page: {
            has_more: true,
            next_cursor: "cur-col-819",
            limit: 50,
            total: 2,
            working: 2,
            needs_you: 0,
            unit: "thread",
          },
        });
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const peerWorkCat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const labelSources = makeLabelSources([peerWorkCat]);
    const compSources = [makeComputerSource({ computerId: PEER_ID, name: "peer-box", read: "ok" })];
    const urgentFilterView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [
        {
          computerId: PEER_ID,
          profileId: "work",
          id: "pw-urgent",
          fallbackGroupName: "Priority",
          fallbackGroupNameKey: "priority",
          fallbackGroupMode: "single",
          fallbackName: "Urgent",
          fallbackNameKey: "urgent",
        },
      ],
    };

    function BoardAndArchiveHarness() {
      const cols = useTogetherBoardColumns({
        sources: compSources,
        scope: { kind: "all" },
        shared: { exclude_instance_main: true, subagents: "exclude" },
        localLens: { profile: "work" },
        sort: "last_activity",
        enabled: true,
        labelView: urgentFilterView,
        labelSources,
      });
      const archive = useMultiComputerBoardShelf(
        compSources,
        { kind: "all" },
        { exclude_instance_main: true, subagents: "exclude" },
        { profile: "work" },
        "archive",
        true,
        urgentFilterView,
        labelSources
      );
      const activeCol = cols.columns?.find(c => c.id === "working");
      return (
        <div>
          <div data-testid="col-active">
            {activeCol?.sessions.map(s => (
              <span key={s.id}>{s.name}</span>
            ))}
            {activeCol?.hasMore ? (
              <button type="button" onClick={activeCol.loadMore}>
                Load more active
              </button>
            ) : null}
          </div>
          <div data-testid="shelf-archive">
            {archive?.sessions.map(s => (
              <span key={s.id}>{s.name}</span>
            ))}
            {archive?.hasMore ? (
              <button type="button" onClick={archive.loadMore}>
                Load more archive
              </button>
            ) : null}
          </div>
        </div>
      );
    }

    const buildApp = (opts: {
      mountBoard: boolean;
      boardKey?: number;
      mountScopeHead: boolean;
      scopeKey?: number;
    }) => (
      <QueryClientProvider client={queryClient}>
        {opts.mountBoard ? <BoardAndArchiveHarness key={`board-${opts.boardKey ?? 1}`} /> : null}
        {opts.mountScopeHead ? (
          <SessionsBoardLabelColumns
            key={`scope-${opts.scopeKey ?? 1}`}
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={labelSources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        ) : null}
      </QueryClientProvider>
    );

    const { rerender } = render(buildApp({ mountBoard: true, boardKey: 1, mountScopeHead: false }));
    await waitFor(() => {
      expect(screen.getByText("Col Page1 Pre 819")).toBeTruthy();
      expect(screen.getByText("Archive Page1 Pre 819")).toBeTruthy();
    });

    // Click Load more on both active column and Archive to cache cursor X pre-denial.
    fireEvent.click(screen.getByRole("button", { name: "Load more active" }));
    fireEvent.click(screen.getByRole("button", { name: "Load more archive" }));
    await waitFor(() => {
      expect(screen.getByText("Col Page2 Pre 819")).toBeTruthy();
      expect(screen.getByText("Archive Page2 Pre 819")).toBeTruthy();
    });
    expect(colCursorCalls).toBe(1);
    expect(archCursorCalls).toBe(1);

    // Navigate away from the board (leaving page 1 and cursor X cached) and hit Scope head 403
    // on (PEER_ID, work): `#825` cancels+resets cached page 1 & cursor X on both surfaces without
    // auto-refetching cursor X.
    phase = "post";
    rerender(buildApp({ mountBoard: false, mountScopeHead: true, scopeKey: 1 }));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });

    // Scope recovers via production remount; remount board and verify `#853-(3)`: page 1 loads
    // Post data with Load more visible, cursor X has NOT been fetched yet, and clicking Load more
    // AFTER recovery fetches cursor X and never shows old pre-denial cursor X data.
    scopeMode = "200";
    rerender(buildApp({ mountBoard: false, mountScopeHead: true, scopeKey: 2 }));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    });

    rerender(buildApp({ mountBoard: true, boardKey: 2, mountScopeHead: true, scopeKey: 2 }));
    await waitFor(() => {
      expect(screen.getByText("Col Page1 Post 819")).toBeTruthy();
      expect(screen.getByText("Archive Page1 Post 819")).toBeTruthy();
      expect(screen.getByRole("button", { name: "Load more active" })).toBeTruthy();
      expect(screen.getByRole("button", { name: "Load more archive" })).toBeTruthy();
    });
    expect(colCursorCalls).toBe(1);
    expect(archCursorCalls).toBe(1);
    expect(screen.queryByText("Col Page2 Pre 819")).toBeNull();
    expect(screen.queryByText("Archive Page2 Pre 819")).toBeNull();

    // Click Load more AFTER recovery: cursor X must be fetched by the click and never show old X.
    fireEvent.click(screen.getByRole("button", { name: "Load more active" }));
    fireEvent.click(screen.getByRole("button", { name: "Load more archive" }));
    await waitFor(() => {
      expect(screen.getByText("Col Page2 Post 819")).toBeTruthy();
      expect(screen.getByText("Archive Page2 Post 819")).toBeTruthy();
    });
    expect(colCursorCalls).toBe(2);
    expect(archCursorCalls).toBe(2);
    expect(screen.queryByText("Col Page2 Pre 819")).toBeNull();
    expect(screen.queryByText("Archive Page2 Pre 819")).toBeNull();
  });

  it("Should clear pre-denial retryable gate on single-profile Separate List so remount after B's 403 -> 200 recovers automatically (#820)", async () => {
    const preRow = makeLabeledSession({
      id: "s820-pre",
      name: "Priority Pre 820",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const postRow = makeLabeledSession({
      id: "s820-post",
      name: "Priority Post 820",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const prioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const scopeBuckets = [
      { label_id: "pw-backend", total: 0 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let prioMode: "pre-200" | "503" | "post-200" = "pre-200";
    let scopeMode: "403" | "200" = "403";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionsQuery;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        if (scopeMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5", { label_buckets: scopeBuckets });
      }
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        if (prioMode === "503") {
          throw new SessionApiError("Unavailable", 503, undefined, { code: "unavailable" });
        }
        return makePageResponse([prioMode === "pre-200" ? preRow : postRow], "c5", {
          label_buckets: prioBuckets,
        });
      }
      return makePageResponse(
        matchesLabel(f, "pw-urgent") ? [prioMode === "pre-200" ? preRow : postRow] : [],
        "c5",
        { label_buckets: prioBuckets }
      );
    });

    const queryClient = makeQueryClient();
    const peerWorkCat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([peerWorkCat]);

    const buildApp = (mode: "list-a" | "kanban-b" | "list-a-remount", bKey = 1) => (
      <QueryClientProvider client={queryClient}>
        {mode === "list-a" || mode === "list-a-remount" ? (
          <SingleProfileListWithGroupCatalogHarness
            key={mode}
            computerId={PEER_ID}
            profileId="work"
            groupRef={WORK_PRIO_REF}
            labelSources={sources}
            testIdPrefix="s820"
          />
        ) : (
          <SessionsBoardLabelColumns
            key={bKey}
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        )}
      </QueryClientProvider>
    );

    // 1. Separate List A loads 200, then hits transient 503 -> creates stored retryable gate.
    const { rerender } = render(buildApp("list-a"));
    await waitFor(() => {
      expect(screen.getByText("Priority Pre 820")).toBeTruthy();
    });
    prioMode = "503";
    // Fault-inject transient 503 on A's head (not a recovery call).
    await act(async () => {
      await queryClient.refetchQueries({
        predicate: q => {
          const f = q.queryKey[6] as SessionListFilters | undefined;
          return q.queryKey[1] === PEER_ID && f?.label_group_by === "pw-prio" && f.limit === 1;
        },
      });
    });
    await waitFor(() => {
      expect(screen.getByTestId("s820-label-groups-retry")).toBeTruthy();
    });

    // 2. Unmount A; mount B -> Scope 403 resets A's stale retryable gate + cache, then B recovers 200.
    rerender(buildApp("kanban-b", 1));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    scopeMode = "200";
    rerender(buildApp("kanban-b", 2));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    });

    // 3. Remount A with post-200 available: MUST recover automatically with zero Retry click and zero refetchQueries!
    prioMode = "post-200";
    rerender(buildApp("list-a-remount"));
    await waitFor(() => {
      expect(screen.getByText("Priority Post 820")).toBeTruthy();
      expect(screen.queryByTestId("s820-label-groups-retry")).toBeNull();
      expect(screen.queryByTestId("s820-label-groups-denied")).toBeNull();
    });
    expect(screen.queryByText("Priority Pre 820")).toBeNull();
  });

  it("Should cancel and reset Pinned and local single-profile Kanban Status queries on head 403 until post-reset 200 settles (#822)", async () => {
    const pinnedPre = makeLabeledSession({
      id: "s822-pin-pre",
      name: "Pinned Urgent Pre 822",
      profileName: "work",
      groupId: "lw-prio",
      labelId: "lw-urgent",
      pinned: true,
    });
    const pinnedPost = makeLabeledSession({
      id: "s822-pin-post",
      name: "Pinned Urgent Post 822",
      profileName: "work",
      groupId: "lw-prio",
      labelId: "lw-urgent",
      pinned: true,
    });
    const boardPre = makeLabeledSession({
      id: "s822-board-pre",
      name: "Local Board Urgent Pre 822",
      profileName: "work",
      groupId: "lw-prio",
      labelId: "lw-urgent",
    });
    const boardPost = makeLabeledSession({
      id: "s822-board-post",
      name: "Local Board Urgent Post 822",
      profileName: "work",
      groupId: "lw-prio",
      labelId: "lw-urgent",
    });
    const scopeBuckets = [
      { label_id: "lw-backend", total: 0 },
      { label_id: "lw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let holdPostReset = false;
    let resolvePinnedPost: ((res: SessionCatalogPageResponse) => void) | null = null;
    let resolveBoardPost: ((res: SessionCatalogPageResponse) => void) | null = null;
    let scopeMode: "403" | "200" = "403";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "lw-scope" && f.limit === 1) {
        if (scopeMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5", { label_buckets: scopeBuckets });
      }
      if (f.pinned === "only") {
        if (holdPostReset) {
          return await new Promise<SessionCatalogPageResponse>(resolve => {
            resolvePinnedPost = resolve;
          });
        }
        return makePageResponse([pinnedPre], "c5");
      }
      if (f.board_column?.includes("working")) {
        if (holdPostReset) {
          return await new Promise<SessionCatalogPageResponse>(resolve => {
            resolveBoardPost = resolve;
          });
        }
        return makePageResponse([boardPre], "c5");
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const localWorkCat = makeThreeGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "work",
      revision: "c5",
      prefix: "lw",
    });
    const sources = makeLabelSources([localWorkCat]);
    const compSources = [
      makeComputerSource({ computerId: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" }),
    ];
    const urgentFilterView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [
        {
          computerId: LOCAL_COMPUTER_ID,
          profileId: "work",
          id: "lw-urgent",
          fallbackGroupName: "Priority",
          fallbackGroupNameKey: "priority",
          fallbackGroupMode: "single",
          fallbackName: "Urgent",
          fallbackNameKey: "urgent",
        },
      ],
    };
    const localScopeRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "work",
      id: "lw-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    function PinnedAndLocalBoardHarness() {
      const pinned = useMultiComputerPinned({
        enabled: true,
        sources: compSources,
        scope: { kind: "all" },
        localLens: { profile: "work" },
        groupFilters: { exclude_instance_main: true, subagents: "exclude" },
        allProjects: true,
        labelView: urgentFilterView,
        labelSources: sources,
      });
      const boardPage = useSessionsBoardPage(
        {
          all_workspaces: true,
          profile: "work",
          board_column: ["working"],
          label: ["lw-urgent"],
          label_catalog_revision: "c5",
          skip_total: false,
        },
        true,
        LOCAL_COMPUTER_ID
      );
      return (
        <div>
          <div data-testid="pinned-822">
            {pinned?.sessions.map(s => (
              <span key={s.id}>{s.name}</span>
            ))}
          </div>
          <div data-testid="board-822">
            <span data-testid="board-822-total">{boardPage.total ?? "none"}</span>
            {boardPage.sessions.map(s => (
              <span key={s.id}>{s.name}</span>
            ))}
          </div>
        </div>
      );
    }

    const buildApp = (mountScope: boolean, scopeKey = 1) => (
      <QueryClientProvider client={queryClient}>
        <PinnedAndLocalBoardHarness />
        {mountScope ? (
          <SessionsBoardLabelColumns
            key={scopeKey}
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={LOCAL_COMPUTER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: localScopeRef }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        ) : null}
      </QueryClientProvider>
    );

    const { rerender } = render(buildApp(false));
    await waitFor(() => {
      expect(screen.getByText("Pinned Urgent Pre 822")).toBeTruthy();
      expect(screen.getByText("Local Board Urgent Pre 822")).toBeTruthy();
      expect(screen.getByTestId("board-822-total").textContent).toBe("1");
    });

    // Head 403 on (local, work): Pinned and local single-profile Kanban Status MUST drop pre-denial
    // rows & totals immediately while their post-reset fetches are held.
    holdPostReset = true;
    rerender(buildApp(true, 1));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
      expect(resolvePinnedPost).not.toBeNull();
      expect(resolveBoardPost).not.toBeNull();
    });
    expect(screen.queryByText("Pinned Urgent Pre 822")).toBeNull();
    expect(screen.queryByText("Local Board Urgent Pre 822")).toBeNull();
    expect(screen.getByTestId("board-822-total").textContent).toBe("none");

    // Scope recovers, and Pinned + board post-reset fetches settle with fresh 200s.
    scopeMode = "200";
    rerender(buildApp(true, 2));
    await act(async () => {
      resolvePinnedPost!(makePageResponse([pinnedPost], "c5"));
      resolveBoardPost!(makePageResponse([boardPost], "c5"));
    });
    await waitFor(() => {
      expect(screen.getByText("Pinned Urgent Post 822")).toBeTruthy();
      expect(screen.getByText("Local Board Urgent Post 822")).toBeTruthy();
      expect(screen.getByTestId("board-822-total").textContent).toBe("1");
    });
    expect(screen.queryByText("Pinned Urgent Pre 822")).toBeNull();
    expect(screen.queryByText("Local Board Urgent Pre 822")).toBeNull();
  });

  it("Should leave unlabeled Kanban Together (include_labels: true alone) untouched across local work head 403 and recovery (#823)", async () => {
    const localCard = makeLabeledSession({
      id: "s823-local",
      name: "Local Unlabeled Board Card 823",
      profileName: "work",
    });
    const peerCard = makeLabeledSession({
      id: "s823-peer",
      name: "Peer Unlabeled Board Card 823",
      profileName: "default",
      computerId: PEER_ID,
    });
    const scopeBuckets = [
      { label_id: "lw-backend", total: 0 },
      { label_id: "lw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let scopeMode: "403" | "200" = "403";
    let localUnlabeledBoardFetches = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const f = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (f.label_group_by === "lw-scope" && f.limit === 1) {
        if (scopeMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5", { label_buckets: scopeBuckets });
      }
      if (f.board_column?.includes("working")) {
        if (cid === LOCAL_COMPUTER_ID) {
          localUnlabeledBoardFetches += 1;
          return makePageResponse([localCard], "c5");
        }
        return makePageResponse([peerCard], "c4");
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const localWorkCat = makeThreeGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "work",
      revision: "c5",
      prefix: "lw",
    });
    const sources = makeLabelSources([localWorkCat]);
    const compSources = [
      makeComputerSource({ computerId: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" }),
      makeComputerSource({ computerId: PEER_ID, name: "peer-box", read: "ok" }),
    ];
    const localScopeRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "work",
      id: "lw-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    function UnlabeledTogetherBoardHarness() {
      const cols = useTogetherBoardColumns({
        sources: compSources,
        scope: { kind: "all" },
        shared: { exclude_instance_main: true, subagents: "exclude", include_labels: true },
        localLens: { profile: "work" },
        sort: "last_activity",
        enabled: true,
      });
      const activeCol = cols.columns?.find(c => c.id === "working");
      return (
        <div data-testid="unlabeled-together-823">
          <span data-testid="unlabeled-denied">{String(Boolean(activeCol?.denied))}</span>
          {activeCol?.sessions.map(s => (
            <span key={s.id}>{s.name}</span>
          ))}
        </div>
      );
    }

    const buildApp = (mountScope: boolean, scopeKey = 1) => (
      <QueryClientProvider client={queryClient}>
        <UnlabeledTogetherBoardHarness />
        {mountScope ? (
          <SessionsBoardLabelColumns
            key={scopeKey}
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={LOCAL_COMPUTER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: localScopeRef }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        ) : null}
      </QueryClientProvider>
    );

    const { rerender } = render(buildApp(false));
    await waitFor(() => {
      expect(screen.getByText("Local Unlabeled Board Card 823")).toBeTruthy();
      expect(screen.getByText("Peer Unlabeled Board Card 823")).toBeTruthy();
    });
    const fetchesBefore403 = localUnlabeledBoardFetches;

    // Trigger local work labeled head 403: unlabeled Together board MUST stay untouched & visible!
    rerender(buildApp(true, 1));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    expect(localUnlabeledBoardFetches).toBe(fetchesBefore403);
    expect(screen.getByTestId("unlabeled-denied").textContent).toBe("false");
    expect(screen.getByText("Local Unlabeled Board Card 823")).toBeTruthy();
    expect(screen.getByText("Peer Unlabeled Board Card 823")).toBeTruthy();

    // Recover Scope head -> BOTH computers' cards still visible and not denied.
    scopeMode = "200";
    rerender(buildApp(true, 2));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    });
    expect(screen.getByText("Local Unlabeled Board Card 823")).toBeTruthy();
    expect(screen.getByText("Peer Unlabeled Board Card 823")).toBeTruthy();
  });

  it("Should stay NOT denied offline on single-profile Separate List after post-barrier infinite head accept (#824)", async () => {
    const workBackend = makeLabeledSession({
      id: "s824-backend",
      name: "Peer Work Backend 824",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-scope",
      groupName: "Scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });
    const scopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "pw-scope") {
        return makePageResponse(
          f.limit === 1 || matchesLabel(f, "pw-backend") ? [workBackend] : [],
          "c5",
          { label_buckets: scopeBuckets }
        );
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const buildApp = (mode: "kanban-403" | "list-online" | "list-offline") => {
      const cat = makeThreeGroupCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        status: mode === "list-offline" ? "offline" : "ok",
        prefix: "pw",
      });
      const sources = makeLabelSources([cat]);
      return (
        <QueryClientProvider client={queryClient}>
          {mode === "kanban-403" ? (
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={PEER_ID}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_PRIO_REF }}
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
              groupRef={WORK_SCOPE_REF}
              labelSources={sources}
              testIdPrefix="s824"
            />
          )}
        </QueryClientProvider>
      );
    };

    // 1. Kanban Priority head gets 403 -> denial + barrier set.
    const { rerender } = render(buildApp("kanban-403"));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });

    // 2. Single-profile Separate List opens Scope (7-segment infinite head) -> validates & accepts!
    rerender(buildApp("list-online"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Backend 824")).toBeTruthy();
      expect(screen.queryByTestId("s824-label-groups-denied")).toBeNull();
    });

    // 3. Peer goes offline: MUST check consumed 7-segment infinite head hash and stay NOT denied!
    rerender(buildApp("list-offline"));
    await waitFor(() => {
      expect(screen.getByText("Peer Work Backend 824")).toBeTruthy();
    });
    expect(screen.queryByTestId("s824-label-groups-denied")).toBeNull();
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();
  });

  it("Should not combine view.catalog and cached first-page bucketHead on single-profile Separate List when infinite 200 omits page.total (#827)", async () => {
    const scopeBuckets = [
      { label_id: "pw-backend", total: 0 },
      { label_id: null, total: 0 },
    ];
    let missingAxisMode: "omit-total" | "explicit-zero" = "omit-total";
    let firstPageRealFetchTotal: number | null = 1;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionsQuery;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.limit === 1 && !f.label_group_by) {
        if (firstPageRealFetchTotal !== null) {
          return makePageResponse([], "c5", {
            page: {
              has_more: false,
              limit: 1,
              total: firstPageRealFetchTotal,
              working: 0,
              needs_you: 0,
              unit: "thread",
            },
          });
        }
        if (missingAxisMode === "omit-total") {
          return {
            sessions: [],
            page: { has_more: false, limit: 1, working: 0, needs_you: 0, unit: "thread" },
            label_catalog_revision: "c5",
          } as SessionCatalogPageResponse;
        }
        return makePageResponse([], "c5", {
          page: { has_more: false, limit: 1, total: 0, working: 0, needs_you: 0, unit: "thread" },
        });
      }
      return makePageResponse([], "c5", { label_buckets: scopeBuckets });
    });

    const queryClient = makeQueryClient();
    const noPrioCat = makeNoPriorityCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([noPrioCat]);
    const missingPrioRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };

    const buildApp = (mode: "scope-403" | "list-missing-axis", listKey = 1) => (
      <QueryClientProvider client={queryClient}>
        {mode === "scope-403" ? (
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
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
            key={listKey}
            computerId={PEER_ID}
            profileId="work"
            groupRef={missingPrioRef}
            labelSources={sources}
            testIdPrefix="s827"
          />
        )}
      </QueryClientProvider>
    );

    // Exact 8-segment `first-page` key observed by `SingleProfileLabelSectionsBody`'s `bucketHead`
    // (including `include_labels: true` as in `SingleProfileListWithGroupCatalogHarness` :385).
    const firstPageOpts = sessionCatalogPageQueryOptions(
      {
        all_workspaces: true,
        profile: "work",
        pinned: "exclude",
        include_labels: true,
        sort: "created",
        skip_total: false,
        label_view: "threads",
        limit: 1,
      },
      undefined,
      PEER_ID
    );

    // 0. `#853-(2)`: Populate the observed `first-page` key via a REAL fetch BEFORE the 403
    //    (zero `setQueryData`), verifying `page.total: 1` is genuinely cached.
    await queryClient.fetchQuery(firstPageOpts);
    expect(
      queryClient.getQueryData<SessionCatalogPageResponse>(firstPageOpts.queryKey)?.page.total
    ).toBe(1);

    // 1. Scope head gets 403 -> denies (PEER_ID, work) and resets pre-denial labeled cache.
    const { rerender } = render(buildApp("scope-403"));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // Re-populate the exact observed 8-segment `first-page` key via a REAL non-head fetch (e.g.
    // Together List) so `bucketHead.data?.page.total === 1` actually exists in the QueryCache right
    // before switching to Separate single-profile List (zero `setQueryData` anywhere!).
    await queryClient.fetchQuery(firstPageOpts);
    expect(
      queryClient.getQueryData<SessionCatalogPageResponse>(firstPageOpts.queryKey)?.page.total
    ).toBe(1);
    expect(gateStore.trackedDeniedHeadCount).toBe(1);
    firstPageRealFetchTotal = null;

    // 2. Switch to Separate single-profile List where infinite head omits `page.total`:
    //    MUST reject candidate, stay denied with 0 Retry, and NOT fall back to cached `first-page` total!
    rerender(buildApp("list-missing-axis", 1));
    await waitFor(() => {
      expect(screen.getByTestId("s827-label-groups-denied")).toBeTruthy();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(1);
    expect(screen.queryByRole("button", { name: /retry/i })).toBeNull();

    // 3. Remount with explicit `page.total: 0` on the infinite head itself: releases denial!
    missingAxisMode = "explicit-zero";
    rerender(buildApp("list-missing-axis", 2));
    await waitFor(() => {
      expect(screen.queryByTestId("s827-label-groups-denied")).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
  });

  it("Should reset open and closed folder partitions on Scope head 403 and never treat a closed-folder limit: 1 probe 403 as a profile head (#828)", async () => {
    const openPre = makeLabeledSession({
      id: "s828-open-pre",
      name: "Open Folder Pre 828",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
      folderId: "folder-open",
    });
    const openPost = makeLabeledSession({
      id: "s828-open-post",
      name: "Open Folder Post 828",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
      folderId: "folder-open",
    });
    const scopeBuckets = [
      { label_id: "pw-backend", total: 0 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];
    const folders: SessionFolderPayload[] = [
      {
        id: "folder-open",
        name: "Open Folder",
        position: 0,
        profile_id: "work",
        workspace_id: primaryWorkspaceFixture.id,
        session_count: 1,
        created_at: "2026-12-16T07:00:00Z",
        updated_at: "2026-12-16T07:00:00Z",
      },
      {
        id: "folder-closed",
        name: "Closed Folder",
        position: 1,
        profile_id: "work",
        workspace_id: primaryWorkspaceFixture.id,
        session_count: 2,
        created_at: "2026-12-16T07:00:00Z",
        updated_at: "2026-12-16T07:00:00Z",
      },
    ];
    const folds = { has: (id: string) => id === "folder-closed" };

    // --- Part A: real Scope head 403 resets open + closed folder partitions ---
    let holdPostReset = false;
    let resolveOpenPost: ((res: SessionCatalogPageResponse) => void) | null = null;
    let resolveClosedPost: ((res: SessionCatalogPageResponse) => void) | null = null;
    let scopeMode: "403" | "200" = "403";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionsQuery;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        if (scopeMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5", { label_buckets: scopeBuckets });
      }
      if (f.folder === "folder-open") {
        if (holdPostReset) {
          return await new Promise<SessionCatalogPageResponse>(resolve => {
            resolveOpenPost = resolve;
          });
        }
        return makePageResponse([openPre], "c5");
      }
      if (f.folder === "folder-closed") {
        if (holdPostReset) {
          return await new Promise<SessionCatalogPageResponse>(resolve => {
            resolveClosedPost = resolve;
          });
        }
        return makePageResponse([], "c5", {
          page: { has_more: false, limit: 1, total: 2, working: 0, needs_you: 0, unit: "thread" },
        });
      }
      return makePageResponse([], "c5");
    });

    const qcA = makeQueryClient();
    const peerWorkCat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([peerWorkCat]);

    function PartitionsHarness() {
      const partitions = useSessionListPartitions(
        {
          all_workspaces: true,
          profile: "work",
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
        },
        folders,
        folds,
        true,
        false,
        undefined,
        PEER_ID
      );
      const openPage = partitions?.pages.get("folder-open");
      const closedPage = partitions?.pages.get("folder-closed");
      return (
        <div>
          <div data-testid="open-folder-828">
            {openPage?.sessions.map(s => (
              <span key={s.id}>{s.name}</span>
            ))}
          </div>
          <span data-testid="closed-folder-total-828">{closedPage?.total ?? "none"}</span>
        </div>
      );
    }

    const buildPartA = (mountScope: boolean, scopeKey = 1) => (
      <QueryClientProvider client={qcA}>
        <PartitionsHarness />
        {mountScope ? (
          <SessionsBoardLabelColumns
            key={scopeKey}
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        ) : null}
      </QueryClientProvider>
    );

    const rA = render(buildPartA(false));
    await waitFor(() => {
      expect(screen.getByText("Open Folder Pre 828")).toBeTruthy();
      expect(screen.getByTestId("closed-folder-total-828").textContent).toBe("2");
    });

    holdPostReset = true;
    rA.rerender(buildPartA(true, 1));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
      expect(resolveOpenPost).not.toBeNull();
      expect(resolveClosedPost).not.toBeNull();
    });
    expect(screen.queryByText("Open Folder Pre 828")).toBeNull();
    expect(screen.getByTestId("closed-folder-total-828").textContent).toBe("none");

    scopeMode = "200";
    rA.rerender(buildPartA(true, 2));
    await act(async () => {
      resolveOpenPost!(makePageResponse([openPost], "c5"));
      resolveClosedPost!(
        makePageResponse([], "c5", {
          page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0, unit: "thread" },
        })
      );
    });
    await waitFor(() => {
      expect(screen.getByText("Open Folder Post 828")).toBeTruthy();
      expect(screen.getByTestId("closed-folder-total-828").textContent).toBe("1");
    });
    rA.unmount();

    // --- Part B: closed-folder limit: 1 probe returning 403 MUST NOT record a profile head denial ---
    const qcB = makeQueryClient();
    const gateB = getLabeledCatalogGateStore(qcB)!;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.folder === "folder-closed") {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.folder === "folder-open") {
        return makePageResponse([openPost], "c5");
      }
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        return makePageResponse([], "c5", { label_buckets: scopeBuckets });
      }
      return makePageResponse([], "c5");
    });

    const rB = render(
      <QueryClientProvider client={qcB}>
        <PartitionsHarness />
        <SessionsBoardLabelColumns
          baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
          computerId={PEER_ID}
          labelSources={sources}
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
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
    await waitFor(() => {
      expect(screen.getByText("Open Folder Post 828")).toBeTruthy();
    });
    expect(gateB.trackedDeniedHeadCount).toBe(0);
    expect(gateB.resetCount).toBe(0);
    expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
    rB.unmount();
  });

  it("Should ignore a stale first 403 from Window A whose fetch started before Window C released the profile denial (#831-(3))", async () => {
    const teamCard = makeLabeledSession({
      id: "s831-team",
      name: "Peer Work Alpha 831",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-team",
      groupName: "Team",
      labelId: "pw-alpha",
      labelName: "Alpha",
    });
    const teamBuckets = [
      { label_id: "pw-alpha", total: 1 },
      { label_id: null, total: 0 },
    ];

    let rejectAFirst: ((err: Error) => void) | null = null;
    let aCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        aCalls += 1;
        return await new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
          if (aCalls === 1) rejectAFirst = reject;
        });
      }
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "pw-team" || matchesLabel(f, "pw-alpha")) {
        return makePageResponse(
          f.limit === 1 || matchesLabel(f, "pw-alpha") ? [teamCard] : [],
          "c5",
          { label_buckets: teamBuckets }
        );
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    const cat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([cat]);

    const buildApp = (showA: boolean, showC: boolean) => (
      <QueryClientProvider client={queryClient}>
        <div data-testid="win-831-b">
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        </div>
        {showA ? (
          <div data-testid="win-831-a">
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={PEER_ID}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_PRIO_REF }}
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
        {showC ? (
          <div data-testid="win-831-c">
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={PEER_ID}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_TEAM_REF }}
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

    // 1. B (Scope) gets 403 -> denies profile (resetCount === 1).
    const { rerender } = render(buildApp(false, false));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-831-b")).getByTestId("board-label-source-denied")
      ).toBeTruthy();
    });
    expect(gateStore.resetCount).toBe(1);

    // 2. A (Priority) mounts and starts its FIRST fetch at E_A (held in-flight).
    rerender(buildApp(true, false));
    await waitFor(() => {
      expect(rejectAFirst).not.toBeNull();
    });

    // 3. C (Team) mounts after A started (E_C > E_A), gets valid 200, and releases profile denial
    //    (stamping release epoch with E_C).
    rerender(buildApp(true, true));
    await waitFor(() => {
      expect(within(screen.getByTestId("win-831-c")).getByText("Peer Work Alpha 831")).toBeTruthy();
      expect(
        within(screen.getByTestId("win-831-c")).queryByTestId("board-label-source-denied")
      ).toBeNull();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);

    // 4. A's real pre-release fetch (started at E_A < E_C) now rejects with its first 403:
    //    `isFetchAfterRelease` MUST reject it as stale so C stays healthy with zero second reset!
    await act(async () => {
      rejectAFirst!(
        new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" })
      );
    });
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-831-a")).getByTestId("board-label-source-denied")
      ).toBeTruthy();
    });
    expect(gateStore.trackedDeniedHeadCount).toBe(0);
    expect(gateStore.resetCount).toBe(1);
    expect(within(screen.getByTestId("win-831-c")).getByText("Peer Work Alpha 831")).toBeTruthy();
    expect(
      within(screen.getByTestId("win-831-c")).queryByTestId("board-label-source-denied")
    ).toBeNull();
  });

  it("Should automatically recover local Window B via #825 reset refetch after local Window A head 403 with zero refetchQueries (#835)", async () => {
    const scopeCardPre = makeLabeledSession({
      id: "s835-pre",
      name: "Local Work Backend Pre 835",
      profileName: "work",
      groupId: "lw-scope",
      groupName: "Scope",
      labelId: "lw-backend",
      labelName: "Backend",
    });
    const scopeCardPost = makeLabeledSession({
      id: "s835-post",
      name: "Local Work Backend Post 835",
      profileName: "work",
      groupId: "lw-scope",
      groupName: "Scope",
      labelId: "lw-backend",
      labelName: "Backend",
    });
    const scopeBuckets = [
      { label_id: "lw-backend", total: 1 },
      { label_id: "lw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let scopeHeadCalls = 0;
    let resolveScopePostReset: ((res: SessionCatalogPageResponse) => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "lw-prio" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "lw-scope" && f.limit === 1) {
        scopeHeadCalls += 1;
        if (scopeHeadCalls === 1) {
          return makePageResponse([scopeCardPre], "c5", { label_buckets: scopeBuckets });
        }
        return await new Promise<SessionCatalogPageResponse>(resolve => {
          resolveScopePostReset = resolve;
        });
      }
      if (matchesLabel(f, "lw-backend")) {
        return makePageResponse([scopeHeadCalls <= 1 ? scopeCardPre : scopeCardPost], "c5", {
          label_buckets: scopeBuckets,
        });
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const localWorkCat = makeThreeGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "work",
      revision: "c5",
      prefix: "lw",
    });
    const sources = makeLabelSources([localWorkCat]);
    const localPrioRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "work",
      id: "lw-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };
    const localScopeRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "work",
      id: "lw-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };

    const buildWindows = (mountA: boolean) => (
      <QueryClientProvider client={queryClient}>
        <div data-testid="win-835-b">
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={LOCAL_COMPUTER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: localScopeRef }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        </div>
        {mountA ? (
          <div data-testid="win-835-a">
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={LOCAL_COMPUTER_ID}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: localPrioRef }}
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

    // 1. Local Window B (Scope) loads initial 200.
    const { rerender } = render(buildWindows(false));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-835-b")).getByText("Local Work Backend Pre 835")
      ).toBeTruthy();
    });
    expect(scopeHeadCalls).toBe(1);

    // 2. Local Window A (Priority) mounts and gets 403 -> `#825` records denial epoch FIRST, then
    //    resets & refetches active local Window B (Scope) automatically!
    rerender(buildWindows(true));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-835-b")).getByTestId("board-label-source-denied")
      ).toBeTruthy();
      expect(resolveScopePostReset).not.toBeNull();
    });
    expect(scopeHeadCalls).toBe(2);
    expect(
      within(screen.getByTestId("win-835-b")).queryByText("Local Work Backend Pre 835")
    ).toBeNull();

    // 3. Access returns: Window B's `#825` post-reset refetch resolves 200 -> Window B recovers
    //    with ZERO queryClient.refetchQueries call!
    await act(async () => {
      resolveScopePostReset!(
        makePageResponse([scopeCardPost], "c5", { label_buckets: scopeBuckets })
      );
    });
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-835-b")).getByText("Local Work Backend Post 835")
      ).toBeTruthy();
      expect(
        within(screen.getByTestId("win-835-b")).queryByTestId("board-label-source-denied")
      ).toBeNull();
    });
  });

  it("Should stamp release with accepted head fetch-start epoch so concurrent C started after B's start still records denial and runs #825 reset (#838-(1))", async () => {
    const scopeCard = makeLabeledSession({
      id: "s838-scope",
      name: "Peer Work Backend 838",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-scope",
      groupName: "Scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });
    const scopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let resolveB: ((res: SessionCatalogPageResponse) => void) | null = null;
    let rejectC: ((err: Error) => void) | null = null;
    let scopeHeadCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        scopeHeadCalls += 1;
        if (scopeHeadCalls === 1) {
          return await new Promise<SessionCatalogPageResponse>(resolve => {
            resolveB = resolve;
          });
        }
        // Post-reset refetch of B after C's 403 stays held so B visibly hides!
        return await new Promise<SessionCatalogPageResponse>(() => undefined);
      }
      if (matchesLabel(f, "pw-backend")) {
        return makePageResponse([scopeCard], "c5", { label_buckets: scopeBuckets });
      }
      if (f.label_group_by === "pw-team" && f.limit === 1) {
        return await new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
          rejectC = reject;
        });
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    const cat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([cat]);

    const buildWindows = (showB: boolean, showC: boolean) => (
      <QueryClientProvider client={queryClient}>
        <div data-testid="win-838-a">
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_PRIO_REF }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        </div>
        {showB ? (
          <div data-testid="win-838-b">
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={PEER_ID}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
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
        {showC ? (
          <div data-testid="win-838-c">
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={PEER_ID}
              labelSources={sources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_TEAM_REF }}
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

    // 1. A gets 403 -> profile denied (resetCount === 1).
    const { rerender } = render(buildWindows(false, false));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-838-a")).getByTestId("board-label-source-denied")
      ).toBeTruthy();
    });
    expect(gateStore.resetCount).toBe(1);

    // 2. B starts fetch at E_B (held), then C starts fetch at E_C > E_B (held).
    rerender(buildWindows(true, false));
    await waitFor(() => {
      expect(resolveB).not.toBeNull();
    });
    rerender(buildWindows(true, true));
    await waitFor(() => {
      expect(rejectC).not.toBeNull();
    });

    // 3. B resolves 200 -> accepted! Stamps release with E_B (NOT accept time > E_C).
    await act(async () => {
      resolveB!(makePageResponse([scopeCard], "c5", { label_buckets: scopeBuckets }));
    });
    await waitFor(() => {
      expect(
        within(screen.getByTestId("win-838-b")).getByText("Peer Work Backend 838")
      ).toBeTruthy();
      expect(gateStore.trackedDeniedHeadCount).toBe(0);
    });

    // 4. C's 403 (started at E_C > E_B) now arrives: MUST record denial AND run `#825` reset #2!
    await act(async () => {
      rejectC!(
        new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" })
      );
    });
    await waitFor(() => {
      expect(gateStore.trackedDeniedHeadCount).toBe(1);
      expect(gateStore.resetCount).toBe(2);
      expect(
        within(screen.getByTestId("win-838-b")).getByTestId("board-label-source-denied")
      ).toBeTruthy();
    });
    expect(within(screen.getByTestId("win-838-b")).queryByText("Peer Work Backend 838")).toBeNull();
  });

  it("Should run #825 reset only on transition into denial, not on subsequent search-string 403s while already denied (#838-(2))", async () => {
    let siblingRefetches = 0;
    let initial403Hits = 0;
    let alpha403Hits = 0;
    let beta403Hits = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        if (f.q === "alpha") alpha403Hits += 1;
        else if (f.q === "beta") beta403Hits += 1;
        else initial403Hits += 1;
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.board_column?.includes("working") && f.label?.includes("pw-urgent")) {
        siblingRefetches += 1;
        return makePageResponse([], "c5");
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    const cat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([cat]);

    function SiblingBoard() {
      useSessionsBoardPage(
        {
          all_workspaces: true,
          profile: "work",
          board_column: ["working"],
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
        },
        true,
        PEER_ID
      );
      return null;
    }

    const buildApp = (mountHead: boolean, search: string) => (
      <QueryClientProvider client={queryClient}>
        <SiblingBoard />
        {mountHead ? (
          <SingleProfileListWithGroupCatalogHarness
            computerId={PEER_ID}
            profileId="work"
            groupRef={WORK_PRIO_REF}
            labelSources={sources}
            testIdPrefix="s838-2"
            search={search}
          />
        ) : null}
      </QueryClientProvider>
    );

    // 0. Mount active sibling board first so its initial fetch settles before denial.
    const { rerender } = render(buildApp(false, ""));
    await waitFor(() => {
      expect(siblingRefetches).toBe(1);
    });

    // 1. Initial transition into denial runs `#825` reset ONCE (`resetCount === 1`) AND the
    //    deferred `setTimeout(..., 0)` refetch timer actually runs (`siblingRefetches` 1 -> 2).
    rerender(buildApp(true, ""));
    await waitFor(() => {
      expect(screen.getByTestId("s838-2-label-groups-denied")).toBeTruthy();
      expect(initial403Hits).toBe(1);
      expect(gateStore.resetCount).toBe(1);
      expect(siblingRefetches).toBe(2);
    });
    const siblingFetchesAfterFirstDenial = siblingRefetches;

    // 2. `#853-(4)`: While profile is ALREADY denied, type 2 new search strings returning 403:
    //    assert BOTH `alpha` and `beta` received a 403, flush timers, and confirm zero extra
    //    resets or deferred refetch bursts on the active sibling query.
    rerender(buildApp(true, "alpha"));
    await waitFor(() => {
      expect(alpha403Hits).toBe(1);
    });
    rerender(buildApp(true, "beta"));
    await waitFor(() => {
      expect(beta403Hits).toBe(1);
    });
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 25));
    });

    expect(gateStore.resetCount).toBe(1);
    expect(siblingRefetches).toBe(siblingFetchesAfterFirstDenial);
  });

  it("Should drop a late pre-denial 200 whose fetch started before a real labelHead denial via profile epoch so old rows never leak (#825 Rule 2, #853-(1))", async () => {
    const leakedRow = makeLabeledSession({
      id: "s825-leaked",
      name: "Late PreDenial Leaked Row 825",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });

    let resolveEarlyUrgent: ((res: SessionCatalogPageResponse) => void) | null = null;
    let rejectScopeHead: ((err: Error) => void) | null = null;
    let urgentFetches = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        return new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
          rejectScopeHead = reject;
        });
      }
      if (f.label?.includes("pw-urgent")) {
        urgentFetches += 1;
        if (urgentFetches === 1) {
          return new Promise<SessionCatalogPageResponse>(resolve => {
            resolveEarlyUrgent = resolve;
          });
        }
        return new Promise<SessionCatalogPageResponse>(() => {
          // Hold post-reset refetch pending so any un-dropped leaked row stays visible.
        });
      }
      return Promise.resolve(makePageResponse([], "c5"));
    });

    const queryClient = makeQueryClient();
    const cat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([cat]);

    function UrgentCatalogHarness() {
      const urgent = useSessionCatalog(
        { kind: "all" },
        {
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
          sort: "created",
        },
        true,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      return (
        <div data-testid="late-urgent-825">
          {urgent.sessions.map(s => (
            <span key={s.id}>{s.name}</span>
          ))}
        </div>
      );
    }

    const buildApp = (mountScopeHead: boolean) => (
      <QueryClientProvider client={queryClient}>
        <UrgentCatalogHarness />
        {mountScopeHead ? (
          <SingleProfileListWithGroupCatalogHarness
            computerId={PEER_ID}
            profileId="work"
            groupRef={WORK_SCOPE_REF}
            labelSources={sources}
            testIdPrefix="s825-head"
          />
        ) : null}
      </QueryClientProvider>
    );

    // 1. Independent `Urgent` list (DIFFERENT selector from Scope; `lastDenialEpoch === 0`)
    //    starts fetch #1 at E1 and stays in flight.
    const { rerender } = render(buildApp(false));
    await waitFor(() => {
      expect(resolveEarlyUrgent).not.toBeNull();
    });

    // 2. Real `labelHead` (Scope) starts fetching at E2 > E1 and stays in flight.
    rerender(buildApp(true));
    await waitFor(() => {
      expect(rejectScopeHead).not.toBeNull();
    });

    // 3. Same-turn concurrent settlement race: Scope head rejects 403 first (recording profile
    //    `headDeniedEpoch`/`headBarrierEpoch` = E3 in Tick 2a) while `Urgent`'s retryer promise
    //    already fulfilled in Tick 1b (so `cancelQueries` cannot un-fulfill it) and calls
    //    `setData(leakedRow)` in Tick 2b with `startedEpoch = E1 <= E3` and `lastDenialEpoch = 0`.
    //    ONLY the profile epoch in `minDenialEpoch` catches and drops `leakedRow`!
    await act(async () => {
      rejectScopeHead!(
        new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        })
      );
      // Align TanStack's retryer `.then(resolve).catch(reject)` (2 hops for reject vs 1 hop for
      // resolve) so `retryerUrgent.promise` resolves right after `retryerScope` rejects and calls
      // `setData(leakedRow)` strictly after Scope's error event has recorded the profile epoch.
      await Promise.resolve();
      resolveEarlyUrgent!(makePageResponse([leakedRow], "c5"));
    });

    await waitFor(() => {
      expect(screen.getByTestId("s825-head-label-groups-denied")).toBeTruthy();
      expect(urgentFetches).toBeGreaterThanOrEqual(2);
    });
    expect(screen.queryByText("Late PreDenial Leaked Row 825")).toBeNull();
  });

  it("Should recover single-profile Separate List after its own head 403 via remote 15s poll and local remount while keeping #807 silent (#841)", async () => {
    const peerUrgent = makeLabeledSession({
      id: "s841-peer-urgent",
      name: "Peer Work Urgent 841",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const peerBackend = makeLabeledSession({
      id: "s841-peer-backend",
      name: "Peer Work Backend 841",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-scope",
      groupName: "Scope",
      labelId: "pw-backend",
      labelName: "Backend",
    });
    const prioBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const scopeBuckets = [
      { label_id: "pw-backend", total: 1 },
      { label_id: "pw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];

    let prioMode: "403" | "200" = "403";
    let prioHeadFetches = 0;
    let scopeHeadFetches = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        prioHeadFetches += 1;
        if (prioMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([peerUrgent], "c5", { label_buckets: prioBuckets });
      }
      if (matchesLabel(f, "pw-urgent")) {
        return makePageResponse([peerUrgent], "c5", { label_buckets: prioBuckets });
      }
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        scopeHeadFetches += 1;
        return makePageResponse([peerBackend], "c5", { label_buckets: scopeBuckets });
      }
      if (matchesLabel(f, "pw-backend")) {
        return makePageResponse([peerBackend], "c5", { label_buckets: scopeBuckets });
      }
      return makePageResponse([], "c5");
    });

    // --- Part A: Remote peer (`#807-1` + 15s poll recovery, zero refetchQueries) ---
    // Control polling only. React and deferred query notifications keep their own timers.
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    try {
      const qcRemote = makeQueryClient();
      const gateRemote = getLabeledCatalogGateStore(qcRemote)!;
      const peerCat = makeThreeGroupCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        prefix: "pw",
      });
      const peerSources = makeLabelSources([peerCat]);
      const buildRemote = (listKey: number | null, mountB: boolean) => (
        <QueryClientProvider client={qcRemote}>
          {listKey !== null ? (
            <div data-testid="win-841-a">
              <SingleProfileListWithGroupCatalogHarness
                key={listKey}
                computerId={PEER_ID}
                profileId="work"
                groupRef={WORK_PRIO_REF}
                labelSources={peerSources}
                testIdPrefix="s841-a"
              />
            </div>
          ) : null}
          {mountB ? (
            <div data-testid="win-841-b">
              <SessionsBoardLabelColumns
                baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
                computerId={PEER_ID}
                labelSources={peerSources}
                labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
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

      // 1. Window A Separate List Priority gets 403; Window B Scope gets 200 and releases profile.
      const rRemote = render(buildRemote(1, false));
      await waitFor(() => {
        expect(screen.getByTestId("s841-a-label-groups-denied")).toBeTruthy();
      });
      expect(gateRemote.trackedDeniedHeadCount).toBe(1);
      expect(gateRemote.resetCount).toBe(1);

      rRemote.rerender(buildRemote(null, true));
      await waitFor(() => {
        expect(
          within(screen.getByTestId("win-841-b")).getByText("Peer Work Backend 841")
        ).toBeTruthy();
        expect(gateRemote.trackedDeniedHeadCount).toBe(0);
      });

      // 2. Remount A while Priority STILL returns 403: `#807` holds (no new denial/reset, B stable).
      const scopeBeforeRemount = scopeHeadFetches;
      rRemote.rerender(buildRemote(2, true));
      await waitFor(() => {
        expect(screen.getByTestId("s841-a-label-groups-denied")).toBeTruthy();
      });
      expect(gateRemote.trackedDeniedHeadCount).toBe(0);
      expect(gateRemote.resetCount).toBe(1);
      expect(scopeHeadFetches).toBe(scopeBeforeRemount);
      expect(
        within(screen.getByTestId("win-841-b")).getByText("Peer Work Backend 841")
      ).toBeTruthy();

      // 3. One 15s remote poll while STILL 403: exactly 1 request per 15s (not a loop `#601`), `#807` holds.
      const prioBefore403Poll = prioHeadFetches;
      await act(async () => {
        await vi.advanceTimersByTimeAsync(14_999);
      });
      expect(prioHeadFetches).toBe(prioBefore403Poll);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1);
      });
      expect(prioHeadFetches).toBe(prioBefore403Poll + 1);
      expect(gateRemote.trackedDeniedHeadCount).toBe(0);
      expect(gateRemote.resetCount).toBe(1);
      expect(
        within(screen.getByTestId("win-841-b")).getByText("Peer Work Backend 841")
      ).toBeTruthy();

      // 4. Restore Priority access on server WITHOUT remounting A and WITHOUT refetchQueries:
      //    next 15s remote poll automatically recovers A!
      prioMode = "200";
      await act(async () => {
        await vi.advanceTimersByTimeAsync(14_999);
      });
      expect(prioHeadFetches).toBe(prioBefore403Poll + 1);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1);
      });
      expect(prioHeadFetches).toBe(prioBefore403Poll + 2);
      await waitFor(() => {
        expect(
          within(screen.getByTestId("win-841-a")).getByText("Peer Work Urgent 841")
        ).toBeTruthy();
        expect(screen.queryByTestId("s841-a-label-groups-denied")).toBeNull();
      });
      rRemote.unmount();
    } finally {
      vi.useRealTimers();
    }

    // --- Part B: Local variant (remount recovers A with zero refetchQueries) ---
    const localUrgent = makeLabeledSession({
      id: "s841-loc-urgent",
      name: "Local Work Urgent 841",
      profileName: "work",
      groupId: "lw-prio",
      labelId: "lw-urgent",
    });
    const localBackend = makeLabeledSession({
      id: "s841-loc-backend",
      name: "Local Work Backend 841",
      profileName: "work",
      groupId: "lw-scope",
      groupName: "Scope",
      labelId: "lw-backend",
      labelName: "Backend",
    });
    const localPrioBuckets = [
      { label_id: "lw-urgent", total: 1 },
      { label_id: "lw-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localScopeBuckets = [
      { label_id: "lw-backend", total: 1 },
      { label_id: "lw-frontend", total: 0 },
      { label_id: null, total: 0 },
    ];
    let localPrioMode: "403" | "200" = "403";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "lw-prio" && f.limit === 1) {
        if (localPrioMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([localUrgent], "c5", { label_buckets: localPrioBuckets });
      }
      if (matchesLabel(f, "lw-urgent")) {
        return makePageResponse([localUrgent], "c5", { label_buckets: localPrioBuckets });
      }
      if (f.label_group_by === "lw-scope" && f.limit === 1) {
        return makePageResponse([localBackend], "c5", { label_buckets: localScopeBuckets });
      }
      if (matchesLabel(f, "lw-backend")) {
        return makePageResponse([localBackend], "c5", { label_buckets: localScopeBuckets });
      }
      return makePageResponse([], "c5");
    });

    const qcLocal = makeQueryClient();
    const localCat = makeThreeGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "work",
      revision: "c5",
      prefix: "lw",
    });
    const localSources = makeLabelSources([localCat]);
    const localPrioRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "work",
      id: "lw-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };
    const localScopeRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "work",
      id: "lw-scope",
      fallbackGroupName: "Scope",
      fallbackGroupNameKey: "scope",
      fallbackGroupMode: "single",
    };
    const buildLocal = (listKey: number | null, mountB: boolean) => (
      <QueryClientProvider client={qcLocal}>
        {listKey !== null ? (
          <SingleProfileListWithGroupCatalogHarness
            key={listKey}
            computerId={LOCAL_COMPUTER_ID}
            profileId="work"
            groupRef={localPrioRef}
            labelSources={localSources}
            testIdPrefix="s841-loc"
          />
        ) : null}
        {mountB ? (
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={LOCAL_COMPUTER_ID}
            labelSources={localSources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: localScopeRef }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        ) : null}
      </QueryClientProvider>
    );

    const rLocal = render(buildLocal(1, false));
    await waitFor(() => {
      expect(screen.getByTestId("s841-loc-label-groups-denied")).toBeTruthy();
    });
    rLocal.rerender(buildLocal(null, true));
    await waitFor(() => {
      expect(screen.getByText("Local Work Backend 841")).toBeTruthy();
    });
    // Restore local Priority access and remount A (production trigger, zero refetchQueries): recovers!
    localPrioMode = "200";
    rLocal.rerender(buildLocal(2, true));
    await waitFor(() => {
      expect(screen.getByText("Local Work Urgent 841")).toBeTruthy();
      expect(screen.queryByTestId("s841-loc-label-groups-denied")).toBeNull();
    });
    rLocal.unmount();
  });

  it("Should show loading then Retry for a new grouping after profile recovery", async () => {
    const client = makeQueryClient();
    const sources = makeLabelSources([
      makeThreeGroupCatalog({
        computerId: PEER_ID,
        computerName: "peer-box",
        profileId: "work",
        revision: "c5",
        prefix: "pw",
      }),
    ]);
    const grouped = (group: SessionLabelRef, key: number) => (
      <QueryClientProvider client={client}>
        <SingleProfileListWithGroupCatalogHarness
          key={key}
          computerId={PEER_ID}
          profileId="work"
          groupRef={group}
          labelSources={sources}
          testIdPrefix="recovered"
        />
      </QueryClientProvider>
    );
    const gate = getLabeledCatalogGateStore(client)!;
    let rejectScope!: (err: Error) => void;
    const response = new Promise<SessionCatalogPageResponse>((_resolve, reject) => {
      rejectScope = reject;
    });
    let denied = true;
    let scopeReads = 0;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (denied)
        throw new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" });
      const scope = f.label_group_by === "pw-scope";
      if (scope && ++scopeReads === 1) return response;
      const ids = scope ? ["pw-backend", "pw-frontend", null] : ["pw-urgent", "pw-high", null];
      return makePageResponse([], "c5", {
        label_buckets: ids.map(label_id => ({ label_id, total: 0 })),
      });
    });
    const { rerender } = render(grouped(WORK_PRIO_REF, 1));
    const note = "recovered-label-groups-denied";
    const retry = "recovered-label-groups-retry";
    await screen.findByTestId(note);
    denied = false;
    rerender(grouped(WORK_PRIO_REF, 2));
    await waitFor(() => expect(gate.trackedDeniedHeadCount).toBe(0));
    rerender(grouped(WORK_SCOPE_REF, 3));
    await waitFor(() => expect(scopeReads).toBe(1));
    expect(screen.queryByTestId(note)).toBeNull();
    expect(screen.queryByTestId(retry)).toBeNull();
    await act(async () => {
      rejectScope(new SessionApiError("Unavailable", 503));
    });
    const button = await screen.findByTestId(retry);
    expect(screen.getAllByRole("button", { name: /Retry/ })).toEqual([button]);
    expect(screen.queryByTestId(note)).toBeNull();
    fireEvent.click(button);
    await waitFor(() => expect(scopeReads).toBe(2));
    await waitFor(() => expect(screen.queryByTestId(retry)).toBeNull());
    expect(screen.queryByTestId(note)).toBeNull();
  });

  it("Should exclude pre-denial unlabeled include_labels=true copies from offline labeled aggregation while keeping post-denial pages and preserving #823 (#842)", async () => {
    const localUrgent = makeLabeledSession({
      id: "s842-loc-urgent",
      name: "Local Urgent 842",
      profileName: "default",
      groupId: "lg-prio",
      labelId: "lg-urgent",
    });
    const oldPeerHigh = makeLabeledSession({
      id: "s842-high-old",
      name: "Peer Work High Old 842",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-high",
      labelName: "High",
    });
    const prePeerUrgent = makeLabeledSession({
      id: "s842-urgent-pre",
      name: "Peer Work Urgent Pre 842",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const postPeerUrgent = makeLabeledSession({
      id: "s842-urgent-post",
      name: "Peer Work Urgent Post 842",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
      labelName: "Urgent",
    });
    const localPrioBuckets = [
      { label_id: "lg-urgent", total: 1 },
      { label_id: "lg-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const prePeerBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 1 },
      { label_id: null, total: 0 },
    ];
    const postPeerBuckets = [
      { label_id: "pw-urgent", total: 1 },
      { label_id: "pw-high", total: 0 },
      { label_id: null, total: 0 },
    ];

    let phase: "pre" | "403" | "post" = "pre";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, _signal, computerId) => {
      const f = query as SessionListFilters;
      const cid = computerId ?? LOCAL_COMPUTER_ID;
      if (cid === LOCAL_COMPUTER_ID) {
        if (!f.label_group_by) {
          return makePageResponse([localUrgent], "c3");
        }
        return makePageResponse(
          f.limit === 1 || matchesLabel(f, "lg-urgent") ? [localUrgent] : [],
          "c3",
          { label_buckets: localPrioBuckets }
        );
      }
      // Unlabeled List page (`include_labels: true` alone, NO label constraints): caches `oldPeerHigh`!
      if (!f.label_group_by && !f.label_bucket && !f.label?.length) {
        return makePageResponse([oldPeerHigh], "c5");
      }
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
        if (phase === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (phase === "pre") {
          return makePageResponse([prePeerUrgent], "c5", { label_buckets: prePeerBuckets });
        }
        return makePageResponse([postPeerUrgent], "c5", { label_buckets: postPeerBuckets });
      }
      if (matchesLabel(f, "pw-high")) {
        return makePageResponse(phase === "pre" ? [oldPeerHigh] : [], "c5", {
          label_buckets: phase === "pre" ? prePeerBuckets : postPeerBuckets,
        });
      }
      if (matchesLabel(f, "pw-urgent")) {
        return makePageResponse([phase === "pre" ? prePeerUrgent : postPeerUrgent], "c5", {
          label_buckets: phase === "pre" ? prePeerBuckets : postPeerBuckets,
        });
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const localCat = makeThreeGroupCatalog({
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "default",
      revision: "c3",
      prefix: "lg",
    });
    const peerWorkCat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sharedPrioRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-prio",
      fallbackGroupName: "Priority",
      fallbackGroupNameKey: "priority",
      fallbackGroupMode: "single",
    };

    function UnlabeledFlatListHarness({ peerStatus }: { peerStatus: "ok" | "offline" }) {
      const compSources = [
        makeComputerSource({ computerId: LOCAL_COMPUTER_ID, name: "This computer", read: "ok" }),
        makeComputerSource({ computerId: PEER_ID, name: "peer-box", read: peerStatus }),
      ];
      const flat = useSessionListTogetherFlatPages({
        sources: compSources,
        scope: { kind: "all" },
        view: {
          sort: "created",
          shelf: "active",
          groupFilters: { pinned: "exclude", include_labels: true },
          labelView: DEFAULT_SESSION_LABEL_VIEW_STATE,
          labelSources: makeLabelSources([localCat, { ...peerWorkCat, status: peerStatus }]),
        },
        enabled: true,
      });
      return (
        <div data-testid="unlabeled-flat-842">
          {flat.rows.map(row => (
            <span key={row.session.id}>{row.session.name}</span>
          ))}
        </div>
      );
    }

    const buildApp = (
      mode: "unlabeled-only" | "grouped-online" | "grouped-offline" | "unlabeled-offline",
      groupedKey = 1
    ) => {
      const peerStatus =
        mode === "grouped-offline" || mode === "unlabeled-offline" ? "offline" : "ok";
      const sources = makeLabelSources([localCat, { ...peerWorkCat, status: peerStatus }]);
      return (
        <QueryClientProvider client={queryClient}>
          {mode === "unlabeled-only" || mode === "unlabeled-offline" ? (
            <UnlabeledFlatListHarness peerStatus={peerStatus} />
          ) : (
            <div data-testid="grouped-842">
              <SessionListTogetherLabelSectionsBody
                key={groupedKey}
                sources={[
                  makeComputerSource({
                    computerId: LOCAL_COMPUTER_ID,
                    name: "This computer",
                    read: "ok",
                  }),
                  makeComputerSource({
                    computerId: PEER_ID,
                    name: "peer-box",
                    read: peerStatus,
                  }),
                ]}
                scope={{ kind: "all" }}
                view={sessionListViewFixture({
                  sort: "created",
                  groupFilters: { pinned: "exclude", include_labels: true },
                  labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: sharedPrioRef },
                  labelSources: sources,
                })}
                selection={undefined}
                collapsedThreads={EMPTY_SET}
                subagentThreads={new Map()}
                onThreadBranchChange={vi.fn()}
                onSelectSession={vi.fn()}
                sessionActions={sessionLifecycleActionsFixture()}
                testIdPrefix="s842"
              />
            </div>
          )}
        </QueryClientProvider>
      );
    };

    // 1. Open unlabeled flat List FIRST (before LabeledCatalogGateStore exists): caches `s842-high-old`
    //    in the unlabeled `include_labels: true` population!
    const { rerender } = render(buildApp("unlabeled-only"));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("unlabeled-flat-842")).getByText("Peer Work High Old 842")
      ).toBeTruthy();
    });

    // A second window uses a plain infinite List. This row exists only on
    // its first page, before this profile's denial.
    const plain = { profile: "work", include_labels: true };
    const oldInfiniteRow = {
      ...oldPeerHigh,
      id: "s2326-only",
      name: "High on old page",
      label_root_id: "s2326-only",
    };
    const infinite = new InfiniteQueryObserver(queryClient, {
      ...sessionCatalogOptions(plain, PEER_ID),
      queryFn: async ({ pageParam }) =>
        pageParam
          ? makePageResponse([], "c5")
          : makePageResponse([oldInfiniteRow], "c5", {
              page: { has_more: true, limit: 50, next_cursor: "next" },
            }),
    });
    const offlineIds = () =>
      readCachedOfflineThreadsForComputer(queryClient, PEER_ID, plain, peerWorkCat).sessions.map(
        row => row.id
      );
    await infinite.refetch();
    expect(offlineIds()).toContain(oldInfiniteRow.id);

    // 2. Open Priority grouping: caches `s842-high-old` and `s842-urgent-pre` in labeled pages too.
    rerender(buildApp("grouped-online", 1));
    await waitFor(() => {
      expect(screen.getByText("Peer Work High Old 842")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent Pre 842")).toBeTruthy();
      expect(screen.getByTestId("s842-label-section-count-lg-high").textContent).toBe("1");
    });

    // 3. Priority head returns 403 -> `#825` resets labeled pages while preserving unlabeled page (`#823`).
    phase = "403";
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

    // 4. Priority head recovers with valid 200 (`High = 0`, `Urgent = 1`) via production remount
    //    (zero refetchQueries) and loads post-denial Urgent page (`Peer Work Urgent Post 842`).
    phase = "post";
    rerender(buildApp("grouped-online", 2));
    await waitFor(() => {
      expect(gateStore.trackedDeniedHeadCount).toBe(0);
      expect(screen.getByText("Peer Work Urgent Post 842")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work High Old 842")).toBeNull();
    expect(screen.queryByTestId("s842-label-section-count-lg-high")).toBeNull();

    const appended = await infinite.fetchNextPage();
    expect(appended.data?.pages).toHaveLength(2);
    expect(appended.data?.pages[0]?.sessions[0]?.id).toBe(oldInfiniteRow.id);
    expect(offlineIds()).not.toContain(oldInfiniteRow.id);

    // 5. Go OFFLINE on Priority grouping: pre-denial `s842-high-old` from the unlabeled List MUST
    //    show in NEITHER rows NOR counts, while post-denial `Peer Work Urgent Post 842` DOES show!
    rerender(buildApp("grouped-offline", 2));
    await waitFor(() => {
      expect(screen.getByText("Local Urgent 842")).toBeTruthy();
      expect(screen.getByText("Peer Work Urgent Post 842")).toBeTruthy();
    });
    expect(screen.queryByText("Peer Work High Old 842")).toBeNull();
    expect(screen.queryByTestId("s842-label-section-lg-high")).toBeNull();
    expect(screen.queryByTestId("s842-label-section-count-lg-high")).toBeNull();
    expect(screen.getByTestId("s842-label-section-count-lg-urgent").textContent).toBe("1");

    // 6. `#823` stays intact: switching to the ordinary unlabeled List offline still has the
    //    unreset unlabeled page with `Peer Work High Old 842`!
    rerender(buildApp("unlabeled-offline"));
    await waitFor(() => {
      expect(
        within(screen.getByTestId("unlabeled-flat-842")).getByText("Peer Work High Old 842")
      ).toBeTruthy();
    });
    // A full network refresh authorizes the first page again.
    await infinite.refetch();
    expect(offlineIds()).toContain(oldInfiniteRow.id);
    infinite.destroy();
  });

  it("Should recover local Status Urgent column and local Archive shelf on the existing 60s Kanban poll after Scope head 403 -> reset refetch 403 -> restore access with zero refetchQueries (#846)", async () => {
    const localWorkingCard = makeLabeledSession({
      id: "s846-working",
      name: "Local Urgent Working Card 846",
      profileName: "default",
      computerId: LOCAL_COMPUTER_ID,
      groupId: "loc-prio",
      labelId: "loc-urgent",
    });
    const localArchiveCard = makeLabeledSession({
      id: "s846-archive",
      name: "Local Urgent Archive Card 846",
      profileName: "default",
      computerId: LOCAL_COMPUTER_ID,
      groupId: "loc-prio",
      labelId: "loc-urgent",
    });

    let accessAllowed = true;
    let workingCalls = 0;
    let archiveCalls = 0;
    let scopeDeniedHits = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionsQuery;
      if (f.label_group_by === "loc-scope" && f.limit === 1) {
        if (!accessAllowed) {
          scopeDeniedHits += 1;
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5", {
          label_buckets: [
            { label_id: "loc-backend", total: 0 },
            { label_id: "loc-frontend", total: 0 },
            { label_id: null, total: 0 },
          ],
        });
      }
      if (f.board_column?.includes("working") && f.label?.includes("loc-urgent")) {
        workingCalls += 1;
        if (!accessAllowed) {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([localWorkingCard], "c5");
      }
      if (f.archive === "only" && f.label?.includes("loc-urgent")) {
        archiveCalls += 1;
        if (!accessAllowed) {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([localArchiveCard], "c5");
      }
      return makePageResponse([], "c5");
    });

    // Control polling only. React and deferred query notifications keep their own timers.
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    try {
      const queryClient = makeQueryClient();
      const localCat = makeThreeGroupCatalog({
        computerId: LOCAL_COMPUTER_ID,
        computerName: "local",
        profileId: "default",
        revision: "c5",
        prefix: "loc",
      });
      const labelSources = makeLabelSources([localCat]);
      const localScopeRef: SessionLabelRef = {
        computerId: LOCAL_COMPUTER_ID,
        profileId: "default",
        id: "loc-scope",
        fallbackGroupName: "Scope",
        fallbackGroupNameKey: "scope",
        fallbackGroupMode: "single",
      };
      const urgentFilterView: SessionLabelViewState = {
        ...DEFAULT_SESSION_LABEL_VIEW_STATE,
        include: [
          {
            computerId: LOCAL_COMPUTER_ID,
            profileId: "default",
            id: "loc-urgent",
            fallbackGroupName: "Priority",
            fallbackGroupNameKey: "priority",
            fallbackGroupMode: "single",
            fallbackName: "Urgent",
            fallbackNameKey: "urgent",
          },
        ],
      };
      const localCompSources = [
        makeComputerSource({ computerId: LOCAL_COMPUTER_ID, name: "local", read: "ok" }),
      ];

      function LocalStatusAndArchiveHarness() {
        const working = useSessionsBoardPage(
          {
            all_workspaces: true,
            profile: "default",
            board_column: ["working"],
            label: ["loc-urgent"],
            label_catalog_revision: "c5",
            exclude_instance_main: true,
            subagents: "exclude",
          },
          true,
          LOCAL_COMPUTER_ID
        );
        const archive = useMultiComputerBoardShelf(
          localCompSources,
          { kind: "all" },
          { exclude_instance_main: true, subagents: "exclude" },
          { profile: "default" },
          "archive",
          true,
          urgentFilterView,
          labelSources
        );
        return (
          <div>
            <div data-testid="s846-working-col">
              <span data-testid="s846-working-denied">{String(Boolean(working.denied))}</span>
              {working.sessions.map(s => (
                <span key={s.id}>{s.name}</span>
              ))}
            </div>
            <div data-testid="s846-archive-shelf">
              <span data-testid="s846-archive-denied">
                {String((archive?.deniedSpecs?.size ?? 0) > 0)}
              </span>
              {archive?.sessions.map(s => (
                <span key={s.id}>{s.name}</span>
              ))}
            </div>
          </div>
        );
      }

      const buildApp = (mountScopeHead: boolean) => (
        <QueryClientProvider client={queryClient}>
          <LocalStatusAndArchiveHarness />
          {mountScopeHead ? (
            <SessionsBoardLabelColumns
              baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
              computerId={LOCAL_COMPUTER_ID}
              labelSources={labelSources}
              labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: localScopeRef }}
              lens={{ profile: "default" }}
              onLabelViewChange={vi.fn()}
              onOpen={vi.fn()}
              onToggleFold={vi.fn()}
              scope={{ kind: "all" }}
              together={false}
              workspaceNameOf={() => null}
            />
          ) : null}
        </QueryClientProvider>
      );

      // 1. Local Status Working column and Archive shelf load their Urgent cards.
      const { rerender } = render(buildApp(false));
      await waitFor(() => {
        expect(screen.getByText("Local Urgent Working Card 846")).toBeTruthy();
        expect(screen.getByText("Local Urgent Archive Card 846")).toBeTruthy();
      });

      // 2. Access revoked -> another window Scope head gets 403 -> `#825` reset refetches both
      //    Working and Archive, which ALSO get 403 -> both cards vanish and enter denied state.
      accessAllowed = false;
      rerender(buildApp(true));
      await waitFor(() => {
        expect(scopeDeniedHits).toBeGreaterThanOrEqual(1);
        expect(workingCalls).toBeGreaterThanOrEqual(2);
        expect(archiveCalls).toBeGreaterThanOrEqual(2);
        expect(screen.getByTestId("s846-working-denied").textContent).toBe("true");
        expect(screen.getByTestId("s846-archive-denied").textContent).toBe("true");
      });
      expect(screen.queryByText("Local Urgent Working Card 846")).toBeNull();
      expect(screen.queryByText("Local Urgent Archive Card 846")).toBeNull();

      // Both shelves recover on the 60 second poll without a change event.
      const beforeRecovery = [workingCalls, archiveCalls];
      accessAllowed = true;
      await act(async () => {
        await vi.advanceTimersByTimeAsync(59_999);
      });
      expect([workingCalls, archiveCalls]).toEqual(beforeRecovery);
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1);
      });
      expect([workingCalls, archiveCalls]).toEqual(beforeRecovery.map(count => count + 1));

      await waitFor(() => {
        expect(screen.getByText("Local Urgent Working Card 846")).toBeTruthy();
        expect(screen.getByText("Local Urgent Archive Card 846")).toBeTruthy();
        expect(screen.getByTestId("s846-working-denied").textContent).toBe("false");
        expect(screen.getByTestId("s846-archive-denied").textContent).toBe("false");
      });
    } finally {
      vi.useRealTimers();
    }
  });

  it("Should cancel and clear already-denied selectors on profile transition so unmounting an in-flight refetch never reverts old rows online or offline (#849)", async () => {
    const oldUrgent = makeLabeledSession({
      id: "s849-old-urgent",
      name: "Old PreFetch Urgent 849",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });

    let aFetchCount = 0;
    let aInFlightStarted = false;
    let bMode: "403" | "200" = "403";
    let scopeMode: "403" | "200" = "403";
    let holdPostRecoveryA = false;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        if (scopeMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5", {
          label_buckets: [
            { label_id: "pw-backend", total: 0 },
            { label_id: "pw-frontend", total: 0 },
            { label_id: null, total: 0 },
          ],
        });
      }
      if (f.label?.includes("pw-urgent") && f.sort === "created") {
        aFetchCount += 1;
        if (aFetchCount === 1) {
          return makePageResponse([oldUrgent], "c5");
        }
        if (aFetchCount === 2 || holdPostRecoveryA) {
          aInFlightStarted = true;
          return await new Promise<SessionCatalogPageResponse>(() => {
            // Held pending until unmount/cancel so TanStack retains #revertState if uncancelled.
          });
        }
        return makePageResponse([], "c5");
      }
      if (f.label?.includes("pw-urgent") && f.sort === "last_activity") {
        if (bMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5");
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const peerCatOnline = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      status: "ok",
      prefix: "pw",
    });
    const peerCatOffline = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      status: "offline",
      prefix: "pw",
    });
    const sourcesOnline = makeLabelSources([peerCatOnline]);
    const sourcesOffline = makeLabelSources([peerCatOffline]);

    function ListA() {
      const catA = useSessionCatalog(
        { kind: "all" },
        {
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
          sort: "created",
        },
        true,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      return (
        <div data-testid="s849-list-a">
          {catA.sessions.map(s => (
            <span key={s.id}>{s.name}</span>
          ))}
        </div>
      );
    }

    function ListB() {
      const catB = useSessionCatalog(
        { kind: "all" },
        {
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
          sort: "last_activity",
        },
        true,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      return <span data-testid="s849-list-b-denied">{String(Boolean(catB.denied))}</span>;
    }

    const buildApp = (opts: {
      mountA: boolean;
      mountB: boolean;
      bKey?: number;
      mountScope: boolean;
      scopeKey?: number;
      mountOfflinePrio?: boolean;
    }) => (
      <QueryClientProvider client={queryClient}>
        {opts.mountA ? <ListA key="list-a" /> : null}
        {opts.mountB ? <ListB key={`list-b-${opts.bKey ?? 1}`} /> : null}
        {opts.mountScope ? (
          <SessionsBoardLabelColumns
            key={`scope-${opts.scopeKey ?? 1}`}
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sourcesOnline}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        ) : null}
        {opts.mountOfflinePrio ? (
          <SingleProfileListWithGroupCatalogHarness
            computerId={PEER_ID}
            profileId="work"
            groupRef={WORK_PRIO_REF}
            labelSources={sourcesOffline}
            testIdPrefix="s849-offline"
          />
        ) : null}
      </QueryClientProvider>
    );

    // 1. List A (`sort: created`, `pw-urgent`) loads `Old PreFetch Urgent 849`.
    const { rerender } = render(buildApp({ mountA: true, mountB: false, mountScope: false }));
    await waitFor(() => {
      expect(screen.getByText("Old PreFetch Urgent 849")).toBeTruthy();
    });

    // 2. Start a remote refetch on List A (in flight; TanStack captures `#revertState` holding
    //    `Old PreFetch Urgent 849` with `#abortSignalConsumed = true`).
    void queryClient.refetchQueries({
      predicate: q => (q.queryKey[6] as SessionListFilters | undefined)?.sort === "created",
    });
    await waitFor(() => {
      expect(aInFlightStarted).toBe(true);
    });

    // 3. List B (`sort: last_activity`, SAME selector `pw-urgent`) gets 403 -> marks selector denied.
    rerender(buildApp({ mountA: true, mountB: true, bKey: 1, mountScope: false }));
    await waitFor(() => {
      expect(screen.getByTestId("s849-list-b-denied").textContent).toBe("true");
      expect(screen.queryByText("Old PreFetch Urgent 849")).toBeNull();
    });

    // 4. Scope head gets 403 -> runs profile reset (`#849`: MUST cancel A with `revert: false` and
    //    reset A even though `pw-urgent` is already in `deniedSelectors`!).
    rerender(buildApp({ mountA: true, mountB: true, bKey: 1, mountScope: true, scopeKey: 1 }));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });

    // 5. Unmount List A BEFORE its refetch responds: if `#849` skipped denied selectors, TanStack's
    //    `removeObserver` calls `cancel({ revert: true })` and resurrects `Old PreFetch Urgent 849`!
    rerender(buildApp({ mountA: false, mountB: true, bKey: 1, mountScope: true, scopeKey: 1 }));
    const aQuery = queryClient.getQueryCache().findAll({
      predicate: q => (q.queryKey[6] as SessionListFilters | undefined)?.sort === "created",
    })[0];
    expect(aQuery?.state.data).toBeUndefined();

    // 6. Scope recovers (`200`) and List B releases the `pw-urgent` selector (`200`), then List A
    //    remounts while its new fetch is pending -> `Old PreFetch Urgent 849` MUST NOT show online!
    scopeMode = "200";
    bMode = "200";
    holdPostRecoveryA = true;
    rerender(buildApp({ mountA: false, mountB: true, bKey: 2, mountScope: true, scopeKey: 2 }));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
      expect(screen.getByTestId("s849-list-b-denied").textContent).toBe("false");
    });
    rerender(buildApp({ mountA: true, mountB: true, bKey: 2, mountScope: true, scopeKey: 2 }));
    expect(screen.queryByText("Old PreFetch Urgent 849")).toBeNull();

    // 7. Peer goes offline -> Priority grouping MUST NOT show or count `Old PreFetch Urgent 849`!
    rerender(
      buildApp({
        mountA: false,
        mountB: false,
        mountScope: false,
        mountOfflinePrio: true,
      })
    );
    expect(screen.queryByText("Old PreFetch Urgent 849")).toBeNull();
    expect(screen.queryByTestId("s849-offline-label-section-count-pw-urgent")).toBeNull();
  });

  it("Should preserve optimistic setQueryData pinned reorder in another window after head 403 -> 200 recovery (#853-(5))", async () => {
    const pin1 = makeLabeledSession({
      id: "s853-pin-1",
      name: "Pinned Urgent First 853",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
      workspaceId: "ws-work",
      pinned: true,
    });
    const pin2 = makeLabeledSession({
      id: "s853-pin-2",
      name: "Pinned Urgent Second 853",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
      workspaceId: "ws-work",
      pinned: true,
    });

    let scopeMode: "403" | "200" = "403";

    // Hold `reorderPinnedSessions` and `moveSessionToFolder` pending so we observe the optimistic
    // `setQueryData` writes before `onSettled` invalidation runs (`#853-(5)`, `#859-(2)`).
    vi.mocked(reorderPinnedSessions).mockImplementation(() => new Promise(() => {}));
    vi.mocked(moveSessionToFolder).mockImplementation(() => new Promise(() => {}));
    vi.mocked(fetchSessionFolders).mockResolvedValue([
      {
        id: "folder-853",
        name: "Triage",
        position: 0,
        workspace_id: "ws-work",
      } as SessionFolderPayload,
    ]);
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        if (scopeMode === "403") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        return makePageResponse([], "c5", {
          label_buckets: [
            { label_id: "pw-backend", total: 0 },
            { label_id: "pw-frontend", total: 0 },
            { label_id: null, total: 0 },
          ],
        });
      }
      if (f.pinned === "only" && f.sort === "pinned" && f.label?.includes("pw-urgent")) {
        return makePageResponse([pin1, pin2], "c5");
      }
      if (f.sort === "created" && f.label?.includes("pw-urgent")) {
        return makePageResponse([pin1, pin2], "c5");
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const cat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([cat]);

    function PinnedWindowAndReorderHarness() {
      const pinned = useSessionCatalog(
        { kind: "project", workspaceId: "ws-work" },
        {
          pinned: "only",
          sort: "pinned",
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
        },
        true,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      const urgentList = useSessionCatalog(
        { kind: "project", workspaceId: "ws-work-folders" },
        {
          sort: "created",
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
        },
        true,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      const reorder = useSessionPinnedOrder(
        { computerId: PEER_ID, workspaceId: "ws-work", profile: "work" },
        pinned.sessions
      );
      const foldersState = useSessionFolders({
        workspaceId: "ws-work-folders",
        computerId: PEER_ID,
        profile: "work",
        enabled: true,
      });
      return (
        <div>
          <ul data-testid="s853-pinned-list">
            {pinned.sessions.map(s => (
              <li key={s.id}>{s.name}</li>
            ))}
          </ul>
          <ul data-testid="s853-folder-list">
            {urgentList.sessions.map(s => (
              <li key={s.id}>{`${s.name}:${s.folder_id ?? "root"}`}</li>
            ))}
          </ul>
          <button type="button" onClick={() => reorder?.([pin2.id, pin1.id])}>
            Reorder pinned
          </button>
          {foldersState.layout ? (
            <button
              type="button"
              onClick={() => foldersState.layout?.moveSession(pin1.id, "folder-853")}
            >
              Move to folder
            </button>
          ) : null}
        </div>
      );
    }

    const buildApp = (opts: { scopeKey: number; mountPinned: boolean }) => (
      <QueryClientProvider client={queryClient}>
        <SessionsBoardLabelColumns
          key={opts.scopeKey}
          baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
          computerId={PEER_ID}
          labelSources={sources}
          labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
          lens={{ profile: "work" }}
          onLabelViewChange={vi.fn()}
          onOpen={vi.fn()}
          onToggleFold={vi.fn()}
          scope={{ kind: "all" }}
          together={false}
          workspaceNameOf={() => null}
        />
        {opts.mountPinned ? <PinnedWindowAndReorderHarness /> : null}
      </QueryClientProvider>
    );

    // 1. Scope head fails with 403 -> sets persistent `headBarrierEpoch > 0`.
    const { rerender } = render(buildApp({ scopeKey: 1, mountPinned: false }));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });

    // 2. Scope head recovers (`200`) -> denial releases while `headBarrierEpoch` stays `> 0`.
    scopeMode = "200";
    rerender(buildApp({ scopeKey: 2, mountPinned: true }));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
      const items = within(screen.getByTestId("s853-pinned-list")).getAllByRole("listitem");
      expect(items.map(el => el.textContent)).toEqual([
        "Pinned Urgent First 853",
        "Pinned Urgent Second 853",
      ]);
      expect(screen.getByRole("button", { name: "Move to folder" })).toBeTruthy();
    });

    // 3. Reorder pinned (`useSessionPinnedOrder` calls `setQueryData`) AND move session to folder
    //    (`useSessionFolders.patchSessions` calls `setQueryData`): MUST keep both optimistic
    //    writes intact instead of wiping either list!
    fireEvent.click(screen.getByRole("button", { name: "Reorder pinned" }));
    await waitFor(() => {
      const items = within(screen.getByTestId("s853-pinned-list")).getAllByRole("listitem");
      expect(items.map(el => el.textContent)).toEqual([
        "Pinned Urgent Second 853",
        "Pinned Urgent First 853",
      ]);
    });

    fireEvent.click(screen.getByRole("button", { name: "Move to folder" }));
    await waitFor(() => {
      const items = within(screen.getByTestId("s853-folder-list")).getAllByRole("listitem");
      expect(items.map(el => el.textContent)).toEqual([
        "Pinned Urgent Second 853:root",
        "Pinned Urgent First 853:folder-853",
      ]);
    });
  });

  it("Should cancel cursor X with revert:false on selector purge so slot drop never reverts old rows in flat Together List (#857)", async () => {
    const preP1 = makeLabeledSession({
      id: "s857-p1-pre",
      name: "Flat Page1 Pre 857",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const preP2 = makeLabeledSession({
      id: "s857-p2-pre",
      name: "Flat Page2 Pre 857",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });
    const postP1 = makeLabeledSession({
      id: "s857-p1-post",
      name: "Flat Page1 Post 857",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });

    let phase: "pre" | "revoked" | "post" = "pre";
    let cursorXRefetchSignal: AbortSignal | undefined;
    let cursorXCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (query, signal) => {
      const f = query as SessionsQuery;
      if (f.cursor === "cur-857") {
        cursorXCalls += 1;
        if (phase === "pre") {
          return makePageResponse([preP2], "c5", {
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
        // In `revoked` (in-flight during page-1 403) and `post` (after recovery Load more),
        // hold cursor X pending so any reverted pre-denial rows would immediately show!
        cursorXRefetchSignal = signal;
        return await new Promise<SessionCatalogPageResponse>(() => {});
      }
      if (phase === "revoked") {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      return makePageResponse(phase === "pre" ? [preP1] : [postP1], "c5", {
        page: {
          has_more: true,
          next_cursor: "cur-857",
          limit: 50,
          total: 2,
          working: 2,
          needs_you: 0,
          unit: "thread",
        },
      });
    });

    const queryClient = makeQueryClient();
    const peerCat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const labelSources = makeLabelSources([peerCat]);
    const compSources = [makeComputerSource({ computerId: PEER_ID, name: "peer-box", read: "ok" })];
    const urgentFilterView: SessionLabelViewState = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      include: [
        {
          computerId: PEER_ID,
          profileId: "work",
          id: "pw-urgent",
          fallbackGroupName: "Priority",
          fallbackGroupNameKey: "priority",
          fallbackGroupMode: "single",
          fallbackName: "Urgent",
          fallbackNameKey: "urgent",
        },
      ],
    };

    function FlatTogetherHarness() {
      const view = sessionListViewFixture({
        computerId: PEER_ID,
        aggregate: true,
        allProjects: true,
        sort: "created",
        labelView: urgentFilterView,
        labelSources,
      });
      const flat = useSessionListTogetherFlatPages({
        sources: compSources,
        scope: { kind: "all" },
        view,
        enabled: true,
      });
      return (
        <div data-testid="s857-flat">
          {flat.rows.map(r => (
            <span key={r.session.id}>{r.session.name}</span>
          ))}
          {flat.nextToLoad ? (
            <button type="button" onClick={flat.handleLoadMore}>
              Load more flat
            </button>
          ) : null}
        </div>
      );
    }

    const buildApp = (appKey: number) => (
      <QueryClientProvider client={queryClient}>
        <FlatTogetherHarness key={`flat-${appKey}`} />
      </QueryClientProvider>
    );

    // 1. Flat Together List loads page 1 and cursor X (`Flat Page2 Pre 857`).
    const { rerender } = render(buildApp(1));
    await waitFor(() => {
      expect(screen.getByText("Flat Page1 Pre 857")).toBeTruthy();
      expect(screen.getByRole("button", { name: "Load more flat" })).toBeTruthy();
    });
    fireEvent.click(screen.getByRole("button", { name: "Load more flat" }));
    await waitFor(() => {
      expect(screen.getByText("Flat Page2 Pre 857")).toBeTruthy();
    });
    expect(cursorXCalls).toBe(1);

    // 2. Access is revoked -> catalog wake refetches both page 1 (returns 403) and cursor X
    //    (held pending). Selector purge cancels cursor X with `revert: false`, then slot drop
    //    removes cursor X's last observer: X's data MUST be `undefined` and signal aborted!
    phase = "revoked";
    await act(async () => {
      void queryClient.invalidateQueries({ queryKey: ["computer", PEER_ID, "sessions", "list"] });
    });
    await waitFor(() => {
      expect(screen.queryByText("Flat Page1 Pre 857")).toBeNull();
      expect(screen.queryByText("Flat Page2 Pre 857")).toBeNull();
      expect(cursorXCalls).toBeGreaterThanOrEqual(2);
    });
    const cursorXQuery = queryClient
      .getQueryCache()
      .findAll({ predicate: q => q.queryKey.at(-1) === "cursor:cur-857" })[0];
    expect(cursorXRefetchSignal?.aborted).toBe(true);
    expect(cursorXQuery?.state.data).toBeUndefined();
    expect(cursorXQuery?.state.fetchStatus).toBe("idle");
    expect(queryClient.isFetching({ queryKey: ["computer", PEER_ID, "sessions", "list"] })).toBe(0);

    // 3. After recovery, remount flat Together List and click Load more (cursor X held pending):
    //    old `Flat Page2 Pre 857` rows MUST NEVER appear!
    phase = "post";
    rerender(buildApp(2));
    await waitFor(() => {
      expect(screen.getByText("Flat Page1 Post 857")).toBeTruthy();
      expect(screen.getByRole("button", { name: "Load more flat" })).toBeTruthy();
    });
    fireEvent.click(screen.getByRole("button", { name: "Load more flat" }));
    await waitFor(() => {
      expect(cursorXCalls).toBeGreaterThanOrEqual(3);
    });
    expect(screen.queryByText("Flat Page2 Pre 857")).toBeNull();
  });

  it("Should drop previous search placeholder rows immediately on a profile head 403 before the pending search responds (#859-(1))", async () => {
    const urgentAlpha = makeLabeledSession({
      id: "s859-1-alpha",
      name: "Urgent Alpha Placeholder 859",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });

    let betaFetchStarted = false;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.label?.includes("pw-urgent")) {
        if (f.q === "beta") {
          betaFetchStarted = true;
          return await new Promise<SessionCatalogPageResponse>(() => {
            // Held pending: placeholder rows MUST vanish BEFORE this ever responds!
          });
        }
        return makePageResponse([urgentAlpha], "c5");
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const cat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([cat]);

    function UrgentSearchList({ q }: { q: string }) {
      const list = useSessionCatalog(
        { kind: "all" },
        {
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
          sort: "created",
          ...(q ? { q } : {}),
        },
        true,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      return (
        <div data-testid="s859-1-list">
          <span data-testid="s859-1-placeholder">{String(list.placeholder)}</span>
          {list.sessions.map(s => (
            <span key={s.id}>{s.name}</span>
          ))}
        </div>
      );
    }

    const buildApp = (q: string, mountScope403: boolean) => (
      <QueryClientProvider client={queryClient}>
        <UrgentSearchList q={q} />
        {mountScope403 ? (
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        ) : null}
      </QueryClientProvider>
    );

    // 1. Load initial Urgent list (`q: ""`).
    const { rerender } = render(buildApp("", false));
    await waitFor(() => {
      expect(screen.getByText("Urgent Alpha Placeholder 859")).toBeTruthy();
    });

    // 2. Change search to `"beta"` (held pending): previous rows show as placeholder.
    rerender(buildApp("beta", false));
    await waitFor(() => {
      expect(betaFetchStarted).toBe(true);
      expect(screen.getByTestId("s859-1-placeholder").textContent).toBe("true");
      expect(screen.getByText("Urgent Alpha Placeholder 859")).toBeTruthy();
    });

    // 3. Another window gets Scope head 403 on `(PEER_ID, work)`: old placeholder rows MUST
    //    vanish immediately BEFORE `"beta"`'s pending response arrives!
    rerender(buildApp("beta", true));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
      expect(screen.queryByText("Urgent Alpha Placeholder 859")).toBeNull();
    });
  });

  it("Should clear any pre-purge data restored by a revert:true cancel via the gate subscriber backstop (#859-(2))", async () => {
    const oldPin = makeLabeledSession({
      id: "s859-2-pin",
      name: "Old Pinned Backstop 859",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
      workspaceId: "ws-work",
      pinned: true,
    });

    let pinFetchCalls = 0;
    let siblingMode: "idle" | "403" = "idle";

    vi.mocked(reorderPinnedSessions).mockImplementation(() => new Promise(() => {}));
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.pinned === "only" && f.sort === "pinned" && f.label?.includes("pw-urgent")) {
        pinFetchCalls += 1;
        if (pinFetchCalls === 1) return makePageResponse([oldPin], "c5");
        return await new Promise<SessionCatalogPageResponse>(() => {});
      }
      if (f.sort === "last_activity" && f.label?.includes("pw-urgent") && siblingMode === "403") {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();

    function PinnedAndSiblingHarness({ mountSibling403 }: { mountSibling403: boolean }) {
      const pinned = useSessionCatalog(
        { kind: "project", workspaceId: "ws-work" },
        {
          pinned: "only",
          sort: "pinned",
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
        },
        true,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      const sibling = useSessionCatalog(
        { kind: "project", workspaceId: "ws-work" },
        {
          pinned: "only",
          sort: "last_activity",
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
        },
        mountSibling403,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      const reorder = useSessionPinnedOrder(
        { computerId: PEER_ID, workspaceId: "ws-work", profile: "work" },
        pinned.sessions
      );
      return (
        <div>
          <div data-testid="s859-2-pins">
            {pinned.sessions.map(s => (
              <span key={s.id}>{s.name}</span>
            ))}
          </div>
          <span data-testid="s859-2-sibling-denied">{String(Boolean(sibling.denied))}</span>
          <button type="button" onClick={() => reorder?.([oldPin.id])}>
            Trigger reorder cancel
          </button>
        </div>
      );
    }

    // 1. Load pinned Urgent list (`Old Pinned Backstop 859`) and capture pre-purge snapshot.
    const { rerender } = render(
      <QueryClientProvider client={queryClient}>
        <PinnedAndSiblingHarness mountSibling403={false} />
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.getByText("Old Pinned Backstop 859")).toBeTruthy();
    });
    const pinnedQuery = queryClient.getQueryCache().findAll({
      predicate: q => (q.queryKey[6] as SessionListFilters | undefined)?.sort === "pinned",
    })[0]!;
    const prePurgeData = pinnedQuery.state.data;
    const prePurgeUpdatedAt = pinnedQuery.state.dataUpdatedAt;
    expect(prePurgeData).toBeDefined();

    // 2. Start an in-flight refetch on the pinned query, then purge via sibling 403, then trigger
    //    pinned reorder (`cancelQueries` with default `revert: true`): old data NEVER comes back.
    void queryClient.refetchQueries({ predicate: q => q.queryHash === pinnedQuery.queryHash });
    await waitFor(() => {
      expect(pinFetchCalls).toBe(2);
    });
    siblingMode = "403";
    rerender(
      <QueryClientProvider client={queryClient}>
        <PinnedAndSiblingHarness mountSibling403={true} />
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.getByTestId("s859-2-sibling-denied").textContent).toBe("true");
      expect(screen.queryByText("Old Pinned Backstop 859")).toBeNull();
    });
    fireEvent.click(screen.getByRole("button", { name: "Trigger reorder cancel" }));
    expect(pinnedQuery.state.data).toBeUndefined();

    // 3. Direct backstop invariant: even if ANY caller's `cancel({ revert: true })` invokes
    //    `query.setState({ data: prePurgeData, dataUpdatedAt: prePurgeUpdatedAt })`, the gate
    //    subscriber backstop MUST clear `data` immediately!
    pinnedQuery.setState({
      data: prePurgeData,
      dataUpdatedAt: prePurgeUpdatedAt,
      status: "success",
      fetchStatus: "idle",
    });
    expect(pinnedQuery.state.data).toBeUndefined();
    expect(screen.queryByText("Old Pinned Backstop 859")).toBeNull();
  });

  it("Should clear pending deferred reset-refetch timers when the gate store is disposed (#859-(4))", async () => {
    let siblingCalls = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.board_column?.includes("working") && f.label?.includes("pw-urgent")) {
        siblingCalls += 1;
        return makePageResponse([], "c5");
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();
    const cat = makeThreeGroupCatalog({
      computerId: PEER_ID,
      computerName: "peer-box",
      profileId: "work",
      revision: "c5",
      prefix: "pw",
    });
    const sources = makeLabelSources([cat]);

    function ActiveSibling() {
      useSessionsBoardPage(
        {
          all_workspaces: true,
          profile: "work",
          board_column: ["working"],
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
        },
        true,
        PEER_ID
      );
      return null;
    }

    const buildApp = (mountScope: boolean) => (
      <QueryClientProvider client={queryClient}>
        <ActiveSibling />
        {mountScope ? (
          <SessionsBoardLabelColumns
            baseFilters={{ exclude_instance_main: true, subagents: "exclude" }}
            computerId={PEER_ID}
            labelSources={sources}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: WORK_SCOPE_REF }}
            lens={{ profile: "work" }}
            onLabelViewChange={vi.fn()}
            onOpen={vi.fn()}
            onToggleFold={vi.fn()}
            scope={{ kind: "all" }}
            together={false}
            workspaceNameOf={() => null}
          />
        ) : null}
      </QueryClientProvider>
    );

    const { rerender } = render(buildApp(false));
    const sibling = queryClient.getQueryCache().findAll({
      predicate: query =>
        (query.queryKey[6] as SessionListFilters | undefined)?.label?.includes("pw-urgent") ??
        false,
    })[0]!;
    await waitFor(() => {
      expect(siblingCalls).toBe(1);
      expect(sibling.state.status).toBe("success");
    });

    // Hold the deferred refetch until the denial has reset the active sibling.
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    vi.useFakeTimers({ toFake: ["setTimeout", "clearTimeout"] });
    try {
      await act(async () => {
        rerender(buildApp(true));
        await Promise.resolve();
      });
      expect(gateStore.resetCount).toBe(1);
      expect(sibling.isActive()).toBe(true);
      expect(sibling.state).toMatchObject({ status: "pending", fetchStatus: "idle" });
      gateStore.dispose();
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0);
      });
      expect(siblingCalls).toBe(1);
    } finally {
      vi.useRealTimers();
    }
  });
});
