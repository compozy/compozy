// Suite: sessions-board
// Invariant: the board renders the daemon's five columns as labelled regions
// whose names carry their facet counts; a card names its parent ("↳") or its
// child rollup, flags a child that needs you, and opens its session on click;
// any column folds into a rail (mark, vertical name, count) that expands it
// again, one fold per column across every swimlane (#1075); only an initial read failure replaces
// a column, while a failed next page or background re-read keeps the loaded
// cards with a local retry; the Archive bar is absent only after a read
// confirms zero archived sessions — a pending or failed read keeps the bar with
// its state and a retry — and lists archived cards once expanded. The Later bar
// (#1076) is the same bar over the parked sessions: absent at zero, labelled
// Later with its count, and its cards say why they wait.
// Owning layer: component (systems/session/components). Card mapping rules live
// in lib/__tests__/session-board-card.test.ts; queries and toggle in E2E-005..007.
// #952: with the session list's lifecycle verbs, every card offers them on
// right-click and behind a `…` button that never opens the session; a grouped
// board renders one swimlane per group, each reading the five columns through
// the group's own scope.
// #958: a board or column that has not answered yet holds its place with
// card-shaped placeholders under one busy status region — never a "Loading…"
// sentence, never an empty-state claim — and loaded cards replace them. The
// standalone board skeleton needs no query client.
// #1053: inside `SessionsBoardSelection` the board reuses the list's bulk selection:
// Cmd/Ctrl-click toggles, Shift-click ranges within a column, an open selection turns
// every click into a toggle, column and lane checkboxes select what they show, Esc
// clears; the selection bar replaces the head's actions with the list's verbs and
// counts; a selected card's context menu acts on the selection, and a context click
// outside it retargets; selected cards survive a column move and drop out once gone;
// a folded column keeps them as hidden; the Archive bar's cards join only while it is open;
// a toggle re-renders only the cards it changes.
// Label columns join the same selection. In a Multiple group a root shows in each column of its
// labels, and each copy selects apart while it still marks the one current session.
import type { AgentInstancePayload } from "@/systems/agent";
import { primaryAgentFixture } from "@/systems/agent/mocks";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { projectSessionGroup } from "../../lib/session-list-groups";
import { workspaceBadgeIdentity, workspacesListOptions } from "@/systems/workspace";
import { formatAbsoluteTime, UIProvider } from "@compozy/ui";
import { sessionKeys } from "../../lib/query-keys";
import { sessionCatalogPageQueryOptions } from "../../lib/session-catalog-options";
import { buildSharedLabelFacets, sourceCatalogKey } from "../../lib/session-labels-model";
import type { SessionLabelSourceCatalog } from "../../lib/session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelFoldKey,
} from "../../lib/session-labels-view-state";
import { buildBoardLabelColumns, planBoardLabelDrop } from "../../lib/session-board-label-columns";
import { boardLabelMovePatch } from "../../lib/session-board-label-move-plan";
import {
  SessionLabelPickerContext,
  type SessionLabelPickerOpener,
} from "../../contexts/session-label-picker-context-value";
import { withSessionOccurrence } from "../../lib/session-row-ref";
import { SessionBoardLabelCard } from "../session-board/session-board-label-card";
import { SessionsBoardLabelColumns } from "../session-board/sessions-board-label-columns";

import { fetchSessionCatalogPage, fetchSessionFacets } from "../../adapters/session-catalog-api";
import type { SessionLifecycleActionHandlers } from "../../hooks/use-session-lifecycle-actions";
import { useSessionLabelSources } from "../../hooks/use-session-label-sources";
import type { SessionsBoardColumnView, SessionsBoardView } from "../../hooks/use-sessions-board";
import type { SessionBoardColumnId } from "../../lib/session-board-contract";
import { SESSION_LINK_SETS } from "../../mocks/session-links-fixtures";
import { boardRuntimeFixture } from "../../mocks/sessions-board-view-fixtures";
import { primarySessionFixture, resetSessionBoardColumnFolds } from "../../testing";
import { startSessionDeparture } from "../../stores/session-departures-store";
import type { SessionPayload } from "../../types";
import { renderWithTopbar } from "@/test/render-with-topbar";

import { useSessionRowRuntimeLabel } from "../../hooks/use-session-row-runtime-label";
import { SessionBoardCardView } from "../session-board/session-board-card-view";
import { SessionsBoard } from "../session-board/sessions-board";
import { SessionsBoardSelection } from "../session-board/sessions-board-selection";
import { publishSessionTerminalInputWaiting } from "../../lib/session-terminal-input-waiting";
import { SessionsBoardSkeleton } from "../session-board/sessions-board-skeleton";
import * as agentApi from "@/systems/agent/adapters/agent-api";
import * as sessionApi from "../../adapters/session-api";
import { SessionApiError } from "../../adapters/session-api-errors";
import { AgentIdentityProvider } from "@/systems/agent/components/agent-identity-provider";

const mockInstances = vi.hoisted(() => vi.fn(async () => [] as AgentInstancePayload[]));

vi.mock("@/systems/agent/adapters/agent-instance-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/agent/adapters/agent-instance-api")>()),
  fetchAgentInstances: async () => ({ instances: await mockInstances(), capacity: {} }),
}));

vi.mock("../../hooks/use-session-row-runtime-label", async importOriginal => {
  const actual = await importOriginal<typeof import("../../hooks/use-session-row-runtime-label")>();
  // Wrapped so a test can count how often each card renders.
  return { useSessionRowRuntimeLabel: vi.fn(actual.useSessionRowRuntimeLabel) };
});

vi.mock("../../adapters/session-catalog-api", () => ({
  fetchSessionCatalogPage: vi.fn(),
  fetchSessionFacets: vi.fn(),
}));

const LABELS: Record<SessionBoardColumnId, string> = {
  needs_you: "Needs you",
  working: "Working",
  waiting: "Waiting",
  in_review: "In review",
  done: "Done",
};

function card(id: string, overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...primarySessionFixture,
    id,
    name: `Session ${id}`,
    badge: "running",
    board_column: "working",
    pull_request: null,
    pull_request_lookup: null,
    ...overrides,
  };
}

function page(sessions: SessionPayload[] = [], overrides: Partial<SessionsBoardColumnView> = {}) {
  return {
    sessions,
    loading: false,
    failure: null,
    retrying: false,
    fetching: false,
    hasMore: false,
    loadingMore: false,
    loadMore: vi.fn(),
    retry: vi.fn(),
    total: undefined,
    ...overrides,
  };
}

function board(
  columns: Partial<Record<SessionBoardColumnId, Partial<SessionsBoardColumnView>>> = {},
  archive: Partial<SessionsBoardView["archive"]> = {},
  later: Partial<SessionsBoardView["later"]> = {}
): SessionsBoardView {
  return {
    columns: (Object.keys(LABELS) as SessionBoardColumnId[]).map(id => ({
      ...page(),
      id,
      label: LABELS[id],
      count: 0,
      ...columns[id],
    })),
    lanes: null,
    focusedWorkspaceId: null,
    lanesLoading: false,
    groupBy: "none",
    groupByOptions: ["none"],
    archive: { ...page(), count: 0, ...archive },
    later: { ...page(), count: 0, ...later },
    workspaceNameOf: () => null,
    selectionKey: "board",
  };
}

function boardWrapper() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <AgentIdentityProvider>{children}</AgentIdentityProvider>
    </QueryClientProvider>
  );
}

function renderBoard(
  view: SessionsBoardView,
  onOpen = vi.fn(),
  actions?: SessionLifecycleActionHandlers
) {
  render(<SessionsBoard actions={actions} board={view} onOpen={onOpen} />, {
    wrapper: boardWrapper(),
  });
  return onOpen;
}

function lifecycleActions(): SessionLifecycleActionHandlers {
  return {
    pendingAction: null,
    pendingSessionIds: [],
    onStop: vi.fn(),
    onRename: vi.fn(),
    onArchive: vi.fn(),
    onUnarchive: vi.fn(),
    onDelete: vi.fn(),
  };
}

afterEach(() => resetSessionBoardColumnFolds());

describe("SessionsBoard", () => {
  // Invariant: a card names its agent by label with its face, and every card shares one catalog read.
  it("Should show each card's agent label and avatar from one catalog read", async () => {
    const fetchAgents = vi
      .spyOn(agentApi, "fetchAgents")
      .mockResolvedValue([
        { name: "code_implementer", label: "Builder", resolved_appearance: null } as never,
      ]);
    renderBoard(
      board({
        working: {
          sessions: [card("one", { agent_name: "code_implementer" })],
          count: 1,
        },
        done: { sessions: [card("two", { agent_name: "code_implementer" })], count: 1 },
      })
    );

    await waitFor(() => expect(screen.getAllByText("Builder")).toHaveLength(2));
    expect(screen.getByTestId("session-agent-mark-one")).toHaveAttribute(
      "data-slot",
      "agent-avatar"
    );
    expect(fetchAgents).toHaveBeenCalledTimes(1);
    fetchAgents.mockRestore();
  });

  // Invariant: the card view uses its resolved computer for title and footer identity.
  it("Should use the card owner to resolve its agent when the payload has no computer", async () => {
    const computerId = "cmp_devbox";
    const session = card("shared", {
      name: "",
      agent_name: primaryAgentFixture.name,
      instance_id: "ainst-shared",
      computerId: undefined,
    });
    const fetchAgents = vi
      .spyOn(agentApi, "fetchAgents")
      .mockImplementation(async (_workspace, _signal, _profile, computer) => [
        {
          ...primaryAgentFixture,
          label: computer === computerId ? "Remote Builder" : "Local Builder",
        },
      ]);
    onTestFinished(() => fetchAgents.mockRestore());
    const props = { session, runtime: boardRuntimeFixture(session), onOpen: vi.fn() };
    render(
      <>
        <SessionBoardCardView {...props} />
        <SessionBoardCardView {...props} computerId={computerId} />
      </>,
      { wrapper: boardWrapper() }
    );

    const localCard = await screen.findByRole("button", { name: /^Local Builder,/ });
    const remoteCard = await screen.findByRole("button", { name: /^Remote Builder,/ });
    expect(within(localCard).getByTestId("session-agent-mark-shared")).toHaveAttribute(
      "aria-label",
      "Local Builder"
    );
    expect(within(remoteCard).getByTestId("session-agent-mark-shared")).toHaveAttribute(
      "aria-label",
      "Remote Builder"
    );
  });

  // UT-060: the card shows and speaks the line that the list row shows.
  it.each([
    [{ outcome: "delivered", left: 2 }, "Delivered · 2 left for you"],
    [{}, "3 members · 1 needs you · 2 working"],
  ])("Should show and speak the group line of a lead with %o", (facts, text) => {
    const lead = card("lead", {
      annotation: {
        namespace: "swarm",
        key: "sw_1",
        kind: "lead",
        name: "lead",
        fold: false,
        ...facts,
      },
      annotated: { total: 3, needs_you: 1, waiting: 0, working: 2 },
    });
    renderBoard(board({ working: { sessions: [lead], count: 1 } }));
    expect(screen.getByTestId("session-board-card-group-summary-lead")).toHaveTextContent(text);
    expect(screen.getByRole("button", { name: /^Session lead,/ })).toHaveAccessibleName(
      expect.stringContaining(text)
    );
  });

  // Issue 2531: a label does not tick, so it names the instant that the visible age counts from.
  it("Should speak the exact time of the last change of a card", () => {
    const one = card("one");
    renderBoard(board({ working: { sessions: [one], count: 1 } }));
    expect(screen.getByRole("button", { name: /^Session one,/ })).toHaveAccessibleName(
      expect.stringContaining(formatAbsoluteTime(one.updated_at))
    );
  });

  it("Should show the complete title of a card on hover", () => {
    const name = "Reconcile the customs invoices of every supplier with the bank statement of June";
    renderBoard(board({ working: { sessions: [card("one", { name })], count: 1 } }));
    expect(screen.getByText(name)).toHaveAttribute("title", name);
  });

  it("Should name each column region with its facet count", () => {
    renderBoard(board({ working: { count: 9 }, done: { count: 1 } }));
    expect(screen.getByRole("region", { name: "Working, 9 sessions" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Done, 1 session" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Needs you, 0 sessions" })).toHaveTextContent(
      "Nothing needs you"
    );
  });

  // Invariant: an open terminal request marks the card of its session where the card already is.
  it("Should mark a working card while its terminal waits for an answer", () => {
    onTestFinished(() => act(() => publishSessionTerminalInputWaiting([])));
    renderBoard(board({ working: { sessions: [card("one"), card("two")], count: 2 } }));
    expect(screen.queryByTestId("session-board-card-status-one")).not.toBeInTheDocument();

    act(() => publishSessionTerminalInputWaiting(["one"]));

    expect(screen.getByTestId("session-board-card-status-one")).toHaveTextContent("Input");
    expect(screen.queryByTestId("session-board-card-status-two")).not.toBeInTheDocument();
  });

  it("Should explain an early stop alongside a Later return on the session card", () => {
    const child = card("ended-early", {
      board_column: "needs_you",
      badge: "needs-attention",
      attention: "ended_early",
      returned_from_later_at: "2026-10-30T09:00:00Z",
    });
    renderBoard(board({ needs_you: { sessions: [child], count: 1 } }));
    const sessionCard = screen.getByTestId("session-board-card-ended-early");
    expect(sessionCard).toHaveAccessibleDescription(/Back from Later\s+Stopped before delivering/);
  });

  it("UT-070: Should show the parent link on a child and a highlighted rollup on its parent", () => {
    const parent = card("parent", {
      name: "Coordinator",
      children: { total: 3, needs_you: 1, working: 2, waiting: 0, in_review: 0, done: 0 },
    });
    const child = card("child", {
      board_column: "needs_you",
      badge: "waiting-for-input",
      parent_title: "  Coordinator  ",
    });
    renderBoard(
      board({
        needs_you: { sessions: [child], count: 1 },
        working: { sessions: [parent], count: 1 },
      })
    );
    expect(screen.getByTestId("session-board-card-parent-child")).toHaveTextContent("Coordinator");
    expect(
      screen.getByRole("button", { name: /Session child, Input, Child of Coordinator,/ })
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: /Coordinator,.*3 child sessions, A child needs you,/ })
    ).toBeInTheDocument();
    const rollup = screen.getByTestId("session-board-card-children-parent");
    expect(rollup).toHaveTextContent("3");
    expect(rollup).toHaveAttribute("data-needs-you", "true");
    expect(screen.getByTestId("session-board-card-status-child")).toHaveTextContent("Input");
  });

  it("Should keep the linked work count on a card whose lead is only a branch", () => {
    const lead = SESSION_LINK_SETS.worktreeNoPr[0]!;
    const session = card("links", {
      branch: "",
      linked_work: { total: 3, pull_requests: 2, needs_you: 0, lead },
    });
    renderBoard(board({ working: { sessions: [session], count: 1 } }));
    expect(screen.getByTestId("session-board-card-meta-links")).toHaveTextContent("+2 PRs");
  });

  it("Should name a fork's source as provenance, not as its parent", () => {
    const fork = card("fork", {
      parent_title: "Coordinator",
      lineage: { ...card("fork").lineage!, parent_session_id: "parent", kind: "fork" },
    });
    renderBoard(board({ working: { sessions: [fork], count: 1 } }));
    const origin = screen.getByTestId("session-board-card-parent-fork");
    expect(origin).toHaveTextContent("Coordinator");
    expect(origin).toHaveAttribute("data-lineage", "fork");
    const named = screen.getByRole("button", { name: /Session fork,.*Forked from Coordinator,/ });
    expect(named.getAttribute("aria-label")).not.toContain("Child of");
  });

  it("Should name one child without an attention signal and omit absent family facts", () => {
    renderBoard(
      board({
        working: {
          sessions: [
            card("one", {
              children: { total: 1, needs_you: 0, working: 1, waiting: 0, in_review: 0, done: 0 },
            }),
            card("none", { parent_title: "  ", children: null }),
          ],
        },
      })
    );
    const one = screen.getByRole("button", { name: /Session one,.*1 child session,/ });
    expect(one).not.toHaveAccessibleName(/A child needs you/);
    expect(screen.getByTestId("session-board-card-none")).not.toHaveAccessibleName(
      /Child of|child session|child needs you/
    );
  });

  it("Should open the clicked session and offer the next page with its progress", async () => {
    const user = userEvent.setup();
    const loadMore = vi.fn();
    const done = card("done-1", { board_column: "done", badge: "idle" });
    const onOpen = renderBoard(
      board({ done: { sessions: [done], count: 60, hasMore: true, loadMore } })
    );
    await user.click(screen.getByTestId("session-board-card-done-1"));
    expect(onOpen).toHaveBeenCalledWith(done);
    const more = screen.getByTestId("sessions-board-load-more-done");
    expect(more).toHaveTextContent("Load more1 of 60");
    await user.click(more);
    expect(loadMore).toHaveBeenCalledOnce();
  });

  it("Should replace a column with its error only when nothing has loaded", async () => {
    const user = userEvent.setup();
    const retry = vi.fn();
    renderBoard(board({ in_review: { failure: "initial", retry } }));
    const error = screen.getByTestId("sessions-board-column-error-in_review");
    expect(error).toHaveTextContent("Couldn't load the “In review” column.");
    await user.click(within(error).getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledOnce();
  });

  it("Should keep loaded cards when the next page fails and retry it in place", async () => {
    const user = userEvent.setup();
    const retry = vi.fn();
    const loaded = [card("d1", { board_column: "done" }), card("d2", { board_column: "done" })];
    renderBoard(
      board({ done: { sessions: loaded, count: 300, hasMore: true, failure: "more", retry } })
    );
    expect(screen.queryByTestId("sessions-board-column-error-done")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-board-card-d1")).toBeInTheDocument();
    expect(screen.getByTestId("session-board-card-d2")).toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-load-more-done")).not.toBeInTheDocument();
    const failure = screen.getByTestId("sessions-board-read-error-done");
    expect(failure).toHaveRole("alert");
    expect(failure).toHaveTextContent("Couldn't load more sessions.");
    await user.click(within(failure).getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledOnce();
  });

  it("Should keep loaded cards when a background re-read fails", () => {
    renderBoard(
      board({
        working: {
          sessions: [card("w1")],
          count: 1,
          failure: "refresh",
          retrying: true,
        },
      })
    );
    expect(screen.getByTestId("session-board-card-w1")).toBeInTheDocument();
    const failure = screen.getByTestId("sessions-board-read-error-working");
    expect(failure).toHaveTextContent("Couldn't refresh. Showing the last loaded sessions.");
    expect(within(failure).getByRole("button", { name: "Retry" })).toBeDisabled();
  });

  it("Should mount only an initial window of a large board column", () => {
    const sessions = Array.from({ length: 80 }, (_, i) =>
      card("working-" + i, { board_column: "working" })
    );
    renderBoard(board({ working: { sessions, count: sessions.length } }));
    expect(screen.getByTestId("session-board-card-working-0")).toBeInTheDocument();
    expect(screen.queryByTestId("session-board-card-working-79")).not.toBeInTheDocument();
  });

  it("Should fold any column into a rail that names it and counts its sessions", async () => {
    const user = userEvent.setup();
    renderBoard(
      board({
        waiting: {
          sessions: [card("wt", { board_column: "waiting", badge: "waiting" })],
          count: 1,
        },
        done: { sessions: [card("d", { board_column: "done" })], count: 1 },
      })
    );
    for (const label of Object.values(LABELS)) {
      expect(screen.getByRole("button", { name: `Collapse ${label}` })).toHaveAttribute(
        "aria-expanded",
        "true"
      );
    }
    await user.click(screen.getByRole("button", { name: "Collapse Waiting" }));
    const rail = screen.getByRole("button", { name: "Expand Waiting" });
    expect(rail).toHaveAttribute("aria-expanded", "false");
    expect(rail).toHaveTextContent("Waiting1");
    expect(screen.getByTestId("sessions-board-column-waiting")).toHaveAttribute(
      "data-collapsed",
      "true"
    );
    expect(screen.queryByTestId("session-board-card-wt")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-board-card-d")).toBeVisible();
    // Done keeps its own state: one fold never folds a neighbour.
    expect(screen.getByTestId("sessions-board-column-done")).not.toHaveAttribute("data-collapsed");

    rail.focus();
    await user.keyboard("{Enter}");
    expect(screen.getByRole("button", { name: "Collapse Waiting" })).toHaveFocus();
    expect(screen.getByTestId("session-board-card-wt")).toBeVisible();
    expect(screen.getByTestId("sessions-board-column-waiting")).not.toHaveAttribute(
      "data-collapsed"
    );
  });

  it("Should show the Waiting column's empty state", () => {
    renderBoard(board());
    expect(screen.getByTestId("sessions-board-column-empty-waiting")).toHaveTextContent(
      "Nothing waiting on a wake"
    );
  });

  it("UT-071: Should hide the Archive bar with no archived sessions", () => {
    renderBoard(board());
    expect(screen.queryByTestId("sessions-board-archive")).not.toBeInTheDocument();
  });

  it("Should keep the Archive bar while its first read is pending", () => {
    renderBoard(board({}, { count: undefined, loading: true }));
    const status = screen.getByTestId("sessions-board-archive-status");
    expect(status).toHaveTextContent("Archive");
    // The count's place is a text bar under one busy region, not a spinner.
    const loading = within(status).getByRole("status");
    expect(loading).toHaveTextContent("Loading archived sessions");
    expect(loading).toHaveAttribute("aria-busy", "true");
    expect(loading.querySelector('[data-slot="skeleton-text"]')).not.toBeNull();
  });

  it("Should keep the Archive bar with a retry when its first read fails", async () => {
    const user = userEvent.setup();
    const retry = vi.fn();
    renderBoard(board({}, { count: undefined, failure: "initial", retry }));
    const status = screen.getByTestId("sessions-board-archive-status");
    expect(status).toHaveRole("alert");
    expect(status).toHaveTextContent("Couldn't load archived sessions.");
    await user.click(within(status).getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledOnce();
  });

  it("Should keep archived cards when the next archive page fails", async () => {
    const user = userEvent.setup();
    const archived = card("a1", { archived_at: "2026-10-21T10:00:00Z", board_column: "done" });
    renderBoard(board({}, { sessions: [archived], count: 40, hasMore: true, failure: "more" }));
    await user.click(screen.getByTestId("sessions-board-archive-toggle"));
    const body = screen.getByTestId("sessions-board-archive-body");
    expect(within(body).getByTestId("session-board-card-a1")).toBeInTheDocument();
    expect(within(body).getByTestId("sessions-board-read-error-archive")).toHaveTextContent(
      "Couldn't load more sessions."
    );
    expect(screen.queryByTestId("sessions-board-load-more-archive")).not.toBeInTheDocument();
  });

  it("Should list archived cards once the Archive bar is expanded", async () => {
    const user = userEvent.setup();
    const archived = [1, 2, 3].map(index =>
      card(`a${index}`, { archived_at: "2026-10-21T10:00:00Z", board_column: "done" })
    );
    renderBoard(board({}, { sessions: archived, count: 3 }));
    const toggle = screen.getByTestId("sessions-board-archive-toggle");
    expect(toggle).toHaveTextContent("Archive3");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    await user.click(toggle);
    const body = screen.getByTestId("sessions-board-archive-body");
    expect(within(body).getAllByRole("button")).toHaveLength(3);
  });

  it("Should hide the Later bar until a read finds parked sessions", () => {
    renderBoard(board({}, {}, { count: undefined, failure: "initial" }));
    expect(screen.getByTestId("sessions-board-later-status")).toHaveTextContent(
      "Couldn't load sessions in Later."
    );
    cleanup();
    renderBoard(board());
    expect(screen.queryByTestId("sessions-board-later")).not.toBeInTheDocument();
  });

  it("Should list parked cards with their reason and waiting messages in the Later bar", async () => {
    const user = userEvent.setup();
    const parked = card("l1", {
      board_column: "done",
      state: "stopped",
      later: {
        parked_at: "2026-10-30T09:00:00Z",
        reason: "Waiting on the vendor",
        return_at: "2026-11-04T09:00:00Z",
        pending_messages: 1,
      },
    });
    renderBoard(board({}, {}, { sessions: [parked], count: 1 }));
    const toggle = screen.getByTestId("sessions-board-later-toggle");
    expect(toggle).toHaveTextContent("Later1");
    expect(screen.queryByTestId("sessions-board-archive")).not.toBeInTheDocument();
    await user.click(toggle);
    const body = screen.getByTestId("sessions-board-later-body");
    const parkedCard = within(body).getByTestId("session-board-card-l1");
    expect(toggle).toHaveAttribute("aria-controls", body.id);
    await user.tab();
    expect(parkedCard).toHaveFocus();
    expect(parkedCard).not.toHaveAttribute("data-archived");
    expect(parkedCard).toHaveAccessibleName(
      /In Later, Waiting on the vendor, Back .*, Parked .*, 1 message waiting/
    );
    expect(within(body).getByTestId("session-later-pending-l1")).toHaveAttribute(
      "title",
      "1 message waiting"
    );
  });
});

describe("SessionsBoard always-on agents (IT-006)", () => {
  afterEach(() => mockInstances.mockResolvedValue([]));

  function alwaysOnCard(
    id: string,
    overrides: Partial<SessionPayload> = {},
    summaryOverrides: Partial<NonNullable<SessionPayload["instance_summary"]>> = {}
  ): SessionPayload {
    return card(id, {
      name: "Release Captain",
      agent_name: "release-captain",
      instance_id: `ainst-${id}`,
      board_column: "needs_you",
      lineage: undefined,
      instance_summary: {
        active_schedules_count: 2,
        checks_enabled: true,
        daily_budget_exceeded: false,
        instance_id: `ainst-${id}`,
        last_check_at: "2026-12-18T00:00:00Z",
        last_check_status: "ok",
        next_wake_at: "2026-12-18T08:00:00Z",
        pause_reason: "",
        pending_proposals_count: 2,
        pending_skill_reviews_count: 0,
        state: "active",
        unread_failures_count: 0,
        ...summaryOverrides,
      },
      ...overrides,
    });
  }

  it("Should render zero legacy always-on-row strip DOM nodes", async () => {
    renderBoard(board());

    await screen.findByTestId("sessions-board");
    expect(screen.queryByTestId("always-on-row")).toBeNull();
  });

  it("Should render always-on cards inline in Status columns with 24px AgentMark, status pill, watch count, and sibling labels without nested buttons", async () => {
    const onOpen = vi.fn();
    const needsCard = alwaysOnCard("ao-needs", {
      board_column: "needs_you",
      workspace_id: "",
      session_labels: [
        {
          id: "lbl-1",
          group_id: "grp-1",
          name: "Urgent",
          name_key: "urgent",
          color: "",
          position: 0,
          archived: false,
        },
      ],
    });
    const budgetCard = alwaysOnCard(
      "ao-budget",
      { board_column: "waiting", name: "Triage Lead", agent_name: "triage-lead" },
      {
        state: "paused",
        daily_budget_exceeded: true,
        pause_reason: "daily_budget",
        pending_proposals_count: 0,
        active_schedules_count: 1,
      }
    );
    const checkingCard = alwaysOnCard(
      "ao-check",
      { board_column: "working", badge: "running", name: "Docs Keeper", agent_name: "docs-keeper" },
      { pending_proposals_count: 0, last_check_status: "running", active_schedules_count: 3 }
    );

    renderBoard(
      {
        ...board({
          needs_you: { sessions: [needsCard] },
          working: { sessions: [checkingCard] },
          waiting: { sessions: [budgetCard] },
        }),
        workspaceNameOf: session => (session.workspace_id ? "compozy" : "User"),
      },
      onOpen
    );

    expect(screen.queryByTestId("always-on-row")).toBeNull();

    const needsBtn = await screen.findByTestId("session-board-card-ao-needs");
    expect(needsBtn).toHaveAttribute("title", "Release Captain");
    expect(needsBtn.querySelector("button")).toBeNull();
    expect(screen.getByTestId("session-board-card-status-ao-needs")).toHaveTextContent("Needs you");
    expect(screen.getByTestId("session-board-card-summary-ao-needs")).toHaveTextContent(
      "2 need you"
    );
    expect(screen.getByTestId("session-board-card-watches-ao-needs")).toHaveTextContent(
      "2 watches"
    );
    expect(screen.getByTestId("session-board-card-attention-ao-needs")).toHaveTextContent(
      "2 need you"
    );
    expect(screen.getByTestId("session-board-card-meta-ao-needs")).toHaveTextContent("User");
    expect(screen.getByTestId("session-board-card-labels-ao-needs")).toHaveTextContent("Urgent");
    expect(screen.getByTestId("session-agent-mark-ao-needs")).toBeInTheDocument();

    expect(screen.getByTestId("session-board-card-status-ao-budget")).toHaveTextContent(
      "Budget paused"
    );
    expect(screen.getByTestId("session-board-card-watches-ao-budget")).toHaveTextContent("1 watch");
    expect(screen.getByTestId("session-board-card-status-ao-check")).toHaveTextContent("Checking");

    fireEvent.click(needsBtn);
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: "ao-needs" }));
  });
});

