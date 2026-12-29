// Suite: the Kanban board's session drawer (#1052)
// Invariant: a session window on Kanban shows its own session in a drawer beside the board,
// opened and closed through the window route (`drawer=open`) so Back/Forward, reload and window
// restore follow it. A card opens its session there; Escape, the close button and a click on the
// empty board close it — the click never while the composer holds unsent input — and focus
// returns to the session's card. Previous/Next step through the cards in board order, and
// archiving the drawer's session closes it and lands focus on the next card in its column.
// Selection gestures (#1053) — Cmd/Ctrl-click, Shift-click, any click while a selection is
// open — never open the drawer; a plain click does. A bulk archive or delete holding the
// drawer's session closes it and lands focus on a card outside the batch.
// A Multiple label group shows a root on several cards: steps and focus continue from the copy
// the drawer opened from, and a step always passes the session's other copies.
// The drawer renders the session view's own head (published into a drawer-local slot) without
// replacing the board window's.
// Owning layer: the OS session app's board window. The drawer primitive's layout, resize and
// focus mechanics are owned by `resizable-drawer.test.tsx`; route sync by the routing coordinator.
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createElement, useSyncExternalStore, type ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createTopbarSlotStore, TopbarSlotProvider, useTopbarSlot } from "@compozy/ui";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { LOCAL_COMPUTER_ID } from "@/lib/computer-scope";
import { primarySessionFixture, resetSessionBoardColumnFolds } from "@/systems/session/testing";
import type { SessionPayload } from "@/systems/session";
import { sessionSidebarStore } from "@/systems/session/hooks/use-session-sidebar-state";
import {
  buildSharedLabelFacets,
  sourceCatalogKey,
} from "@/systems/session/lib/session-labels-model";
import type { SessionLabelSourceCatalog } from "@/systems/session/lib/session-labels-types";
import {
  DEFAULT_SESSION_LABEL_VIEW_STATE,
  sessionLabelViewKey,
} from "@/systems/session/lib/session-labels-view-state";
import { DEFAULT_SESSION_LIST_FILTERS } from "@/systems/session/lib/session-list-filter";
import { sessionWindowSearchStore } from "@/systems/session/lib/session-window-search";
import type { SessionListGroupBy } from "@/systems/session/lib/session-list-preferences";
import { sessionStore } from "@/systems/session/stores/session-store";
import { sessionsBoardViewFixture } from "@/systems/session/mocks/sessions-board-view-fixtures";
import { SESSION_LINK_SETS } from "@/systems/session/mocks/session-links-fixtures";
import { sessionDetailOptions } from "@/systems/session/lib/query-options";
import { withSessionOccurrence } from "@/systems/session/lib/session-row-ref";
import { ownerDataScope, workspaceSelectorForScope } from "@/systems/workspace";

const WINDOW_ID = "w-board";

const harness = vi.hoisted(() => ({
  desktop: {
    focusedId: "w-board",
    windowManagerConfig: {
      effectiveShortcuts: {
        "session.cycle.next": ["control+shift+ArrowDown"],
        "session.cycle.previous": ["control+shift+ArrowUp"],
      },
    },
    windows: {} as Record<
      string,
      {
        id: string;
        app: string;
        instanceKey: string;
        route: { pathname: string; search: Record<string, unknown> };
      }
    >,
  },
  userRetarget: vi.fn(),
  setView: vi.fn(),
  lifecycleOptions: {} as {
    onRemoved?: (session: { id: string }, action: "archive" | "later" | "delete") => void;
  },
  onArchive: vi.fn(),
  onArchiveMany: vi.fn(),
  onDeleteMany: vi.fn(),
  deleteDialog: null as { open: boolean; session: SessionPayload } | null,
  board: null as unknown,
  hideChildren: false,
  setHideChildren: vi.fn(),
  orderGroupBy: "none" as SessionListGroupBy,
  setOrderGroupBy: vi.fn(),
}));

vi.mock("../../../hooks/use-desktop", () => ({
  useDesktop: (selector: (state: typeof harness.desktop) => unknown) => selector(harness.desktop),
}));
vi.mock("../../../hooks/use-os-shell", () => ({
  useOsShell: () => ({
    coordinator: { userRetarget: harness.userRetarget, userRetireSession: vi.fn() },
    manager: { getState: () => ({ ...harness.desktop, client: { focusOrder: [WINDOW_ID] } }) },
  }),
}));
vi.mock("../../../hooks/use-attention-jump", () => ({ useAttentionJump: () => vi.fn() }));
vi.mock("../../../hooks/use-window-live-data-enabled", () => ({
  useWindowLiveDataEnabled: () => true,
}));
vi.mock("@/hooks/use-document-active", () => ({ useDocumentActive: () => true }));
vi.mock("../../../components/os-sessions-derive-host", () => ({
  OsSessionsDeriveHost: ({ children }: { children: (state: object) => ReactNode }) =>
    children({ deriveOpen: false }),
}));
vi.mock("../../../hooks/use-session-list-lifecycle-actions", () => ({
  useSessionListLifecycleActions: (options: typeof harness.lifecycleOptions) => {
    harness.lifecycleOptions = options;
    return {
      actions: {
        pendingAction: null,
        pendingSessionIds: [],
        onStop: vi.fn(),
        onRename: vi.fn(),
        onArchive: harness.onArchive,
        onUnarchive: vi.fn(),
        onDelete: vi.fn(),
        onStopMany: vi.fn(),
        onArchiveMany: harness.onArchiveMany,
        onUnarchiveMany: vi.fn(),
        onDeleteMany: harness.onDeleteMany,
      },
      batchResults: [],
      deleteDialog: harness.deleteDialog ?? { open: false, session: null },
      renameDialog: { open: false },
      laterDialog: { open: false },
      processDialog: { open: false },
    };
  },
}));
vi.mock("@/systems/session/hooks/use-session-entry-preload", () => ({
  useSessionEntryPreload: () => ({}),
}));
vi.mock("@/systems/session/components/session-delete-dialog", () => ({
  SessionDeleteDialog: ({ open, session }: { open: boolean; session: SessionPayload }) =>
    createElement(
      "div",
      { "data-testid": "session-delete-dialog-host", "data-open": String(open) },
      session.name
    ),
}));
vi.mock("@/systems/workspace", async importOriginal => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useDataScope: () => ({ kind: "project", workspaceId: "ws-1" }),
  useWindowDataWorkspace: () => ({ kind: "project", workspaceId: "ws-1" }),
}));
vi.mock("@/systems/session", async importOriginal => ({
  ...(await importOriginal<Record<string, unknown>>()),
  useSessionsBoard: () => harness.board,
  useSessionWindowViewState: () => ({
    view: "kanban",
    setView: harness.setView,
    hideChildren: harness.hideChildren,
    setHideChildren: harness.setHideChildren,
    drawerWidth: 640,
    setDrawerWidth: vi.fn(),
  }),
  useSessionWindowOrder: () => ({
    sort: "created",
    groupBy: harness.orderGroupBy,
    computerScope: "local",
    setSort: vi.fn(),
    setGroupBy: harness.setOrderGroupBy,
  }),
  useSessionCreateActions: () => ({ openForAgent: vi.fn() }),
}));

