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
import { useMultiComputerPinned } from "../../hooks/use-multi-computer-pinned";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import { useSessionCatalog } from "../../hooks/use-session-catalog";
import { useSessionListGroupCatalog } from "../../hooks/use-session-list-group-catalog";
import { useSessionListPartitions } from "../../hooks/use-session-list-partitions";
import { useMultiComputerBoardShelf } from "../../hooks/use-sessions-board-multi-pages";
import { useSessionsBoardPage } from "../../hooks/use-sessions-board-page";
import { useTogetherBoardColumns } from "../../hooks/use-together-board-columns";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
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
import { SessionListLabelSectionsBody } from "../session-list/session-list-label-sections";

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
}): SessionPayload {
  return {
    ...primarySessionFixture,
    id: input.id,
    name: input.name,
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
  return <SessionListLabelSectionsBody {...props} />;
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

    const buildApp = (mountScopeHead: boolean, scopeKey = 1) => (
      <QueryClientProvider client={queryClient}>
        <BoardAndArchiveHarness />
        {mountScopeHead ? (
          <SessionsBoardLabelColumns
            key={scopeKey}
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

    const { rerender } = render(buildApp(false));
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

    // Trigger head 403 on (PEER_ID, work): `#825` cancels+resets page 1 & cursor X on both surfaces.
    phase = "post";
    rerender(buildApp(true, 1));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
      expect(screen.queryByText("Col Page1 Pre 819")).toBeNull();
      expect(screen.queryByText("Col Page2 Pre 819")).toBeNull();
      expect(screen.queryByText("Archive Page1 Pre 819")).toBeNull();
      expect(screen.queryByText("Archive Page2 Pre 819")).toBeNull();
    });

    // Scope recovers via production remount; both active & Archive have post-reset page 1 + cursor X.
    scopeMode = "200";
    rerender(buildApp(true, 2));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-source-denied")).toBeNull();
      expect(screen.getByText("Col Page1 Post 819")).toBeTruthy();
      expect(screen.getByText("Col Page2 Post 819")).toBeTruthy();
      expect(screen.getByText("Archive Page1 Post 819")).toBeTruthy();
      expect(screen.getByText("Archive Page2 Post 819")).toBeTruthy();
    });
    expect(colCursorCalls).toBeGreaterThanOrEqual(2);
    expect(archCursorCalls).toBeGreaterThanOrEqual(2);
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

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionsQuery;
      if (f.label_group_by === "pw-scope" && f.limit === 1) {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      if (f.limit === 1 && !f.label_group_by) {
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

    // 1. Scope head gets 403 -> denies (PEER_ID, work).
    const { rerender } = render(buildApp("scope-403"));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-source-denied")).toBeTruthy();
    });
    const gateStore = getLabeledCatalogGateStore(queryClient)!;
    expect(gateStore.trackedDeniedHeadCount).toBe(1);

    // Seed a cached 8-segment `first-page` missing-axis entry with `page.total: 1` (as Together
    // List caches): SingleProfileLabelSectionsBody MUST ignore it when `view.catalog` is active!
    const firstPageOpts = sessionCatalogPageQueryOptions(
      {
        all_workspaces: true,
        profile: "work",
        pinned: "exclude",
        sort: "created",
        skip_total: false,
        label_view: "threads",
        limit: 1,
      },
      undefined,
      PEER_ID
    );
    queryClient.setQueryData(
      firstPageOpts.queryKey,
      makePageResponse([], "c5", {
        page: { has_more: false, limit: 1, total: 1, working: 0, needs_you: 0, unit: "thread" },
      })
    );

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

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.label_group_by === "pw-prio" && f.limit === 1) {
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

    const buildApp = (search: string) => (
      <QueryClientProvider client={queryClient}>
        <SiblingBoard />
        <SingleProfileListWithGroupCatalogHarness
          computerId={PEER_ID}
          profileId="work"
          groupRef={WORK_PRIO_REF}
          labelSources={sources}
          testIdPrefix="s838-2"
          search={search}
        />
      </QueryClientProvider>
    );

    // 1. Initial transition into denial runs `#825` reset ONCE (resetCount === 1).
    const { rerender } = render(buildApp(""));
    await waitFor(() => {
      expect(screen.getByTestId("s838-2-label-groups-denied")).toBeTruthy();
      expect(gateStore.resetCount).toBe(1);
    });
    const siblingFetchesAfterFirstDenial = siblingRefetches;

    // 2. While profile is ALREADY denied, type 2 new search strings returning 403:
    //    MUST NOT trigger extra resets or refetch bursts on the active sibling query!
    rerender(buildApp("alpha"));
    await waitFor(() => {
      expect(screen.getByTestId("s838-2-label-groups-denied")).toBeTruthy();
    });
    rerender(buildApp("beta"));
    await waitFor(() => {
      expect(screen.getByTestId("s838-2-label-groups-denied")).toBeTruthy();
    });

    expect(gateStore.resetCount).toBe(1);
    expect(siblingRefetches).toBe(siblingFetchesAfterFirstDenial);
  });

  it("Should drop a late pre-denial 200 whose fetch started before a sibling selector denial so old rows never leak (#825 Rule 2)", async () => {
    const leakedRow = makeLabeledSession({
      id: "s825-leaked",
      name: "Late PreDenial Leaked Row 825",
      profileName: "work",
      computerId: PEER_ID,
      groupId: "pw-prio",
      labelId: "pw-urgent",
    });

    let resolveEarlyFetch: ((res: SessionCatalogPageResponse) => void) | null = null;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => {
      const f = query as SessionListFilters;
      if (f.sort === "created") {
        return await new Promise<SessionCatalogPageResponse>(resolve => {
          resolveEarlyFetch = resolve;
        });
      }
      if (f.sort === "last_activity") {
        throw new SessionApiError("Forbidden", 403, undefined, {
          code: "session_label_forbidden",
        });
      }
      return makePageResponse([], "c5");
    });

    const queryClient = makeQueryClient();

    function TwoSortCatalogsHarness({ mountSecond }: { mountSecond: boolean }) {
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
      const catB = useSessionCatalog(
        { kind: "all" },
        {
          label: ["pw-urgent"],
          label_catalog_revision: "c5",
          sort: "last_activity",
        },
        mountSecond,
        { computerId: PEER_ID, lens: { profile: "work" }, facets: false }
      );
      return (
        <div>
          <div data-testid="late-a">
            <span data-testid="late-a-denied">{String(Boolean(catA.denied))}</span>
            {catA.sessions.map(s => (
              <span key={s.id}>{s.name}</span>
            ))}
          </div>
          <span data-testid="late-b-denied">{String(Boolean(catB.denied))}</span>
        </div>
      );
    }

    // 1. Query A (sort: created) starts fetching at E1 (held).
    const { rerender } = render(
      <QueryClientProvider client={queryClient}>
        <TwoSortCatalogsHarness mountSecond={false} />
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(resolveEarlyFetch).not.toBeNull();
    });

    // 2. Sibling Query B (same denial selector, sort: updated) fails with 403 at E2 > E1.
    rerender(
      <QueryClientProvider client={queryClient}>
        <TwoSortCatalogsHarness mountSecond={true} />
      </QueryClientProvider>
    );
    await waitFor(() => {
      expect(screen.getByTestId("late-b-denied").textContent).toBe("true");
      expect(screen.getByTestId("late-a-denied").textContent).toBe("true");
    });

    // 3. Query A's pre-denial fetch (started at E1 <= E2) now resolves 200:
    //    `#825` Rule 2 MUST drop it so `Late PreDenial Leaked Row 825` NEVER appears!
    await act(async () => {
      resolveEarlyFetch!(makePageResponse([leakedRow], "c5"));
    });
    expect(screen.queryByText("Late PreDenial Leaked Row 825")).toBeNull();
    expect(screen.getByTestId("late-a-denied").textContent).toBe("true");
  });
});
