// Suite: Kanban Status label swimlanes (#238) — authoritative Single-group lane discovery,
//        5 runtime Status columns per lane via useSessionsBoardStatusLane, independent hideChildren,
//        Columns <-> Status restoration, Together/Separate/offline bands, and partial 503/403 notices.
// Invariant: Status label swimlanes discover populated buckets (active, used archived, No {group})
//            from server label_buckets / missing-axis totals (never slicing a loaded page), read
//            5 status columns per open lane with label_view="rows", respect hideChildren and fold
//            state, drop unavailable profiles from counts with distinct 403/503 handling, and
//            suspend cleanly during label-column mode without losing the chosen groupBy axis.
// Owning layer: component (systems/session/components/session-board)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionsBoardView as SessionsBoardModel } from "../../hooks/use-sessions-board";
import { sessionKeys } from "../../lib/query-keys";
import type { SessionBoardColumnId, SessionBoardPayload } from "../../lib/session-board-contract";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type {
  SessionLabelRef,
  SessionLabelSourceCatalog,
  SessionLabelViewState,
} from "../../lib/session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelFoldKey,
} from "../../lib/session-labels-view-state";
import { primarySessionFixture } from "../../mocks/fixtures";
import type { SessionCatalogPageResponse, SessionListFilters } from "../../types";
import { SessionsBoard, type SessionsBoardLabelConfig } from "../session-board/sessions-board";

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

const GROUP_REF: SessionLabelRef = {
  computerId: LOCAL_COMPUTER_ID,
  profileId: "default",
  id: "lg-prio",
};

const REMOTE_ID = "cmp_omarchy" as ComputerId;

function makeCard(
  id: string,
  name: string,
  boardColumn: SessionBoardColumnId,
  overrides: Partial<SessionBoardPayload> = {}
): SessionBoardPayload {
  return {
    ...(primarySessionFixture as SessionBoardPayload),
    id,
    name,
    lineage: undefined,
    board_column: boardColumn,
    label_root_id: id,
    profile_name: "default",
    ...overrides,
  };
}

function makeLocalCatalog(
  overrides: Partial<SessionLabelSourceCatalog> = {}
): SessionLabelSourceCatalog {
  return {
    computerId: LOCAL_COMPUTER_ID,
    computerName: "This computer",
    profileId: "default",
    profileName: "Default",
    revision: "c3",
    status: "ok",
    groups: [
      { id: "lg-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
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
        id: "ll-normal",
        name: "Normal",
        name_key: "normal",
        color: "#3B82F6",
        group_id: "lg-prio",
        position: 2,
        archived: false,
      },
    ],
    ...overrides,
  };
}

function makeSources(
  sources: SessionLabelSourceCatalog[],
  confirmedGroupInvalidation: SessionLabelSourcesModel["confirmedGroupInvalidation"] = () => ({
    invalid: false,
  })
): SessionLabelSourcesModel {
  return {
    sources,
    bySourceKey: new Map(
      sources.map(src => [sourceCatalogKey(src.computerId, src.profileId), src])
    ),
    facets: buildSharedLabelFacets(sources),
    isLoading: false,
    hasAnySupportedSource: sources.some(src => src.status === "ok" || src.status === "offline"),
    allUnsupported: false,
    confirmedGroupInvalidation,
  };
}

function emptyShelf() {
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
    archive: emptyShelf(),
    later: emptyShelf(),
    workspaceNameOf: () => null,
    focusedWorkspaceId: null,
    hideAlwaysOnTop: true,
    selectionKey: "board-status-label-lanes-test",
    hasRemoteComputers: false,
    writableComputers: new Set([LOCAL_COMPUTER_ID]),
    labelReadContext: {
      baseFilters: {
        exclude_instance_main: true,
        subagents: "exclude",
      },
      matchedWorkspaceIdsByComputer: new Map(),
      sort: "last_activity",
    },
    ...overrides,
  };
}

const DEFAULT_BUCKETS = [
  { label_id: "ll-urgent", total: 0 },
  { label_id: "ll-high", total: 1 },
  { label_id: "ll-normal", total: 0 },
  { label_id: null, total: 0 },
];

function pageResponse(
  sessions: SessionBoardPayload[],
  overrides: Partial<SessionCatalogPageResponse> = {}
): SessionCatalogPageResponse {
  return {
    sessions,
    label_catalog_revision: "c3",
    label_buckets: DEFAULT_BUCKETS,
    page: {
      has_more: false,
      limit: 50,
      total: sessions.length,
      unit: "row",
      working: 0,
      needs_you: 0,
    },
    ...overrides,
  };
}