import { useSessionWindowRuntime } from "../hooks/use-session-window-runtime";
import { SessionBoardWindow } from "../session-board-window";

function card(id: string, column: SessionPayload["board_column"]): SessionPayload {
  return {
    ...primarySessionFixture,
    id,
    name: `Session ${id}`,
    agent_name: "claude",
    workspace_id: "ws-1",
    board_column: column,
    archived_at: null,
    pull_request: null,
    pull_request_lookup: null,
  };
}

const empty = { sessions: [], count: 0, hasMore: false };

function setRoute(sessionId: string | null, drawer: boolean) {
  harness.desktop.windows = {
    [WINDOW_ID]: {
      id: WINDOW_ID,
      app: "session",
      instanceKey: sessionId ?? "",
      route: {
        pathname: sessionId ? `/agents/claude/sessions/${sessionId}` : "/sessions",
        search: drawer ? { drawer: "open" } : {},
      },
    },
  };
}

/** The session view the drawer shows: it publishes its head the way the real one does. */
function FakeSessionView() {
  const { sessionId } = useSessionWindowRuntime(WINDOW_ID);
  useTopbarSlot({
    crumb: `Session ${sessionId}`,
    toolbar: <button type="button">Review transfer</button>,
  });
  return <textarea aria-label="Composer" />;
}

function renderBoard(seed?: (client: QueryClient) => void) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  seed?.(client);
  const windowSlot = createTopbarSlotStore();
  const ui = () => (
    <QueryClientProvider client={client}>
      <TopbarSlotProvider store={windowSlot}>
        <SessionBoardWindow session={<FakeSessionView />} windowId={WINDOW_ID} />
      </TopbarSlotProvider>
    </QueryClientProvider>
  );
  const view = render(ui());
  return { ...view, windowSlot, rerenderBoard: () => view.rerender(ui()) };
}

// Submenus are driven by keys, as the session list suite does: a pointer click on a submenu
// item can land before jsdom settles its pointer guard.
async function openRolledUpSession(
  user: ReturnType<typeof userEvent.setup>,
  cardId: string,
  number: number
) {
  await user.click(screen.getByTestId(`session-row-actions-${cardId}`));
  const trigger = await screen.findByRole("menuitem", { name: `Pull request #${number}` });
  trigger.focus();
  await user.keyboard("{ArrowRight}");
  const submenu = await waitFor(() => {
    const menu = document.activeElement?.closest<HTMLElement>('[role="menu"]');
    expect(menu).toBeTruthy();
    expect(menu).not.toContainElement(trigger);
    return menu!;
  });
  within(submenu).getByRole("menuitem", { name: "Open session" }).focus();
  await user.keyboard("{Enter}");
  // The next card's menu must not find this closing menu's Open session.
  await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
}

/** Applies the route the last gesture asked for, as the window manager would. */
function applyLastRetarget() {
  const [, target] = harness.userRetarget.mock.calls.at(-1)!;
  harness.desktop.windows[WINDOW_ID] = {
    id: WINDOW_ID,
    app: "session",
    instanceKey: target.instanceKey,
    route: target.route,
  };
}

const drawerRoute = (id: string) => ({
  app: "session",
  instanceKey: id,
  route: { pathname: `/agents/claude/sessions/${id}`, search: { drawer: "open" } },
});
const closedRoute = (id: string) => ({
  app: "session",
  instanceKey: id,
  route: { pathname: `/agents/claude/sessions/${id}`, search: {} },
});

beforeEach(() => {
  harness.deleteDialog = null;
  harness.hideChildren = false;
  harness.setHideChildren.mockReset();
  harness.orderGroupBy = "none";
  harness.setOrderGroupBy.mockReset();
  harness.userRetarget.mockReset();
  harness.onArchive.mockReset();
  harness.onArchiveMany.mockReset();
  harness.onDeleteMany.mockReset();
  harness.setView.mockReset();
  harness.board = sessionsBoardViewFixture(
    {
      needs_you: empty,
      working: { sessions: [card("w1", "working"), card("w2", "working"), card("w3", "working")] },
      waiting: empty,
      in_review: empty,
      done: { sessions: [card("d1", "done")], count: 1, hasMore: false },
    },
    { sessions: [], count: 0, hasMore: false }
  );
  // A wide board: the drawer sits beside it rather than covering it.
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1600);
  vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(900);
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(null, { status: 404 }))
  );
});

afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  resetSessionBoardColumnFolds();
  sessionStore.trigger.composerDraftChanged({ sessionId: "w2", text: "" });
  sessionSidebarStore.trigger.labelViewChanged({
    scopeId: WINDOW_ID,
    viewKey: sessionLabelViewKey("local", "all"),
    view: DEFAULT_SESSION_LABEL_VIEW_STATE,
  });
});