describe("SessionsBoard agents needing you", () => {
  it("Should say so in the lane header from the served facet", () => {
    const group = projectSessionGroup(
      "ws-alpha",
      { all: 1, working: 1, needs_you: 0, instances_needing_attention: 2 },
      {
        workspaces: [{ id: "ws-alpha", name: "Alpha" }],
        lens: { profile: "default" },
      },
      "en"
    );
    renderBoard({
      ...board(),
      columns: [],
      lanes: [
        {
          group,
          filters: { workspace_id: "ws-alpha", sort: "created" as const },
          collapsed: false,
          onToggle: vi.fn(),
        },
      ],
    });

    expect(
      screen.getByTestId("sessions-board-lane-project:ws-alpha-agents-waiting")
    ).toHaveTextContent("2 agents need you");
  });
});

describe("SessionsBoard card actions", () => {
  it("Should open the session list's verbs from a card's context menu", async () => {
    const user = userEvent.setup();
    const actions = lifecycleActions();
    const working = card("ctx");
    const onOpen = renderBoard(
      board({ working: { sessions: [working], count: 1 } }),
      vi.fn(),
      actions
    );

    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId("session-board-card-ctx"),
    });
    const menu = await screen.findByRole("menu");
    expect(within(menu).getByRole("menuitem", { name: "Rename session" })).toBeInTheDocument();
    await user.click(within(menu).getByRole("menuitem", { name: "Delete session" }));
    expect(actions.onDelete).toHaveBeenCalledExactlyOnceWith(working);
    expect(onOpen).not.toHaveBeenCalled();
  });

  it.each([null, "column:all:ll-decide"])(
    "Should archive the session from the card menu without opening it (section %s)",
    async section => {
      const user = userEvent.setup();
      const actions = lifecycleActions();
      const working = card("dots");
      const displayed = section ? withSessionOccurrence(working, section) : working;
      const onOpen = renderBoard(
        board({ working: { sessions: [displayed], count: 1 } }),
        vi.fn(),
        actions
      );

      const trigger = screen.getByRole("button", { name: "More actions for Session dots" });
      await user.click(trigger);
      await user.click(await screen.findByTestId("session-row-archive-dots"));
      expect(actions.onArchive).toHaveBeenCalledExactlyOnceWith(working);
      expect(onOpen).not.toHaveBeenCalled();
    }
  );

  // Invariant: a card lists no parent, so its menu reads an archived subagent session's parent.
  // Under an archived parent it offers no Unarchive (the daemon refuses it); under an active or
  // deleted parent it does. A parent it cannot read stays unknown, so Unarchive stays out.
  // Owner: the session row menu, through the board card host.
  it.each([
    { parent: "archived", offered: false, reads: 1 },
    { parent: "active", offered: true, reads: 1 },
    { parent: "deleted", offered: true, reads: 1 },
    { parent: "unreadable", offered: false, reads: 2 },
  ])(
    "Should offer Unarchive on an archived subagent card only under an active parent: $parent",
    async ({ parent, offered, reads }) => {
      const user = userEvent.setup();
      const fetchParent = vi.spyOn(sessionApi, "fetchSession").mockImplementation(async () => {
        if (parent === "deleted") throw new SessionApiError("Session not found", 404);
        if (parent === "unreadable") throw new Error("Daemon unavailable");
        return card("parent-a", {
          archived_at: parent === "archived" ? "2026-10-21T09:00:00Z" : null,
        });
      });
      onTestFinished(() => fetchParent.mockRestore());
      const subagent = card("sub", {
        archived_at: "2026-10-21T10:00:00Z",
        board_column: "done",
        lineage: {
          kind: "spawn",
          spawn_role: "subagent",
          parent_session_id: "parent-a",
          root_session_id: "parent-a",
          spawn_depth: 1,
          auto_stop_on_parent: false,
          notify_creator: false,
          spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
          permission_policy: { tools: [], skills: [], mcp_servers: [], workspace_paths: [] },
        },
      });
      renderBoard(board({}, { sessions: [subagent], count: 1 }), vi.fn(), lifecycleActions());
      await user.click(screen.getByTestId("sessions-board-archive-toggle"));
      await user.click(screen.getByRole("button", { name: "More actions for Session sub" }));

      expect(await screen.findByTestId("session-row-delete-sub")).toBeInTheDocument();
      // A failed read retries once before it settles.
      await waitFor(() => expect(fetchParent.mock.calls.length).toBeGreaterThanOrEqual(reads), {
        timeout: 3_000,
      });
      if (offered) expect(await screen.findByTestId("session-row-unarchive-sub")).toBeVisible();
      else {
        await act(async () => {});
        expect(screen.queryByTestId("session-row-unarchive-sub")).not.toBeInTheDocument();
      }
      expect(fetchParent.mock.calls[0]?.[1]).toBe("parent-a");
    }
  );

  // Invariant: a card on its way out leaves its column at once and comes back when its request
  // gives it up. A card that a newer read already shows in its new place stays.
  it("Should take a leaving card off its column and keep the one that already moved", async () => {
    const user = userEvent.setup();
    const moved = card("moved", { archived_at: "2026-10-21T09:00:00Z", board_column: "done" });
    renderBoard(
      board(
        { working: { sessions: [card("leaves"), card("stays")], count: 2 } },
        { sessions: [moved], count: 1 }
      ),
      vi.fn(),
      lifecycleActions()
    );
    await user.click(screen.getByTestId("sessions-board-archive-toggle"));

    let release = () => {};
    act(() => {
      release = startSessionDeparture("archive", [card("leaves"), moved]);
    });
    expect(screen.queryByTestId("session-board-card-leaves")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-board-card-stays")).toBeInTheDocument();
    expect(screen.getByTestId("session-board-card-moved")).toBeInTheDocument();

    act(() => release());
    expect(screen.getByTestId("session-board-card-leaves")).toBeInTheDocument();
  });

  it("Should reach the card's `…` from the keyboard right after its card", async () => {
    const user = userEvent.setup();
    renderBoard(
      board({ working: { sessions: [card("keys")], count: 1 } }),
      vi.fn(),
      lifecycleActions()
    );
    screen.getByTestId("session-board-card-keys").focus();
    await user.tab();
    expect(screen.getByRole("button", { name: "More actions for Session keys" })).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("menuitem", { name: "Rename session" })).toBeInTheDocument();
  });

  it("Should carry no menus when the host offers no verbs", () => {
    renderBoard(board({ working: { sessions: [card("plain")], count: 1 } }));
    expect(screen.queryByRole("button", { name: /More actions for/ })).not.toBeInTheDocument();
  });
});

describe("SessionsBoard swimlanes", () => {
  const names = new Map([
    ["ws-alpha", "Alpha"],
    ["ws-beta", "Beta"],
  ]);
  const lane = (workspaceId: string, total: number) => ({
    group: {
      key: `project:${workspaceId}`,
      kind: "project" as const,
      badge: workspaceBadgeIdentity(workspaceId, names),
      total,
      working: total,
      needsYou: 0,
      instancesNeedingAttention: 0,
      scope: { kind: "project" as const, workspaceId },
      lens: { profile: "default" },
      pair: null,
    },
    filters: { workspace_id: workspaceId, sort: "created" as const },
    collapsed: false,
    onToggle: vi.fn(),
  });

  // #1132: a folded lane keeps its name and count, and neither it nor an empty one reads columns.
  it("Should fold a lane to its header and read no columns for folded or empty lanes", async () => {
    const user = userEvent.setup();
    vi.mocked(fetchSessionCatalogPage).mockClear();
    const folded = { ...lane("ws-alpha", 4), collapsed: true };
    renderBoard({ ...board(), columns: [], lanes: [folded, lane("ws-beta", 0)] });

    const header = screen.getByTestId("sessions-board-lane-project:ws-alpha-header");
    expect(header).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByTestId("sessions-board-lane-project:ws-alpha-count")).toHaveTextContent("4");
    expect(screen.getByTestId("sessions-board-lane-project:ws-beta-empty")).toHaveTextContent(
      "No sessions in Beta yet."
    );
    expect(screen.queryByRole("region", { name: /Working/ })).toBeNull();
    expect(fetchSessionCatalogPage).not.toHaveBeenCalled();

    await user.click(header);
    expect(folded.onToggle).toHaveBeenCalledOnce();
  });

  // #1132: the header's name replaces its content, so it must carry the folded lane's signal.
  it("Should name a folded project lane's signal in its header", () => {
    const folded = { ...lane("ws-alpha", 2), collapsed: true };
    folded.group = { ...folded.group, needsYou: 1 };
    renderBoard({ ...board(), columns: [], lanes: [folded] });

    expect(screen.getByRole("button", { name: "Alpha project, 1 needs you" })).toHaveAttribute(
      "aria-expanded",
      "false"
    );
  });

  // #1132: a failed project order read leaves the lanes on screen and offers its retry.
  it("Should keep the lanes and offer a retry when the project order fails", async () => {
    const user = userEvent.setup();
    const retry = vi.fn();
    renderBoard({
      ...board(),
      columns: [],
      lanes: [{ ...lane("ws-alpha", 1), collapsed: true }],
      layoutError: { retry },
    });

    expect(screen.getByTestId("sessions-board-lane-project:ws-alpha")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(retry).toHaveBeenCalledOnce();
  });

  it.each([
    { state: "no lanes", lanes: {}, testId: "sessions-board-lanes-empty" },
    {
      state: "loading lanes",
      lanes: { lanesLoading: true },
      testId: "sessions-board-lanes-skeleton",
    },
    {
      state: "failed lanes",
      lanes: { lanesError: { retry: vi.fn() } },
      testId: "sessions-board-lanes-error",
    },
  ])("Should offer the project order retry with $state", ({ lanes, testId }) => {
    renderBoard({ ...board(), columns: [], lanes: [], layoutError: { retry: vi.fn() }, ...lanes });

    expect(screen.getByTestId(testId)).toBeInTheDocument();
    expect(screen.getByText("Couldn’t load folders.")).toBeInTheDocument();
  });

  it("Should render one lane per group, each reading the five columns in its own scope", async () => {
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => ({
      sessions:
        query?.workspace_id === "ws-alpha" && query.board_column?.includes("working")
          ? [card("alpha-1", { workspace_id: "ws-alpha" })]
          : [],
      page: { has_more: false, limit: 50 },
    }));
    vi.mocked(fetchSessionFacets).mockResolvedValue({
      facets: {
        terminal_approvals: 0,
        instances_needing_attention: 0,
        all: 1,
        needs_you: 0,
        working: 1,
        finished: 0,
        idle: 0,
        board: { needs_you: 0, working: 1, waiting: 0, in_review: 0, done: 0 },
      },
      by_workspace: [],
      by_profile: [],
      later: 0,
    });
    renderBoard({
      ...board(),
      columns: [],
      lanes: [lane("ws-alpha", 1), lane("ws-beta", 2)],
      workspaceNameOf: session => names.get(session.workspace_id ?? "") ?? null,
    });

    const alpha = screen.getByRole("region", { name: "Alpha" });
    expect(screen.queryByTestId("sessions-board-lane-project:ws-alpha-agents-waiting")).toBeNull();
    expect(screen.getByRole("region", { name: "Beta" })).toBeInTheDocument();
    expect(await within(alpha).findByTestId("session-board-card-alpha-1")).toBeInTheDocument();
    // The lane header names the project; its cards do not repeat it.
    expect(within(alpha).getByTestId("session-board-card-alpha-1")).not.toHaveTextContent("Alpha");
    expect(
      within(alpha).getByRole("region", { name: "Alpha, Working, 1 session" })
    ).toBeInTheDocument();
    const reads = vi.mocked(fetchSessionCatalogPage).mock.calls.map(([query]) => query);
    expect(reads.filter(query => query?.workspace_id === "ws-beta")).toHaveLength(5);
    expect(reads.every(query => query?.sort === "created")).toBe(true);

    // One fold per column: folding Working in Alpha folds it in Beta too, so lanes stay aligned.
    await userEvent.click(within(alpha).getByRole("button", { name: "Collapse Working" }));
    const beta = screen.getByRole("region", { name: "Beta" });
    expect(within(beta).getByRole("button", { name: "Expand Working" })).toBeInTheDocument();
    expect(within(alpha).getByRole("button", { name: "Expand Working" })).toHaveFocus();
  });

  // Invariant: a catalog read renders the cards whose session changed and leaves the others asleep,
  // while a card still opens through the board's latest handler.
  it("Should render only the card a refetch changes, and none when the data is equal", async () => {
    const stored = ["a", "b", "c"].map(id => card(id, { workspace_id: "ws-alpha" }));
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async query => ({
      sessions: query?.board_column?.includes("working") ? structuredClone(stored) : [],
      page: { has_more: false, limit: 50 },
    }));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const firstOpen = vi.fn();
    const latestOpen = vi.fn();
    // New handlers, provenance and writable sets on each render, as the board's owners build them.
    const ui = (onOpen: (sessionId: string) => void) => (
      <QueryClientProvider client={client}>
        <SessionsBoard
          actions={lifecycleActions()}
          board={{
            ...board(),
            columns: [],
            computerBySessionId: new Map(),
            lanes: [lane("ws-alpha", 3)],
            writableComputers: new Set(["local"]),
          }}
          onOpen={session => onOpen(session.id)}
        />
      </QueryClientProvider>
    );
    const { rerender } = render(ui(firstOpen));
    await screen.findByTestId("session-board-card-a");
    await waitFor(() => expect(client.isFetching({ queryKey: sessionKeys.lists() })).toBe(0));

    const readAgain = async () => {
      vi.mocked(useSessionRowRuntimeLabel).mockClear();
      const reads = vi.mocked(fetchSessionCatalogPage).mock.calls.length;
      await act(() => client.refetchQueries({ queryKey: sessionKeys.lists() }));
      expect(vi.mocked(fetchSessionCatalogPage).mock.calls.length).toBeGreaterThan(reads);
      rerender(ui(latestOpen));
      const rendered = vi.mocked(useSessionRowRuntimeLabel).mock.calls.map(([row]) => row.id);
      return [...new Set(rendered)];
    };
    expect(await readAgain()).toEqual([]);

    stored[1] = { ...stored[1]!, name: "Renamed b" };
    expect(await readAgain()).toEqual(["b"]);
    expect(screen.getByTestId("session-board-card-b")).toHaveTextContent("Renamed b");

    fireEvent.click(screen.getByTestId("session-board-card-a"));
    expect(latestOpen).toHaveBeenCalledExactlyOnceWith("a");
    expect(firstOpen).not.toHaveBeenCalled();
  });

  // #1029: a project lane header is a project surface: right-click and Shift+F10 open the
  // project's own actions, the same flow every other project surface uses.
  it.each(["{Shift>}{F10}{/Shift}", "{ContextMenu}"])(
    "Should open a project lane's actions by mouse and %s",
    async key => {
      const user = userEvent.setup();
      vi.mocked(fetchSessionCatalogPage).mockResolvedValue({
        sessions: [],
        page: { has_more: false, limit: 50 },
      });
      const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      client.setQueryData(workspacesListOptions().queryKey, [
        {
          id: "ws-alpha",
          name: "Alpha",
          root_dir: "/projects/alpha",
          add_dirs: [],
          created_at: "2026-10-29T00:00:00Z",
          updated_at: "2026-10-29T00:00:00Z",
        },
      ]);
      render(
        <SessionsBoard
          board={{ ...board(), columns: [], lanes: [lane("ws-alpha", 0)] }}
          onOpen={vi.fn()}
        />,
        {
          wrapper: ({ children }: { children: ReactNode }) => (
            <QueryClientProvider client={client}>
              <AgentIdentityProvider>{children}</AgentIdentityProvider>
            </QueryClientProvider>
          ),
        }
      );

      const header = screen.getByTestId("sessions-board-lane-project:ws-alpha-header");
      fireEvent.contextMenu(header);
      expect(await screen.findByRole("menuitem", { name: "Archive project" })).toBeVisible();
      await user.keyboard("{Escape}");
      await waitFor(() =>
        expect(screen.queryByRole("menuitem", { name: "Archive project" })).toBeNull()
      );
      header.focus();
      await user.keyboard(key);
      await user.click(await screen.findByRole("menuitem", { name: "Remove project" }));
      expect(await screen.findByRole("dialog", { name: "Remove Alpha?" })).toBeVisible();
    }
  );
});

