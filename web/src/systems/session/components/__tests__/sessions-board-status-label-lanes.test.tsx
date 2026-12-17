// Suite: Kanban Status label swimlanes (#238) — authoritative label lane discovery,
//        5 runtime Status columns per lane via useSessionsBoardStatusLane, independent hideChildren,
//        Columns <-> Status restoration, Together/Separate/offline bands, and partial 503/403 notices.
// Invariant: Status label swimlanes discover populated buckets (active, used archived, No {group})
//            from server label_buckets / missing-axis totals (never slicing a loaded page), read
//            5 status columns per open lane with label_view="rows", respect hideChildren and fold
//            state, drop unavailable profiles from counts with distinct 403/503 handling, and
//            suspend cleanly during label-column mode without losing the chosen groupBy axis.
//            In a Multiple group each lane copy of a root is its own card: it selects apart from
//            its other copies, while current-session marks and verbs stay on the real session.
// Owning layer: component (systems/session/components/session-board)
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { createDeferred } from "@/test/event-recorder";
import { renderWithTopbar } from "@/test/render-with-topbar";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import * as sessionLabelsApi from "../../adapters/session-labels-api";
import { SessionApiError } from "../../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../../adapters/session-catalog-api";
import type { ComputerSessionsSource } from "../../hooks/use-computer-sessions-sources";
import type { SessionLabelSourcesModel } from "../../hooks/use-session-label-sources";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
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
import { SessionsBoardSelection } from "../session-board/sessions-board-selection";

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
  }),
  retrySource?: SessionLabelSourcesModel["retrySource"]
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
    ...(retrySource ? { retrySource } : {}),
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
          page: { has_more: true, limit: 1, total: 3, unit: "thread", working: 1, needs_you: 1 },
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

    // Discovery heads use label_view="threads" (root unit), open columns use label_view="rows", and all forward subagents="exclude".
    const headCalls = calls.filter(c => c.limit === 1 && !c.board_column);
    const columnCalls = calls.filter(c => Boolean(c.board_column));
    expect(headCalls.length).toBeGreaterThan(0);
    expect(columnCalls.length).toBeGreaterThan(0);
    expect(headCalls.every(c => c.label_view === "threads" && c.subagents === "exclude")).toBe(
      true
    );
    expect(columnCalls.every(c => c.label_view === "rows" && c.subagents === "exclude")).toBe(true);
  });

  it("Should keep stable root-unit lane header counts across fold/reopen and no-axis peers while Status column headers show per-card counts", async () => {
    const localCat = makeLocalCatalog();
    const remoteNoAxisCat: SessionLabelSourceCatalog = {
      computerId: REMOTE_ID,
      computerName: "Omarchy",
      profileId: "default",
      profileName: "Default",
      revision: "r1",
      status: "ok",
      groups: [],
      labels: [],
    };
    const sources = makeSources([localCat, remoteNoAxisCat]);

    const calls: Array<{ cid: string; req: SessionListFilters }> = [];
    const rootWorking = makeCard("sess-root-1", "High Root", "working");
    const childDone = makeCard("sess-child-1", "High Child", "done", {
      label_root_id: "sess-root-1",
      tree_parent_session_id: "sess-root-1",
    });
    const localNoneRoot = makeCard("sess-loc-none", "Local Unlabeled Root", "needs_you");
    const remoteNoneRoot = makeCard("sess-rem-root", "Remote No-Axis Root", "working", {
      computerId: REMOTE_ID,
    });
    const remoteNoneChild = makeCard("sess-rem-child", "Remote No-Axis Child", "done", {
      computerId: REMOTE_ID,
      label_root_id: "sess-rem-root",
      tree_parent_session_id: "sess-rem-root",
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const req = (filters ?? {}) as SessionListFilters;
      const computerId = cid ?? LOCAL_COMPUTER_ID;
      calls.push({ cid: computerId, req });
      if (computerId === REMOTE_ID) {
        if (req.limit === 1 && !req.board_column) {
          // Real Go server returns 1 root thread on label_view="threads" vs 2 rows on label_view="rows".
          const isThreads = req.label_view === "threads";
          return pageResponse([remoteNoneRoot], {
            label_catalog_revision: "r1",
            label_buckets: undefined,
            page: {
              has_more: false,
              limit: 1,
              total: isThreads ? 1 : 2,
              unit: isThreads ? "thread" : "row",
              working: 1,
              needs_you: 0,
            },
          });
        }
        if (req.board_column?.[0] === "working") {
          return pageResponse([remoteNoneRoot], {
            label_catalog_revision: "r1",
            label_buckets: undefined,
          });
        }
        if (req.board_column?.[0] === "done") {
          return pageResponse([remoteNoneChild], {
            label_catalog_revision: "r1",
            label_buckets: undefined,
          });
        }
        return pageResponse([], { label_catalog_revision: "r1", label_buckets: undefined });
      }
      if (req.limit === 1 && !req.board_column) {
        return pageResponse([rootWorking], {
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 1 },
          ],
          page: { has_more: false, limit: 1, total: 2, unit: "thread", working: 1, needs_you: 1 },
        });
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([rootWorking]);
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "done") {
        return pageResponse([childDone]);
      }
      if (req.label_bucket === "none" && req.board_column?.[0] === "needs_you") {
        return pageResponse([localNoneRoot]);
      }
      return pageResponse([]);
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const renderWithFolds = (folds: Record<string, boolean>) => (
      <QueryClientProvider client={client}>
        <SessionsBoard
          board={makeBoardModel({
            hasRemoteComputers: true,
            writableComputers: new Set([LOCAL_COMPUTER_ID, REMOTE_ID]),
            labelSources: sources,
            labelReadContext: {
              baseFilters: { exclude_instance_main: true },
              matchedWorkspaceIdsByComputer: new Map(),
              sort: "last_activity",
            },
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

    const highLane = await screen.findByTestId("sessions-board-label-lane-ll-high");
    const noneLane = await screen.findByTestId("sessions-board-label-lane-none");
    await within(highLane).findByTestId("session-board-card-sess-root-1");
    await within(highLane).findByTestId("session-board-card-sess-child-1");
    await within(noneLane).findByTestId("session-board-card-sess-loc-none");
    await within(noneLane).findByTestId("session-board-card-sess-rem-root");
    await within(noneLane).findByTestId("session-board-card-sess-rem-child");

    // Open state: lane headers show stable root counts (High=1, No Priority=2: 1 local + 1 peer root),
    // while per-card counts stay in the Status column headers (Working=1, Done=1).
    expect(screen.getByTestId("sessions-board-label-lane-ll-high-count")).toHaveTextContent("1");
    expect(screen.getByTestId("sessions-board-label-lane-ll-high-header")).toHaveAttribute(
      "aria-label",
      "High · This computer, 1"
    );
    expect(
      within(highLane).getByTestId("sessions-board-label-lane-ll-high-column-working")
    ).toHaveAttribute("aria-label", "High, Working, 1 session");
    expect(
      within(highLane).getByTestId("sessions-board-label-lane-ll-high-column-done")
    ).toHaveAttribute("aria-label", "High, Done, 1 session");
    expect(screen.getByTestId("sessions-board-label-lane-none-count")).toHaveTextContent("2");
    expect(
      within(noneLane).getByTestId("sessions-board-label-lane-none-column-working")
    ).toHaveAttribute("aria-label", "No Priority, Working, 1 session");
    expect(
      within(noneLane).getByTestId("sessions-board-label-lane-none-column-done")
    ).toHaveAttribute("aria-label", "No Priority, Done, 1 session");

    // Fold both lanes -> header counts stay identical (1 and 2, zero jump!).
    const highFoldKey = sessionLabelFoldKey("board-lane", GROUP_REF, "ll-high");
    const noneFoldKey = sessionLabelFoldKey("board-lane", GROUP_REF, null);
    rerender(renderWithFolds({ [highFoldKey]: true, [noneFoldKey]: true }));
    expect(screen.getByTestId("sessions-board-label-lane-ll-high-count")).toHaveTextContent("1");
    expect(screen.getByTestId("sessions-board-label-lane-none-count")).toHaveTextContent("2");

    // Reopen both lanes -> header counts remain 1 and 2, and per-card Status columns stay 1+1.
    rerender(renderWithFolds({}));
    await within(highLane).findByTestId("session-board-card-sess-child-1");
    expect(screen.getByTestId("sessions-board-label-lane-ll-high-count")).toHaveTextContent("1");
    expect(screen.getByTestId("sessions-board-label-lane-none-count")).toHaveTextContent("2");

    // Verify wire contract: head queries (incl. no-axis peer) used label_view="threads", columns used "rows".
    const headCalls = calls.filter(c => c.req.limit === 1 && !c.req.board_column);
    const colCalls = calls.filter(c => Boolean(c.req.board_column));
    expect(headCalls.some(c => c.cid === REMOTE_ID && c.req.label_view === "threads")).toBe(true);
    expect(
      headCalls.every(c => c.req.subagents === undefined && c.req.label_view === "threads")
    ).toBe(true);
    expect(colCalls.every(c => c.req.subagents === undefined && c.req.label_view === "rows")).toBe(
      true
    );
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
            page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 0, needs_you: 0 },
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
          page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 1, needs_you: 0 },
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
            page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 1, needs_you: 0 },
          });
        }
        return pageResponse([highWorking], {
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 1, needs_you: 0 },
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

  it("Should render explicit invalidation alert with Restore grouping action when the group is deleted", async () => {
    const user = userEvent.setup();
    const onLabelViewChange = vi.fn();
    renderStatusLanes({
      labelSources: makeSources([makeLocalCatalog()], () => ({
        invalid: true,
        reason: "Priority was deleted.",
      })),
      onLabelViewChange,
    });

    const alert = screen.getByTestId("board-label-lanes-invalid");
    expect(alert).toHaveTextContent("Priority was deleted.");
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
            page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 0, needs_you: 1 },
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
          page: { has_more: false, limit: 1, total: 2, unit: "thread", working: 1, needs_you: 1 },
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
            page: { has_more: false, limit: 1, total: 2, unit: "thread", working: 1, needs_you: 1 },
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
          page: { has_more: false, limit: 1, total: 2, unit: "thread", working: 2, needs_you: 0 },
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

  it("Should surface catalog definitions 503/403/unsupported failures before session reads, keep healthy sibling visible with partial markers, and offer Retry only for 503", async () => {
    const user = userEvent.setup();
    const retrySource = vi.fn();
    const profA = makeLocalCatalog({
      profileId: "prof-a",
      profileName: "Prof A",
      revision: "ca1",
    });
    const profBError: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-b",
      profileName: "Prof B",
      revision: "",
      status: "error",
      error: "503 catalog outage",
      groups: [],
      labels: [],
    };
    const profCForbidden: SessionLabelSourceCatalog = {
      computerId: LOCAL_COMPUTER_ID,
      computerName: "This computer",
      profileId: "prof-c",
      profileName: "Prof C",
      revision: "",
      status: "forbidden",
      error: "403 denied",
      groups: [],
      labels: [],
    };
    const profDUnsupported: SessionLabelSourceCatalog = {
      computerId: REMOTE_ID,
      computerName: "LegacyBox",
      profileId: "default",
      profileName: "Default",
      revision: "",
      status: "unsupported",
      groups: [],
      labels: [],
    };
    const sources = makeSources(
      [profA, profBError, profCForbidden, profDUnsupported],
      undefined,
      retrySource
    );
    const groupRef: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "prof-a",
      id: "lg-prio",
    };

    const aHigh = makeCard("sess-cat-a", "Prof A Healthy High", "working", {
      profile_name: "prof-a",
    });
    const sessionCalls: SessionListFilters[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      sessionCalls.push(req);
      if (req.limit === 1 && !req.board_column) {
        return pageResponse([aHigh], {
          label_catalog_revision: "ca1",
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 1, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([aHigh], { label_catalog_revision: "ca1" });
      }
      return pageResponse([], { label_catalog_revision: "ca1" });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const renderAll = (
      currentSources: SessionLabelSourcesModel,
      folds: Record<string, boolean> = {}
    ) => (
      <QueryClientProvider client={client}>
        <SessionsBoard
          board={makeBoardModel({
            hasRemoteComputers: true,
            writableComputers: new Set([LOCAL_COMPUTER_ID]),
            labelSources: currentSources,
          })}
          labelBoard={{
            scope: { kind: "all" },
            lens: { all_profiles: true },
            labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: groupRef, folds },
            labelSources: currentSources,
            onLabelViewChange: vi.fn(),
            onToggleFold: vi.fn(),
          }}
          onOpen={vi.fn()}
        />
      </QueryClientProvider>
    );

    const { rerender } = render(renderAll(sources));

    // 1. Healthy Prof A renders; ZERO session requests issued for catalog-failed Prof B or catalog-denied Prof C.
    const highLane = await screen.findByTestId("sessions-board-label-lane-ll-high");
    await within(highLane).findByTestId("session-board-card-sess-cat-a");
    expect(sessionCalls.some(c => c.profile === "prof-b" || c.profile === "prof-c")).toBe(false);

    // Distinct catalog 503 alert (with Retry), 403 denial (no Retry), unsupported notice (no Retry), plus partial uncounted notice & lane aria-label.
    const catError = screen.getByTestId("board-label-lanes-catalog-error");
    expect(catError).toHaveTextContent(/definitions.*Prof B/i);
    expect(screen.queryByTestId("board-label-lanes-error")).not.toBeInTheDocument();
    const denied = screen.getByTestId("board-label-lanes-denied");
    expect(denied).toHaveTextContent(/definitions.*Prof C/i);
    expect(within(denied).queryByRole("button", { name: /Retry/i })).not.toBeInTheDocument();
    const unsupported = screen.getByTestId("board-label-lanes-unsupported");
    expect(unsupported).toHaveTextContent(/LegacyBox/i);
    expect(within(unsupported).queryByRole("button", { name: /Retry/i })).not.toBeInTheDocument();
    expect(screen.getByTestId("board-label-lanes-uncounted")).toHaveTextContent(/Prof B/i);
    expect(screen.getByTestId("board-label-lanes-uncounted")).toHaveTextContent(/Prof C/i);
    expect(screen.getByTestId("board-label-lanes-uncounted")).toHaveTextContent(/LegacyBox/i);
    expect(screen.getByTestId("sessions-board-label-lane-ll-high-header")).toHaveAttribute(
      "aria-label",
      "High · This computer, 1 (partial)"
    );

    // Clicking catalog Retry retries ONLY Prof B's catalog definitions, never Prof C or healthy session heads.
    const callsBeforeRetry = sessionCalls.length;
    await user.click(screen.getByTestId("board-label-lanes-catalog-retry"));
    expect(retrySource).toHaveBeenCalledTimes(1);
    expect(retrySource).toHaveBeenCalledWith(sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b"));
    expect(sessionCalls.length).toBe(callsBeforeRetry);

    // 2. Partial 403-only catalog failure (Prof A ok, Prof C 403): NO Retry button anywhere, Prof A stays visible.
    const partialForbiddenSources = makeSources([profA, profCForbidden], undefined, retrySource);
    rerender(renderAll(partialForbiddenSources));
    expect(screen.queryByTestId("board-label-lanes-catalog-error")).not.toBeInTheDocument();
    expect(screen.queryByTestId("board-label-lanes-catalog-retry")).not.toBeInTheDocument();
    expect(screen.queryByTestId("board-label-lanes-retry")).not.toBeInTheDocument();
    expect(screen.getByTestId("board-label-lanes-denied")).toHaveTextContent(/Prof C/i);
    expect(screen.getByTestId("sessions-board-label-lane-ll-high-header")).toHaveAttribute(
      "aria-label",
      "High · This computer, 1 (partial)"
    );

    // 3. All owner catalogs failed (503) before any session reads: NO "No matching sessions", offers catalog Retry.
    sessionCalls.length = 0;
    retrySource.mockClear();
    const allErrorSources = makeSources([profBError], undefined, retrySource);
    rerender(renderAll(allErrorSources));
    expect(screen.queryByTestId("sessions-board-lanes-empty")).not.toBeInTheDocument();
    expect(screen.getByTestId("board-label-lanes-catalog-error")).toHaveTextContent(/Prof B/i);
    await user.click(screen.getByTestId("board-label-lanes-catalog-retry"));
    expect(retrySource).toHaveBeenCalledWith(sourceCatalogKey(LOCAL_COMPUTER_ID, "prof-b"));
    expect(sessionCalls).toEqual([]);

    // 4. All owner catalogs denied (403) before any session reads: NO "No matching sessions" and NO Retry.
    const allDeniedSources = makeSources([profCForbidden], undefined, retrySource);
    rerender(renderAll(allDeniedSources));
    expect(screen.queryByTestId("sessions-board-lanes-empty")).not.toBeInTheDocument();
    expect(screen.queryByTestId("board-label-lanes-catalog-retry")).not.toBeInTheDocument();
    expect(screen.queryByTestId("board-label-lanes-retry")).not.toBeInTheDocument();
    expect(screen.getByTestId("board-label-lanes-denied")).toHaveTextContent(/Prof C/i);
    expect(sessionCalls).toEqual([]);

    // 5. All owner catalogs unsupported before any session reads: NO "No matching sessions" and NO Retry.
    const allUnsupportedSources = makeSources([profDUnsupported], undefined, retrySource);
    rerender(renderAll(allUnsupportedSources));
    expect(screen.queryByTestId("sessions-board-lanes-empty")).not.toBeInTheDocument();
    expect(screen.queryByTestId("board-label-lanes-catalog-retry")).not.toBeInTheDocument();
    expect(screen.getByTestId("board-label-lanes-unsupported")).toHaveTextContent(/LegacyBox/i);
    expect(sessionCalls).toEqual([]);
  });

  it("Should preserve cached offline peer cards as partial read-only in Together Status label swimlanes, drop them on 403 denial, and reconnect without duplicates", async () => {
    const localCat = makeLocalCatalog({ revision: "lc1" });
    const remoteOnlineCat = makeLocalCatalog({
      computerId: REMOTE_ID,
      computerName: "Omarchy",
      profileId: "default",
      profileName: "Default",
      revision: "rc1",
      status: "ok",
    });
    const remoteOfflineCat: SessionLabelSourceCatalog = {
      ...remoteOnlineCat,
      status: "offline",
    };
    const remoteDeniedCat: SessionLabelSourceCatalog = {
      ...remoteOnlineCat,
      revision: "",
      status: "forbidden",
      groups: [],
      labels: [],
    };

    const localHigh = makeCard("sess-tog-loc-h1", "Local Online High", "working", {
      updated_at: "2026-12-15T12:00:00Z",
      session_labels: [localCat.labels[1]!],
    });
    const remoteHigh = makeCard("sess-tog-rem-h1", "Remote Cached High", "working", {
      updated_at: "2026-12-15T11:00:00Z",
      session_labels: [remoteOnlineCat.labels[1]!],
    });
    const remoteUrgent = makeCard("sess-tog-rem-u1", "Remote Cached Urgent", "working", {
      updated_at: "2026-12-15T11:30:00Z",
      session_labels: [remoteOnlineCat.labels[0]!],
    });

    const remoteCalls: SessionListFilters[] = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const req = (filters ?? {}) as SessionListFilters;
      const isRemote = cid === REMOTE_ID;
      if (isRemote) {
        remoteCalls.push(req);
        if (req.limit === 1 && !req.board_column) {
          return pageResponse([remoteHigh], {
            label_catalog_revision: "rc1",
            label_buckets: [
              { label_id: "ll-urgent", total: 1 },
              { label_id: "ll-high", total: 1 },
              { label_id: "ll-normal", total: 0 },
              { label_id: null, total: 0 },
            ],
            page: { has_more: false, limit: 1, total: 2, unit: "thread", working: 2, needs_you: 0 },
          });
        }
        if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
          return pageResponse([remoteHigh], {
            label_catalog_revision: "rc1",
            page: {
              has_more: true,
              next_cursor: "cur-rem-high-2",
              limit: 50,
              total: 2,
              unit: "row",
              working: 2,
              needs_you: 0,
            },
          });
        }
        if (req.label_bucket === "ll-urgent" && req.board_column?.[0] === "working") {
          return pageResponse([remoteUrgent], {
            label_catalog_revision: "rc1",
          });
        }
        return pageResponse([], { label_catalog_revision: "rc1" });
      }
      if (req.limit === 1 && !req.board_column) {
        return pageResponse([localHigh], {
          label_catalog_revision: "lc1",
          label_buckets: [
            { label_id: "ll-urgent", total: 0 },
            { label_id: "ll-high", total: 1 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 1, needs_you: 0 },
        });
      }
      if (req.label_bucket === "ll-high" && req.board_column?.[0] === "working") {
        return pageResponse([localHigh], { label_catalog_revision: "lc1" });
      }
      return pageResponse([], { label_catalog_revision: "lc1" });
    });

    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // Seed the exact production label catalog query key so offline cache verification resolves rc1.
    client.setQueryData(sessionKeys.forComputer(REMOTE_ID).labelCatalog("default", false), {
      revision: remoteOnlineCat.revision,
      groups: remoteOnlineCat.groups,
      labels: remoteOnlineCat.labels,
    });

    const renderWithSources = (
      currentSources: SessionLabelSourcesModel,
      writable: ComputerId[]
    ) => (
      <QueryClientProvider client={client}>
        <SessionsBoard
          board={makeBoardModel({
            hasRemoteComputers: true,
            writableComputers: new Set(writable),
            labelSources: currentSources,
          })}
          labelBoard={{
            scope: { kind: "all" },
            lens: { profile: "default" },
            labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: GROUP_REF },
            labelSources: currentSources,
            onLabelViewChange: vi.fn(),
            onToggleFold: vi.fn(),
          }}
          onOpen={vi.fn()}
        />
      </QueryClientProvider>
    );

    const onlineSources = makeSources([localCat, remoteOnlineCat]);
    const { rerender } = render(renderWithSources(onlineSources, [LOCAL_COMPUTER_ID, REMOTE_ID]));

    // 1. Both computers online: High has both cards (count=2, Load more from remote cursor), Urgent has remote card (count=1).
    const highLane = await screen.findByTestId("sessions-board-label-lane-high");
    const urgentLane = await screen.findByTestId("sessions-board-label-lane-urgent");
    await within(highLane).findByTestId("session-board-card-sess-tog-loc-h1");
    await within(highLane).findByTestId("session-board-card-sess-tog-rem-h1");
    await within(urgentLane).findByTestId("session-board-card-sess-tog-rem-u1");
    expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("2");
    expect(screen.getByTestId("sessions-board-label-lane-urgent-count")).toHaveTextContent("1");
    expect(within(highLane).getByRole("button", { name: /Load more/i })).toBeInTheDocument();

    // 2. Peer goes offline while local stays online: cached remote cards STAY visible, read-only,
    //    excluded from live totals (High drops 2 -> 1 partial, Urgent hides count) & cursors (no Load more),
    //    offline notice renders, and ZERO new network calls hit the offline peer!
    const remoteCallsBeforeOffline = remoteCalls.length;
    const mixedOfflineSources = makeSources([localCat, remoteOfflineCat]);
    rerender(renderWithSources(mixedOfflineSources, [LOCAL_COMPUTER_ID]));

    await waitFor(() => {
      expect(screen.getByTestId("board-label-lanes-offline")).toHaveTextContent(/Omarchy/i);
      expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("1");
      expect(screen.getByTestId("sessions-board-label-lane-high-header")).toHaveAttribute(
        "aria-label",
        "High, 1 (partial)"
      );
    });
    expect(within(highLane).getByTestId("session-board-card-sess-tog-loc-h1")).toBeInTheDocument();
    const cachedRemoteHighCard = within(highLane).getByTestId("session-board-card-sess-tog-rem-h1");
    expect(cachedRemoteHighCard).toHaveAttribute("data-computer-offline", "true");
    expect(within(highLane).queryByRole("button", { name: /Load more/i })).not.toBeInTheDocument();
    // Working column count drops 3 -> 1 (offline peer excluded from live column total too).
    expect(
      within(highLane).getByTestId("sessions-board-label-lane-high-column-count-working")
    ).toHaveTextContent("1");
    // Offline-only Urgent lane stays visible in catalog order from cache without fabricating a live count.
    const urgentOfflineLane = screen.getByTestId("sessions-board-label-lane-urgent");
    expect(urgentOfflineLane).toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-label-lane-urgent-count")).not.toBeInTheDocument();
    expect(
      within(urgentOfflineLane).getByTestId("session-board-card-sess-tog-rem-u1")
    ).toHaveAttribute("data-computer-offline", "true");
    expect(remoteCalls.length).toBe(remoteCallsBeforeOffline);

    // 3. Peer transitions to 403 denied: cached remote cards are immediately removed, no Retry.
    const mixedDeniedSources = makeSources([localCat, remoteDeniedCat]);
    rerender(renderWithSources(mixedDeniedSources, [LOCAL_COMPUTER_ID]));
    await waitFor(() => {
      expect(screen.getByTestId("board-label-lanes-denied")).toHaveTextContent(/Omarchy/i);
      expect(
        within(highLane).queryByTestId("session-board-card-sess-tog-rem-h1")
      ).not.toBeInTheDocument();
      expect(screen.queryByTestId("sessions-board-label-lane-urgent")).not.toBeInTheDocument();
    });
    expect(screen.queryByTestId("board-label-lanes-catalog-retry")).not.toBeInTheDocument();

    // 4. Peer reconnects (ok): both cards return cleanly with restored totals and ZERO duplicate cards!
    rerender(renderWithSources(onlineSources, [LOCAL_COMPUTER_ID, REMOTE_ID]));
    await waitFor(() => {
      expect(screen.queryByTestId("board-label-lanes-offline")).not.toBeInTheDocument();
      expect(screen.getByTestId("sessions-board-label-lane-high-count")).toHaveTextContent("2");
      expect(screen.getByTestId("sessions-board-label-lane-high-header")).toHaveAttribute(
        "aria-label",
        "High, 2"
      );
      expect(screen.getByTestId("sessions-board-label-lane-urgent-count")).toHaveTextContent("1");
    });
    expect(within(highLane).getAllByTestId("session-board-card-sess-tog-loc-h1")).toHaveLength(1);
    expect(within(highLane).getAllByTestId("session-board-card-sess-tog-rem-h1")).toHaveLength(1);
    expect(screen.getAllByTestId("session-board-card-sess-tog-rem-u1")).toHaveLength(1);
  });

  function multipleGroupFixture() {
    const needsMe: SessionLabelRef = {
      computerId: LOCAL_COMPUTER_ID,
      profileId: "default",
      id: "lg-needs",
      fallbackGroupMode: "multiple",
    };
    const label = (id: string, name: string, groupId: string, position: number) => ({
      id,
      name,
      name_key: name.toLowerCase(),
      color: "#3B82F6",
      group_id: groupId,
      position,
      archived: false,
    });
    const catalog = makeLocalCatalog({
      groups: [
        { id: "lg-needs", name: "Needs me", name_key: "needs me", mode: "multiple", position: 0 },
        { id: "lg-flags", name: "Flags", name_key: "flags", mode: "multiple", position: 1 },
      ],
      labels: [
        label("ll-approve", "Approve", "lg-needs", 0),
        label("ll-decide", "Decide", "lg-needs", 1),
        label("ll-feedback", "Feedback", "lg-needs", 2),
        label("ll-test", "Test", "lg-needs", 3),
        label("ll-reference", "Reference", "lg-flags", 0),
        label("ll-focus", "Focus", "lg-flags", 1),
      ],
    });
    return { needsMe, catalog };
  }

  it("Should render a Multiple-group root in each of its lanes as a separately selectable card bound to one session", async () => {
    const user = userEvent.setup();
    const { needsMe, catalog } = multipleGroupFixture();
    // One root carries Approve and Decide: the server lists it in both buckets.
    const shared = makeCard("sess-shared", "Shared Root", "working");
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const req = (filters ?? {}) as SessionListFilters;
      if (req.limit === 1 && !req.board_column) {
        return pageResponse([shared], {
          label_buckets: [
            { label_id: "ll-approve", total: 1 },
            { label_id: "ll-decide", total: 1 },
            { label_id: "ll-feedback", total: 0 },
            { label_id: "ll-test", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 1, needs_you: 0 },
        });
      }
      if (
        (req.label_bucket === "ll-approve" || req.label_bucket === "ll-decide") &&
        req.board_column?.[0] === "working"
      ) {
        return pageResponse([shared]);
      }
      return pageResponse([]);
    });
    const labelSources = makeSources([catalog]);
    const actions: SessionLifecycleActionHandlers = {
      pendingAction: null,
      pendingSessionIds: [],
      onStop: vi.fn(),
      onRename: vi.fn(),
      onArchive: vi.fn(),
      onUnarchive: vi.fn(),
      onDelete: vi.fn(),
      onStopMany: vi.fn(),
      onArchiveMany: vi.fn(),
      onUnarchiveMany: vi.fn(),
      onDeleteMany: vi.fn(),
    };
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderWithTopbar(
      <QueryClientProvider client={client}>
        <SessionsBoardSelection selectionKey="multi-lanes" sessionActions={actions} topbar={{}}>
          <SessionsBoard
            actions={actions}
            board={makeBoardModel({ labelSources })}
            currentSessionId="sess-shared"
            labelBoard={{
              scope: { kind: "all" },
              lens: { profile: "default" },
              labelView: { ...DEFAULT_SESSION_LABEL_VIEW_STATE, groupBy: needsMe },
              labelSources,
              onLabelViewChange: vi.fn(),
              onToggleFold: vi.fn(),
            }}
            onOpen={vi.fn()}
          />
        </SessionsBoardSelection>
      </QueryClientProvider>
    );

    const approveLane = await screen.findByTestId("sessions-board-label-lane-ll-approve");
    const decideLane = screen.getByTestId("sessions-board-label-lane-ll-decide");
    const approveCopy = await within(approveLane).findByTestId("session-board-card-sess-shared");
    const decideCopy = await within(decideLane).findByTestId("session-board-card-sess-shared");
    expect(screen.queryByTestId("sessions-board-label-lane-none")).not.toBeInTheDocument();

    // Each copy is its own card, and both mark the drawer's one session as current.
    expect(approveCopy.dataset.sessionRowKey).not.toBe(decideCopy.dataset.sessionRowKey);
    expect(approveCopy.dataset.sessionId).toBe("sess-shared");
    expect(decideCopy.dataset.sessionId).toBe("sess-shared");
    expect(approveCopy).toHaveAttribute("aria-current", "true");
    expect(decideCopy).toHaveAttribute("aria-current", "true");

    // Selecting one copy leaves the other unselected.
    await user.click(within(approveLane).getByTestId("session-board-card-select-sess-shared"));
    expect(approveCopy).toHaveAttribute("aria-pressed", "true");
    expect(decideCopy).toHaveAttribute("aria-pressed", "false");

    // Both copies can be selected. Clearing one leaves the other selected.
    await user.click(decideCopy);
    expect(approveCopy).toHaveAttribute("aria-pressed", "true");
    expect(decideCopy).toHaveAttribute("aria-pressed", "true");
    await user.click(approveCopy);
    expect(approveCopy).toHaveAttribute("aria-pressed", "false");
    expect(decideCopy).toHaveAttribute("aria-pressed", "true");

    // Clearing the last selection restores both ordinary open buttons.
    await user.click(decideCopy);
    expect(approveCopy).not.toHaveAttribute("aria-pressed");
    expect(decideCopy).not.toHaveAttribute("aria-pressed");
    expect(screen.queryByTestId("sessions-board-selection-bar")).not.toBeInTheDocument();

    // A lane's select-all covers only its own copies.
    await user.click(screen.getByTestId("sessions-board-label-lane-ll-decide-select"));
    expect(decideCopy).toHaveAttribute("aria-pressed", "true");
    expect(approveCopy).toHaveAttribute("aria-pressed", "false");
  });

  it("Should focus the moved card when a new lane reads its first page after the counts", async () => {
    const user = userEvent.setup();
    const { needsMe, catalog } = multipleGroupFixture();
    const firstPage = createDeferred<SessionCatalogPageResponse>();
    let assigned = ["ll-approve", "ll-decide"];
    let revision = 1;
    const root = () =>
      makeCard("sess-late", "Release notes", "working", {
        label_revision: `r${revision}`,
        session_labels: catalog.labels.filter(label => assigned.includes(label.id)),
      });
    const patch = vi
      .spyOn(sessionLabelsApi, "patchSessionRootLabels")
      .mockImplementation(async (_, body) => {
        assigned = [...assigned.filter(id => !body.remove?.includes(id)), ...(body.add ?? [])];
        revision++;
        return {
          root_id: "sess-late",
          revision: `r${revision}`,
          catalog_revision: "c3",
          label_ids: assigned,
        };
      });
    onTestFinished(() => patch.mockRestore());
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      if (!filters?.board_column) {
        return pageResponse([root()], {
          label_buckets: [
            { label_id: "ll-approve", total: 1 },
            { label_id: "ll-decide", total: Number(assigned.includes("ll-decide")) },
            { label_id: "ll-feedback", total: Number(assigned.includes("ll-feedback")) },
            { label_id: "ll-test", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: { has_more: false, limit: 1, total: 1, unit: "thread", working: 1, needs_you: 0 },
        });
      }
      if (filters.board_column[0] !== "working") return pageResponse([]);
      if (!filters.label_bucket || !assigned.includes(filters.label_bucket))
        return pageResponse([]);
      if (filters.label_bucket === "ll-feedback") return firstPage.promise;
      return pageResponse([root()]);
    });
    renderStatusLanes({ labelView: { groupBy: needsMe }, labelSources: makeSources([catalog]) });
    const source = await screen.findByTestId("sessions-board-label-lane-ll-decide");
    const trigger = await within(source).findByRole("button", {
      name: "Move Release notes to lane",
    });
    expect(screen.queryByTestId("sessions-board-label-lane-ll-feedback")).toBeNull();
    trigger.focus();
    await user.keyboard("{Enter}");
    await user.click(await screen.findByRole("menuitem", { name: /to Feedback/ }));

    const destination = await screen.findByTestId("sessions-board-label-lane-ll-feedback");
    expect(within(destination).queryByTestId("session-board-card-sess-late")).toBeNull();
    expect(screen.getByTestId("sessions-board-label-lane-ll-feedback-header")).not.toHaveFocus();
    firstPage.resolve(pageResponse([root()]));
    const movedCard = await within(destination).findByTestId("session-board-card-sess-late");
    await waitFor(() => expect(movedCard).toHaveFocus());
    const sibling = screen.getByTestId("sessions-board-label-lane-ll-approve");
    expect(within(sibling).getByTestId("session-board-card-sess-late")).not.toHaveFocus();
    expect(patch).toHaveBeenCalledTimes(1);

    // Removing Feedback leaves the same root in Approve, so that copy receives focus.
    await user.click(
      within(destination).getByRole("button", { name: "Move Release notes to lane" })
    );
    await user.click(await screen.findByRole("menuitem", { name: /No Needs me/ }));
    await waitFor(() =>
      expect(within(sibling).getByTestId("session-board-card-sess-late")).toHaveFocus()
    );
    expect(screen.queryByTestId("sessions-board-label-lane-ll-feedback")).not.toBeInTheDocument();
    expect(assigned).toEqual(["ll-approve"]);
    expect(patch).toHaveBeenCalledTimes(2);
  });
});