describe("SessionBoardWindow drawer", () => {
  it("keeps a closed delete dialog mounted with its target so it can reopen", async () => {
    setRoute(null, false);
    harness.deleteDialog = { open: true, session: card("delete-target", "working") };
    const { rerenderBoard } = renderBoard();
    const dialog = await screen.findByTestId("session-delete-dialog-host");
    expect(dialog).toHaveAttribute("data-open", "true");

    harness.deleteDialog = { open: false, session: card("delete-target", "working") };
    rerenderBoard();
    expect(screen.getByTestId("session-delete-dialog-host")).toBe(dialog);
    expect(dialog).toHaveAttribute("data-open", "false");

    harness.deleteDialog = { open: true, session: card("delete-target", "working") };
    rerenderBoard();
    expect(screen.getByTestId("session-delete-dialog-host")).toBe(dialog);
    expect(dialog).toHaveAttribute("data-open", "true");
  });

  it("Should open a card's session in the drawer beside the live board", async () => {
    setRoute(null, false);
    const { rerenderBoard, windowSlot } = renderBoard();
    expect(screen.queryByRole("dialog")).toBeNull();

    await userEvent.click(screen.getByTestId("session-board-card-w2"));
    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, drawerRoute("w2"));

    applyLastRetarget();
    rerenderBoard();
    const drawer = await screen.findByRole("dialog", { name: "Session w2" });
    expect(drawer).toHaveAttribute("data-mode", "inline");
    expect(within(drawer).getByLabelText("Composer")).toBeVisible();
    expect(screen.getByTestId("sessions-board")).toBeVisible();
    expect(screen.getByTestId("session-board-card-w2")).toHaveAttribute("aria-current", "true");
    // The session's head renders in the drawer; the window keeps the board's.
    expect(within(drawer).getByRole("button", { name: "Review transfer" })).toBeVisible();
    expect(within(drawer).getByTestId("session-board-drawer-head")).toHaveTextContent("Session w2");
    expect(windowSlot.getSnapshot()?.crumb).toBe("Sessions");
  });

  it("Should keep Kanban and reopen the original card after the palette returns to its closed route", async () => {
    const user = userEvent.setup();
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });

    await user.click(screen.getByTestId("session-board-card-w1"));
    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, drawerRoute("w1"));
    applyLastRetarget();
    rerenderBoard();
    const projected = await screen.findByRole("dialog", { name: "Session w1" });
    expect(screen.getByTestId("session-board-card-w1")).toHaveAttribute("aria-current", "true");
    await user.click(within(projected).getByRole("button", { name: "Close session drawer" }));
    expect(harness.userRetarget).toHaveBeenNthCalledWith(2, WINDOW_ID, closedRoute("w1"));

    // The runtime drops the refused switch's close and lands the palette request
    // on the original window without drawer=open (window-manager-runtime.test.ts).
    setRoute("w2", false);
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(screen.queryByRole("textbox", { name: "Composer" })).toBeNull();
    expect(screen.getByTestId("sessions-board")).toBeVisible();
    expect(screen.getByTestId("session-board-card-w1")).not.toHaveAttribute("aria-current");
    const original = screen.getByTestId("session-board-card-w2");
    expect(original).toHaveAttribute("aria-current", "true");
    expect(harness.setView).not.toHaveBeenCalled();

    await user.click(original);
    expect(harness.userRetarget).toHaveBeenCalledTimes(3);
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w2"));
    applyLastRetarget();
    rerenderBoard();
    const reopened = await screen.findByRole("dialog", { name: "Session w2" });
    expect(within(reopened).getByLabelText("Composer")).toBeVisible();
    expect(harness.setView).not.toHaveBeenCalled();
  });

  // Invariant: a rolled-up linked-work item names only its child session; Open session from a
  // card's menu reads the child's agent and opens it in this drawer, not another window.
  it("Should open a rolled-up item's child session in the drawer from a card's menu", async () => {
    const lead = SESSION_LINK_SETS.rolledUp[0]!;
    const childId = lead.source_session_id!;
    const parent = {
      ...card("w2", "working"),
      linked_work: { lead, total: 1, needs_you: 0, pull_requests: 1 },
    };
    harness.board = sessionsBoardViewFixture(
      {
        needs_you: empty,
        working: { sessions: [card("w1", "working"), parent], count: 2, hasMore: false },
        waiting: empty,
        in_review: empty,
        done: empty,
      },
      empty
    );
    setRoute(null, false);
    renderBoard(client =>
      client.setQueryData(
        sessionDetailOptions(workspaceSelectorForScope(ownerDataScope("ws-1")), childId).queryKey,
        { ...card(childId, "working"), agent_name: "codex" }
      )
    );
    const user = userEvent.setup({ pointerEventsCheck: 0 });

    await openRolledUpSession(user, "w2", lead.pull_request!.number);

    await waitFor(() =>
      expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, {
        app: "session",
        instanceKey: childId,
        route: { pathname: `/agents/codex/sessions/${childId}`, search: { drawer: "open" } },
      })
    );
  });

  // Invariant: the latest open wins; a slower child lookup never replaces a later choice.
  it("Should keep the later child when an earlier child's lookup finishes last", async () => {
    const [slowLead, , fastLead] = SESSION_LINK_SETS.rolledUp;
    const slowId = slowLead!.source_session_id!;
    const fastId = fastLead!.source_session_id!;
    harness.board = sessionsBoardViewFixture(
      {
        needs_you: empty,
        working: {
          sessions: [
            {
              ...card("w1", "working"),
              linked_work: { lead: slowLead!, total: 1, needs_you: 0, pull_requests: 1 },
            },
            {
              ...card("w2", "working"),
              linked_work: { lead: fastLead!, total: 1, needs_you: 0, pull_requests: 1 },
            },
          ],
          count: 2,
          hasMore: false,
        },
        waiting: empty,
        in_review: empty,
        done: empty,
      },
      empty
    );
    let release: () => void = () => undefined;
    vi.stubGlobal(
      "fetch",
      vi.fn(
        (request: Request) =>
          new Promise<Response>(resolve => {
            if (!String(request.url ?? request).includes(slowId)) {
              resolve(new Response(null, { status: 404 }));
              return;
            }
            release = () =>
              resolve(
                Response.json({ session: { ...card(slowId, "working"), agent_name: "slow" } })
              );
          })
      )
    );
    setRoute(null, false);
    renderBoard(client =>
      client.setQueryData(
        sessionDetailOptions(workspaceSelectorForScope(ownerDataScope("ws-1")), fastId).queryKey,
        { ...card(fastId, "working"), agent_name: "codex" }
      )
    );
    const user = userEvent.setup({ pointerEventsCheck: 0 });

    await openRolledUpSession(user, "w1", slowLead!.pull_request!.number);
    await openRolledUpSession(user, "w2", fastLead!.pull_request!.number);
    await waitFor(() => expect(harness.userRetarget).toHaveBeenCalledTimes(1));
    await act(async () => release());

    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, {
      app: "session",
      instanceKey: fastId,
      route: { pathname: `/agents/codex/sessions/${fastId}`, search: { drawer: "open" } },
    });
  });

  it("Should close on Escape through the route and return focus to the session's card", async () => {
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    const drawer = await screen.findByRole("dialog", { name: "Session w2" });
    within(drawer).getByLabelText("Composer").focus();

    await userEvent.keyboard("{Escape}");
    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, closedRoute("w2"));

    applyLastRetarget();
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("session-board-card-w2")).toHaveFocus());
  });

  it("Should close on an empty-board click only while the composer holds no unsent input", async () => {
    setRoute("w2", true);
    renderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });
    const background = screen.getByText("No open pull requests");
    const click = () => {
      fireEvent.pointerDown(background, { button: 0, clientX: 10, clientY: 10 });
      fireEvent.pointerUp(background, { button: 0, clientX: 10, clientY: 10 });
    };

    act(() => sessionStore.trigger.composerDraftChanged({ sessionId: "w2", text: "half done" }));
    click();
    expect(harness.userRetarget).not.toHaveBeenCalled();
    expect(screen.getByTestId("session-board-card-draft-w2")).toHaveTextContent("Draft");

    // A drag that ends on the board is not a click.
    act(() => sessionStore.trigger.composerDraftChanged({ sessionId: "w2", text: "" }));
    fireEvent.pointerDown(background, { button: 0, clientX: 10, clientY: 10 });
    fireEvent.pointerUp(background, { button: 0, clientX: 80, clientY: 10 });
    expect(harness.userRetarget).not.toHaveBeenCalled();

    click();
    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, closedRoute("w2"));
  });

  it("Should step through the cards in board order from the head and the session shortcut", async () => {
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    const drawer = await screen.findByRole("dialog", { name: "Session w2" });
    // Each step lands like the window manager would before the next one reads the drawer.
    const land = () => {
      applyLastRetarget();
      rerenderBoard();
    };

    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w3"));
    land();
    await userEvent.click(within(drawer).getByRole("button", { name: "Previous session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w2"));
    land();
    harness.userRetarget.mockClear();

    // The shortcut works from the drawer's controls, never from inside text entry.
    within(drawer).getByRole("button", { name: "Next session" }).focus();
    await userEvent.keyboard("{Control>}{Shift>}{ArrowDown}{/Shift}{/Control}");
    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, drawerRoute("w3"));
    land();
    within(drawer).getByLabelText("Composer").focus();
    await userEvent.keyboard("{Control>}{Shift>}{ArrowDown}{/Shift}{/Control}");
    expect(harness.userRetarget).toHaveBeenCalledTimes(1);
  });

  it("Should step through a virtual column and cross its boundary without mounting every card", async () => {
    const sessions = Array.from({ length: 80 }, (_, i) => card("row-" + i, "working"));
    harness.board = sessionsBoardViewFixture(
      {
        needs_you: empty,
        working: { sessions, count: sessions.length, hasMore: false },
        waiting: empty,
        in_review: empty,
        done: { sessions: [card("d1", "done")], count: 1, hasMore: false },
      },
      { sessions: [], count: 0, hasMore: false }
    );
    setRoute("row-60", true);
    const { rerenderBoard } = renderBoard();
    const drawer = await screen.findByRole("dialog", { name: "Session row-60" });
    expect(screen.queryByTestId("session-board-card-row-35")).toBeNull();
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("row-61"));
    await userEvent.click(within(drawer).getByRole("button", { name: "Previous session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("row-59"));
    setRoute("d1", true);
    rerenderBoard();
    await userEvent.click(within(drawer).getByRole("button", { name: "Previous session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("row-79"));
  });

  it("Should skip the cards of a folded column when stepping", async () => {
    setRoute("w3", true);
    renderBoard();
    const drawer = await screen.findByRole("dialog", { name: "Session w3" });
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("d1"));

    await userEvent.click(screen.getByRole("button", { name: "Collapse Done" }));
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w1"));
  });

  it("Should step and return focus from the copy a Multiple label card opened from", async () => {
    // `w2` carries Approve and Decide: one copy sits before `w3`, the other between `w3` and `d1`.
    harness.board = sessionsBoardViewFixture(
      {
        needs_you: empty,
        working: {
          sessions: [
            card("w1", "working"),
            withSessionOccurrence(card("w2", "working"), "lane:all:ll-approve"),
            card("w3", "working"),
          ],
        },
        waiting: empty,
        in_review: empty,
        done: {
          sessions: [
            withSessionOccurrence(card("w2", "working"), "lane:all:ll-decide"),
            card("d1", "done"),
          ],
          count: 2,
          hasMore: false,
        },
      },
      { sessions: [], count: 0, hasMore: false }
    );
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    const drawer = await screen.findByRole("dialog", { name: "Session w2" });
    const copies = screen.getAllByTestId("session-board-card-w2");
    expect(copies).toHaveLength(2);
    expect(copies[0]!.dataset.sessionRowKey).not.toBe(copies[1]!.dataset.sessionRowKey);

    // Without a chosen copy, a step starts at the first one.
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w3"));

    // A click on the second copy moves the start there, in both directions.
    await userEvent.click(copies[1]!);
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("d1"));
    await userEvent.click(copies[1]!);
    harness.userRetarget.mockResolvedValueOnce(false);
    await userEvent.click(within(drawer).getByRole("button", { name: "Previous session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w3"));

    // The window manager refused Previous. Next still starts from Decide.
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("d1"));
    applyLastRetarget();
    rerenderBoard();
    const destination = await screen.findByRole("dialog", { name: "Session d1" });
    await userEvent.click(within(destination).getByRole("button", { name: "Previous session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w2"));
    applyLastRetarget();
    rerenderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("d1"));

    // Another window owns w3. Previous opens it there, so Next still starts at the Decide copy.
    harness.desktop.windows["w-other"] = { id: "w-other", ...closedRoute("w3") };
    await userEvent.click(copies[1]!);
    await userEvent.click(within(drawer).getByRole("button", { name: "Previous session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, closedRoute("w3"));
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("d1"));

    // A selection gesture on another copy must not replace the drawer's origin.
    await userEvent.click(copies[1]!);
    harness.userRetarget.mockClear();
    fireEvent.click(copies[0]!, { ctrlKey: true });
    expect(copies[0]).toHaveAttribute("aria-pressed", "true");
    expect(harness.userRetarget).not.toHaveBeenCalled();
    await userEvent.click(copies[0]!);
    expect(copies[0]).not.toHaveAttribute("aria-pressed");
    expect(harness.userRetarget).not.toHaveBeenCalled();

    // The shell can show d1 before the daemon refuses the switch and restores w2.
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("d1"));
    applyLastRetarget();
    rerenderBoard();
    await screen.findByRole("dialog", { name: "Session d1" });
    setRoute("w2", true);
    rerenderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });

    // No new card click: both Next and the close target still use the Decide copy.
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenCalledTimes(2);
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("d1"));
    harness.userRetarget.mockClear();
    within(drawer).getByLabelText("Composer").focus();
    await userEvent.keyboard("{Escape}");
    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, closedRoute("w2"));
    applyLastRetarget();
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(screen.getAllByTestId("session-board-card-w2")[1]).toHaveFocus());
  });

  it("Should step from the board's ends and return focus to the fold when the session is out of sight", async () => {
    setRoute("d1", true);
    const { rerenderBoard } = renderBoard();
    const drawer = await screen.findByRole("dialog", { name: "Session d1" });
    await userEvent.click(screen.getByRole("button", { name: "Collapse Done" }));

    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w1"));
    await userEvent.click(within(drawer).getByRole("button", { name: "Previous session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w3"));

    // Once the drawer lands on a visible card, stepping continues from that card.
    setRoute("w1", true);
    rerenderBoard();
    await userEvent.click(within(drawer).getByRole("button", { name: "Next session" }));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, drawerRoute("w2"));

    setRoute("d1", true);
    rerenderBoard();
    within(drawer).getByLabelText("Composer").focus();
    await userEvent.keyboard("{Escape}");
    harness.desktop.windows[WINDOW_ID] = {
      id: WINDOW_ID,
      app: "session",
      instanceKey: "d1",
      route: { pathname: "/agents/claude/sessions/d1", search: {} },
    };
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(screen.getByRole("button", { name: "Expand Done" })).toHaveFocus());
  });

  it("Should close when its session is archived and land focus on the next card in the column", async () => {
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });

    const user = userEvent.setup();
    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId("session-board-card-w2"),
    });
    const menu = await screen.findByRole("menu");
    await user.click(within(menu).getByRole("menuitem", { name: "Stop and archive session" }));
    await waitFor(() =>
      expect(harness.onArchive).toHaveBeenCalledWith(expect.objectContaining({ id: "w2" }))
    );

    harness.userRetarget.mockClear();
    act(() => harness.lifecycleOptions.onRemoved?.({ id: "w2" }, "archive"));
    expect(harness.userRetarget).not.toHaveBeenCalled();
    setRoute(null, false);
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("session-board-card-w3")).toHaveFocus());
  });

  it("Should take the drawer along when the window leaves the board for List", async () => {
    setRoute("w2", true);
    renderBoard();
    const drawer = await screen.findByRole("dialog", { name: "Session w2" });

    await userEvent.click(within(drawer).getByRole("button", { name: "Open full session" }));
    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, closedRoute("w2"));
    expect(harness.setView).toHaveBeenCalledWith("list");
  });

  it("Should land focus on a visible card when the archived session sat in a folded column", async () => {
    setRoute("d1", true);
    const { rerenderBoard } = renderBoard();
    await screen.findByRole("dialog", { name: "Session d1" });
    await userEvent.click(screen.getByRole("button", { name: "Collapse Done" }));

    harness.userRetarget.mockClear();
    act(() => harness.lifecycleOptions.onRemoved?.({ id: "d1" }, "archive"));
    expect(harness.userRetarget).not.toHaveBeenCalled();
    setRoute(null, false);
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("session-board-card-w3")).toHaveFocus());
  });

  it("Should close the drawer itself when its session moves to Later", async () => {
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });

    act(() => harness.lifecycleOptions.onRemoved?.({ id: "w2" }, "later"));
    expect(harness.userRetarget).toHaveBeenLastCalledWith(WINDOW_ID, closedRoute("w2"));
    applyLastRetarget();
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("session-board-card-w3")).toHaveFocus());
  });

  it("Should land focus below a deleted session once its window retires the drawer", async () => {
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });
    const user = userEvent.setup();
    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId("session-board-card-w2"),
    });
    await user.click(
      within(await screen.findByRole("menu")).getByRole("menuitem", { name: "Delete session" })
    );

    // The delete retires the window's session (closing the drawer) before it confirms.
    setRoute(null, false);
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    act(() => harness.lifecycleOptions.onRemoved?.({ id: "w2" }, "delete"));
    await waitFor(() => expect(screen.getByTestId("session-board-card-w3")).toHaveFocus());
  });

  it("Should open the drawer from a plain click only, never from a selection gesture", async () => {
    setRoute(null, false);
    renderBoard();
    const user = userEvent.setup();

    await user.keyboard("{Control>}");
    await user.click(screen.getByTestId("session-board-card-w1"));
    await user.keyboard("{/Control}");
    await user.keyboard("{Shift>}");
    await user.click(screen.getByTestId("session-board-card-w3"));
    await user.keyboard("{/Shift}");
    // An open selection turns a plain click into a toggle as well.
    await user.click(screen.getByTestId("session-board-card-d1"));
    expect(screen.getByTestId("session-board-card-d1")).toHaveAttribute("aria-pressed", "true");
    expect(harness.userRetarget).not.toHaveBeenCalled();

    await user.keyboard("{Escape}");
    await user.click(screen.getByTestId("session-board-card-w2"));
    expect(harness.userRetarget).toHaveBeenCalledExactlyOnceWith(WINDOW_ID, drawerRoute("w2"));
  });

  it("Should close on a bulk archive holding its session and land focus past the batch", async () => {
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });
    const user = userEvent.setup();
    await user.click(screen.getByTestId("session-board-card-select-w2"));
    await user.click(screen.getByTestId("session-board-card-w3"));

    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId("session-board-card-w3"),
    });
    await user.click(await screen.findByTestId("sessions-board-selection-menu-archive"));
    expect(harness.onArchiveMany).toHaveBeenCalledExactlyOnceWith([
      expect.objectContaining({ id: "w2" }),
      expect.objectContaining({ id: "w3" }),
    ]);

    harness.userRetarget.mockClear();
    act(() => harness.lifecycleOptions.onRemoved?.({ id: "w2" }, "archive"));
    expect(harness.userRetarget).not.toHaveBeenCalled();
    setRoute(null, false);
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    // w3 leaves with it, so focus lands on the card above.
    await waitFor(() => expect(screen.getByTestId("session-board-card-w1")).toHaveFocus());
  });

  it("Should land focus past the batch once a bulk delete retires the drawer", async () => {
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });
    const user = userEvent.setup();
    await user.click(screen.getByTestId("session-board-card-select-w2"));
    await user.click(screen.getByTestId("session-board-card-w3"));

    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId("session-board-card-w2"),
    });
    await user.click(await screen.findByTestId("sessions-board-selection-menu-delete-item"));
    expect(harness.onDeleteMany).toHaveBeenCalledExactlyOnceWith(
      [expect.objectContaining({ id: "w2" }), expect.objectContaining({ id: "w3" })],
      expect.any(Function)
    );

    // The delete retires the window's session (closing the drawer) before it confirms.
    setRoute(null, false);
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    act(() => harness.lifecycleOptions.onRemoved?.({ id: "w2" }, "delete"));
    await waitFor(() => expect(screen.getByTestId("session-board-card-w1")).toHaveFocus());
  });

  it("Should land on a batch member the archive skipped when no other card remains", async () => {
    harness.board = sessionsBoardViewFixture(
      {
        needs_you: empty,
        working: { sessions: [card("w2", "working"), card("w3", "working")] },
        waiting: empty,
        in_review: empty,
        done: empty,
      },
      { sessions: [], count: 0, hasMore: false }
    );
    setRoute("w2", true);
    const { rerenderBoard } = renderBoard();
    await screen.findByRole("dialog", { name: "Session w2" });
    const user = userEvent.setup();
    await user.click(screen.getByTestId("session-board-card-select-w2"));
    await user.click(screen.getByTestId("session-board-card-w3"));
    await user.pointer({
      keys: "[MouseRight]",
      target: screen.getByTestId("session-board-card-w2"),
    });
    await user.click(await screen.findByTestId("sessions-board-selection-menu-archive"));

    // w3 was skipped (or failed) and stays on the board: it is still the best landing.
    act(() => harness.lifecycleOptions.onRemoved?.({ id: "w2" }, "archive"));
    setRoute(null, false);
    rerenderBoard();
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("session-board-card-w3")).toHaveFocus());
  });
});