describe("SessionsBoard loading", () => {
  const PLACEHOLDER_CARD = '[data-slot="session-board-card-skeleton"]';

  function groupedBoard(overrides: Partial<SessionsBoardView> = {}): SessionsBoardView {
    return {
      ...board(),
      columns: [],
      lanes: [],
      groupBy: "project",
      groupByOptions: ["none", "project"],
      ...overrides,
    };
  }

  it("Should hold a grouped board's place with lane and card placeholders until its lanes land", () => {
    const wrapper = boardWrapper();
    const { rerender } = render(
      <SessionsBoard board={groupedBoard({ lanesLoading: true })} onOpen={vi.fn()} />,
      { wrapper }
    );

    const region = screen.getByRole("status");
    expect(screen.getAllByRole("status")).toHaveLength(1);
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(region).toHaveTextContent("Loading sessions");
    expect(region.querySelectorAll('[data-slot="sessions-board-lane-skeleton"]')).toHaveLength(2);
    expect(region.querySelectorAll('[data-slot="sessions-board-column-skeleton"]')).toHaveLength(
      10
    );
    expect(region.querySelectorAll(PLACEHOLDER_CARD).length).toBeGreaterThan(10);
    // A pending read is not an answer: no sentence, and no claim that there is nothing.
    expect(screen.queryByText("Loading sessions…")).not.toBeInTheDocument();
    expect(screen.queryByTestId("sessions-board-lanes-empty")).not.toBeInTheDocument();

    rerender(<SessionsBoard board={groupedBoard()} onOpen={vi.fn()} />);

    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(screen.getByTestId("sessions-board-lanes-empty")).toHaveTextContent("No sessions yet.");
  });

  it("Should show cards where a column is loading and keep every column that has answered", () => {
    const wrapper = boardWrapper();
    const working = { sessions: [card("w1")], count: 1 };
    const { rerender } = render(
      <SessionsBoard
        board={board({ needs_you: { loading: true, count: undefined }, working })}
        onOpen={vi.fn()}
      />,
      { wrapper }
    );

    const needsYou = screen.getByTestId("sessions-board-column-needs_you");
    const region = within(needsYou).getByRole("status");
    expect(region).toHaveTextContent("Loading sessions");
    expect(region.querySelectorAll(PLACEHOLDER_CARD).length).toBeGreaterThan(0);
    expect(within(needsYou).queryByTestId("sessions-board-column-empty-needs_you")).toBeNull();
    expect(within(needsYou).queryByTestId("sessions-board-column-count-needs_you")).toBeNull();
    // The columns that already answered keep their cards, with no placeholder beside them.
    const loaded = screen.getByTestId("sessions-board-column-working");
    expect(within(loaded).getByTestId("session-board-card-w1")).toBeInTheDocument();
    expect(within(loaded).queryByRole("status")).not.toBeInTheDocument();

    rerender(
      <SessionsBoard
        board={board({ needs_you: { sessions: [], count: 0 }, working })}
        onOpen={vi.fn()}
      />
    );

    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(screen.getByTestId("sessions-board-column-empty-needs_you")).toHaveTextContent(
      "Nothing needs you"
    );
  });

  it("Should render the whole board's skeleton as one busy region without a query client", () => {
    const { rerender } = render(<SessionsBoardSkeleton />);

    const region = screen.getByRole("status");
    expect(region).toHaveAttribute("aria-busy", "true");
    expect(region).toHaveTextContent("Loading sessions");
    // The five columns keep their real names, so only the cards are placeholders; the Archive
    // bar holds its place under them.
    for (const name of [...Object.values(LABELS), "Archive"]) {
      expect(region).toHaveTextContent(name);
    }
    expect(region.querySelectorAll('[data-slot="sessions-board-column-skeleton"]')).toHaveLength(5);
    expect(region.querySelectorAll(PLACEHOLDER_CARD).length).toBeGreaterThan(5);
    expect(region.querySelector("button, a, input, [tabindex]")).toBeNull();

    rerender(<SessionsBoardSkeleton layout="lanes" />);

    expect(screen.getAllByRole("status")).toHaveLength(1);
    expect(
      screen.getByRole("status").querySelectorAll('[data-slot="sessions-board-lane-skeleton"]')
    ).toHaveLength(2);
  });
});

describe("SessionsBoard selection", () => {
  function bulkActions(): SessionLifecycleActionHandlers {
    return {
      ...lifecycleActions(),
      onStopMany: vi.fn(),
      onArchiveMany: vi.fn(),
      onUnarchiveMany: vi.fn(),
      onDeleteMany: vi.fn(),
    };
  }

  function renderSelectable(view: SessionsBoardView, actions = bulkActions()) {
    const onOpen = vi.fn();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const ui = (next: SessionsBoardView) => (
      <QueryClientProvider client={client}>
        <SessionsBoardSelection
          selectionKey={next.selectionKey}
          paused={next.lanesLoading}
          sessionActions={actions}
          topbar={{ actions: <button type="button">New session</button> }}
        >
          <SessionsBoard actions={actions} board={next} onOpen={onOpen} />
        </SessionsBoardSelection>
      </QueryClientProvider>
    );
    const result = renderWithTopbar(ui(view));
    return { onOpen, actions, rerender: (next: SessionsBoardView) => result.rerender(ui(next)) };
  }

  const cardOf = (id: string) => screen.getByTestId(`session-board-card-${id}`);
  const selectedCount = () => screen.getByTestId("sessions-board-selection-count");

  it("Should toggle with Cmd/Ctrl, toggle every click while open, and clear on Esc", async () => {
    const user = userEvent.setup();
    const { onOpen } = renderSelectable(
      board({ working: { sessions: [card("a"), card("b")], count: 2 } })
    );

    await user.keyboard("{Meta>}");
    await user.click(cardOf("a"));
    await user.keyboard("{/Meta}");
    // The selection bar takes the head's actions, so the board itself never moves.
    expect(screen.queryByRole("button", { name: "New session" })).not.toBeInTheDocument();
    expect(selectedCount()).toHaveTextContent("1 selected");
    expect(screen.getByTestId("sessions-board-selection-status")).toHaveTextContent(
      "1 session selected"
    );
    expect(cardOf("a")).toHaveAttribute("aria-pressed", "true");
    expect(cardOf("b")).toHaveAttribute("aria-pressed", "false");

    await user.click(cardOf("b"));
    expect(selectedCount()).toHaveTextContent("2 selected");
    await user.click(cardOf("a"));
    expect(selectedCount()).toHaveTextContent("1 selected");
    expect(onOpen).not.toHaveBeenCalled();

    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("sessions-board-selection-bar")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "New session" })).toBeInTheDocument();
    expect(cardOf("b")).not.toHaveAttribute("aria-pressed");
    await user.click(cardOf("b"));
    expect(onOpen).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: "b" }));
  });

  it("Should range with Shift inside the clicked card's column", async () => {
    const user = userEvent.setup();
    renderSelectable(
      board({
        working: { sessions: [card("w1"), card("w2"), card("w3")], count: 3 },
        done: { sessions: [card("d1", { board_column: "done" })], count: 1 },
      })
    );

    await user.click(screen.getByTestId("session-board-card-select-w1"));
    await user.keyboard("{Shift>}");
    await user.click(cardOf("w3"));
    expect(selectedCount()).toHaveTextContent("3 selected");
    // An anchor in another column starts a new range at the clicked card.
    await user.click(cardOf("d1"));
    await user.keyboard("{/Shift}");
    expect(selectedCount()).toHaveTextContent("4 selected");
    expect(cardOf("d1")).toHaveAttribute("aria-pressed", "true");
  });

  it("Should select and clear a column, then a lane, through their header checkboxes", async () => {
    const user = userEvent.setup();
    renderSelectable(
      board({
        working: { sessions: [card("w1"), card("w2")], count: 2 },
        done: { sessions: [card("d1", { board_column: "done" })], count: 1 },
      })
    );

    const working = screen.getByTestId("sessions-board-column-select-working");
    expect(working).toHaveAccessibleName("Select all in Working");
    await user.click(working);
    expect(selectedCount()).toHaveTextContent("2 selected");
    await user.click(cardOf("d1"));
    expect(screen.getByTestId("sessions-board-column-select-working")).toHaveAccessibleName(
      "Deselect all in Working"
    );
    await user.click(screen.getByTestId("sessions-board-column-select-working"));
    // Clearing a column removes only its cards.
    expect(selectedCount()).toHaveTextContent("1 selected");
    expect(cardOf("d1")).toHaveAttribute("aria-pressed", "true");

    await user.keyboard("{Control>}a{/Control}");
    expect(selectedCount()).toHaveTextContent("3 selected");
  });

  it("Should act on the whole selection from a selected card and retarget from outside it", async () => {
    const user = userEvent.setup();
    const live = card("live", { state: "active" });
    const idle = card("idle", { state: "stopped", badge: "idle", board_column: "done" });
    const other = card("other");
    const { actions } = renderSelectable(
      board({
        working: { sessions: [live, other], count: 2 },
        done: { sessions: [idle], count: 1 },
      })
    );
    await user.click(screen.getByTestId("session-board-card-select-live"));
    await user.click(cardOf("idle"));

    await user.pointer({ keys: "[MouseRight]", target: cardOf("idle") });
    const menu = await screen.findByRole("menu");
    expect(within(menu).getByTestId("sessions-board-selection-menu-count")).toHaveTextContent(
      "2 sessions"
    );
    expect(within(menu).getByTestId("sessions-board-selection-menu-stop")).toHaveTextContent(
      "1 active"
    );
    expect(within(menu).getByTestId("sessions-board-selection-menu-archive")).toHaveTextContent(
      "Stop and archive2 sessions"
    );
    await user.click(within(menu).getByTestId("sessions-board-selection-menu-stop"));
    expect(actions.onStopMany).toHaveBeenCalledExactlyOnceWith([live, idle]);

    // Finder's rule: a context click outside the selection makes that card the selection.
    await user.pointer({ keys: "[MouseRight]", target: cardOf("other") });
    expect(await screen.findByRole("menuitem", { name: "Rename session" })).toBeInTheDocument();
    expect(selectedCount()).toHaveTextContent("1 selected");
    expect(cardOf("other")).toHaveAttribute("aria-pressed", "true");

    // Escape closes the menu onto its card, so the next Escape clears the selection.
    await user.keyboard("{Escape}");
    await waitFor(() => expect(cardOf("other")).toHaveFocus());
    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("sessions-board-selection-bar")).not.toBeInTheDocument();
  });

  it("Should run the bar's verbs and confirm a delete through the list's dialog", async () => {
    const user = userEvent.setup();
    const a = card("a");
    const archived = card("arch", { archived_at: "2026-10-01T00:00:00Z", state: "stopped" });
    const { actions } = renderSelectable(
      board({ working: { sessions: [a], count: 1 } }, { sessions: [archived], count: 1 })
    );
    await user.click(screen.getByTestId("sessions-board-archive-toggle"));
    await user.click(screen.getByTestId("session-board-card-select-a"));
    await user.click(cardOf("arch"));

    await user.click(screen.getByTestId("sessions-board-selection-more"));
    expect(await screen.findByTestId("sessions-board-selection-unarchive")).toHaveTextContent(
      "1 archived"
    );
    await user.click(screen.getByTestId("sessions-board-selection-unarchive"));
    expect(actions.onUnarchiveMany).toHaveBeenCalledExactlyOnceWith([a, archived]);

    await user.click(screen.getByTestId("sessions-board-selection-delete"));
    expect(actions.onDeleteMany).toHaveBeenCalledExactlyOnceWith(
      [a, archived],
      expect.any(Function)
    );
  });

  it("Should keep a selected card that moves column and drop one gone from every read", async () => {
    const user = userEvent.setup();
    const moving = card("moving");
    const gone = card("gone");
    const { rerender } = renderSelectable(
      board({ working: { sessions: [moving, gone], count: 2 } })
    );
    await user.click(screen.getByTestId("sessions-board-column-select-working"));
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });
    expect(selectedCount()).toHaveTextContent("2 selected");

    // Working re-read first: the card is in no column while Done is still reading. The bar
    // counts what the verbs would act on, but the card keeps its place in the selection.
    rerender(board({ working: { sessions: [gone], count: 1 }, done: { fetching: true } }));
    expect(selectedCount()).toHaveTextContent("1 selected");
    // Both reads settled without it (Done read before it finished): still held for a re-read.
    rerender(board({ working: { sessions: [gone], count: 1 } }));
    const moved = { ...moving, board_column: "done" as const, badge: "idle" as const };
    rerender(board({ working: { sessions: [gone], count: 1 }, done: { sessions: [moved] } }));
    expect(selectedCount()).toHaveTextContent("2 selected");
    expect(cardOf("moving")).toHaveAttribute("aria-pressed", "true");
    await act(async () => {});
    await act(async () => vi.advanceTimersByTimeAsync(400));
    expect(selectedCount()).toHaveTextContent("2 selected");

    // Gone from every read after the confirming re-read: it leaves the selection.
    rerender(board({ done: { sessions: [moved], count: 1 } }));
    expect(selectedCount()).toHaveTextContent("1 selected");
    await act(async () => {});
    await act(async () => vi.advanceTimersByTimeAsync(400));
    expect(selectedCount()).toHaveTextContent("1 selected");
    vi.useRealTimers();
    await user.keyboard("{Control>}a{/Control}");
    expect(selectedCount()).toHaveTextContent("1 selected");
  });

  it("Should confirm a repeated absence with a fresh re-read, never an earlier one", async () => {
    const user = userEvent.setup();
    const flaky = card("flaky");
    const stay = card("stay");
    const present = board({ working: { sessions: [flaky, stay], count: 2 } });
    const absent = board({ working: { sessions: [stay], count: 1 } });
    const { rerender } = renderSelectable(present);
    await user.click(screen.getByTestId("sessions-board-column-select-working"));
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });

    // Missing after a confirming re-read: it leaves the selection.
    rerender(absent);
    expect(selectedCount()).toHaveTextContent("1 selected");
    await act(async () => {});
    await act(async () => vi.advanceTimersByTimeAsync(400));
    rerender(present);
    expect(cardOf("flaky")).toHaveAttribute("aria-pressed", "false");

    // Selected again and missing again: held until its own re-read, so a quick return keeps it.
    vi.useRealTimers();
    await user.click(cardOf("flaky"));
    vi.useFakeTimers();
    rerender(absent);
    rerender(present);
    expect(cardOf("flaky")).toHaveAttribute("aria-pressed", "true");
    await act(async () => {});
    await act(async () => vi.advanceTimersByTimeAsync(400));
    expect(selectedCount()).toHaveTextContent("2 selected");
  });

  it("Should hold a missing card while a board read has failed", async () => {
    const user = userEvent.setup();
    const kept = card("kept");
    const { rerender } = renderSelectable(board({ working: { sessions: [kept], count: 1 } }));
    await user.click(screen.getByTestId("session-board-card-select-kept"));
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });

    // The re-read returns, but a column failed: nothing confirms the card is gone.
    rerender(board({ working: { failure: "refresh" } }));
    await act(async () => {});
    await act(async () => vi.advanceTimersByTimeAsync(400));
    rerender(board({ working: { sessions: [kept], count: 1 } }));
    expect(cardOf("kept")).toHaveAttribute("aria-pressed", "true");
  });

  it("Should hold the selection while the lanes are off screen", async () => {
    const user = userEvent.setup();
    const kept = card("kept");
    const { rerender } = renderSelectable(board({ working: { sessions: [kept], count: 1 } }));
    await user.click(screen.getByTestId("session-board-card-select-kept"));
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });

    rerender({ ...board(), columns: [], lanes: [], lanesLoading: true, groupBy: "project" });
    await act(async () => {});
    await act(async () => vi.advanceTimersByTimeAsync(400));
    rerender(board({ working: { sessions: [kept], count: 1 } }));
    expect(selectedCount()).toHaveTextContent("1 selected");
    expect(cardOf("kept")).toHaveAttribute("aria-pressed", "true");
  });

  it("Should move only a selection that sits in one project and profile", async () => {
    const user = userEvent.setup();
    renderSelectable(
      board({
        working: {
          sessions: [
            card("alpha", { workspace_id: "ws-alpha" }),
            card("beta", { workspace_id: "ws-beta" }),
          ],
          count: 2,
        },
      })
    );
    await user.click(screen.getByTestId("sessions-board-column-select-working"));
    expect(selectedCount()).toHaveTextContent("2 selected");

    // jsdom 31 lacks the layout needed for pointer-driven menus. The Move item was missing
    // after the pointer click, so open both menus with the keyboard.
    const more = within(screen.getByRole("toolbar", { name: "Selected sessions" })).getByRole(
      "button",
      { name: "More actions" }
    );
    more.focus();
    await user.keyboard("{Enter}");
    const move = await screen.findByRole("menuitem", { name: "Move" });
    move.focus();
    await user.keyboard("{ArrowRight}");

    expect(await screen.findByTestId("sessions-board-selection-move-blocked")).toHaveTextContent(
      "Select sessions from one project and profile to move them."
    );
  });

  it("Should keep folded Done cards as hidden and drop archived cards once the bar closes", async () => {
    const user = userEvent.setup();
    const archived = card("arch", { archived_at: "2026-10-01T00:00:00Z", state: "stopped" });
    renderSelectable(
      board(
        { done: { sessions: [card("d1", { board_column: "done" })], count: 1 } },
        { sessions: [archived], count: 1 }
      )
    );
    await user.click(screen.getByTestId("session-board-card-select-d1"));
    await user.click(screen.getByTestId("sessions-board-column-toggle-done"));
    expect(selectedCount()).toHaveTextContent("1 selected· 1 hidden");

    await user.click(screen.getByTestId("sessions-board-archive-toggle"));
    await user.click(cardOf("arch"));
    expect(selectedCount()).toHaveTextContent("2 selected· 1 hidden");
    // Closing the bar drops its cards at once: reopening it right away finds them unselected.
    await user.click(screen.getByTestId("sessions-board-archive-toggle"));
    expect(selectedCount()).toHaveTextContent("1 selected· 1 hidden");
    await user.click(screen.getByTestId("sessions-board-archive-toggle"));
    expect(cardOf("arch")).toHaveAttribute("aria-pressed", "false");
  });

  it("Should keep a card's checkbox on a board that offers no verbs", async () => {
    const user = userEvent.setup();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderWithTopbar(
      <QueryClientProvider client={client}>
        <SessionsBoardSelection selectionKey="board" sessionActions={bulkActions()} topbar={{}}>
          <SessionsBoard
            board={board({ working: { sessions: [card("bare")], count: 1 } })}
            onOpen={vi.fn()}
          />
        </SessionsBoardSelection>
      </QueryClientProvider>
    );
    await user.click(screen.getByTestId("session-board-card-select-bare"));
    expect(cardOf("bare")).toHaveAttribute("aria-pressed", "true");
  });

  it("Should re-render only the cards a toggle changes", async () => {
    const user = userEvent.setup();
    const ids = ["a", "b", "c", "d", "e"];
    renderSelectable(board({ working: { sessions: ids.map(id => card(id)), count: 5 } }));
    const renders = (id: string) =>
      vi.mocked(useSessionRowRuntimeLabel).mock.calls.filter(([session]) => session.id === id)
        .length;
    await user.click(screen.getByTestId("session-board-card-select-a"));
    const single = Object.fromEntries(ids.map(id => [id, renders(id)]));
    await user.click(cardOf("b"));
    expect(selectedCount()).toHaveTextContent("2 selected");
    for (const id of ["a", "b"]) expect(renders(id)).toBeGreaterThan(single[id]!);
    for (const id of ["c", "d", "e"]) expect(renders(id)).toBe(single[id]);
    const before = Object.fromEntries(ids.map(id => [id, renders(id)]));

    await user.click(cardOf("c"));
    expect(selectedCount()).toHaveTextContent("3 selected");
    expect(renders("c")).toBeGreaterThan(before.c!);
    for (const id of ["a", "b", "d", "e"]) expect(renders(id)).toBe(before[id]);
  });
});