function renderStatusLanes(options: {
  board?: Partial<SessionsBoardModel>;
  labelView?: Partial<SessionLabelViewState>;
  labelSources?: SessionLabelSourcesModel;
  onLabelViewChange?: (next: SessionLabelViewState) => void;
  onToggleFold?: (foldKey: string, defaultCollapsed?: boolean) => void;
  client?: QueryClient;
}) {
  const client =
    options.client ?? new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const labelSources = options.labelSources ?? makeSources([makeLocalCatalog()]);
  const labelView: SessionLabelViewState = {
    ...DEFAULT_SESSION_LABEL_VIEW_STATE,
    groupBy: GROUP_REF,
    ...options.labelView,
  };
  const labelBoard: SessionsBoardLabelConfig = {
    scope: { kind: "all" },
    lens: { profile: "default" },
    labelView,
    labelSources,
    onLabelViewChange: options.onLabelViewChange ?? vi.fn(),
    onToggleFold: options.onToggleFold ?? vi.fn(),
  };
  const board = makeBoardModel({ labelSources, ...options.board });
  const result = render(
    <QueryClientProvider client={client}>
      <SessionsBoard board={board} labelBoard={labelBoard} onOpen={vi.fn()} />
    </QueryClientProvider>
  );
  return { ...result, client, board, labelBoard };
}