function TopbarActionsHost({ store }: { store: ReturnType<typeof createTopbarSlotStore> }) {
  const snapshot = useSyncExternalStore(store.subscribe, store.getSnapshot, store.getSnapshot);
  return <div data-testid="board-topbar-actions">{snapshot?.actions ?? null}</div>;
}

// The board's head carries the window's view controls at its start edge: List | Kanban inline
// in a full-width window, folded into one "Session view" menu in a phone-width window.
describe("SessionBoardWindow head", () => {
  function renderHeadStart(windowSlot: ReturnType<typeof createTopbarSlotStore>) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const head = render(
      <QueryClientProvider client={client}>{windowSlot.getSnapshot()?.start}</QueryClientProvider>
    );
    return within(head.container);
  }

  // The head renders outside the scope of the window, so the body gives it the filters.
  it("Should show and change the filters and the search of its own window", async () => {
    const user = userEvent.setup();
    setRoute(null, false);
    const filters = { type: { match: "is" as const, values: ["root"] } };
    sessionSidebarStore.trigger.filtersChanged({
      scopeId: WINDOW_ID,
      filters: { ...DEFAULT_SESSION_LIST_FILTERS, ...filters },
    });
    sessionWindowSearchStore.trigger.searchChanged({ scopeId: WINDOW_ID, search: "fix" });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const windowSlot = createTopbarSlotStore();
    render(
      <QueryClientProvider client={client}>
        <WindowScopeContext value={WINDOW_ID}>
          <TopbarSlotProvider store={windowSlot}>
            <SessionBoardWindow session={<FakeSessionView />} windowId={WINDOW_ID} />
          </TopbarSlotProvider>
        </WindowScopeContext>
      </QueryClientProvider>
    );
    const head = render(
      <QueryClientProvider client={client}>{windowSlot.getSnapshot()?.actions}</QueryClientProvider>
    );
    expect(within(head.container).getByTestId("sessions-board-filter-trigger")).toHaveTextContent(
      "1"
    );
    const chips = screen.getByTestId("sessions-board-filter-chips");
    expect(within(chips).getByTestId("sessions-board-filter-search")).toHaveTextContent("fix");

    await user.click(within(chips).getByRole("button", { name: "Clear search" }));
    expect(screen.queryByTestId("sessions-board-filter-search")).toBeNull();
    await user.click(screen.getByTestId("sessions-board-filter-clear"));
    expect(screen.queryByTestId("sessions-board-filter-chips")).toBeNull();
  });

  it("Should show List and Kanban inline at the head's start edge", async () => {
    setRoute(null, false);
    const { windowSlot } = renderBoard();
    expect(windowSlot.getSnapshot()?.overflow).toBeUndefined();

    const head = renderHeadStart(windowSlot);
    const toggle = head.getByTestId("session-view-toggle");
    expect(within(toggle).getByRole("button", { name: "Kanban" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(head.queryByTestId("session-view-controls-trigger")).toBeNull();
    await userEvent.click(within(toggle).getByRole("button", { name: "List" }));
    expect(harness.setView).toHaveBeenCalledWith("list");
  });

  it("Should fold the view controls into a Session view menu in a phone-width window", async () => {
    const user = userEvent.setup();
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(
      DOMRect.fromRect({ width: 600, height: 800 })
    );
    setRoute(null, false);
    const { windowSlot } = renderBoard();

    const head = renderHeadStart(windowSlot);
    expect(head.queryByTestId("session-view-toggle")).toBeNull();
    const trigger = head.getByRole("button", { name: "Session view: Kanban" });
    expect(trigger).toHaveTextContent("Kanban");
    await user.click(trigger);

    const menu = await screen.findByTestId("session-view-controls-menu");
    await user.click(within(menu).getByRole("button", { name: "List" }));
    expect(harness.setView).toHaveBeenCalledWith("list");
    await waitFor(() => expect(screen.queryByTestId("session-view-controls-menu")).toBeNull());
  });
});

describe("SessionBoardWindow view options — Status label swimlanes and columns", () => {
  const catalogSource: SessionLabelSourceCatalog = {
    computerId: LOCAL_COMPUTER_ID,
    computerName: "This computer",
    profileId: "default",
    profileName: "default",
    revision: "rev-board-1",
    status: "ok",
    groups: [
      { id: "lg-priority", name: "Priority", name_key: "priority", mode: "single", position: 0 },
      { id: "lg-area", name: "Area", name_key: "area", mode: "single", position: 1 },
      { id: "lg-tags", name: "Tags", name_key: "tags", mode: "multiple", position: 2 },
    ],
    labels: [
      {
        id: "ll-urgent",
        name: "Urgent",
        name_key: "urgent",
        color: "#EF4444",
        group_id: "lg-priority",
        position: 0,
        archived: false,
      },
      {
        id: "ll-backend",
        name: "Backend",
        name_key: "backend",
        color: "#3B82F6",
        group_id: "lg-area",
        position: 0,
        archived: false,
      },
      {
        id: "ll-web",
        name: "Web",
        name_key: "web",
        color: "#10B981",
        group_id: "lg-tags",
        position: 0,
        archived: false,
      },
    ],
  };

  let testScopeSeq = 0;

  function setupBoardControls(initial: {
    groupBy: SessionListGroupBy;
    hideChildren: boolean;
    groupByOptions?: readonly SessionListGroupBy[];
  }) {
    const scopeId = `${WINDOW_ID}-controls-${++testScopeSeq}`;
    const facets = buildSharedLabelFacets([catalogSource]);
    const labelSources = {
      sources: [catalogSource],
      facets,
      bySourceKey: new Map([[sourceCatalogKey(LOCAL_COMPUTER_ID, "default"), catalogSource]]),
      isLoading: false,
      hasAnySupportedSource: true,
      allUnsupported: false,
      confirmedGroupInvalidation: () => ({ invalid: false }),
    };
    const groupByOptions = initial.groupByOptions ?? (["none", "project", "profile"] as const);
    harness.orderGroupBy = initial.groupBy;
    harness.hideChildren = initial.hideChildren;
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    const windowSlot = createTopbarSlotStore();

    const syncBoard = () => {
      const base = sessionsBoardViewFixture(
        {
          needs_you: empty,
          working: { sessions: [card("w1", "working")] },
          waiting: empty,
          in_review: empty,
          done: empty,
        },
        { sessions: [], count: 0, hasMore: false }
      );
      harness.board = {
        ...base,
        groupBy: harness.orderGroupBy,
        groupByOptions,
        labelSources,
      };
    };

    const ui = () => (
      <QueryClientProvider client={client}>
        <WindowScopeContext value={scopeId}>
          <TopbarSlotProvider store={windowSlot}>
            <TopbarActionsHost store={windowSlot} />
            <SessionBoardWindow session={<FakeSessionView />} windowId={WINDOW_ID} />
          </TopbarSlotProvider>
        </WindowScopeContext>
      </QueryClientProvider>
    );

    syncBoard();
    setRoute(null, false);
    const rendered = render(ui());
    const refresh = () => {
      syncBoard();
      rendered.rerender(ui());
    };

    harness.setOrderGroupBy.mockImplementation((next: SessionListGroupBy) => {
      harness.orderGroupBy = next;
      refresh();
    });
    harness.setHideChildren.mockImplementation((next: boolean) => {
      harness.hideChildren = next;
      refresh();
    });

    return { ...rendered, refresh };
  }

  it("Should offer both label modes in catalog order, enforce mutual exclusion, and keep Hide children interactive", async () => {
    const user = userEvent.setup();
    setupBoardControls({ groupBy: "project", hideChildren: true });

    await user.click(screen.getByTestId("sessions-board-view-options-trigger"));
    expect(await screen.findByTestId("sessions-board-group-by-project")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.getByTestId("sessions-board-show-empty-projects")).toBeInTheDocument();
    const priorityGroupBy = screen.getByTestId("sessions-board-group-by-label-priority");
    expect(priorityGroupBy).toHaveAttribute("aria-checked", "false");
    expect(screen.getByTestId("sessions-board-group-by-label-area")).toBeInTheDocument();
    for (const axis of ["group-by", "columns"]) {
      const items = screen.getAllByTestId(new RegExp(`^sessions-board-${axis}-label-`));
      expect(items.map(item => item.textContent)).toEqual(["Priority", "Area", "Tags"]);
    }
    const tags = screen.getByTestId("sessions-board-group-by-label-tags");
    tags.focus();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(tags).toHaveAttribute("aria-checked", "true"));
    expect(harness.orderGroupBy).toBe("none");
    await user.click(screen.getByTestId("sessions-board-columns-label-tags"));
    expect(screen.getByTestId("sessions-board-columns-label-tags")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.queryByTestId("sessions-board-group-by-label-tags")).toBeNull();
    await user.click(screen.getByTestId("sessions-board-columns-status"));
    expect(screen.getByTestId("sessions-board-group-by-label-tags")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    await user.click(screen.getByTestId("sessions-board-group-by-project"));
    expect(screen.getByTestId("sessions-board-hide-children")).toHaveAttribute(
      "aria-checked",
      "true"
    );

    // Keyboard activation chooses Single label swimlane and clears conventional Project grouping.
    screen.getByTestId("sessions-board-group-by-label-priority").focus();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(harness.orderGroupBy).toBe("none"));
    expect(screen.getByTestId("sessions-board-collapse-all")).toBeInTheDocument();
    expect(screen.getByTestId("sessions-board-group-by-label-priority")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.getByTestId("sessions-board-group-by-project")).toHaveAttribute(
      "aria-checked",
      "false"
    );
    expect(screen.queryByTestId("sessions-board-show-empty-projects")).toBeNull();

    // Toggle Hide child sessions off while on label swimlanes.
    await user.click(screen.getByTestId("sessions-board-hide-children"));
    expect(harness.hideChildren).toBe(false);
    expect(screen.getByTestId("sessions-board-hide-children")).toHaveAttribute(
      "aria-checked",
      "false"
    );

    // Selecting conventional Project via keyboard clears the label swimlane and restores Project.
    const projectItem = screen.getByTestId("sessions-board-group-by-project");
    projectItem.focus();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(harness.orderGroupBy).toBe("project"));
    expect(screen.getByTestId("sessions-board-group-by-project")).toHaveAttribute(
      "aria-checked",
      "true"
    );
    expect(screen.getByTestId("sessions-board-group-by-label-priority")).toHaveAttribute(
      "aria-checked",
      "false"
    );
    expect(screen.getByTestId("sessions-board-hide-children")).toHaveAttribute(
      "aria-checked",
      "false"
    );
  });

  it.each([
    { initialGroupBy: "project" as const, pickLabelSwimlane: false, hideChildren: true },
    { initialGroupBy: "none" as const, pickLabelSwimlane: true, hideChildren: false },
  ])(
    "Should preserve Status grouping (label=$pickLabelSwimlane, conventional=$initialGroupBy) and Hide children ($hideChildren) across label-column toggles without changing List grouping",
    async ({ initialGroupBy, pickLabelSwimlane, hideChildren }) => {
      const user = userEvent.setup();
      setupBoardControls({ groupBy: initialGroupBy, hideChildren });

      await user.click(screen.getByTestId("sessions-board-view-options-trigger"));
      if (pickLabelSwimlane) {
        await user.click(await screen.findByTestId("sessions-board-group-by-label-priority"));
        await waitFor(() =>
          expect(screen.getByTestId("sessions-board-group-by-label-priority")).toHaveAttribute(
            "aria-checked",
            "true"
          )
        );
      }
      const groupByBeforeColumns = harness.orderGroupBy;
      const setGroupByCallsBefore = harness.setOrderGroupBy.mock.calls.length;
      const setHideChildrenCallsBefore = harness.setHideChildren.mock.calls.length;

      // Switch Columns -> Area (label columns): suspends Group by, Hide children, and Fold all
      // without mutating stored Status/List grouping or Hide children preferences.
      await user.click(await screen.findByTestId("sessions-board-columns-label-area"));
      await waitFor(() =>
        expect(screen.getByTestId("sessions-board-columns-label-area")).toHaveAttribute(
          "aria-checked",
          "true"
        )
      );
      expect(harness.orderGroupBy).toBe(groupByBeforeColumns);
      expect(harness.setOrderGroupBy).toHaveBeenCalledTimes(setGroupByCallsBefore);
      expect(harness.setHideChildren).toHaveBeenCalledTimes(setHideChildrenCallsBefore);
      expect(screen.queryByTestId("sessions-board-collapse-all")).toBeNull();
      expect(screen.queryByTestId("sessions-board-group-by-none")).toBeNull();
      expect(screen.queryByTestId("sessions-board-group-by-label-priority")).toBeNull();
      expect(screen.queryByTestId("sessions-board-hide-children")).toBeNull();

      // Switch Columns -> Status: restores the exact previous Status grouping and Hide children state.
      await user.click(screen.getByTestId("sessions-board-columns-status"));
      await waitFor(() =>
        expect(screen.getByTestId("sessions-board-columns-status")).toHaveAttribute(
          "aria-checked",
          "true"
        )
      );
      expect(harness.orderGroupBy).toBe(groupByBeforeColumns);
      expect(harness.setOrderGroupBy).toHaveBeenCalledTimes(setGroupByCallsBefore);
      expect(harness.setHideChildren).toHaveBeenCalledTimes(setHideChildrenCallsBefore);

      if (pickLabelSwimlane) {
        expect(screen.getByTestId("sessions-board-group-by-label-priority")).toHaveAttribute(
          "aria-checked",
          "true"
        );
        expect(screen.getByTestId("sessions-board-group-by-none")).toHaveAttribute(
          "aria-checked",
          "false"
        );
      } else {
        expect(screen.getByTestId(`sessions-board-group-by-${initialGroupBy}`)).toHaveAttribute(
          "aria-checked",
          "true"
        );
      }
      expect(screen.getByTestId("sessions-board-hide-children")).toHaveAttribute(
        "aria-checked",
        String(hideChildren)
      );
    }
  );
});