// UT-007: Kanban label columns — discriminated IDs, drop/refusal planning, linked child tree
// disclosure without opening/dragging root, keyboard Move to column, and explicit remote
// Create and move with cancel + partial-failure retry sending only the root assignment update.
describe("SessionsBoard label columns (UT-007)", () => {
  const localCatalog: SessionLabelSourceCatalog = {
    computerId: "local",
    computerName: "This computer",
    profileId: "default",
    profileName: "default",
    revision: "c3",
    status: "ok",
    canManage: true,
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
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: "c1",
  };

  const omarchyCatalog: SessionLabelSourceCatalog = {
    computerId: "cmp_omarchy",
    computerName: "omarchy",
    profileId: "default",
    profileName: "default",
    revision: "c7",
    status: "ok",
    canManage: true,
    groups: [
      { id: "og-prio", name: "Priority", name_key: "priority", mode: "single", position: 0 },
    ],
    labels: [
      {
        id: "ol-urgent",
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        group_id: "og-prio",
        position: 0,
        archived: false,
      },
      {
        id: "ol-high",
        name: "High",
        name_key: "high",
        color: "#F97316",
        group_id: "og-prio",
        position: 1,
        archived: false,
      },
    ],
    archivedLabels: [],
    archivedLabelsStatus: "verified",
    archivedLabelsRevision: "c7",
  };

  it("Should distinguish label column identities from status columns and enforce drop/remote-create boundaries (UT-007)", () => {
    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog]);
    const prioFacet = facets.find(f => f.group?.name_key === "priority")!;
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const sourceBuckets = new Map([
      [
        sourceCatalogKey("local", "default"),
        [
          { label_id: "ll-urgent", total: 1 },
          { label_id: "ll-high", total: 0 },
          {
            label_id: "ll-old",
            total: 1,
            archived_label: {
              id: "ll-old",
              name: "Legacy",
              name_key: "legacy",
              color: "#64748B",
              group_id: "lg-prio",
              position: 3,
              archived: true,
            },
          },
          { label_id: null, total: 2 },
        ],
      ],
    ]);
    const columns = buildBoardLabelColumns({ facet: prioFacet, groupRef, sourceBuckets });
    // Discriminated kind="label" never collides with runtime status column IDs; empty High stays as a target.
    expect(columns.every(col => col.kind === "label")).toBe(true);
    expect(columns.map(c => [c.label, c.archived, c.count])).toEqual([
      ["Urgent", false, 1],
      ["High", false, 0],
      ["Normal", false, 0],
      ["Legacy", true, 1],
      ["No Priority", false, 2],
    ]);

    const localRoot = {
      ...card("root-local"),
      label_root_id: "root-local",
      label_revision: "r1",
      session_labels: [localCatalog.labels[0]!],
    };
    const childCard = {
      ...card("child-1"),
      label_root_id: "root-local",
      lineage: { parent_session_id: "root-local" } as ReturnType<typeof card>["lineage"],
    };
    const omarchyRoot = {
      ...card("root-omarchy"),
      computerId: "cmp_omarchy",
      label_root_id: "root-omarchy",
      label_revision: "r4",
      session_labels: [omarchyCatalog.labels[0]!],
    };

    const [urgentCol, highCol, normalCol, archivedCol, noneCol] = columns;
    // Same column -> noop; empty active High -> set; No Priority -> clear.
    expect(
      planBoardLabelDrop({
        card: localRoot,
        cardComputerId: "local",
        cardProfileId: "default",
        sourceCatalog: localCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: urgentCol!,
      }).kind
    ).toBe("noop");
    expect(
      planBoardLabelDrop({
        card: localRoot,
        cardComputerId: "local",
        cardProfileId: "default",
        sourceCatalog: localCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: highCol!,
      })
    ).toMatchObject({ kind: "set", labelId: "ll-high" });
    expect(
      planBoardLabelDrop({
        card: localRoot,
        cardComputerId: "local",
        cardProfileId: "default",
        sourceCatalog: localCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: noneCol!,
      })
    ).toMatchObject({ kind: "clear", groupId: "lg-prio" });

    // Archived column, child card, offline computer, and cross-band drops are refused.
    expect(
      planBoardLabelDrop({
        card: localRoot,
        cardComputerId: "local",
        cardProfileId: "default",
        sourceCatalog: localCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: archivedCol!,
      }).kind
    ).toBe("refuse");
    expect(
      planBoardLabelDrop({
        card: childCard,
        cardComputerId: "local",
        cardProfileId: "default",
        sourceCatalog: localCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: highCol!,
      }).kind
    ).toBe("refuse");
    expect(
      planBoardLabelDrop({
        card: localRoot,
        cardComputerId: "local",
        cardProfileId: "default",
        sourceCatalog: localCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: highCol!,
        offline: true,
      }).kind
    ).toBe("refuse");
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: omarchyCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: highCol!,
        targetBandComputerId: "local",
      }).kind
    ).toBe("refuse");

    // Missing Normal on omarchy with compatible Single group -> remote_create; without canManage -> refuse.
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: omarchyCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: normalCol!,
      })
    ).toMatchObject({
      kind: "remote_create",
      computerId: "cmp_omarchy",
      proposedName: "Normal",
      groupId: "og-prio",
    });
    expect(
      planBoardLabelDrop({
        card: omarchyRoot,
        cardComputerId: "cmp_omarchy",
        cardProfileId: "default",
        sourceCatalog: { ...omarchyCatalog, canManage: false },
        destinationGroupFacet: prioFacet,
        targetColumn: normalCol!,
      }).kind
    ).toBe("refuse");
  });

  it("Should move one Multiple-group value between label columns and keep siblings and other groups", () => {
    const label = (id: string, name: string, groupId: string, position: number) => ({
      id,
      name,
      name_key: name.toLowerCase(),
      color: "#3B82F6",
      group_id: groupId,
      position,
      archived: false,
    });
    const multiCatalog: SessionLabelSourceCatalog = {
      computerId: "local",
      computerName: "This computer",
      profileId: "default",
      profileName: "default",
      revision: "c9",
      status: "ok",
      canManage: true,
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
      archivedLabels: [],
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c9",
    };
    const [approve, decide, , , reference] = multiCatalog.labels;
    const needsFacet = buildSharedLabelFacets([multiCatalog]).find(
      f => f.group?.name_key === "needs me"
    )!;
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-needs" };
    const columns = buildBoardLabelColumns({ facet: needsFacet, groupRef });
    const column = (name: string) => columns.find(col => col.label === name)!;
    const root = {
      ...card("root-multi"),
      label_root_id: "root-multi",
      label_revision: "r3",
      session_labels: [approve!, decide!, reference!],
    };
    const plan = (target: string, source: string, session = root) =>
      planBoardLabelDrop({
        card: session,
        cardComputerId: "local",
        cardProfileId: "default",
        sourceCatalog: multiCatalog,
        destinationGroupFacet: needsFacet,
        targetColumn: column(target),
        sourceColumn: column(source),
      });

    // Approve -> Feedback removes only Approve; Decide and the Flags value stay.
    const toFeedback = plan("Feedback", "Approve");
    expect(toFeedback).toMatchObject({
      kind: "set",
      labelId: "ll-feedback",
      removeLabelIds: ["ll-approve"],
      preview: "Move from Approve to Feedback",
    });
    expect(
      boardLabelMovePatch(toFeedback as Extract<typeof toFeedback, { kind: "set" }>, "r3")
    ).toEqual({
      expected_revision: "r3",
      catalog_revision: "c9",
      add: ["ll-feedback"],
      remove: ["ll-approve"],
    });

    // Approve -> Decide (already assigned) and Approve -> No Needs me remove only Approve.
    const toDecide = plan("Decide", "Approve");
    expect(toDecide).toMatchObject({ kind: "set", skipAdd: true, removeLabelIds: ["ll-approve"] });
    expect(
      boardLabelMovePatch(toDecide as Extract<typeof toDecide, { kind: "set" }>, "r3")
    ).toEqual({ expected_revision: "r3", catalog_revision: "c9", remove: ["ll-approve"] });
    const toNone = plan("No Needs me", "Approve");
    expect(toNone).toMatchObject({ kind: "clear", removeLabelIds: ["ll-approve"] });
    expect(boardLabelMovePatch(toNone as Extract<typeof toNone, { kind: "clear" }>, "r3")).toEqual({
      expected_revision: "r3",
      catalog_revision: "c9",
      remove: ["ll-approve"],
    });

    // Same target is a no-op. A stale source occurrence is refused.
    expect(plan("Approve", "Approve").kind).toBe("noop");
    expect(plan("Feedback", "Test").kind).toBe("refuse");

    // A root in No Needs me adds the target and removes nothing.
    const unassigned = { ...root, session_labels: [reference!] };
    expect(plan("No Needs me", "No Needs me", unassigned).kind).toBe("noop");
    const fromNone = plan("Test", "No Needs me", unassigned);
    expect(fromNone).toMatchObject({ kind: "set", labelId: "ll-test", removeLabelIds: [] });
    expect(
      boardLabelMovePatch(fromNone as Extract<typeof fromNone, { kind: "set" }>, "r3")
    ).toEqual({ expected_revision: "r3", catalog_revision: "c9", add: ["ll-test"] });

    // Single groups keep their replace and clear_group writes.
    const prioFacet = buildSharedLabelFacets([localCatalog])[0]!;
    const prioColumns = buildBoardLabelColumns({
      facet: prioFacet,
      groupRef: { computerId: "local", profileId: "default", id: "lg-prio" },
    });
    const singleRoot = { ...root, session_labels: [localCatalog.labels[0]!] };
    const singlePlan = (target: string) =>
      planBoardLabelDrop({
        card: singleRoot,
        cardComputerId: "local",
        cardProfileId: "default",
        sourceCatalog: localCatalog,
        destinationGroupFacet: prioFacet,
        targetColumn: prioColumns.find(col => col.label === target)!,
        sourceColumn: prioColumns.find(col => col.label === "Urgent")!,
      });
    const singleSet = singlePlan("High");
    expect(singleSet).not.toHaveProperty("removeLabelIds");
    expect(
      boardLabelMovePatch(singleSet as Extract<typeof singleSet, { kind: "set" }>, "r1")
    ).toEqual({ expected_revision: "r1", catalog_revision: "c3", add: ["ll-high"] });
    const singleClear = singlePlan("No Priority");
    expect(
      boardLabelMovePatch(singleClear as Extract<typeof singleClear, { kind: "clear" }>, "r1")
    ).toEqual({ expected_revision: "r1", catalog_revision: "c3", clear_group: "lg-prio" });
  });

  it("Should toggle linked child tree and execute Move to column with real keyboard events without root open or drag (UT-007)", async () => {
    const user = userEvent.setup();
    const facets = buildSharedLabelFacets([localCatalog]);
    const prioFacet = facets[0]!;
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const columns = buildBoardLabelColumns({ facet: prioFacet, groupRef });
    const root = {
      ...card("root-1"),
      label_root_id: "root-1",
      label_revision: "r1",
      session_labels: [localCatalog.labels[0]!],
      child_session_summary: {
        total: 1,
        working: 0,
        needs_you: 0,
        waiting: 0,
        in_review: 0,
        done: 1,
      },
    };
    const child = {
      ...card("child-1"),
      name: "Nested child work",
      label_root_id: "root-1",
      lineage: { parent_session_id: "root-1" } as ReturnType<typeof card>["lineage"],
    };
    const onOpen = vi.fn();
    const onMoveToColumn = vi.fn();
    const onDragStartCard = vi.fn();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionBoardLabelCard
            root={root}
            descendants={[child]}
            computerId="local"
            columns={columns}
            planMoveToColumn={col =>
              planBoardLabelDrop({
                card: root,
                cardComputerId: "local",
                cardProfileId: "default",
                sourceCatalog: localCatalog,
                destinationGroupFacet: prioFacet,
                targetColumn: col,
              })
            }
            onMoveToColumn={onMoveToColumn}
            onDragStartCard={onDragStartCard}
            onOpen={onOpen}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    // Real keyboard Enter toggles descendant disclosure without opening root or starting drag.
    const toggle = screen.getByTestId("board-label-card-children-toggle-root-1");
    toggle.focus();
    expect(toggle).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onOpen).not.toHaveBeenCalled();
    expect(onDragStartCard).not.toHaveBeenCalled();
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("board-label-card-children-list-root-1")).toBeInTheDocument();

    // Keyboard activation on descendant navigates to descendant; no drag handle or label editor.
    const childBtn = screen.getByTestId("board-label-child-child-1");
    expect(childBtn).not.toHaveAttribute("draggable", "true");
    childBtn.focus();
    expect(childBtn).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onOpen).toHaveBeenCalledTimes(1);
    expect(onOpen).toHaveBeenCalledWith(expect.objectContaining({ id: "child-1" }));

    // Keyboard Space collapses descendant disclosure while keeping focus on the toggle.
    toggle.focus();
    await user.keyboard(" ");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByTestId("board-label-card-children-list-root-1")).not.toBeInTheDocument();
    expect(toggle).toHaveFocus();

    // Real keyboard activation on Move to column opens menu and selects High via Enter (no clicks).
    const moveBtn = screen.getByTestId("board-label-card-move-root-1");
    moveBtn.focus();
    expect(moveBtn).toHaveFocus();
    await user.keyboard("{Enter}");
    const highItem = await screen.findByTestId("board-label-card-move-root-1-to-ll-high");
    for (let step = 0; step < 4 && document.activeElement !== highItem; step += 1) {
      await user.keyboard("{ArrowDown}");
    }
    expect(highItem).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onMoveToColumn).toHaveBeenCalledWith(expect.objectContaining({ bucketId: "ll-high" }));
    expect(onDragStartCard).not.toHaveBeenCalled();
    qc.clear();
  });

  it("Should handle real DOM drag with Escape cancel (zero writes), 409 conflict reconciliation + focus recovery, and owner-switch late-write guard (UT-007)", async () => {
    const user = userEvent.setup();
    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const localRoot = {
      ...card("root-local"),
      name: "Local drag card",
      computerId: "local",
      workspace_id: "ws-local",
      profile_name: "default",
      label_root_id: "root-local",
      label_revision: "r1",
      session_labels: [localCatalog.labels[0]!],
    };

    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });

    let catalogFetches = 0;
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      catalogFetches += 1;
      const rev = filters?.label_catalog_revision ?? "c1";
      if (filters?.label_bucket === "ll-urgent") {
        return {
          sessions: [localRoot],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
          label_buckets: [
            { label_id: "ll-urgent", total: 1 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 0 },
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
          { label_id: "ll-urgent", total: 1 },
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-normal", total: 0 },
          { label_id: null, total: 0 },
        ],
      };
    });

    const patches: Array<{ url: string; body: unknown }> = [];
    let pendingResolve: ((res: Response) => void) | null = null;
    let mode: "conflict" | "deferred" = "conflict";

    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.includes("/labels") && method === "PATCH") {
        patches.push({ url, body: init?.body ? JSON.parse(String(init.body)) : undefined });
        if (mode === "conflict") {
          return jsonResp({ code: "session_label_stale", error: "Session labels changed" }, 409);
        }
        return await new Promise<Response>(resolve => {
          pendingResolve = resolve;
        });
      }
      if (url.includes("/profiles")) return jsonResp([]);
      if (url.includes("/agents/instances")) return jsonResp({ instances: [] });
      if (url.includes("/profiles")) return jsonResp([]);
      if (url.includes("/agents/instances")) return jsonResp({ instances: [] });
      return jsonResp({});
    });
    onTestFinished(() => fetchMock.mockRestore());

    const bySourceKey = new Map([
      [sourceCatalogKey("local", "default"), localCatalog],
      [sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog],
    ]);
    const labelSources = {
      sources: [localCatalog, omarchyCatalog],
      facets,
      bySourceKey,
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    const renderBoardForOwner = (computerId: "local" | "cmp_omarchy") => (
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId={computerId}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const { rerender } = render(renderBoardForOwner("local"));
    const dragCard = await screen.findByTestId("board-label-card-root-local");
    const highCol = screen.getByTestId("board-label-column-ll-high");
    const dataTransfer = {
      effectAllowed: "move",
      dropEffect: "move",
      setData: vi.fn(),
      getData: vi.fn(() => "root-local"),
    };

    // 1. Real DOM dragStart -> dragOver High shows drop preview -> Escape cancels with ZERO writes.
    fireEvent.dragStart(dragCard, { dataTransfer });
    fireEvent.dragOver(highCol, { dataTransfer });
    expect(await screen.findByTestId("board-label-drop-hint-ll-high")).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByTestId("board-label-drop-hint-ll-high")).not.toBeInTheDocument()
    );
    fireEvent.drop(highCol, { dataTransfer });
    expect(patches).toHaveLength(0);

    // 2. Real DOM drag + drop hitting 409 conflict: shows alert, reconciles columns, restores focus.
    const fetchesBeforeConflict = catalogFetches;
    fireEvent.dragStart(dragCard, { dataTransfer });
    fireEvent.dragOver(highCol, { dataTransfer });
    fireEvent.drop(highCol, { dataTransfer });
    expect(await screen.findByRole("alert")).toHaveTextContent(/Session labels changed/i);
    expect(patches).toHaveLength(1);
    await waitFor(() => expect(catalogFetches).toBeGreaterThan(fetchesBeforeConflict));
    await waitFor(() =>
      expect(document.activeElement).toBe(screen.getByTestId("board-label-card-move-root-local"))
    );

    // 3. Switching owner while a move is pending ignores the late response with no cross-owner notice.
    mode = "deferred";
    fireEvent.dragStart(dragCard, { dataTransfer });
    fireEvent.dragOver(highCol, { dataTransfer });
    fireEvent.drop(highCol, { dataTransfer });
    await waitFor(() => expect(patches).toHaveLength(2));
    expect(pendingResolve).not.toBeNull();

    // Switch board owner to cmp_omarchy before the local PATCH resolves.
    rerender(renderBoardForOwner("cmp_omarchy"));
    await act(async () => {
      pendingResolve?.(jsonResp({ code: "session_label_stale", error: "Late local failure" }, 409));
    });
    expect(screen.queryByTestId("board-label-notice")).not.toBeInTheDocument();
    expect(patches).toHaveLength(2);
    qc.clear();
  });

  it("Should confirm remote Create and move and retry only assignment on partial failure (UT-007)", async () => {
    const user = userEvent.setup();
    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const omarchyRoot = {
      ...card("root-omarchy"),
      name: "Remote checkout fix",
      computerId: "cmp_omarchy",
      workspace_id: "ws-remote",
      profile_name: "default",
      label_root_id: "root-omarchy",
      label_revision: "r4",
      session_labels: [omarchyCatalog.labels[0]!],
    };

    const requests: Array<{ url: string; method: string; body: unknown }> = [];
    let failFirstPatch = true;
    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const rev = filters?.label_catalog_revision ?? "c7";
      if (filters?.label_bucket === "ol-urgent") {
        return {
          sessions: [omarchyRoot],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
          label_buckets: [
            { label_id: "ol-urgent", total: 1 },
            { label_id: "ol-high", total: 0 },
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
          { label_id: "ol-urgent", total: 1 },
          { label_id: "ol-high", total: 0 },
          { label_id: null, total: 0 },
        ],
      };
    });

    const createdOlNormal = {
      id: "ol-normal",
      name: "Normal",
      name_key: "normal",
      color: "#3B82F6",
      group_id: "og-prio",
      position: 2,
      archived: false,
    };
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      requests.push({ url, method, body });
      if (url.includes("/session-labels/edits") && method === "POST") {
        return jsonResp({
          revision: "c8",
          groups: omarchyCatalog.groups,
          labels: [...omarchyCatalog.labels, createdOlNormal],
          label: createdOlNormal,
        });
      }
      if (url.includes("/sessions/root-omarchy/labels") && method === "GET") {
        return jsonResp({
          root_id: "root-omarchy",
          revision: "r4",
          catalog_revision: "c8",
          label_ids: ["ol-urgent"],
        });
      }
      if (url.includes("/session-labels") && method === "GET") {
        return jsonResp({
          revision: "c8",
          groups: omarchyCatalog.groups,
          labels: [...omarchyCatalog.labels, createdOlNormal],
        });
      }
      if (url.includes("/labels") && method === "PATCH") {
        if (failFirstPatch) {
          failFirstPatch = false;
          return jsonResp({ code: "session_label_stale", error: "Temporary conflict" }, 409);
        }
        return jsonResp({
          root_id: "root-omarchy",
          revision: "r5",
          catalog_revision: "c8",
          label_ids: ["ol-normal"],
        });
      }
      if (url.includes("/profiles")) {
        return jsonResp([]);
      }
      if (url.includes("/agents/instances")) {
        return jsonResp({ instances: [] });
      }
      if (url.includes("/profiles")) return jsonResp([]);
      if (url.includes("/agents/instances")) return jsonResp({ instances: [] });
      return jsonResp({});
    });
    onTestFinished(() => fetchMock.mockRestore());

    const bySourceKey = new Map([
      [sourceCatalogKey("local", "default"), localCatalog],
      [sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog],
    ]);
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });

    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId="cmp_omarchy"
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={{
              sources: [localCatalog, omarchyCatalog],
              facets,
              bySourceKey,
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

    // Open Move to column via keyboard on omarchyRoot -> choose Normal (absent on omarchy) -> opens Create and move dialog.
    const moveTrigger = await screen.findByTestId("board-label-card-move-root-omarchy");
    moveTrigger.focus();
    await user.keyboard("{Enter}");
    await user.click(await screen.findByTestId("board-label-card-move-root-omarchy-to-ll-normal"));
    expect(
      await screen.findByText(/Create Normal on omarchy and move this session\?/i)
    ).toBeInTheDocument();

    // Cancel sends zero write requests.
    await user.click(screen.getByRole("button", { name: /^Cancel$/i }));
    expect(requests.filter(r => r.method !== "GET")).toHaveLength(0);

    // Reopen via keyboard and confirm: creates Normal (c7 -> c8), then fails root PATCH (r4, c8) -> Retry sends ONLY PATCH!
    screen.getByTestId("board-label-card-move-root-omarchy").focus();
    await user.keyboard("{Enter}");
    await user.click(await screen.findByTestId("board-label-card-move-root-omarchy-to-ll-normal"));
    await user.click(await screen.findByRole("button", { name: /Create and move/i }));
    expect(
      await screen.findByText(/Normal was created on omarchy, but assigning it failed/i)
    ).toBeInTheDocument();

    const beforeRetryPosts = requests.filter(r => r.method === "POST").length;
    expect(beforeRetryPosts).toBe(1);

    await user.click(screen.getByRole("button", { name: /Retry assignment/i }));
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: /Retry assignment/i })).not.toBeInTheDocument()
    );
    // Still only ONE create POST; two PATCH attempts (second succeeded with c8 + r4).
    expect(requests.filter(r => r.method === "POST")).toHaveLength(1);
    const patches = requests.filter(r => r.method === "PATCH");
    expect(patches).toHaveLength(2);
    expect(patches[1]?.body).toEqual({
      expected_revision: "r4",
      catalog_revision: "c8",
      add: ["ol-normal"],
    });
    qc.clear();
  });

  it("Should move focus to the destination card on success and to the source column heading when an active filter hides it (UT-007)", async () => {
    const user = userEvent.setup();
    const facets = buildSharedLabelFacets([localCatalog]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    let cardBucket: "ll-urgent" | "ll-high" | "hidden" = "ll-urgent";
    let cardRevision = "r1";

    const currentRoot = () => ({
      ...card("root-focus"),
      name: "Keyboard move focus target",
      workspace_id: "ws-local",
      profile_name: "default",
      label_root_id: "root-focus",
      label_revision: cardRevision,
      session_labels:
        cardBucket === "ll-high" ? [localCatalog.labels[1]!] : [localCatalog.labels[0]!],
    });

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const rev = filters?.label_catalog_revision ?? "c1";
      const bucket = filters?.label_bucket;
      if (bucket && bucket === cardBucket) {
        return {
          sessions: [currentRoot()],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
          label_buckets: [
            { label_id: "ll-urgent", total: cardBucket === "ll-urgent" ? 1 : 0 },
            { label_id: "ll-high", total: cardBucket === "ll-high" ? 1 : 0 },
            { label_id: "ll-normal", total: 0 },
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
          { label_id: "ll-urgent", total: cardBucket === "ll-urgent" ? 1 : 0 },
          { label_id: "ll-high", total: cardBucket === "ll-high" ? 1 : 0 },
          { label_id: "ll-normal", total: 0 },
          { label_id: null, total: 0 },
        ],
      };
    });

    let hideAfterMove = false;
    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });

    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      if (url.includes("/labels") && method === "PATCH") {
        cardRevision = cardRevision === "r1" ? "r2" : "r3";
        cardBucket = hideAfterMove ? "hidden" : "ll-high";
        return jsonResp({
          session_id: "root-focus",
          label_root_id: "root-focus",
          revision: cardRevision,
          catalog_revision: "c1",
          labels: [localCatalog.labels[1]!],
        });
      }
      if (url.includes("/profiles")) return jsonResp([]);
      if (url.includes("/agents/instances")) return jsonResp({ instances: [] });
      if (url.includes("/profiles")) return jsonResp([]);
      if (url.includes("/agents/instances")) return jsonResp({ instances: [] });
      return jsonResp({});
    });
    onTestFinished(() => fetchMock.mockRestore());

    const bySourceKey = new Map([[sourceCatalogKey("local", "default"), localCatalog]]);
    const labelSources = {
      sources: [localCatalog],
      facets,
      bySourceKey,
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const qc1 = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    const first = render(
      <QueryClientProvider client={qc1}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId="local"
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    // 1. Visible destination move: keyboard move Urgent -> High follows the card into High.
    const urgentCol = await screen.findByTestId("board-label-column-ll-urgent");
    const moveTrigger = await within(urgentCol).findByTestId("board-label-card-move-root-focus");
    moveTrigger.focus();
    await user.keyboard("{Enter}");
    await user.click(await screen.findByTestId("board-label-card-move-root-focus-to-ll-high"));

    const highCol = screen.getByTestId("board-label-column-ll-high");
    const movedTrigger = await within(highCol).findByTestId("board-label-card-move-root-focus");
    await waitFor(() => expect(document.activeElement).toBe(movedTrigger));
    first.unmount();
    qc1.clear();

    // 2. Active filter hides the moved card: focus returns to the source column heading.
    cardBucket = "ll-urgent";
    hideAfterMove = true;
    const qc2 = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc2}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId="local"
            labelView={{
              ...DEFAULT_SESSION_LABEL_VIEW_STATE,
              columnGroup: groupRef,
              include: [{ computerId: "local", profileId: "default", id: "ll-urgent" }],
            }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const filteredUrgentCol = await screen.findByTestId("board-label-column-ll-urgent");
    const filteredTrigger = await within(filteredUrgentCol).findByTestId(
      "board-label-card-move-root-focus"
    );
    filteredTrigger.focus();
    await user.keyboard("{Enter}");
    await user.click(await screen.findByTestId("board-label-card-move-root-focus-to-ll-high"));

    await waitFor(() =>
      expect(screen.queryByTestId("board-label-card-root-focus")).not.toBeInTheDocument()
    );
    await waitFor(() =>
      expect(document.activeElement).toBe(
        screen.getByTestId("board-label-column-heading-ll-urgent")
      )
    );
    qc2.clear();
  });

  it("Should show a Multiple-group root in each of its label columns as a separately selectable card", async () => {
    const user = userEvent.setup();
    const label = (id: string, name: string, groupId: string, position: number) => ({
      id,
      name,
      name_key: name.toLowerCase(),
      color: "#3B82F6",
      group_id: groupId,
      position,
      archived: false,
    });
    const multiCatalog: SessionLabelSourceCatalog = {
      ...localCatalog,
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
    };
    const groupRef = {
      computerId: "local" as const,
      profileId: "default",
      id: "lg-needs",
      fallbackGroupMode: "multiple" as const,
    };
    // One root carries Approve and Decide: the server lists it in both buckets.
    const shared = {
      ...card("shared"),
      workspace_id: "ws-a",
      label_root_id: "shared",
      session_labels: [multiCatalog.labels[0]!, multiCatalog.labels[1]!],
    };
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => ({
      sessions:
        filters?.label_bucket === "ll-approve" || filters?.label_bucket === "ll-decide"
          ? [shared]
          : [],
      ancestors: [],
      label_catalog_revision: filters?.label_catalog_revision ?? "c3",
      page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
      label_buckets: [
        { label_id: "ll-approve", total: 1 },
        { label_id: "ll-decide", total: 1 },
        { label_id: "ll-feedback", total: 0 },
        { label_id: "ll-test", total: 0 },
        { label_id: null, total: 0 },
      ],
    }));
    const labelSources = {
      sources: [multiCatalog],
      facets: buildSharedLabelFacets([multiCatalog]),
      bySourceKey: new Map([[sourceCatalogKey("local", "default"), multiCatalog]]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };
    const actions: SessionLifecycleActionHandlers = {
      ...lifecycleActions(),
      onStopMany: vi.fn(),
      onArchiveMany: vi.fn(),
      onUnarchiveMany: vi.fn(),
      onDeleteMany: vi.fn(),
    };
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const fold = sessionLabelFoldKey("board-column", groupRef, "ll-approve");
    const view = (collapsed: boolean) => (
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardSelection selectionKey="multi-columns" sessionActions={actions} topbar={{}}>
            <SessionsBoardLabelColumns
              actions={actions}
              currentSessionId="shared"
              scope={{ kind: "project", workspaceId: "ws-a" }}
              lens={{ profile: "default" }}
              labelView={{
                ...DEFAULT_SESSION_LABEL_VIEW_STATE,
                columnGroup: groupRef,
                folds: { [fold]: collapsed },
              }}
              labelSources={labelSources}
              onLabelViewChange={vi.fn()}
              onToggleFold={vi.fn()}
              workspaceNameOf={() => null}
              onOpen={vi.fn()}
            />
          </SessionsBoardSelection>
        </UIProvider>
      </QueryClientProvider>
    );

    const { rerender } = renderWithTopbar(view(false));
    const approve = await screen.findByTestId("board-label-column-ll-approve");
    const decide = await screen.findByTestId("board-label-column-ll-decide");
    const approveCopy = await within(approve).findByTestId("session-board-card-shared");
    const decideCopy = await within(decide).findByTestId("session-board-card-shared");

    // Each copy is its own card, and both mark the drawer's one session as current.
    expect(approveCopy.dataset.sessionRowKey).not.toBe(decideCopy.dataset.sessionRowKey);
    expect(approveCopy).toHaveAttribute("aria-current", "true");
    expect(decideCopy).toHaveAttribute("aria-current", "true");

    // Selecting one copy leaves the other unselected, and the selection counts one card.
    await user.click(within(approve).getByTestId("session-board-card-select-shared"));
    expect(approveCopy).toHaveAttribute("aria-pressed", "true");
    expect(decideCopy).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByTestId("sessions-board-selection-count")).toHaveTextContent("1 selected");
    rerender(view(true));
    expect(within(approve).queryByTestId("session-board-card-shared")).toBeNull();
    expect(screen.getByTestId("sessions-board-selection-count")).toHaveTextContent("1 selected");
    expect(decideCopy).toHaveAttribute("aria-pressed", "false");
    rerender(view(false));
    expect(await within(approve).findByTestId("session-board-card-shared")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(decideCopy).toHaveAttribute("aria-pressed", "false");
    qc.clear();
  });

  it("Should return picker focus to the remaining label button and then the unlabeled card", async () => {
    const user = userEvent.setup();
    const openPicker = vi.fn<SessionLabelPickerOpener>();
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const labels = ["Approve", "Decide"].map((name, position) => ({
      ...localCatalog.labels[0]!,
      group_id: "lg-needs",
      id: name.toLowerCase(),
      name,
      name_key: name.toLowerCase(),
      position,
    }));
    const view = (sections: string[]) => (
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionLabelPickerContext value={openPicker}>
            {sections.map(section => (
              <SessionBoardLabelCard
                key={section}
                root={withSessionOccurrence(
                  card("release", {
                    label_root_id: "release",
                    session_labels: labels.filter(label => sections.includes(label.id)),
                  }),
                  section
                )}
                descendants={[]}
                computerId="local"
                columns={[]}
                planMoveToColumn={() => ({ kind: "noop" })}
                onMoveToColumn={vi.fn()}
                onOpen={vi.fn()}
              />
            ))}
          </SessionLabelPickerContext>
        </UIProvider>
      </QueryClientProvider>
    );
    const { rerender } = render(view(["approve", "decide"]));
    const [first, second] = screen.getAllByTestId("board-labels-marks-release");
    await user.click(second!);
    const request = openPicker.mock.calls[0]![0];
    expect(request.anchorElement?.()).toBe(second);
    rerender(view(["approve"]));
    request.anchorElement?.()?.focus();
    expect(first).toHaveFocus();
    rerender(view(["none"]));
    expect(request.anchorElement?.()).toBeNull();
    request.fallbackAnchorElement?.()?.focus();
    expect(screen.getByTestId("session-board-card-release")).toHaveFocus();
    qc.clear();
  });

  it("Should scope remote label columns to matched project workspaces and forward exclude_instance_main", async () => {
    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const seenCalls: Array<{ computerId?: string; filters?: Record<string, unknown> }> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      seenCalls.push({ computerId: cid, filters: filters as Record<string, unknown> });
      const rev = filters?.label_catalog_revision ?? (cid === "cmp_omarchy" ? "c7" : "c1");
      if (cid === "cmp_omarchy") {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 0, unit: "thread" },
          label_buckets: [
            { label_id: "ol-urgent", total: 0 },
            { label_id: "ol-high", total: 0 },
            { label_id: null, total: 0 },
          ],
        };
      }
      return {
        sessions:
          filters?.label_bucket === "ll-urgent"
            ? [
                {
                  ...card("local-a"),
                  name: "Local project A",
                  workspace_id: "ws-a",
                  label_root_id: "local-a",
                  session_labels: [localCatalog.labels[0]!],
                },
              ]
            : [],
        ancestors: [],
        label_catalog_revision: rev,
        page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
        label_buckets: [
          { label_id: "ll-urgent", total: 1 },
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-normal", total: 0 },
          { label_id: null, total: 0 },
        ],
      };
    });

    const labelSources = {
      sources: [localCatalog, omarchyCatalog],
      facets,
      bySourceKey: new Map([
        [sourceCatalogKey("local", "default"), localCatalog],
        [sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog],
      ]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    // 1. Peer has matched workspace ws-peer-a: remote reads must restrict workspace_ids and keep exclude_instance_main.
    const qc1 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const first = render(
      <QueryClientProvider client={qc1}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "project", workspaceId: "ws-a" }}
            lens={{ profile: "default" }}
            together
            baseFilters={{ exclude_instance_main: true }}
            matchedWorkspaceIdsByComputer={new Map([["cmp_omarchy", ["ws-peer-a"]]])}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );
    await screen.findByTestId("board-label-card-local-a");
    const remoteCalls = seenCalls.filter(c => c.computerId === "cmp_omarchy");
    expect(remoteCalls.length).toBeGreaterThan(0);
    for (const call of remoteCalls) {
      expect(call.filters?.workspace_ids).toEqual(["ws-peer-a"]);
      expect(call.filters?.exclude_instance_main).toBe(true);
    }
    for (const call of seenCalls) {
      expect(call.filters?.exclude_instance_main).toBe(true);
    }
    first.unmount();
    qc1.clear();

    // 2. Peer has zero matching workspaces: zero remote queries, zero remote cards, zero remote counts.
    seenCalls.length = 0;
    const qc2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc2}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "project", workspaceId: "ws-a" }}
            lens={{ profile: "default" }}
            together
            baseFilters={{ exclude_instance_main: true }}
            matchedWorkspaceIdsByComputer={new Map([["cmp_omarchy", []]])}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );
    await screen.findByTestId("board-label-card-local-a");
    expect(seenCalls.filter(c => c.computerId === "cmp_omarchy")).toHaveLength(0);
    qc2.clear();
  });

  it("Should send sort=label with opposing permutations and advance only the limiting cursor in label columns", async () => {
    const user = userEvent.setup();
    const localWithArea = {
      ...localCatalog,
      groups: [
        ...localCatalog.groups,
        {
          id: "lg-area",
          name: "Area",
          name_key: "area",
          mode: "single" as const,
          position: 1,
        },
      ],
      labels: [
        ...localCatalog.labels,
        {
          id: "ll-web",
          group_id: "lg-area",
          name: "Web",
          name_key: "web",
          color: "#3B82F6",
          position: 0,
          archived: false,
        },
        {
          id: "ll-api",
          group_id: "lg-area",
          name: "API",
          name_key: "api",
          color: "#10B981",
          position: 1,
          archived: false,
        },
      ],
    };
    const remoteWithArea = {
      ...omarchyCatalog,
      groups: [
        ...omarchyCatalog.groups,
        {
          id: "og-area",
          name: "Area",
          name_key: "area",
          mode: "single" as const,
          position: 1,
        },
      ],
      labels: [
        ...omarchyCatalog.labels,
        {
          id: "ol-api",
          group_id: "og-area",
          name: "API",
          name_key: "api",
          color: "#10B981",
          position: 0,
          archived: false,
        },
        {
          id: "ol-web",
          group_id: "og-area",
          name: "Web",
          name_key: "web",
          color: "#3B82F6",
          position: 1,
          archived: false,
        },
      ],
    };
    const facets = buildSharedLabelFacets([localWithArea, remoteWithArea]);
    const requests: Array<{ cid?: string; filters?: Record<string, unknown> }> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      requests.push({ cid, filters: filters as Record<string, unknown> });
      const rev = filters?.label_catalog_revision ?? (cid === "cmp_omarchy" ? "c7" : "c1");
      const isHead = filters?.limit === 1;
      if (isHead) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 1, total: 1, unit: "thread" },
          label_buckets:
            cid === "cmp_omarchy"
              ? [
                  { label_id: "ol-urgent", total: 2 },
                  { label_id: "ol-high", total: 0 },
                  { label_id: null, total: 0 },
                ]
              : [
                  { label_id: "ll-urgent", total: 2 },
                  { label_id: "ll-high", total: 0 },
                  { label_id: "ll-normal", total: 0 },
                  { label_id: null, total: 0 },
                ],
        };
      }
      if (cid === "cmp_omarchy") {
        const remoteBuckets = [
          { label_id: "ol-urgent", total: 2 },
          { label_id: "ol-high", total: 0 },
          { label_id: null, total: 0 },
        ];
        if (filters?.cursor === "cur-remote-2") {
          return {
            sessions: [
              {
                ...card("remote-api"),
                name: "Remote API",
                computerId: "cmp_omarchy",
                label_root_id: "remote-api",
                label_sort_key: {
                  value_id: "ol-api",
                  archived: false,
                  position: 1,
                  created_at: "2026-04-01T10:00:00Z",
                  root_id: "remote-api",
                },
                session_labels: [remoteWithArea.labels[0]!],
              },
            ],
            ancestors: [],
            label_catalog_revision: rev,
            label_buckets: remoteBuckets,
            page: { has_more: false, next_cursor: "", limit: 1, total: 2, unit: "thread" },
          };
        }
        return {
          sessions: [
            {
              ...card("remote-web"),
              name: "Remote Web",
              computerId: "cmp_omarchy",
              label_root_id: "remote-web",
              label_sort_key: {
                value_id: "ol-web",
                archived: false,
                position: 0,
                created_at: "2026-04-01T11:00:00Z",
                root_id: "remote-web",
              },
              session_labels: [remoteWithArea.labels[0]!],
            },
          ],
          ancestors: [],
          label_catalog_revision: rev,
          label_buckets: remoteBuckets,
          page: {
            has_more: true,
            next_cursor: "cur-remote-2",
            limit: 1,
            total: 2,
            unit: "thread",
          },
        };
      }
      return {
        sessions: [
          {
            ...card("local-api"),
            name: "Local API",
            label_root_id: "local-api",
            label_sort_key: {
              value_id: "ll-api",
              archived: false,
              position: 1,
              created_at: "2026-04-01T12:00:00Z",
              root_id: "local-api",
            },
            session_labels: [localWithArea.labels[0]!],
          },
        ],
        ancestors: [],
        label_catalog_revision: rev,
        label_buckets: [
          { label_id: "ll-urgent", total: 2 },
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-normal", total: 0 },
          { label_id: null, total: 0 },
        ],
        page: { has_more: true, next_cursor: "cur-local-2", limit: 1, total: 2, unit: "thread" },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            together
            labelView={{
              ...DEFAULT_SESSION_LABEL_VIEW_STATE,
              columnGroup: { computerId: "local", profileId: "default", id: "lg-prio" },
              sortGroup: { computerId: "local", profileId: "default", id: "lg-area" },
            }}
            labelSources={{
              sources: [localWithArea, remoteWithArea],
              facets,
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localWithArea],
                [sourceCatalogKey("cmp_omarchy", "default"), remoteWithArea],
              ]),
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

    const urgentCol = await screen.findByTestId("board-label-column-ll-urgent");
    // Common Area order is [Web, API], so remote-web (Web) renders first and truncates local-api (API).
    await within(urgentCol).findByTestId("board-label-card-remote-web");
    expect(within(urgentCol).queryByTestId("board-label-card-local-api")).not.toBeInTheDocument();

    const remoteSortReq = requests.find(r => r.cid === "cmp_omarchy");
    expect(remoteSortReq?.filters?.sort).toBe("label");
    expect(remoteSortReq?.filters?.label_sort_group).toBe("og-area");
    expect(remoteSortReq?.filters?.label_sort_order).toEqual(["ol-web", "ol-api"]);

    // Clicking Load more advances ONLY the limiting remote cursor (`cur-remote-2`), never `cur-local-2`.
    await user.click(within(urgentCol).getByRole("button", { name: "Load more" }));
    await within(urgentCol).findByTestId("board-label-card-local-api");
    expect(requests.some(r => r.filters?.cursor === "cur-remote-2")).toBe(true);
    expect(requests.some(r => r.filters?.cursor === "cur-local-2")).toBe(false);
    qc.clear();
  });

  it("Should respect offline eligibility on populated cache and skip incompatible or unknown catalogs", async () => {
    const localWithRelease: SessionLabelSourceCatalog = {
      ...localCatalog,
      labels: [
        ...localCatalog.labels,
        {
          id: "ll-release",
          group_id: null,
          name: "Release",
          name_key: "release",
          color: "#F97316",
          position: 0,
          archived: false,
        },
      ],
    };
    const offlinePeer = { ...omarchyCatalog, status: "offline" as const };
    const unknownOfflinePeer = { ...omarchyCatalog, revision: "", status: "offline" as const };
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => ({
      sessions: [],
      ancestors: [],
      label_catalog_revision: filters?.label_catalog_revision ?? "c1",
      page: { has_more: false, next_cursor: "", limit: 50, total: 0, unit: "thread" },
      label_buckets: [
        { label_id: "ll-urgent", total: 0 },
        { label_id: "ll-high", total: 0 },
        { label_id: "ll-normal", total: 0 },
        { label_id: null, total: 0 },
      ],
    }));

    const cachedRemoteUrgent = {
      ...card("offline-remote-1"),
      name: "Cached offline remote",
      computerId: "cmp_omarchy",
      workspace_id: "ws-remote",
      profile_name: "default",
      label_root_id: "offline-remote-1",
      session_labels: [omarchyCatalog.labels[0]!],
    };

    const seedOfflineCache = (qc: QueryClient) => {
      qc.setQueryData(
        sessionKeys
          .forComputer("cmp_omarchy")
          .catalogPage({ all_workspaces: true, all_profiles: true }),
        {
          sessions: [cachedRemoteUrgent],
          ancestors: [],
          page: { has_more: false, next_cursor: "", limit: 50, total: 1 },
        }
      );
    };

    // 1. Incompatible filter (Release only exists locally): zero remote cards shown despite populated cache.
    const qc1 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    seedOfflineCache(qc1);
    const facets1 = buildSharedLabelFacets([localWithRelease, offlinePeer]);
    const r1 = render(
      <QueryClientProvider client={qc1}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            together
            labelView={{
              ...DEFAULT_SESSION_LABEL_VIEW_STATE,
              columnGroup: groupRef,
              include: [{ computerId: "local", profileId: "default", id: "ll-release" }],
            }}
            labelSources={{
              sources: [localWithRelease, offlinePeer],
              facets: facets1,
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localWithRelease],
                [sourceCatalogKey("cmp_omarchy", "default"), offlinePeer],
              ]),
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
    await screen.findByTestId("board-label-column-ll-urgent");
    expect(screen.queryByTestId("board-label-card-offline-remote-1")).not.toBeInTheDocument();
    expect(screen.getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent("0");
    r1.unmount();
    qc1.clear();

    // 2. Unknown offline catalog (revision ""): zero remote cards shown.
    const qc2 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    seedOfflineCache(qc2);
    const facets2 = buildSharedLabelFacets([localCatalog, unknownOfflinePeer]);
    const r2 = render(
      <QueryClientProvider client={qc2}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            together
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={{
              sources: [localCatalog, unknownOfflinePeer],
              facets: facets2,
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localCatalog],
                [sourceCatalogKey("cmp_omarchy", "default"), unknownOfflinePeer],
              ]),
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
    await screen.findByTestId("board-label-column-ll-urgent");
    expect(screen.queryByTestId("board-label-card-offline-remote-1")).not.toBeInTheDocument();
    r2.unmount();
    qc2.clear();

    // 3. Matching cached control (known revision, compatible filter): cached remote card renders read-only.
    const qc3 = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    seedOfflineCache(qc3);
    const facets3 = buildSharedLabelFacets([localCatalog, offlinePeer]);
    render(
      <QueryClientProvider client={qc3}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            together
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={{
              sources: [localCatalog, offlinePeer],
              facets: facets3,
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localCatalog],
                [sourceCatalogKey("cmp_omarchy", "default"), offlinePeer],
              ]),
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
    const offlineCard = await screen.findByTestId("board-label-card-offline-remote-1");
    expect(offlineCard).toHaveAttribute("draggable", "false");
    expect(screen.queryByTestId("board-label-card-move-offline-remote-1")).not.toBeInTheDocument();
    qc3.clear();
  });

  it("Should reconcile fresh root and catalog revisions on Create and move retry without recreating the label", async () => {
    const user = userEvent.setup();
    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const omarchyRoot = {
      ...card("root-retry-fresh"),
      name: "Remote concurrent edit root",
      computerId: "cmp_omarchy",
      workspace_id: "ws-remote",
      profile_name: "default",
      label_root_id: "root-retry-fresh",
      label_revision: "r1",
      session_labels: [omarchyCatalog.labels[0]!],
    };

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const rev = filters?.label_catalog_revision ?? "c7";
      if (filters?.label_bucket === "ol-urgent") {
        return {
          sessions: [omarchyRoot],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
          label_buckets: [
            { label_id: "ol-urgent", total: 1 },
            { label_id: "ol-high", total: 0 },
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
          { label_id: "ol-urgent", total: 1 },
          { label_id: "ol-high", total: 0 },
          { label_id: null, total: 0 },
        ],
      };
    });

    const requests: Array<{ method: string; url: string; body?: unknown }> = [];
    let firstPatch = true;
    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });

    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      const body = init?.body ? JSON.parse(String(init.body)) : undefined;
      requests.push({ method, url, body });
      if (url.includes("/session-labels/edits") && method === "POST") {
        return jsonResp({
          revision: "c8",
          label: {
            id: "ol-normal",
            group_id: "og-prio",
            name: "Normal",
            name_key: "normal",
            color: "#3B82F6",
            position: 2,
            created_at: "2026-04-01T00:00:00Z",
            updated_at: "2026-04-01T00:00:00Z",
          },
        });
      }
      if (url.includes("/sessions/root-retry-fresh/labels") && method === "PATCH") {
        if (firstPatch) {
          firstPatch = false;
          return jsonResp({ code: "session_label_stale", error: "Edited concurrently" }, 409);
        }
        return jsonResp({
          session_id: "root-retry-fresh",
          label_root_id: "root-retry-fresh",
          revision: "r3",
          catalog_revision: "c9",
          label_ids: ["ol-normal", "ol-other-cat"],
        });
      }
      // Fresh GET reads triggered by Retry after concurrent edit r1 -> r2 and catalog c8 -> c9.
      if (url.includes("/sessions/root-retry-fresh/labels") && method === "GET") {
        return jsonResp({
          root_id: "root-retry-fresh",
          revision: "r2",
          catalog_revision: "c9",
          label_ids: ["ol-urgent", "ol-other-cat"],
        });
      }
      if (url.includes("/session-labels") && method === "GET") {
        return jsonResp({
          revision: "c9",
          groups: omarchyCatalog.groups,
          labels: [
            ...omarchyCatalog.labels,
            {
              id: "ol-normal",
              group_id: "og-prio",
              name: "Normal",
              name_key: "normal",
              color: "#3B82F6",
              position: 2,
              archived: false,
            },
          ],
        });
      }
      if (url.includes("/profiles")) return jsonResp([]);
      if (url.includes("/agents/instances")) return jsonResp({ instances: [] });
      return jsonResp({});
    });
    onTestFinished(() => fetchMock.mockRestore());

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId="cmp_omarchy"
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={{
              sources: [localCatalog, omarchyCatalog],
              facets,
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localCatalog],
                [sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog],
              ]),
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

    const moveBtn = await screen.findByTestId("board-label-card-move-root-retry-fresh");
    moveBtn.focus();
    await user.keyboard("{Enter}");
    await user.click(
      await screen.findByTestId("board-label-card-move-root-retry-fresh-to-ll-normal")
    );
    await user.click(await screen.findByRole("button", { name: /Create and move/i }));
    await screen.findByText(/Normal was created on omarchy, but assigning it failed/i);

    await user.click(screen.getByRole("button", { name: /Retry assignment/i }));
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: /Retry assignment/i })).not.toBeInTheDocument()
    );

    // Exactly ONE create POST; second PATCH uses refreshed root revision r2 and catalog revision c9.
    expect(requests.filter(r => r.method === "POST")).toHaveLength(1);
    const patches = requests.filter(r => r.method === "PATCH");
    expect(patches).toHaveLength(2);
    expect(patches[1]?.body).toEqual({
      expected_revision: "r2",
      catalog_revision: "c9",
      add: ["ol-normal"],
    });
    qc.clear();
  });

  it("Should sum missing-axis peer totals into No Priority even when collapsed and skip confirmed-empty column queries", async () => {
    const manyLabels = Array.from({ length: 100 }, (_, index) => ({
      id: `ll-opt-${index}`,
      group_id: "lg-prio",
      name: `Option ${index}`,
      name_key: `option-${index}`,
      color: "#3B82F6",
      position: index,
      archived: false,
    }));
    const localMany = { ...localCatalog, labels: manyLabels };
    const peerNoAxis = {
      ...omarchyCatalog,
      groups: [],
      labels: [],
    };
    const facets = buildSharedLabelFacets([localMany, peerNoAxis]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const pageCalls: Array<{ cid?: string; limit?: number; bucket?: string }> = [];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      pageCalls.push({ cid, limit: filters?.limit, bucket: filters?.label_bucket });
      const rev = filters?.label_catalog_revision ?? (cid === "cmp_omarchy" ? "c7" : "c1");
      if (cid === "cmp_omarchy") {
        return {
          sessions:
            filters?.limit === 1
              ? []
              : [
                  { ...card("peer-u1"), computerId: "cmp_omarchy", label_root_id: "peer-u1" },
                  { ...card("peer-u2"), computerId: "cmp_omarchy", label_root_id: "peer-u2" },
                ],
          ancestors: [],
          label_catalog_revision: rev,
          page: {
            has_more: false,
            next_cursor: "",
            limit: filters?.limit ?? 50,
            total: 2,
            unit: "thread",
          },
        };
      }
      return {
        sessions: [],
        ancestors: [],
        label_catalog_revision: rev,
        page: {
          has_more: false,
          next_cursor: "",
          limit: filters?.limit ?? 50,
          total: 0,
          unit: "thread",
        },
        label_buckets: [
          ...manyLabels.map(label => ({ label_id: label.id, total: 0 })),
          { label_id: null, total: 0 },
        ],
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            together
            labelView={{
              ...DEFAULT_SESSION_LABEL_VIEW_STATE,
              columnGroup: groupRef,
              folds: { [sessionLabelFoldKey("board-column", groupRef, null)]: true },
            }}
            labelSources={{
              sources: [localMany, peerNoAxis],
              facets,
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localMany],
                [sourceCatalogKey("cmp_omarchy", "default"), peerNoAxis],
              ]),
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

    // Missing column shows exact count 2 even while collapsed, and all 100 drop targets render.
    const noneCol = await screen.findByTestId("board-label-column-none");
    await waitFor(() => expect(noneCol).toHaveTextContent("2"));
    expect(screen.getByTestId("board-label-column-ll-opt-0")).toBeInTheDocument();
    expect(screen.getByTestId("board-label-column-ll-opt-99")).toBeInTheDocument();

    // Only the 2 head reads (limit=1) ran; zero full-page column reads fired for the 100 confirmed-empty options!
    const fullColumnCalls = pageCalls.filter(call => call.limit !== 1);
    expect(fullColumnCalls).toHaveLength(0);
    qc.clear();
  });

  it("Should reject legacy responses missing label_root_id and surface distinct Retry notice for failed label catalogs", async () => {
    const user = userEvent.setup();
    const erroredPeer = {
      ...omarchyCatalog,
      status: "error" as const,
      error: "503 Service Unavailable",
    };
    const facets = buildSharedLabelFacets([localCatalog]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const retrySource = vi.fn();

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      const rev = filters?.label_catalog_revision ?? "c1";
      if (filters?.limit === 1) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: { has_more: false, next_cursor: "", limit: 1, total: 1, unit: "thread" },
          label_buckets: [
            { label_id: "ll-urgent", total: 1 },
            { label_id: "ll-high", total: 0 },
            { label_id: "ll-normal", total: 0 },
            { label_id: null, total: 0 },
          ],
        };
      }
      // Malformed legacy 200 response missing label_root_id on a child row!
      return {
        sessions: [{ ...card("legacy-child-without-root"), name: "Should not become card" }],
        ancestors: [],
        label_catalog_revision: rev,
        page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            together
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={
              {
                sources: [localCatalog, erroredPeer],
                facets,
                bySourceKey: new Map([
                  [sourceCatalogKey("local", "default"), localCatalog],
                  [sourceCatalogKey("cmp_omarchy", "default"), erroredPeer],
                ]),
                isLoading: false,
                hasAnySupportedSource: true,
                allUnsupported: false,
                confirmedGroupInvalidation: () => ({ invalid: false }),
                retrySource,
              } as unknown as Parameters<typeof SessionsBoardLabelColumns>[0]["labelSources"]
            }
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const errBanner = await screen.findByTestId("board-label-source-error");
    expect(errBanner).toHaveTextContent(/omarchy/i);
    await user.click(within(errBanner).getByRole("button", { name: "Retry" }));
    expect(retrySource).toHaveBeenCalledWith(sourceCatalogKey("cmp_omarchy", "default"));

    // Legacy child row missing label_root_id is rejected (never promoted to root card).
    await waitFor(() =>
      expect(
        screen.queryByTestId("board-label-card-legacy-child-without-root")
      ).not.toBeInTheDocument()
    );
    expect(await screen.findByText(/Couldn’t load Urgent/i)).toBeInTheDocument();
    qc.clear();
  });

  it("Should send zero writes on Create and move retry when fresh snapshot fails or created label moved out of group", async () => {
    const user = userEvent.setup();
    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const omarchyRoot = {
      ...card("root-retry-refuse"),
      name: "Remote refused retry root",
      computerId: "cmp_omarchy",
      workspace_id: "ws-remote",
      profile_name: "default",
      label_root_id: "root-retry-refuse",
      label_revision: "r1",
      session_labels: [omarchyCatalog.labels[0]!],
    };

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => ({
      sessions: filters?.label_bucket === "ol-urgent" ? [omarchyRoot] : [],
      ancestors: [],
      label_catalog_revision: filters?.label_catalog_revision ?? "c7",
      page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
      label_buckets: [
        { label_id: "ol-urgent", total: 1 },
        { label_id: "ol-high", total: 0 },
        { label_id: null, total: 0 },
      ],
    }));

    const requests: Array<{ method: string; url: string }> = [];
    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });

    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
      const url =
        typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
      const method = (init?.method ?? "GET").toUpperCase();
      requests.push({ method, url });
      if (url.includes("/session-labels/edits") && method === "POST") {
        return jsonResp({
          revision: "c8",
          label: {
            id: "ol-normal",
            group_id: "og-prio",
            name: "Normal",
            name_key: "normal",
            color: "#3B82F6",
            position: 2,
            archived: false,
          },
        });
      }
      if (url.includes("/sessions/root-retry-refuse/labels") && method === "PATCH") {
        return jsonResp({ code: "session_label_stale", error: "Temporary conflict" }, 409);
      }
      if (url.includes("/sessions/root-retry-refuse/labels") && method === "GET") {
        return jsonResp({
          root_id: "root-retry-refuse",
          revision: "r2",
          catalog_revision: "c9",
          label_ids: ["ol-urgent"],
        });
      }
      if (url.includes("/session-labels") && method === "GET") {
        return jsonResp({
          revision: "c9",
          groups: omarchyCatalog.groups,
          labels: [
            ...omarchyCatalog.labels,
            {
              id: "ol-normal",
              group_id: "og-other",
              name: "Normal",
              name_key: "normal",
              color: "#3B82F6",
              position: 0,
              archived: false,
            },
          ],
        });
      }
      if (url.includes("/profiles")) return jsonResp([]);
      if (url.includes("/agents/instances")) return jsonResp({ instances: [] });
      return jsonResp({});
    });
    onTestFinished(() => fetchMock.mockRestore());

    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId="cmp_omarchy"
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={{
              sources: [localCatalog, omarchyCatalog],
              facets,
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localCatalog],
                [sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog],
              ]),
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

    const moveBtn = await screen.findByTestId("board-label-card-move-root-retry-refuse");
    moveBtn.focus();
    await user.keyboard("{Enter}");
    await user.click(
      await screen.findByTestId("board-label-card-move-root-retry-refuse-to-ll-normal")
    );
    await user.click(await screen.findByRole("button", { name: /Create and move/i }));
    await screen.findByText(/Normal was created on omarchy, but assigning it failed/i);

    const postsBeforeRetry = requests.filter(r => r.method === "POST").length;
    const patchesBeforeRetry = requests.filter(r => r.method === "PATCH").length;
    await user.click(screen.getByRole("button", { name: /Retry assignment/i }));
    await screen.findByText(/moved out of Priority on omarchy/i);
    expect(requests.filter(r => r.method === "POST")).toHaveLength(postsBeforeRetry);
    expect(requests.filter(r => r.method === "PATCH")).toHaveLength(patchesBeforeRetry);
    qc.clear();
  });

  it("Should drop failed label profile from merge and counts on page-2 failure, rebuild from page 1 on Retry, and purge stale rows on 403", async () => {
    const user = userEvent.setup();
    const unmatchedPeer: SessionLabelSourceCatalog = {
      ...omarchyCatalog,
      computerId: "cmp_unmatched",
      computerName: "unmatched-box",
      revision: "c5",
      archivedLabelsStatus: "verified",
      archivedLabelsRevision: "c5",
    };
    const facets = buildSharedLabelFacets([localCatalog, omarchyCatalog, unmatchedPeer]);
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };

    const calls: Array<{ cid?: string; cursor?: string; limit?: number }> = [];
    let remotePage1Mode: "ok" | "deny403" = "ok";
    let remotePage2Mode: "fail503" | "ok" = "fail503";

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      calls.push({ cid, cursor: filters?.cursor, limit: filters?.limit });
      const rev = filters?.label_catalog_revision ?? (cid === "cmp_omarchy" ? "c7" : "c1");
      if (filters?.limit === 1) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: {
            has_more: false,
            next_cursor: "",
            limit: 1,
            total: cid === "cmp_omarchy" ? 2 : 1,
            unit: "thread",
          },
          label_buckets:
            cid === "cmp_omarchy"
              ? [
                  { label_id: "ol-urgent", total: 2 },
                  { label_id: "ol-high", total: 0 },
                  { label_id: null, total: 0 },
                ]
              : [
                  { label_id: "ll-urgent", total: 1 },
                  { label_id: "ll-high", total: 0 },
                  { label_id: "ll-normal", total: 0 },
                  { label_id: null, total: 0 },
                ],
        };
      }
      if (cid === "cmp_omarchy") {
        if (filters?.cursor === "cur-omarchy-2") {
          if (remotePage2Mode === "fail503") {
            throw Object.assign(new Error("Temporary 503"), { status: 503 });
          }
          return {
            sessions: [
              {
                ...card("remote-u2"),
                name: "Remote urgent 2",
                updated_at: "2026-04-17T14:00:00Z",
                computerId: "cmp_omarchy",
                label_root_id: "remote-u2",
                session_labels: [omarchyCatalog.labels[0]!],
              },
            ],
            ancestors: [],
            label_catalog_revision: rev,
            page: { has_more: false, next_cursor: "", limit: 50, total: 2, unit: "thread" },
          };
        }
        if (remotePage1Mode === "deny403") {
          throw Object.assign(new Error("Forbidden"), {
            status: 403,
            code: "session_label_forbidden",
          });
        }
        return {
          sessions: [
            {
              ...card("remote-u1"),
              name: "Remote urgent 1",
              updated_at: "2026-04-17T15:00:00Z",
              computerId: "cmp_omarchy",
              label_root_id: "remote-u1",
              session_labels: [omarchyCatalog.labels[0]!],
            },
          ],
          ancestors: [],
          label_catalog_revision: rev,
          label_buckets: [
            { label_id: "ol-urgent", total: 2 },
            { label_id: "ol-high", total: 0 },
            { label_id: null, total: 0 },
          ],
          page: {
            has_more: true,
            next_cursor: "cur-omarchy-2",
            limit: 50,
            total: 2,
            unit: "thread",
          },
        };
      }
      return {
        sessions: [
          {
            ...card("local-u1"),
            name: "Local urgent 1",
            updated_at: "2026-04-18T16:00:00Z",
            label_root_id: "local-u1",
            session_labels: [localCatalog.labels[0]!],
          },
        ],
        ancestors: [],
        label_catalog_revision: rev,
        label_buckets: [
          { label_id: "ll-urgent", total: 1 },
          { label_id: "ll-high", total: 0 },
          { label_id: "ll-normal", total: 0 },
          { label_id: null, total: 0 },
        ],
        page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "project", workspaceId: "ws-local" }}
            lens={{ profile: "default" }}
            together
            matchedWorkspaceIdsByComputer={
              new Map([
                ["cmp_omarchy", ["ws-remote"]],
                ["cmp_unmatched", []],
              ])
            }
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={{
              sources: [localCatalog, omarchyCatalog, unmatchedPeer],
              facets,
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localCatalog],
                [sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog],
                [sourceCatalogKey("cmp_unmatched", "default"), unmatchedPeer],
              ]),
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

    const urgentCol = await screen.findByTestId("board-label-column-ll-urgent");
    await within(urgentCol).findByTestId("board-label-card-local-u1");
    await within(urgentCol).findByTestId("board-label-card-remote-u1");
    expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
      "3"
    );

    // 1. Page 2 fails with 503: failed profile is removed from live merge AND live count (3 -> 1), healthy sibling stays.
    await user.click(within(urgentCol).getByRole("button", { name: "Load more" }));
    const partialErr = await within(urgentCol).findByTestId(
      "board-label-column-partial-error-ll-urgent"
    );
    expect(partialErr).toHaveTextContent(/omarchy/i);
    expect(within(urgentCol).getByTestId("board-label-card-local-u1")).toBeInTheDocument();
    expect(within(urgentCol).queryByTestId("board-label-card-remote-u1")).not.toBeInTheDocument();
    expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
      "1"
    );

    // 2. Retry rebuilds ONLY the failed remote profile from page 1 (cursor: undefined) — zero calls to healthy local or excluded peer, no stale cursor replay!
    calls.length = 0;
    remotePage2Mode = "ok";
    await user.click(within(partialErr).getByRole("button", { name: "Retry" }));
    await within(urgentCol).findByTestId("board-label-card-remote-u1");
    expect(calls).toEqual([{ cid: "cmp_omarchy", cursor: undefined, limit: 50 }]);
    expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
      "3"
    );

    // 3. Access revoked (403) on refresh: stale remote rows purged, count drops 3 -> 1, denied notice has NO Retry button, healthy local stays!
    remotePage1Mode = "deny403";
    await act(async () => {
      await qc.refetchQueries({
        queryKey: sessionKeys.forComputer("cmp_omarchy").lists(),
      });
    });
    const deniedNotice = await within(urgentCol).findByTestId(
      "board-label-column-denied-ll-urgent"
    );
    expect(deniedNotice).toHaveTextContent(/omarchy/i);
    expect(within(urgentCol).queryByRole("button", { name: "Retry" })).not.toBeInTheDocument();
    expect(within(urgentCol).queryByTestId("board-label-card-remote-u1")).not.toBeInTheDocument();
    expect(within(urgentCol).getByTestId("board-label-card-local-u1")).toBeInTheDocument();
    expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
      "1"
    );
    qc.clear();
  });

  it("Should gate Create and move preflight via real useSessionLabelSources archive verification", async () => {
    const jsonResp = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), {
        status,
        headers: { "content-type": "application/json" },
      });
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const omarchyRoot = {
      ...card("root-preflight"),
      name: "Remote preflight session",
      computerId: "cmp_omarchy",
      workspace_id: "ws-remote",
      profile_name: "default",
      label_root_id: "root-preflight",
      label_revision: "r1",
      session_labels: [omarchyCatalog.labels[0]!],
    };
    const multiSources = [
      {
        key: "local" as const,
        name: "This computer",
        isLocal: true,
        read: "ok" as const,
        canOperate: true,
        profiles: [{ name: "default", display_name: "Default" }],
        computer: {
          id: "local",
          name: "This computer",
          platform: "darwin",
          status: "connected",
        },
      },
      {
        key: "cmp_omarchy" as const,
        name: "omarchy",
        isLocal: false,
        read: "ok" as const,
        canOperate: true,
        profiles: [{ name: "default", display_name: "Default" }],
        computer: {
          id: "cmp_omarchy",
          name: "omarchy",
          platform: "linux",
          status: "connected",
        },
      },
    ];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => ({
      sessions: cid === "cmp_omarchy" && filters?.label_bucket === "ol-urgent" ? [omarchyRoot] : [],
      ancestors: [],
      label_catalog_revision:
        filters?.label_catalog_revision ?? (cid === "cmp_omarchy" ? "c7" : "c1"),
      page: {
        has_more: false,
        next_cursor: "",
        limit: 50,
        total: cid === "cmp_omarchy" ? 1 : 0,
        unit: "thread",
      },
      label_buckets:
        cid === "cmp_omarchy"
          ? [
              { label_id: "ol-urgent", total: 1 },
              { label_id: "ol-high", total: 0 },
              { label_id: null, total: 0 },
            ]
          : [
              { label_id: "ll-urgent", total: 0 },
              { label_id: "ll-high", total: 0 },
              { label_id: "ll-normal", total: 0 },
              { label_id: null, total: 0 },
            ],
    }));

    const runPreflight = async (
      archivedResponse: () => Response
    ): Promise<ReturnType<typeof planBoardLabelDrop>> => {
      let capturedPlan: ReturnType<typeof planBoardLabelDrop> | null = null;
      const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementation(async input => {
        const url =
          typeof input === "string" ? input : input instanceof Request ? input.url : String(input);
        const isRemote = url.includes("/c/cmp_omarchy/");
        if (url.includes("/profiles"))
          return jsonResp([{ name: "default", display_name: "Default" }]);
        if (url.includes("/session-labels") && url.includes("archived=true")) {
          return isRemote
            ? archivedResponse()
            : jsonResp({
                revision: "c1",
                groups: localCatalog.groups,
                labels: [],
                page: { has_more: false, limit: 100 },
              });
        }
        if (url.includes("/session-labels")) {
          return isRemote
            ? jsonResp({
                revision: "c7",
                groups: omarchyCatalog.groups,
                labels: omarchyCatalog.labels,
              })
            : jsonResp({
                revision: "c1",
                groups: localCatalog.groups,
                labels: localCatalog.labels,
              });
        }
        return jsonResp({});
      });

      const Probe = () => {
        const labelView = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef };
        const sources = useSessionLabelSources({
          multiSources: multiSources as never,
          labelView,
        });
        const facet = sources.facets.find(f => f.group?.name_key === "priority");
        const remoteSrc = sources.bySourceKey.get(sourceCatalogKey("cmp_omarchy", "default"));
        if (facet && remoteSrc && remoteSrc.status === "ok") {
          const cols = buildBoardLabelColumns({ facet, groupRef });
          const normalCol = cols.find(col => col.label === "Normal");
          if (normalCol) {
            capturedPlan = planBoardLabelDrop({
              card: omarchyRoot,
              cardComputerId: "cmp_omarchy",
              cardProfileId: "default",
              sourceCatalog: remoteSrc,
              destinationGroupFacet: facet,
              targetColumn: normalCol,
              offline: false,
              canOperate: true,
            });
          }
        }
        return <div data-testid="preflight-kind">{capturedPlan?.kind ?? "pending"}</div>;
      };

      const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
      const view = render(
        <QueryClientProvider client={qc}>
          <Probe />
        </QueryClientProvider>
      );
      try {
        await waitFor(() => expect(capturedPlan).not.toBeNull());
        // Let archived verification settle when enabled.
        await waitFor(() => expect(qc.isFetching()).toBe(0));
        return capturedPlan!;
      } finally {
        view.unmount();
        qc.clear();
        fetchMock.mockRestore();
      }
    };

    // 1. Active-only response on archived=true (missing page.has_more) NEVER enables Create and move.
    const activeOnlyPlan = await runPreflight(() =>
      jsonResp({ revision: "c7", groups: omarchyCatalog.groups, labels: omarchyCatalog.labels })
    );
    expect(activeOnlyPlan.kind).toBe("refuse");

    // 2. Verified archived catalog matching owner revision c7 enables Create and move.
    const verifiedPlan = await runPreflight(() =>
      jsonResp({
        revision: "c7",
        groups: omarchyCatalog.groups,
        labels: [],
        page: { has_more: false, limit: 100 },
      })
    );
    expect(verifiedPlan.kind).toBe("remote_create");

    // 3. Verified archived catalog with archived duplicate "Normal" in og-prio blocks Create and move.
    const archivedDupPlan = await runPreflight(() =>
      jsonResp({
        revision: "c7",
        groups: omarchyCatalog.groups,
        labels: [
          {
            id: "ol-normal-arch",
            group_id: "og-prio",
            name: "Normal",
            name_key: "normal",
            color: "#3B82F6",
            position: 2,
            archived: true,
          },
        ],
        page: { has_more: false, limit: 100 },
      })
    );
    expect(archivedDupPlan.kind).toBe("refuse");
  });

  it("Should permanently reset label-column cursors on A->B->A, unmount failed page-2 cursors, gate deferred Retry, and recover on byte-identical page-1 data", async () => {
    const user = userEvent.setup();
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const localRoot = {
      ...card("local-urgent-1"),
      name: "Local Urgent",
      updated_at: "2026-04-18T16:00:00Z",
      label_root_id: "local-urgent-1",
      label_revision: "r1",
      session_labels: [localCatalog.labels[0]!],
    };
    const peerRoot1 = {
      ...card("peer-urgent-1"),
      name: "Peer Urgent Page 1",
      updated_at: "2026-04-17T15:00:00Z",
      computerId: "cmp_omarchy",
      label_root_id: "peer-urgent-1",
      label_revision: "r2",
      session_labels: [omarchyCatalog.labels[0]!],
    };
    const peerRoot2 = {
      ...card("peer-urgent-2"),
      name: "Peer Urgent Page 2",
      updated_at: "2026-04-16T14:00:00Z",
      computerId: "cmp_omarchy",
      label_root_id: "peer-urgent-2",
      label_revision: "r3",
      session_labels: [omarchyCatalog.labels[0]!],
    };

    const peerPage1Json = JSON.stringify({
      sessions: [peerRoot1],
      ancestors: [],
      label_catalog_revision: "c7",
      label_buckets: [
        { label_id: "ol-urgent", total: 2 },
        { label_id: "ol-high", total: 0 },
        { label_id: null, total: 0 },
      ],
      page: { has_more: true, next_cursor: "cur-peer-2", limit: 50, total: 2, unit: "thread" },
    });

    let peerPage2Requests = 0;
    let failPeerPage1 = false;
    let failPeerPage2 = true;
    let releaseRetry: (() => void) | null = null;
    let failRetry = false;
    let deferRetry = false;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const isRemote = cid === "cmp_omarchy";
      const rev = isRemote ? omarchyCatalog.revision : localCatalog.revision;
      const remoteBuckets = [
        { label_id: "ol-urgent", total: 2 },
        { label_id: "ol-high", total: 0 },
        { label_id: null, total: 0 },
      ];
      const localBuckets = [
        { label_id: "ll-urgent", total: 1 },
        { label_id: "ll-high", total: 0 },
        { label_id: "ll-normal", total: 0 },
        { label_id: null, total: 0 },
      ];
      if (filters?.limit === 1) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          page: {
            has_more: false,
            next_cursor: "",
            limit: 1,
            total: isRemote ? 2 : 1,
            unit: "thread",
          },
          label_buckets: isRemote ? remoteBuckets : localBuckets,
        };
      }
      if (!isRemote) {
        return {
          sessions: filters?.label_bucket === "ll-urgent" ? [localRoot] : [],
          ancestors: [],
          label_catalog_revision: rev,
          label_buckets: localBuckets,
          page: {
            has_more: false,
            next_cursor: "",
            limit: 50,
            total: filters?.label_bucket === "ll-urgent" ? 1 : 0,
            unit: "thread",
          },
        };
      }
      if (filters?.cursor === "cur-peer-2") {
        peerPage2Requests += 1;
        if (failPeerPage2) {
          throw Object.assign(new Error("Peer page 2 unavailable"), { status: 503 });
        }
        return {
          sessions: [peerRoot2],
          ancestors: [],
          label_catalog_revision: "c7",
          label_buckets: remoteBuckets,
          page: { has_more: false, next_cursor: "", limit: 50, total: 2, unit: "thread" },
        };
      }
      if (deferRetry && filters?.label_bucket === "ol-urgent") {
        await new Promise<void>(resolve => {
          releaseRetry = resolve;
        });
        if (failRetry) {
          throw Object.assign(new Error("Peer retry failed"), { status: 503 });
        }
      }
      if (failPeerPage1 && filters?.label_bucket === "ol-urgent") {
        throw Object.assign(new Error("Peer still unavailable"), { status: 503 });
      }
      return filters?.label_bucket === "ol-urgent"
        ? JSON.parse(peerPage1Json)
        : {
            sessions: [],
            ancestors: [],
            label_catalog_revision: "c7",
            label_buckets: remoteBuckets,
            page: { has_more: false, next_cursor: "", limit: 50, total: 0, unit: "thread" },
          };
    });

    const labelSources = {
      sources: [localCatalog, omarchyCatalog],
      facets: buildSharedLabelFacets([localCatalog, omarchyCatalog]),
      bySourceKey: new Map([
        [sourceCatalogKey("local", "default"), localCatalog],
        [sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog],
      ]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const viewA = { ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef };
    const viewB = {
      ...DEFAULT_SESSION_LABEL_VIEW_STATE,
      columnGroup: groupRef,
      exclude: [{ computerId: "local" as const, profileId: "default", id: "ll-high" }],
    };

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const renderView = (labelView: typeof viewA) => (
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            together
            labelView={labelView}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const { rerender } = render(renderView(viewA));

    const urgentCol = await screen.findByTestId("board-label-column-ll-urgent");
    await waitFor(() => {
      expect(within(urgentCol).getByText("Local Urgent")).toBeInTheDocument();
      expect(within(urgentCol).getByText("Peer Urgent Page 1")).toBeInTheDocument();
      expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
        "3"
      );
    });

    // Trigger page 2 on peer -> 503 removes peer card + count immediately and unmounts cur-peer-2.
    await user.click(within(urgentCol).getByRole("button", { name: /Load more/i }));
    await waitFor(() => {
      expect(within(urgentCol).queryByText("Peer Urgent Page 1")).not.toBeInTheDocument();
      expect(within(urgentCol).getByText("Local Urgent")).toBeInTheDocument();
      expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
        "1"
      );
      expect(within(urgentCol).getByRole("button", { name: /^Retry$/i })).toBeInTheDocument();
    });
    const requestsAfterFail = peerPage2Requests;

    // Manual setQueryData with stale page-1 payload must NEVER clear the gated failure.
    const peerHeadQuery = qc
      .getQueryCache()
      .getAll()
      .find(
        q =>
          JSON.stringify(q.queryKey).includes("cmp_omarchy") &&
          JSON.stringify(q.queryKey).includes("ol-urgent") &&
          !JSON.stringify(q.queryKey).includes("cur-peer-2")
      );
    expect(peerHeadQuery).toBeDefined();
    act(() => {
      qc.setQueryData(peerHeadQuery!.queryKey, JSON.parse(peerPage1Json));
    });
    expect(within(urgentCol).queryByText("Peer Urgent Page 1")).not.toBeInTheDocument();

    // Background invalidateQueries while peer is still failing must NEVER replay failed cur-peer-2 or leak peer-urgent-1 back.
    failPeerPage1 = true;
    await act(async () => {
      await qc.invalidateQueries();
    });
    failPeerPage1 = false;
    expect(peerPage2Requests).toBe(requestsAfterFail);
    const failedCursorQueries = qc
      .getQueryCache()
      .getAll()
      .filter(q => JSON.stringify(q.queryKey).includes("cur-peer-2"));
    expect(failedCursorQueries.every(q => q.getObserversCount() === 0)).toBe(true);
    expect(within(urgentCol).queryByText("Peer Urgent Page 1")).not.toBeInTheDocument();

    // Deferred Retry hitting a second 503 hides stale peer-urgent-1 while pending and after failure.
    deferRetry = true;
    failRetry = true;
    await user.click(within(urgentCol).getByRole("button", { name: /^Retry$/i }));
    await waitFor(() => expect(releaseRetry).not.toBeNull());
    expect(within(urgentCol).queryByText("Peer Urgent Page 1")).not.toBeInTheDocument();
    expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
      "1"
    );

    act(() => releaseRetry?.());
    await waitFor(() => {
      expect(within(urgentCol).queryByText("Peer Urgent Page 1")).not.toBeInTheDocument();
      expect(within(urgentCol).getByRole("button", { name: /^Retry$/i })).toBeInTheDocument();
    });

    // Next Retry returns byte-identical JSON -> cleanly recovers Peer Urgent Page 1 and count 3!
    releaseRetry = null;
    failRetry = false;
    await user.click(within(urgentCol).getByRole("button", { name: /^Retry$/i }));
    await waitFor(() => expect(releaseRetry).not.toBeNull());
    expect(within(urgentCol).queryByText("Peer Urgent Page 1")).not.toBeInTheDocument();
    act(() => releaseRetry?.());
    await waitFor(() => {
      expect(within(urgentCol).getByText("Peer Urgent Page 1")).toBeInTheDocument();
      expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
        "3"
      );
    });

    // Load page 2 cleanly, then flip filter A -> B -> A (same revision) -> cur-peer-2 must NEVER resurrect.
    deferRetry = false;
    failPeerPage2 = false;
    await user.click(within(urgentCol).getByRole("button", { name: /Load more/i }));
    await waitFor(() => {
      expect(within(urgentCol).getByText("Peer Urgent Page 2")).toBeInTheDocument();
    });
    const page2CountBeforeFlip = peerPage2Requests;
    rerender(renderView(viewB));
    rerender(renderView(viewA));
    await waitFor(() => {
      expect(within(urgentCol).getByText("Peer Urgent Page 1")).toBeInTheDocument();
      expect(within(urgentCol).queryByText("Peer Urgent Page 2")).not.toBeInTheDocument();
    });
    expect(peerPage2Requests).toBe(page2CountBeforeFlip);
  });

  it("Should forward effective non-label sort (Name) to label column queries and reset cursors when switching sort after pagination", async () => {
    const user = userEvent.setup();
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const alphaOlder = {
      ...card("local-alpha"),
      name: "Alpha older",
      updated_at: "2026-04-01T10:00:00Z",
      label_root_id: "local-alpha",
      label_revision: "r1",
      session_labels: [localCatalog.labels[0]!],
    };
    const zuluNewer = {
      ...card("local-zulu"),
      name: "Zulu newer",
      updated_at: "2026-04-10T10:00:00Z",
      label_root_id: "local-zulu",
      label_revision: "r2",
      session_labels: [localCatalog.labels[0]!],
    };

    const requests: Array<{ sort?: string; cursor?: string; limit?: number }> = [];
    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      requests.push({ sort: filters?.sort, cursor: filters?.cursor, limit: filters?.limit });
      const buckets = [
        { label_id: "ll-urgent", total: 2 },
        { label_id: "ll-high", total: 0 },
        { label_id: "ll-normal", total: 0 },
        { label_id: null, total: 0 },
      ];
      if (filters?.limit === 1) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: localCatalog.revision,
          label_buckets: buckets,
          page: { has_more: false, next_cursor: "", limit: 1, total: 2, unit: "thread" },
        };
      }
      if (filters?.label_bucket !== "ll-urgent") {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: localCatalog.revision,
          label_buckets: buckets,
          page: { has_more: false, next_cursor: "", limit: 50, total: 0, unit: "thread" },
        };
      }
      if (filters?.sort === "name") {
        return {
          sessions: [alphaOlder, zuluNewer],
          ancestors: [],
          label_catalog_revision: localCatalog.revision,
          label_buckets: buckets,
          page: { has_more: false, next_cursor: "", limit: 50, total: 2, unit: "thread" },
        };
      }
      if (filters?.cursor === "cur-recent-2") {
        return {
          sessions: [alphaOlder],
          ancestors: [],
          label_catalog_revision: localCatalog.revision,
          label_buckets: buckets,
          page: { has_more: false, next_cursor: "", limit: 50, total: 2, unit: "thread" },
        };
      }
      return {
        sessions: [zuluNewer],
        ancestors: [],
        label_catalog_revision: localCatalog.revision,
        label_buckets: buckets,
        page: { has_more: true, next_cursor: "cur-recent-2", limit: 50, total: 2, unit: "thread" },
      };
    });

    const labelSources = {
      sources: [localCatalog],
      facets: buildSharedLabelFacets([localCatalog]),
      bySourceKey: new Map([[sourceCatalogKey("local", "default"), localCatalog]]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const renderBoard = (boardSort: "last_activity" | "name") => (
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            boardSort={boardSort}
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const { rerender } = render(renderBoard("last_activity"));
    const urgentCol = await screen.findByTestId("board-label-column-ll-urgent");
    await waitFor(() => {
      expect(within(urgentCol).getByText("Zulu newer")).toBeInTheDocument();
    });
    // Advance pagination under last_activity.
    await user.click(within(urgentCol).getByRole("button", { name: /Load more/i }));
    await waitFor(() => {
      expect(within(urgentCol).getByText("Alpha older")).toBeInTheDocument();
    });
    const cursorReqsBeforeSwitch = requests.filter(r => r.cursor === "cur-recent-2").length;
    expect(cursorReqsBeforeSwitch).toBe(1);

    // Switch boardSort to "name" -> must send sort="name", order Alpha before Zulu, and NEVER replay cur-recent-2.
    rerender(renderBoard("name"));
    await waitFor(() => {
      const cards = within(urgentCol).getAllByTestId(/^board-label-card-local-/);
      expect(cards.map(el => el.getAttribute("data-testid"))).toEqual([
        "board-label-card-local-alpha",
        "board-label-card-local-zulu",
      ]);
    });
    expect(requests.some(r => r.sort === "name" && r.cursor === "cur-recent-2")).toBe(false);
    expect(requests.some(r => r.sort === "name" && r.cursor === undefined && r.limit === 50)).toBe(
      true
    );
  });

  it("Should hide label column count instead of displaying cached roots.length when offline in open and folded states", async () => {
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const offlinePeer: SessionLabelSourceCatalog = {
      ...omarchyCatalog,
      status: "offline",
    };
    const cachedPeerRoot = {
      ...card("offline-high-1"),
      name: "Cached Offline High",
      computerId: "cmp_omarchy",
      label_root_id: "offline-high-1",
      label_revision: "r1",
      session_labels: [omarchyCatalog.labels[1]!],
    };

    const labelSources = {
      sources: [localCatalog, offlinePeer],
      facets: buildSharedLabelFacets([localCatalog, offlinePeer]),
      bySourceKey: new Map([
        [sourceCatalogKey("local", "default"), localCatalog],
        [sourceCatalogKey("cmp_omarchy", "default"), offlinePeer],
      ]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    // Seed cached thread page for offline peer's High bucket.
    qc.setQueryData(
      sessionCatalogPageQueryOptions(
        {
          all_workspaces: true,
          profile: "default",
          include_labels: true,
          label_catalog_revision: "c7",
          label_view: "threads",
          label_group_by: "og-prio",
          label_bucket: "ol-high",
          sort: "last_activity",
          limit: 50,
        },
        undefined,
        "cmp_omarchy"
      ).queryKey,
      {
        sessions: [cachedPeerRoot],
        ancestors: [],
        label_catalog_revision: "c7",
        label_buckets: [
          { label_id: "ol-urgent", total: 0 },
          { label_id: "ol-high", total: 1 },
          { label_id: null, total: 0 },
        ],
        page: { has_more: false, next_cursor: "", limit: 50, total: 1, unit: "thread" },
      }
    );

    const openRender = render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId="cmp_omarchy"
            bandComputerId="cmp_omarchy"
            offline
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const highCol = await screen.findByTestId("board-label-column-ol-high");
    expect(within(highCol).getByText("Cached Offline High")).toBeInTheDocument();
    // Offline band must NEVER show cached roots.length (1) as an exact count.
    expect(within(highCol).queryByTestId("board-label-column-count-ol-high")).toBeNull();
    openRender.unmount();

    // Folded offline band also omits count.
    const foldKey = `board-column:local:default:lg-prio:ol-high:cmp_omarchy`;
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId="cmp_omarchy"
            bandComputerId="cmp_omarchy"
            offline
            labelView={{
              ...DEFAULT_SESSION_LABEL_VIEW_STATE,
              columnGroup: groupRef,
              folds: { [foldKey]: true },
            }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const foldedHighCol = await screen.findByTestId("board-label-column-ol-high");
    expect(within(foldedHighCol).queryByTestId("board-label-column-count-ol-high")).toBeNull();
  });

  it("Should keep page-2-only 403 gated across manual setQueryData, pending, and repeated failures, then recover page 1 only on same-revision network head refetch in label columns", async () => {
    const user = userEvent.setup();
    const groupRef = { computerId: "local" as const, profileId: "default", id: "lg-prio" };
    const localRoot = {
      ...card("local-urgent-1"),
      name: "Local Urgent",
      updated_at: "2026-04-18T16:00:00Z",
      label_root_id: "local-urgent-1",
      label_revision: "r1",
      session_labels: [localCatalog.labels[0]!],
    };
    const peerRoot1 = {
      ...card("peer-urgent-1"),
      name: "Peer Urgent Page 1",
      updated_at: "2026-04-17T15:00:00Z",
      computerId: "cmp_omarchy",
      label_root_id: "peer-urgent-1",
      label_revision: "r2",
      session_labels: [omarchyCatalog.labels[0]!],
    };
    const peerRoot2 = {
      ...card("peer-urgent-2"),
      name: "Peer Urgent Page 2",
      updated_at: "2026-04-16T14:00:00Z",
      computerId: "cmp_omarchy",
      label_root_id: "peer-urgent-2",
      label_revision: "r3",
      session_labels: [omarchyCatalog.labels[0]!],
    };
    const remoteBuckets = [
      { label_id: "ol-urgent", total: 2 },
      { label_id: "ol-high", total: 0 },
      { label_id: null, total: 0 },
    ];
    const localBuckets = [
      { label_id: "ll-urgent", total: 1 },
      { label_id: "ll-high", total: 0 },
      { label_id: "ll-normal", total: 0 },
      { label_id: null, total: 0 },
    ];
    const peerPage1Json = JSON.stringify({
      sessions: [peerRoot1],
      ancestors: [],
      label_catalog_revision: "c7",
      label_buckets: remoteBuckets,
      page: { has_more: true, next_cursor: "cur-peer-2", limit: 50, total: 2, unit: "thread" },
    });

    let peerHeadMode: "ok" | "deny403" | "fail503" = "ok";
    let peerPage2Mode: "deny403" | "ok" = "deny403";
    let deferPeerHead = false;
    let releasePeerHead: (() => void) | null = null;
    let peerPage2Requests = 0;

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async (filters, _signal, cid) => {
      const isRemote = cid === "cmp_omarchy";
      const rev = isRemote ? omarchyCatalog.revision : localCatalog.revision;
      if (filters?.limit === 1) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: rev,
          label_buckets: isRemote ? remoteBuckets : localBuckets,
          page: {
            has_more: false,
            next_cursor: "",
            limit: 1,
            total: isRemote ? 2 : 1,
            unit: "thread",
          },
        };
      }
      if (!isRemote) {
        return {
          sessions: filters?.label_bucket === "ll-urgent" ? [localRoot] : [],
          ancestors: [],
          label_catalog_revision: localCatalog.revision,
          label_buckets: localBuckets,
          page: {
            has_more: false,
            next_cursor: "",
            limit: 50,
            total: filters?.label_bucket === "ll-urgent" ? 1 : 0,
            unit: "thread",
          },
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
          sessions: [peerRoot2],
          ancestors: [],
          label_catalog_revision: "c7",
          label_buckets: remoteBuckets,
          page: { has_more: false, next_cursor: "", limit: 50, total: 2, unit: "thread" },
        };
      }
      if (filters?.label_bucket === "ol-urgent") {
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
        return JSON.parse(peerPage1Json);
      }
      return {
        sessions: [],
        ancestors: [],
        label_catalog_revision: "c7",
        label_buckets: remoteBuckets,
        page: { has_more: false, next_cursor: "", limit: 50, total: 0, unit: "thread" },
      };
    });

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            together
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef }}
            labelSources={{
              sources: [localCatalog, omarchyCatalog],
              facets: buildSharedLabelFacets([localCatalog, omarchyCatalog]),
              bySourceKey: new Map([
                [sourceCatalogKey("local", "default"), localCatalog],
                [sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog],
              ]),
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

    const urgentCol = await screen.findByTestId("board-label-column-ll-urgent");
    await waitFor(() => {
      expect(within(urgentCol).getByText("Local Urgent")).toBeInTheDocument();
      expect(within(urgentCol).getByText("Peer Urgent Page 1")).toBeInTheDocument();
      expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
        "3"
      );
    });

    // 1. Page-2-only 403 removes peer rows & count (3 -> 1), shows denied notice with NO Retry, keeps healthy local.
    await user.click(within(urgentCol).getByRole("button", { name: /Load more/i }));
    await waitFor(() => {
      expect(
        within(urgentCol).getByTestId("board-label-column-denied-ll-urgent")
      ).toBeInTheDocument();
      expect(within(urgentCol).queryByRole("button", { name: /^Retry$/i })).toBeNull();
      expect(within(urgentCol).queryByText("Peer Urgent Page 1")).toBeNull();
      expect(within(urgentCol).getByText("Local Urgent")).toBeInTheDocument();
      expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
        "1"
      );
    });
    const page2CallsAfterDeny = peerPage2Requests;
    const cursorQueries = qc
      .getQueryCache()
      .getAll()
      .filter(q => JSON.stringify(q.queryKey).includes("cur-peer-2"));
    expect(cursorQueries.every(q => q.getObserversCount() === 0)).toBe(true);

    // 2. Manual setQueryData with byte-identical page 1 MUST NOT recover the denied peer.
    const peerHeadQuery = qc
      .getQueryCache()
      .getAll()
      .find(
        q =>
          JSON.stringify(q.queryKey).includes("cmp_omarchy") &&
          JSON.stringify(q.queryKey).includes("ol-urgent") &&
          !JSON.stringify(q.queryKey).includes("cur-peer-2")
      );
    expect(peerHeadQuery).toBeDefined();
    act(() => {
      qc.setQueryData(peerHeadQuery!.queryKey, JSON.parse(peerPage1Json));
    });
    expect(within(urgentCol).queryByText("Peer Urgent Page 1")).toBeNull();
    expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
      "1"
    );

    // 3. Pending refetch + repeated 403 failure keep peer excluded and never replay page 2.
    deferPeerHead = true;
    peerHeadMode = "deny403";
    let invalidatePromise: Promise<void> | undefined;
    act(() => {
      invalidatePromise = qc.invalidateQueries({ queryKey: peerHeadQuery!.queryKey });
    });
    await waitFor(() => expect(releasePeerHead).not.toBeNull());
    expect(within(urgentCol).queryByText("Peer Urgent Page 1")).toBeNull();
    expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
      "1"
    );
    await act(async () => {
      releasePeerHead?.();
      await invalidatePromise;
    });
    expect(within(urgentCol).queryByText("Peer Urgent Page 1")).toBeNull();
    expect(peerPage2Requests).toBe(page2CallsAfterDeny);

    // 4. Same-revision reauthorization + genuine network head refetch with byte-identical JSON
    // restores ONLY page 1, restores count 3, and re-enables Load more.
    deferPeerHead = false;
    peerHeadMode = "ok";
    peerPage2Mode = "ok";
    await act(async () => {
      await qc.invalidateQueries({ queryKey: peerHeadQuery!.queryKey });
    });
    await waitFor(() => {
      expect(within(urgentCol).getByText("Peer Urgent Page 1")).toBeInTheDocument();
      expect(within(urgentCol).queryByText("Peer Urgent Page 2")).toBeNull();
      expect(within(urgentCol).getByTestId("board-label-column-count-ll-urgent")).toHaveTextContent(
        "3"
      );
      expect(within(urgentCol).queryByTestId("board-label-column-denied-ll-urgent")).toBeNull();
    });
    expect(peerPage2Requests).toBe(page2CallsAfterDeny);

    // 5. Load more works again and fetches page 2 cleanly.
    await user.click(within(urgentCol).getByRole("button", { name: /Load more/i }));
    await waitFor(() => {
      expect(within(urgentCol).getByText("Peer Urgent Page 2")).toBeInTheDocument();
    });
    expect(peerPage2Requests).toBe(page2CallsAfterDeny + 1);
    qc.clear();
  });

  it("Should omit column count instead of inventing 0 when zero healthy sources remain in open and folded headers, while preserving real 0", async () => {
    const user = userEvent.setup();
    const groupRef = { computerId: "cmp_omarchy" as const, profileId: "default", id: "og-prio" };
    const peerRoot1 = {
      ...card("peer-only-1"),
      name: "Peer Only Urgent",
      updated_at: "2026-04-17T15:00:00Z",
      computerId: "cmp_omarchy",
      label_root_id: "peer-only-1",
      label_revision: "r1",
      session_labels: [omarchyCatalog.labels[0]!],
    };
    const remoteBuckets = [
      { label_id: "ol-urgent", total: 2 },
      { label_id: "ol-high", total: 0 },
      { label_id: null, total: 0 },
    ];

    vi.mocked(fetchSessionCatalogPage).mockImplementation(async filters => {
      if (filters?.limit === 1) {
        return {
          sessions: [],
          ancestors: [],
          label_catalog_revision: "c7",
          label_buckets: remoteBuckets,
          page: { has_more: false, next_cursor: "", limit: 1, total: 2, unit: "thread" },
        };
      }
      if (filters?.cursor === "cur-only-2") {
        throw Object.assign(new Error("Forbidden"), {
          status: 403,
          code: "session_label_forbidden",
        });
      }
      if (filters?.label_bucket === "ol-urgent") {
        return {
          sessions: [peerRoot1],
          ancestors: [],
          label_catalog_revision: "c7",
          label_buckets: remoteBuckets,
          page: { has_more: true, next_cursor: "cur-only-2", limit: 50, total: 2, unit: "thread" },
        };
      }
      return {
        sessions: [],
        ancestors: [],
        label_catalog_revision: "c7",
        label_buckets: remoteBuckets,
        page: { has_more: false, next_cursor: "", limit: 50, total: 0, unit: "thread" },
      };
    });

    const labelSources = {
      sources: [omarchyCatalog],
      facets: buildSharedLabelFacets([omarchyCatalog]),
      bySourceKey: new Map([[sourceCatalogKey("cmp_omarchy", "default"), omarchyCatalog]]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };

    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const renderBoard = (folds: Record<string, boolean>) => (
      <QueryClientProvider client={qc}>
        <UIProvider reducedMotion="never" skipAnimations>
          <SessionsBoardLabelColumns
            scope={{ kind: "all" }}
            lens={{ profile: "default" }}
            computerId="cmp_omarchy"
            labelView={{ ...DEFAULT_SESSION_LABEL_VIEW_STATE, columnGroup: groupRef, folds }}
            labelSources={labelSources}
            onLabelViewChange={vi.fn()}
            onToggleFold={vi.fn()}
            workspaceNameOf={() => null}
            onOpen={vi.fn()}
          />
        </UIProvider>
      </QueryClientProvider>
    );

    const { rerender } = render(renderBoard({}));

    const urgentCol = await screen.findByTestId("board-label-column-ol-urgent");
    const highCol = await screen.findByTestId("board-label-column-ol-high");
    await waitFor(() => {
      expect(within(urgentCol).getByText("Peer Only Urgent")).toBeInTheDocument();
      expect(within(urgentCol).getByTestId("board-label-column-count-ol-urgent")).toHaveTextContent(
        "2"
      );
      // Real zero on healthy empty High column renders "0".
      expect(within(highCol).getByTestId("board-label-column-count-ol-high")).toHaveTextContent(
        "0"
      );
    });

    // Page-2 403 on sole source leaves zero healthy sources -> Urgent count MUST be omitted (never "0"),
    // while healthy empty High STILL renders "0".
    await user.click(within(urgentCol).getByRole("button", { name: /Load more/i }));
    await waitFor(() => {
      expect(
        within(urgentCol).getByTestId("board-label-column-denied-ol-urgent")
      ).toBeInTheDocument();
      expect(within(urgentCol).queryByTestId("board-label-column-count-ol-urgent")).toBeNull();
      expect(within(highCol).getByTestId("board-label-column-count-ol-high")).toHaveTextContent(
        "0"
      );
    });

    // Fold both Urgent (unavailable) and High (real zero): folded Urgent STILL omits count, folded High STILL renders "0".
    rerender(
      renderBoard({
        [sessionLabelFoldKey("board-column", groupRef, "ol-urgent")]: true,
        [sessionLabelFoldKey("board-column", groupRef, "ol-high")]: true,
      })
    );
    await waitFor(() => {
      expect(within(urgentCol).queryByTestId("board-label-column-count-ol-urgent")).toBeNull();
      expect(within(highCol).getByTestId("board-label-column-count-ol-high")).toHaveTextContent(
        "0"
      );
    });
    qc.clear();
  });
});