describe("SessionsBoard Status label swimlanes (#238)", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("Should render authoritative Single-group swimlanes with 5 Status columns each, hide empty buckets, preserve archived and No {group} order, and stay lazy when folded", async () => {
    const calls: SessionListFilters[] = [];
    const highWorking = makeCard("sess-high-w", "High Working Root", "working");
    const archDone = makeCard("sess-arch-d", "Archived Done Root", "done");
    const noneNeeds = makeCard("sess-none-n", "Unlabeled Needs You", "needs_you");

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      calls.push(req);
      if (req.limit === 1 && !req.board_column) {
        return pageResponse([highWorking], {
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            {
              label_id: "ll-arch-old",
              total: 1,
              archived_label: {
                id: "ll-arch-old",
                name: "Legacy P1",
                name_key: "legacy p1",
                color: "#A855F7",
                group_id: "lg-prio",
                position: 0,
                archived: true,
              },
            },
            { label_id: null, total: 1 },
          ],
          page: { has_more: true, limit: 1, total: 3, unit: "row", working: 1, needs_you: 1 },
        });
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([highWorking]);
      }
      if (req.label_bucket === "ll-arch-old" && req.board_column?.[0] === "done") {
        return pageResponse([archDone]);
      }
      if (req.label_bucket === "none" && req.board_column?.[0] === "needs_you") {
        return pageResponse([noneNeeds]);
      }
      return pageResponse([]);
    });

    const archivedFoldKey = sessionLabelFoldKey("board-lane", GROUP_REF, "ll-arch-old");
    renderStatusLanes({
      labelView: {
        groupBy: GROUP_REF,
        folds: { [archivedFoldKey]: true },
      },
    });

    const container = await screen.findByTestId("sessions-board-label-lanes");
    const lanes = within(container).getAllByTestId(
      /^sessions-board-label-lane-(?!.*-(header|count|select|column|denied|uncounted))/
    );
    expect(lanes.map(el => el.getAttribute("data-testid"))).toEqual([
      "sessions-board-label-lane-ll-high",
      "sessions-board-label-lane-ll-arch-old",
      "sessions-board-label-lane-none",
    ]);

    // Empty active buckets (Urgent, Normal) stay hidden.
    expect(screen.queryByTestId("sessions-board-label-lane-ll-urgent")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-label-lane-ll-normal")).not.toBeInTheDocument();

    // Open High lane renders all 5 runtime Status columns and its Working card.
    const highLane = screen.getByTestId("sessions-board-label-lane-ll-high");
    await within(highLane).findByTestId("session-board-card-sess-high-w");
    for (const statusCol of ["needs_you", "working", "waiting", "in_review", "done"]) {
      expect(
        within(highLane).getByTestId(`sessions-board-label-lane-ll-high-column-${statusCol}`)
      ).toBeInTheDocument();
    }
    expect(screen.getByTestId("sessions-board-label-lane-ll-high-count")).toHaveTextContent("1");

    // Open No Priority lane renders its Needs You card.
    const noneLane = screen.getByTestId("sessions-board-label-lane-none");
    await within(noneLane).findByTestId("session-board-card-sess-none-n");
    expect(screen.getByTestId("sessions-board-label-lane-none-count")).toHaveTextContent("1");

    // Folded archived lane keeps exact server count (1) and triggers ZERO column fetches.
    const archLane = screen.getByTestId("sessions-board-label-lane-ll-arch-old");
    expect(archLane).toHaveTextContent("Legacy P1");
    expect(archLane).toHaveTextContent("Archived");
    expect(screen.getByTestId("sessions-board-label-lane-ll-arch-old-count")).toHaveTextContent(
      "1"
    );
    expect(calls.some(c => c.label_bucket === "ll-arch-old")).toBe(false);

    // Every head and column read uses label_view="rows" and forwards subagents="exclude".
    expect(calls.every(c => c.label_view === "rows" && c.subagents === "exclude")).toBe(true);
  });

  it("Should honor independent hideChildren=false by forwarding row filters without subagents exclude and summing exact 5-column row totals", async () => {
    const calls: SessionListFilters[] = [];
    const rootWorking = makeCard("sess-root-1", "High Root", "working");
    const childDone = makeCard("sess-child-1", "High Child", "done", {
      label_root_id: "sess-root-1",
      tree_parent_session_id: "sess-root-1",
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      calls.push(req);
      if (req.limit === 1 && !req.board_column) {
        return pageResponse([rootWorking], {
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "row", working: 1, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([rootWorking]);
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "done") {
        return pageResponse([childDone]);
      }
      return pageResponse([]);
    });

    renderStatusLanes({
      board: {
        labelReadContext: {
          baseFilters: { exclude_instance_main: true },
          matchedWorkspaceIdsByComputer: new Map(),
          sort: "last_activity",
        },
      },
    });

    const highLane = await screen.findByTestId("sessions-board-label-lane-ll-high");
    await within(highLane).findByTestId("session-board-card-sess-root-1");
    await within(highLane).findByTestId("session-board-card-sess-child-1");
    // Lane count sums exact 5-column row totals (1 working root + 1 done child = 2).
    await waitFor(() =>
      expect(screen.getByTestId("sessions-board-label-lane-ll-high-count")).toHaveTextContent("2")
    );
    expect(calls.every(c => c.subagents === undefined && c.label_view === "rows")).toBe(true);
  });

  it("Should suspend Status swimlanes when Columns selects a Single label group and restore them on return to Status", async () => {
    const highWorking = makeCard("sess-high-keep", "High Preserved", "working");
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      if (req.limit === 1 && !req.board_column) {
        return pageResponse([highWorking], {
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: {
            has_more: false,
            limit: 1,
            total: 1,
            unit: req.label_view === "threads" ? "thread" : "row",
            working: 1,
            needs_you: 0,
          },
        });
      }
      if (
        req.label_bucket === "ll-high" &&
        (!req.board_column || req.board_column[0] === "working")
      ) {
        return pageResponse([highWorking], {
          page: {
            has_more: false,
            limit: 50,
            total: 1,
            unit: req.label_view === "threads" ? "thread" : "row",
            working: 1,
            needs_you: 0,
          },
        });
      }
      return pageResponse([], {
        page: {
          has_more: false,
          limit: 50,
          total: 0,
          unit: req.label_view === "threads" ? "thread" : "row",
          working: 0,
          needs_you: 0,
        },
      });
    });

    const { rerender, client, board, labelBoard } = renderStatusLanes({});
    await screen.findByTestId("sessions-board-label-lane-ll-high");

    // Switch Columns -> Priority while keeping labelView.groupBy intact.
    rerender(
      <QueryClientProvider client={client}>
        <SessionsBoard
          board={board}
          labelBoard={{
            ...labelBoard,
            labelView: { ...labelBoard.labelView, columnGroup: GROUP_REF },
          }}
          onOpen={vi.fn()}
        />
      </QueryClientProvider>
    );
    await screen.findByTestId("sessions-board-label-columns-priority");
    expect(screen.queryByTestId("sessions-board-label-lanes")).not.toBeInTheDocument();

    // Switch Columns -> Status: Priority swimlanes return automatically.
    rerender(
      <QueryClientProvider client={client}>
        <SessionsBoard board={board} labelBoard={labelBoard} onOpen={vi.fn()} />
      </QueryClientProvider>
    );
    await screen.findByTestId("sessions-board-label-lane-ll-high");
  });

  it("Should merge missing-axis remote sources into No {group} in Together mode, surface explicit 403 denials without Retry, and reject incomplete heads (#238, #280)", async () => {
    const localCat = makeLocalCatalog();
    const remoteMissingCat: SessionLabelSourceCatalog = {
      computerId: REMOTE_ID,
      computerName: "Omarchy",
      profileId: "default",
      profileName: "Default",
      revision: "r1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const deniedRemoteId = "cmp_denied" as ComputerId;
    const deniedCat: SessionLabelSourceCatalog = {
      computerId: deniedRemoteId,
      computerName: "SecretBox",
      profileId: "default",
      profileName: "Default",
      revision: "d1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const sources = makeSources([localCat, remoteMissingCat, deniedCat]);

    const localHigh = makeCard("sess-loc-h1", "Local High", "working");
    const remoteNone = makeCard("sess-rem-n1", "Remote Unclassified", "in_review", {
      computerId: REMOTE_ID,
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, computerId) => {
      const req = (filters ?? {}) as SessionListFilters;
      if (computerId === deniedRemoteId) {
        throw new SessionApiError("Forbidden", 403, undefined, { code: "session_label_forbidden" });
      }
      if (computerId === REMOTE_ID) {
        if (req.limit === 1 && !req.board_column) {
          return pageResponse([remoteNone], {
            label_catalog_revision: "r1",
            label_buckets: undefined,
            page: { has_more: false, limit: 1, total: 1, unit: "row", working: 0, needs_you: 0 },
          });
        }
        if (req.board_column?.[0] === "in_review") {
          return pageResponse([remoteNone], {
            label_catalog_revision: "r1",
            label_buckets: undefined,
          });
        }
        return pageResponse([], { label_catalog_revision: "r1", label_buckets: undefined });
      }
      if (req.limit === 1 && !req.board_column) {
        return pageResponse([localHigh], {
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "row", working: 1, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([localHigh]);
      }
      return pageResponse([]);
    });

    renderStatusLanes({
      board: {
        hasRemoteComputers: true,
        writableComputers: new Set([LOCAL_COMPUTER_ID, REMOTE_ID]),
      },
      labelSources: sources,
    });

    await screen.findByTestId("sessions-board-label-lane-ll-high");
    const noneLane = await screen.findByTestId("sessions-board-label-lane-none");
    await within(noneLane).findByTestId("session-board-card-sess-rem-n1");
    expect(screen.getByTestId("board-label-lanes-denied")).toHaveTextContent(/SecretBox/i);
    expect(screen.queryByTestId("board-label-lanes-retry")).not.toBeInTheDocument();
    expect(screen.getByTestId("board-label-lanes-uncounted")).toHaveTextContent(/SecretBox/i);
  });

  it("Should reject incomplete head label_buckets into retryable error and render Separate offline band cached lanes without live totals", async () => {
    const user = userEvent.setup();
    let attempt = 0;
    const highWorking = makeCard("sess-rec-1", "Recovered High", "working");
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      if (req.limit === 1 && !req.board_column) {
        attempt += 1;
        if (attempt === 1) {
          return pageResponse([highWorking], {
            // Incomplete: missing ll-normal and explicit null bucket.
            label_buckets: [{ label_id: "ll-high", total: 1 }],
            page: { has_more: false, limit: 1, total: 1, unit: "row", working: 1, needs_you: 0 },
          });
        }
        return pageResponse([highWorking], {
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "row", working: 1, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([highWorking]);
      }
      return pageResponse([]);
    });

    const { unmount } = renderStatusLanes({});
    const retryBtn = await screen.findByTestId("board-label-lanes-retry");
    expect(screen.queryByTestId("sessions-board-label-lane-ll-high")).not.toBeInTheDocument();
    await user.click(retryBtn);
    await screen.findByTestId("sessions-board-label-lane-ll-high");
    unmount();

    // Offline Separate band renders cached matches without live counts or network calls.
    vi.mocked(fetchSessionCatalogPage).mockClear();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const offlineCat = makeLocalCatalog({
      computerId: REMOTE_ID,
      computerName: "Omarchy",
      status: "offline",
    });
    const offlineHigh = makeCard("sess-off-h1", "Offline High Card", "working", {
      computerId: REMOTE_ID,
      session_labels: [offlineCat.labels[1]!],
    });
    client.setQueryData(sessionKeys.forComputer(REMOTE_ID).labelCatalogForProfile("default"), {
      revision: offlineCat.revision,
      groups: offlineCat.groups,
      labels: offlineCat.labels,
    });
    client.setQueryData(
      sessionKeys.forComputer(REMOTE_ID).catalogPage({
        exclude_instance_main: true,
        subagents: "exclude",
        profile: "default",
        all_workspaces: true,
        board_column: ["working"],
      }),
      { pages: [pageResponse([offlineHigh])], pageParams: [undefined] }
    );
    const offlineBandSource = {
      key: REMOTE_ID,
      isLocal: false,
      computer: { id: REMOTE_ID, name: "Omarchy", platform: "linux", iconKind: "desktop" },
      name: "Omarchy",
      read: "offline",
      detail: "Offline",
      count: null,
      laterCount: 0,
      working: 0,
      needsYou: 0,
      canOperate: false,
      canCreate: false,
      facets: undefined,
      workspaces: [],
      workspacesLoading: false,
      workspacesError: false,
      matchedWorkspaceIds: null,
      retry: vi.fn(),
    } as unknown as ComputerSessionsSource;

    renderStatusLanes({
      client,
      labelSources: makeSources([offlineCat]),
      labelView: {
        groupBy: { computerId: REMOTE_ID, profileId: "default", id: "lg-prio" },
      },
      board: {
        computerBands: [
          {
            source: offlineBandSource,
            collapsed: false,
            onToggle: vi.fn(),
            baseFilters: { exclude_instance_main: true, subagents: "exclude" },
            lanes: null,
            boardCounts: undefined,
            workspaceNameOf: () => null,
          },
        ],
      },
    });

    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();
    const band = screen.getByTestId(`sessions-board-label-lanes-band-${REMOTE_ID}`);
    expect(within(band).getByTestId("sessions-board-label-lane-ll-high")).toBeInTheDocument();
    expect(within(band).getByTestId("session-board-card-sess-off-h1")).toBeInTheDocument();
    // Offline lane MUST NOT fabricate a live count badge.
    expect(
      within(band).queryByTestId("sessions-board-label-lane-ll-high-count")
    ).not.toBeInTheDocument();
  });

  it("Should render explicit invalidation alert with Restore grouping action when the group is deleted or converted to Multiple", async () => {
    const user = userEvent.setup();
    const onLabelViewChange = vi.fn();
    renderStatusLanes({
      labelSources: makeSources([makeLocalCatalog()], () => ({
        invalid: true,
        reason: "Priority was converted to a Multiple label group.",
      })),
      onLabelViewChange,
    });

    const alert = screen.getByTestId("board-label-lanes-invalid");
    expect(alert).toHaveTextContent("Priority was converted to a Multiple label group.");
    await user.click(within(alert).getByRole("button", { name: "Restore grouping" }));
    expect(onLabelViewChange).toHaveBeenCalledWith(expect.objectContaining({ groupBy: null }));
  });

  it("Should gate Status column reads on loading, 403-denied, and 503-failed per-profile heads even when rows endpoint is healthy, keep healthy sibling intact, and recover 503 via scoped Retry", async () => {
    const user = userEvent.setup();
    const profA = makeLocalCatalog({
      profileId: "prof-a",
      profileName: "Prof A",
      revision: "ca1",
    });
    const profB: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-b",
      profileName: "Prof B",
      revision: "cb1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const profC: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-c",
      profileName: "Prof C",
      revision: "cc1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const remoteDenied = makeLocalCatalog({
      computerId: REMOTE_ID,
      computerName: "Omarchy",
      profileId: "default",
      profileName: "Default",
      revision: "r1",
    });
    const sources = makeSources([profA, profB, profC, remoteDenied]);
    const groupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "prof-a",
      id: "lg-prio",
    };

    const aHigh = makeCard("sess-a-high", "Prof A High", "working", { profile_name: "prof-a" });
    const aNone = makeCard("sess-a-none", "Prof A None", "needs_you", { profile_name: "prof-a" });
    const bNone = makeCard("sess-b-none", "Prof B Secret None", "needs_you", {
      profile_name: "prof-b",
    });
    const cNone = makeCard("sess-c-none", "Prof C Recovered None", "needs_you", {
      profile_name: "prof-c",
    });
    const rHigh = makeCard("sess-r-high", "Remote Secret High", "working", {
      computerId: REMOTE_ID,
    });
    const rNone = makeCard("sess-r-none", "Remote Secret None", "needs_you", {
      computerId: REMOTE_ID,
    });

    const headCalls: string[] = [];
    const columnCalls: Array<{ cid?: string; profile?: string; bucket?: string; column?: string }> =
      [];
    const deferredRef: { release: (() => void) | null } = { release: null };
    let profCHeadMode: "defer503" | "ok" | "deny403" = "defer503";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const req = (filters ?? {}) as SessionListFilters;
      const isHead = req.limit === 1 && !req.board_column;
      if (isHead) {
        headCalls.push(`${cid ?? LOCAL_COMPUTER_ID}:${req.profile ?? "unknown"}`);
        if (cid === REMOTE_ID || req.profile === "prof-b") {
          throw new SessionApiError("Forbidden", 403, undefined, {
            code: "session_label_forbidden",
          });
        }
        if (req.profile === "prof-c") {
          if (profCHeadMode === "defer503") {
            await new Promise<void>(resolve => {
              deferredRef.release = resolve;
            });
            throw new Error("503 temporary head failure");
          }
          if (profCHeadMode === "deny403") {
            throw new SessionApiError("Forbidden", 403, undefined, {
              code: "session_label_forbidden",
            });
          }
          return pageResponse([cNone], {
            label_catalog_revision: "cc1",
            label_buckets: undefined,
            page: { has_more: false, limit: 1, total: 1, unit: "row", working: 0, needs_you: 1 },
          });
        }
        return pageResponse([aHigh], {
          label_catalog_revision: "ca1",
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 1 },
          ],
          page: { has_more: false, limit: 1, total: 2, unit: "row", working: 1, needs_you: 1 },
        });
      }

      columnCalls.push({
        cid: cid ?? LOCAL_COMPUTER_ID,
        profile: req.profile,
        bucket: req.label_bucket,
        column: req.board_column?.[0],
      });
      // Rows endpoint is HEALTHY 200 for both denied sources (must NEVER be called!).
      if (cid === REMOTE_ID) {
        if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
          return pageResponse([rHigh], { label_catalog_revision: "r1" });
        }
        if (req.label_bucket === "none" && req.board_column?.[0] === "needs_you") {
          return pageResponse([rNone], { label_catalog_revision: "r1" });
        }
        return pageResponse([], { label_catalog_revision: "r1" });
      }
      if (req.profile === "prof-b") {
        if (req.board_column?.[0] === "needs_you") {
          return pageResponse([bNone], { label_catalog_revision: "cb1", label_buckets: undefined });
        }
        return pageResponse([], { label_catalog_revision: "cb1", label_buckets: undefined });
      }
      if (req.profile === "prof-c") {
        if (req.board_column?.[0] === "needs_you") {
          return pageResponse([cNone], { label_catalog_revision: "cc1", label_buckets: undefined });
        }
        return pageResponse([], { label_catalog_revision: "cc1", label_buckets: undefined });
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([aHigh], { label_catalog_revision: "ca1" });
      }
      if (req.label_bucket === "none" && req.board_column?.[0] === "needs_you") {
        return pageResponse([aNone], { label_catalog_revision: "ca1" });
      }
      return pageResponse([], { label_catalog_revision: "ca1" });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // Pre-seed cached row pages for denied prof-b & remoteDenied to verify zero cached leakage.
    client.setQueryData(
      sessionKeys.forComputer(LOCAL_COMPUTER_ID).catalogPage({
        exclude_instance_main: true,
        subagents: "exclude",
        profile: "prof-b",
        all_workspaces: true,
        board_column: ["needs_you"],
        label_catalog_revision: "cb1",
        label_view: "rows",
        limit: 50,
        skip_total: false,
      }),
      pageResponse([bNone], { label_catalog_revision: "cb1", label_buckets: undefined })
    );
    client.setQueryData(
      sessionKeys.forComputer(REMOTE_ID).catalogPage({
        exclude_instance_main: true,
        subagents: "exclude",
        profile: "default",
        all_workspaces: true,
        board_column: ["working"],
        label_group_by: "lg-prio",
        label_bucket: "ll-high",
        label_catalog_revision: "r1",
        label_view: "rows",
        limit: 50,
        skip_total: false,
      }),
      pageResponse([rHigh], { label_catalog_revision: "r1" })
    );

    render(
      <QueryClientProvider client={client}>
        <SessionsBoard
          board={makeBoardModel({
            hasRemoteComputers: true,
            writableComputers: new Set([LOCAL_COMPUTER_ID, REMOTE_ID]),
            labelSources: sources,
          })}
          labelBoard={{
            scope: { kind: "all" },
            lens: { all_profiles: true },
            labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: groupRef },
            labelSources: sources,
            onLabelViewChange: vi.fn(),
            onToggleFold: vi.fn(),
          }}
          onOpen={vi.fn()}
        />
      </QueryClientProvider>
    );

    // 1. While prof-c head is loading: prof-a renders, ZERO column reads for prof-b (403), remote (403), or prof-c (loading)!
    await waitFor(() => expect(deferredRef.release).not.toBeNull());
    const highLane = await screen.findByTestId("sessions-board-label-lane-ll-high");
    const noneLane = await screen.findByTestId("sessions-board-label-lane-none");
    await within(highLane).findByTestId("session-board-card-sess-a-high");
    await within(noneLane).findByTestId("session-board-card-sess-a-none");
    expect(columnCalls.some(c => c.profile === "prof-b")).toBe(false);
    expect(columnCalls.some(c => c.profile === "prof-c")).toBe(false);
    expect(columnCalls.some(c => c.cid === REMOTE_ID)).toBe(false);
    expect(screen.queryByTestId("session-board-card-sess-b-none")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-board-card-sess-r-high")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-board-card-sess-r-none")).not.toBeInTheDocument();
    expect(screen.getByTestId("sessions-board-label-lane-ll-high-count")).toHaveTextContent("1");
    expect(screen.getByTestId("sessions-board-label-lane-none-count")).toHaveTextContent("1");

    // 2. Release prof-c head -> settles as 503. Denied notice lists Prof B & Omarchy, error + Retry lists Prof C.
    deferredRef.release?.();
    const retryBtn = await screen.findByTestId("board-label-lanes-retry");
    expect(screen.getByTestId("board-label-lanes-error")).toHaveTextContent(/Prof C/i);
    expect(screen.getByTestId("board-label-lanes-denied")).toHaveTextContent(/Prof B/i);
    expect(screen.getByTestId("board-label-lanes-denied")).toHaveTextContent(/Omarchy/i);
    expect(columnCalls.some(c => c.profile === "prof-b")).toBe(false);
    expect(columnCalls.some(c => c.profile === "prof-c")).toBe(false);
    expect(columnCalls.some(c => c.cid === REMOTE_ID)).toBe(false);

    // 3. Scoped Retry refetches ONLY prof-c (never prof-a, prof-b, or denied remote) and restores prof-c cleanly.
    const headCallsBeforeRetry = headCalls.length;
    profCHeadMode = "ok";
    await user.click(retryBtn);
    await within(noneLane).findByTestId("session-board-card-sess-c-none");
    await waitFor(() =>
      expect(screen.getByTestId("sessions-board-label-lane-none-count")).toHaveTextContent("2")
    );
    expect(headCalls.slice(headCallsBeforeRetry)).toEqual([`${LOCAL_COMPUTER_ID}:prof-c`]);
    expect(columnCalls.some(c => c.profile === "prof-b")).toBe(false);
    expect(columnCalls.some(c => c.cid === REMOTE_ID)).toBe(false);

    // 4. Subsequent 403 on prof-c head immediately hides prof-c's card & count with zero new prof-c column reads.
    const cColumnCallsBeforeDeny = columnCalls.filter(c => c.profile === "prof-c").length;
    profCHeadMode = "deny403";
    await client.invalidateQueries({
      predicate: q =>
        JSON.stringify(q.queryKey).includes('"profile":"prof-c"') &&
        JSON.stringify(q.queryKey).includes('"limit":1'),
    });
    await waitFor(() => {
      expect(screen.queryByTestId("session-board-card-sess-c-none")).not.toBeInTheDocument();
      expect(screen.getByTestId("sessions-board-label-lane-none-count")).toHaveTextContent("1");
      expect(screen.getByTestId("board-label-lanes-denied")).toHaveTextContent(/Prof C/i);
    });
    expect(columnCalls.filter(c => c.profile === "prof-c").length).toBe(cColumnCallsBeforeDeny);
  });

  it("Should preserve per-column continuation 403 denial and partial counts across folding another lane or folding/unfolding the same lane until authoritative head recovery", async () => {
    const user = userEvent.setup();
    const localCat = makeLocalCatalog({ revision: "ca1" });
    const remoteCat = makeLocalCatalog({
      computerId: REMOTE_ID,
      computerName: "Omarchy",
      profileId: "default",
      profileName: "Default",
      revision: "cb1",
    });
    const sources = makeSources([localCat, remoteCat]);

    const aHigh = makeCard("sess-a-h1", "Local High", "working", {
      updated_at: "2026-12-15T12:00:00Z",
    });
    const aNone = makeCard("sess-a-n1", "Local None", "needs_you", {
      updated_at: "2026-12-15T12:00:00Z",
    });
    const bHigh1 = makeCard("sess-b-h1", "Remote High Page 1", "working", {
      computerId: REMOTE_ID,
      updated_at: "2026-12-15T11:00:00Z",
    });
    const bHigh2 = makeCard("sess-b-h2", "Remote High Page 2", "working", {
      computerId: REMOTE_ID,
      updated_at: "2026-12-15T10:00:00Z",
    });

    const bWorkingPage1Json = JSON.stringify(
      pageResponse([bHigh1], {
        label_catalog_revision: "cb1",
        page: {
          has_more: true,
          next_cursor: "cur-b-high-2",
          limit: 50,
          total: 2,
          unit: "row",
          working: 2,
          needs_you: 0,
        },
      })
    );

    let totalColumnRequests = 0;
    let bPage2Requests = 0;
    let bPage2Mode: "deny403" | "ok" = "deny403";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const req = (filters ?? {}) as SessionListFilters & { cursor?: string };
      const isRemote = cid === REMOTE_ID;
      if (req.limit === 1 && !req.board_column) {
        if (!isRemote) {
          return pageResponse([aHigh], {
            label_catalog_revision: "ca1",
            label_buckets: [
              { label_id: "ll-urgent", total: 0 },
              { label_id: "ll-high", total: 1 },
              { label_id: "ll-normal", total: 0 },
              { label_id: null, total: 1 },
            ],
            page: { has_more: false, limit: 1, total: 2, unit: "row", working: 1, needs_you: 1 },
          });
        }
        return pageResponse([bHigh1], {
          label_catalog_revision: "cb1",
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 2 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 2, unit: "row", working: 2, needs_you: 0 },
        });
      }

      totalColumnRequests += 1;
      if (isRemote && req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        if (req.cursor === "cur-b-high-2") {
          bPage2Requests += 1;
          if (bPage2Mode === "deny403") {
            throw new SessionApiError("Forbidden", 403, undefined, {
              code: "session_label_forbidden",
            });
          }
          return pageResponse([bHigh2], {
            label_catalog_revision: "cb1",
            page: { has_more: false, limit: 50, total: 2, unit: "row", working: 2, needs_you: 0 },
          });
        }
        return JSON.parse(bWorkingPage1Json);
      }
      if (!isRemote && req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([aHigh], { label_catalog_revision: "ca1" });
      }
      if (!isRemote && req.label_bucket === "none" && req.board_column?.[0] === "needs_you") {
        return pageResponse([aNone], { label_catalog_revision: "ca1" });
      }
      return pageResponse([], {
        label_catalog_revision: isRemote ? "cb1" : "ca1",
      });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const renderWithFolds = (folds: Record<string, boolean>) => (
      <QueryClientProvider client={client}>
        <SessionsBoard
          board={makeBoardModel({
            hasRemoteComputers: true,
            writableComputers: new Set([LOCAL_COMPUTER_ID, REMOTE_ID]),
            labelSources: sources,
          })}
          labelBoard={{
            scope: { kind: "all" },
            lens: { profile: "default" },
            labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: GROUP_REF, folds },
            labelSources: sources,
            onLabelViewChange: vi.fn(),
            onToggleFold: vi.fn(),
          }}
          onOpen={vi.fn()}
        />
      </QueryClientProvider>
    );

    const { rerender } = render(renderWithFolds({}));

    const highLane = await screen.findByTestId("sessions-board-label-lane-high");
    await within(highLane).findByTestId("session-board-card-sess-a-h1");
    await within(highLane).findByTestId("session-board-card-sess-b-h1");
    await waitFor(() =>
      expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("3")
    );

    // 1. Trigger page-2 403 on remote in High -> Working: hides remote, drops count 3 -> 1 (partial), NO Retry, unmounts cursor.
    await user.click(within(highLane).getByRole("button", { name: /Load more/i }));
    await waitFor(() => {
      expect(screen.getByTestId("sessions-board-label-lane-high-denied")).toHaveTextContent(
        /Omarchy/i
      );
      expect(
        within(highLane).queryByTestId("session-board-card-sess-b-h1")
      ).not.toBeInTheDocument();
      expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("1");
      expect(screen.getByTestId("sessions-board-label-lane-high-header")).toHaveAttribute(
        "aria-label",
        "High, 1 (partial)"
      );
      expect(within(highLane).queryByRole("button", { name: /^Retry$/i })).not.toBeInTheDocument();
    });
    expect(bPage2Requests).toBe(1);
    const cursorQueries = client
      .getQueryCache()
      .getAll()
      .filter(q => JSON.stringify(q.queryKey).includes("cur-b-high-2"));
    expect(cursorQueries.every(q => q.getObserversCount() === 0)).toBe(true);

    // 2. Folding ANOTHER lane (No Priority) must NOT reset High's denial or partial count!
    const noneFoldKey = sessionLabelFoldKey("board-lane", GROUP_REF, null);
    rerender(renderWithFolds({ [noneFoldKey]: true }));
    expect(within(highLane).queryByTestId("session-board-card-sess-b-h1")).not.toBeInTheDocument();
    expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("1");
    expect(screen.getByTestId("sessions-board-label-lane-high-header")).toHaveAttribute(
      "aria-label",
      "High, 1 (partial)"
    );
    expect(bPage2Requests).toBe(1);

    // 3. Folding High itself preserves partial accessible count (1) & (partial) aria-label with ZERO fetches!
    const highFoldKey = sessionLabelFoldKey(
      "board-lane",
      GROUP_REF,
      `${LOCAL_COMPUTER_ID}:default:ll-high`
    );
    const colReqsBeforeFold = totalColumnRequests;
    rerender(renderWithFolds({ [noneFoldKey]: true, [highFoldKey]: true }));
    expect(totalColumnRequests).toBe(colReqsBeforeFold);
    expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("1");
    expect(screen.getByTestId("sessions-board-label-lane-high-header")).toHaveAttribute(
      "aria-label",
      "High, 1 (partial)"
    );

    // 4. Manual setQueryData while folded + unfolding High keeps remote gated with ZERO cursor replay!
    const bWorkingHeadQuery = client
      .getQueryCache()
      .getAll()
      .find(
        q =>
          JSON.stringify(q.queryKey).includes(REMOTE_ID) &&
          JSON.stringify(q.queryKey).includes('"working"') &&
          !JSON.stringify(q.queryKey).includes("cur-b-high-2")
      );
    expect(bWorkingHeadQuery).toBeDefined();
    client.setQueryData(bWorkingHeadQuery!.queryKey, JSON.parse(bWorkingPage1Json));
    expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("1");

    rerender(renderWithFolds({ [noneFoldKey]: true }));
    expect(within(highLane).queryByTestId("session-board-card-sess-b-h1")).not.toBeInTheDocument();
    expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("1");
    expect(bPage2Requests).toBe(1);

    // 5. Same-revision reauthorization + genuine network head refetch restores page 1 only and re-enables Load more.
    bPage2Mode = "ok";
    await client.invalidateQueries({ queryKey: bWorkingHeadQuery!.queryKey });
    await within(highLane).findByTestId("session-board-card-sess-b-h1");
    await waitFor(() => {
      expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("3");
      expect(screen.queryByTestId("sessions-board-label-lane-high-denied")).not.toBeInTheDocument();
    });
    expect(bPage2Requests).toBe(1);

    await user.click(within(highLane).getByRole("button", { name: /Load more/i }));
    await within(highLane).findByTestId("session-board-card-sess-b-h2");
    expect(bPage2Requests).toBe(2);
  });
});
