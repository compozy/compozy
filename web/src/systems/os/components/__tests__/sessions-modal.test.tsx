// Suite: OS sessions modal
// Invariant: the modal filters catalog truth, retains group state, and dismisses via Dialog. A
// session dialog that fails gives way to a recovery dialog and leaves the shell in place.
// Boundary IN: OsSessionsModal, OS controller, and routing coordinator.
// Boundary OUT: session catalog transport and full browser window journeys.
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { createElement, useState, type ReactNode } from "react";
import { afterEach, describe, expect, it, onTestFinished, vi } from "vitest";
import { http, HttpResponse } from "msw";

import { AgentIdentityProvider } from "@/systems/agent";
import { createMswFetch } from "@/test/msw-fetch";

import {
  SessionDeriveContext,
  SessionForkContext,
  SessionSameSetupContext,
  SessionRowActions,
  type SessionLifecycleActionHandlers,
  type SessionListGroupSpec,
  type SessionListViewModel,
  type SessionPayload,
  type UseSessionLifecycleActionsResult,
} from "@/systems/session";
import { sessionListViewFixture } from "@/systems/session/mocks";
import { setActiveWorkspaceId, workspaceBadgeIdentity } from "@/systems/workspace";

import { OsShellContext, type OsShellHandle } from "../../contexts/os-shell-context";
import { WindowManagerRuntime } from "../../runtime/window-manager-runtime";
import { RoutingCoordinator, type OsRouterPort } from "../../lib/routing-coordinator";
import { OsSessionsDialogHost } from "../sessions-dialog-host";
import { OsSessionsModal } from "../sessions-modal";
import { sessionPermissionDefaults } from "@/systems/session/mocks/fixtures";

const jumpToSession = vi.hoisted(() => vi.fn());
vi.mock("../../hooks/use-attention-jump", () => ({
  useAttentionJump: () => jumpToSession,
}));
vi.mock("../../components/os-sessions-derive-host", () => ({
  OsSessionsDeriveHost: ({
    children,
  }: {
    children: (state: { deriveOpen: boolean }) => ReactNode;
  }) =>
    createElement(
      "div",
      { "data-testid": "os-sessions-derive-host" },
      children({ deriveOpen: false })
    ),
}));
vi.mock("@/systems/session/components/session-delete-dialog", () => ({
  SessionDeleteDialog: ({ open, session }: { open: boolean; session: SessionPayload }) =>
    createElement(
      "div",
      { "data-testid": "session-delete-dialog-host", "data-open": String(open) },
      session.name
    ),
}));
vi.mock("@/systems/session/components/session-later-dialog", () => ({
  SessionLaterDialog: () => {
    throw new Error("the dialog failed");
  },
}));

function session(overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    board_column: "done",
    pull_request: null,
    pull_request_lookup: null,
    supervision: null,
    scope: "workspace",
    ...sessionPermissionDefaults,
    effective_workspace_access: "",
    profile_name: "default",
    profile_id: "00000000000000000000000000",
    id: "session-1",
    name: "Web shell polish",
    agent_name: "codex",
    runtime: {
      status: "ready",
      transition: "initial_bind",
      effective: { provider: "codex" },
      selection_revision: 0,
    },
    workspace_id: "workspace-1",
    workspace_path: "/workspace/compozy",
    state: "active",
    badge: "running",
    attachable: true,
    archived_at: null,
    available_commands: [],
    created_at: "2026-07-20T12:00:00Z",
    updated_at: "2026-07-20T12:01:00Z",
    ...overrides,
    pending_interactions: overrides.pending_interactions ?? [],
  };
}

const SESSIONS: SessionPayload[] = [
  session(),
  session({ id: "session-2", name: "Runtime audit", agent_name: "webgen", badge: "idle" }),
  session({ id: "session-3", name: "Release notes", agent_name: "codex", badge: "stopped" }),
];

const SESSION_ACTIONS: SessionLifecycleActionHandlers = {
  pendingAction: null,
  pendingSessionIds: [],
  onArchive: () => {},
  onDelete: () => {},
  onRename: () => {},
  onStop: () => {},
  onUnarchive: () => {},
};

function listView(overrides: Partial<SessionListViewModel> = {}): SessionListViewModel {
  return sessionListViewFixture({
    sort: "last_activity",
    setSort: vi.fn(),
    setShelf: vi.fn(),
    ownerOf: () => ({ id: "00000000000000000000000000", name: "default", archived: false }),
    ...overrides,
  });
}

/** The app root provides a QueryClient to every SessionList host; the test host does too. */
function TestShell({ value, children }: { value: OsShellHandle; children: ReactNode }) {
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { queries: { retry: false } } })
  );
  return (
    <QueryClientProvider client={client}>
      <OsShellContext.Provider value={value}>{children}</OsShellContext.Provider>
    </QueryClientProvider>
  );
}

const managers: WindowManagerRuntime[] = [];

function createShell(): OsShellHandle {
  const manager = new WindowManagerRuntime(new QueryClient());
  managers.push(manager);
  const port: OsRouterPort = { navigate: () => {}, replace: () => {} };
  const coordinator = new RoutingCoordinator(manager, port);
  coordinator.completeHydration();
  return { projection: manager.projectionAtom, manager, coordinator };
}

function renderModal(
  shell: OsShellHandle,
  open = true,
  view: SessionListViewModel = listView(),
  onNewSession: () => void = vi.fn(),
  sessions: readonly SessionPayload[] = SESSIONS
) {
  return render(
    <TestShell value={shell}>
      <OsSessionsModal
        open={open}
        onOpenChange={() => {}}
        sessions={sessions}
        disconnected={false}
        view={view}
        onNewSession={onNewSession}
        sessionActions={SESSION_ACTIONS}
      />
    </TestShell>
  );
}

function makeLifecycle(deleteOpen: boolean): UseSessionLifecycleActionsResult {
  return {
    actions: SESSION_ACTIONS,
    batchResults: [],
    deleteDialog: {
      open: deleteOpen,
      session: SESSIONS[0]!,
      sessions: [SESSIONS[0]!],
      results: undefined,
      onRetry: vi.fn(),
      isDeleting: false,
      processCount: 0,
      childSessions: undefined,
      sideChats: false,
      onOpenChange: vi.fn(),
      onConfirm: vi.fn(),
    },
    processDialog: {
      open: false,
      action: "stop",
      sessionCount: 0,
      processCount: 0,
      ports: [],
      onOpenChange: vi.fn(),
      onChoose: vi.fn(),
    },
    renameDialog: {
      open: false,
      session: null,
      isRenaming: false,
      onOpenChange: vi.fn(),
      onConfirm: vi.fn(),
    },
    laterDialog: {
      open: false,
      sessions: [],
      isMoving: false,
      onOpenChange: vi.fn(),
      onConfirm: vi.fn(),
    },
  };
}

describe("OsSessionsModal", () => {
  afterEach(() => {
    jumpToSession.mockClear();
    for (const manager of managers.splice(0)) manager.destroy();
  });

  it("keeps the shared delete dialog mounted while closed and reopens it", async () => {
    const renderHost = (deleteOpen: boolean) => (
      <TestShell value={createShell()}>
        <OsSessionsDialogHost
          open={false}
          onOpenChange={vi.fn()}
          disconnected={false}
          view={listView()}
          currentWorkspaceId="workspace-1"
          onNewSession={vi.fn()}
          lifecycle={makeLifecycle(deleteOpen)}
        />
      </TestShell>
    );
    const view = render(renderHost(true));
    const dialog = await screen.findByTestId("session-delete-dialog-host");
    expect(dialog).toHaveAttribute("data-open", "true");

    view.rerender(renderHost(false));
    expect(screen.getByTestId("session-delete-dialog-host")).toBe(dialog);
    expect(dialog).toHaveAttribute("data-open", "false");

    view.rerender(renderHost(true));
    expect(screen.getByTestId("session-delete-dialog-host")).toBe(dialog);
    expect(dialog).toHaveAttribute("data-open", "true");
  });

  it("Should keep the shell when a session dialog fails", async () => {
    // React reports the contained failure.
    const report = vi.spyOn(console, "error").mockImplementation(() => undefined);
    onTestFinished(() => report.mockRestore());
    const lifecycle = makeLifecycle(false);
    const onOpenChange = vi.fn();
    render(
      <TestShell value={createShell()}>
        <p>Conversation</p>
        <OsSessionsDialogHost
          open={false}
          onOpenChange={vi.fn()}
          disconnected={false}
          view={listView()}
          currentWorkspaceId="workspace-1"
          onNewSession={vi.fn()}
          lifecycle={{
            ...lifecycle,
            laterDialog: { ...lifecycle.laterDialog, open: true, onOpenChange },
          }}
        />
      </TestShell>
    );

    const recovery = await screen.findByRole("dialog", { name: "This dialog couldn't open" });
    expect(screen.getByText("Conversation")).toBeInTheDocument();
    fireEvent.click(within(recovery).getByRole("button", { name: "Close" }));
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("Should mount the catalog on the first open and keep it mounted after a close", async () => {
    const shell = createShell();
    const view = listView();
    const lifecycle = makeLifecycle(false);
    const renderHost = (open: boolean) => (
      <TestShell value={shell}>
        <OsSessionsDialogHost
          open={open}
          onOpenChange={vi.fn()}
          disconnected={false}
          view={view}
          currentWorkspaceId="workspace-1"
          onNewSession={vi.fn()}
          lifecycle={{
            ...lifecycle,
            deleteDialog: { ...lifecycle.deleteDialog, session: null },
          }}
        />
      </TestShell>
    );
    const host = render(renderHost(false));
    expect(screen.queryByTestId("os-sessions-derive-host")).not.toBeInTheDocument();

    host.rerender(renderHost(true));
    expect(await screen.findByTestId("os-sessions-modal")).toBeInTheDocument();
    const mounted = screen.getByTestId("os-sessions-derive-host");

    host.rerender(renderHost(false));
    await waitFor(() => expect(screen.queryByTestId("os-sessions-modal")).not.toBeInTheDocument());
    expect(screen.getByTestId("os-sessions-derive-host")).toBe(mounted);
  });

  it.each([
    ["", "Sessions 3"],
    ["no-match", "Sessions"],
  ])("Should show a grouped total only without a search (%s)", (search, expected) => {
    const group = (key: string, total: number, workspaceId: string): SessionListGroupSpec => ({
      key,
      kind: "project",
      badge: workspaceBadgeIdentity(workspaceId, new Map([["ws-a", "Alpha"]])),
      total,
      working: 0,
      needsYou: 0,
      instancesNeedingAttention: 0,
      scope: workspaceId ? { kind: "project", workspaceId } : { kind: "user" },
      lens: { profile: "default" },
      pair: null,
    });
    const groups = [group("project:ws-a", 2, "ws-a"), group("user", 1, "")];
    const view = listView({
      search,
      groupBy: "project",
      groupByOptions: ["none", "project"],
      groups,
      collapsedGroupKeys: new Set(groups.map(entry => entry.key)),
    });
    renderModal(createShell(), true, view, vi.fn(), []);
    const close = screen.getByRole("button", { name: "Close sessions" });
    expect(close.parentElement?.textContent?.trim()).toBe(expected);
  });

  it("Should keep the modal open when selecting and use Escape to finish selection first", async () => {
    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    const onDeleteMany = vi.fn();
    render(
      <TestShell value={createShell()}>
        <OsSessionsModal
          open
          onOpenChange={onOpenChange}
          sessions={SESSIONS}
          disconnected={false}
          view={listView()}
          onNewSession={vi.fn()}
          sessionActions={{ ...SESSION_ACTIONS, onDeleteMany }}
        />
      </TestShell>
    );
    const row = screen.getByTestId("os-sessions-modal-session-session-1");
    fireEvent.click(row, { metaKey: true });
    expect(screen.getByTestId("os-sessions-modal-selection-bar")).toBeInTheDocument();
    expect(jumpToSession).not.toHaveBeenCalled();
    await user.click(screen.getByTestId("os-sessions-modal-selection-delete"));
    expect(onDeleteMany).toHaveBeenCalledWith([SESSIONS[0]], expect.any(Function));
    act(() => row.focus());
    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("os-sessions-modal-selection-bar")).not.toBeInTheDocument();
    expect(onOpenChange).not.toHaveBeenCalledWith(false);
  });

  it("Should coordinate a foreign project row through the jump and name its project", async () => {
    const user = userEvent.setup();
    const foreign = session({
      id: "session-foreign",
      agent_name: "claude",
      workspace_id: "workspace-2",
      workspace_path: "/workspace/other",
    });
    renderModal(
      createShell(),
      true,
      listView({
        badgeOf: row =>
          workspaceBadgeIdentity(row.workspace_id, new Map([["workspace-2", "Other"]])),
      }),
      vi.fn(),
      [foreign]
    );

    await user.click(screen.getByTestId("os-sessions-modal-session-session-foreign"));

    expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "session-foreign",
      agentName: "claude",
      workspaceId: "workspace-2",
    });
    expect(screen.getByTestId("session-row-project-session-foreign")).toHaveTextContent("Other");
  });

  it("Should nest provenance children under their parent thread and fold them behind the toggle", async () => {
    const user = userEvent.setup();
    const shell = createShell();
    const child = session({
      id: "session-child",
      name: "Digest references",
      agent_name: "webgen",
      badge: "failed",
      lineage: {
        parent_session_id: "session-1",
        root_session_id: "session-1",
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: true,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: {
          tools: [],
          skills: [],
          mcp_servers: [],
          workspace_paths: [],
        },
      },
    });
    render(
      <TestShell value={shell}>
        <OsSessionsModal
          open
          onOpenChange={() => {}}
          sessions={[...SESSIONS, child]}
          disconnected={false}
          view={listView()}
          onNewSession={vi.fn()}
          sessionActions={SESSION_ACTIONS}
        />
      </TestShell>
    );

    const [thread] = screen.getAllByTestId("os-sessions-modal-thread-session-1");
    expect(thread).toBeDefined();
    expect(
      within(thread!).getByTestId("os-sessions-modal-session-session-child")
    ).toBeInTheDocument();

    const [toggle] = screen.getAllByTestId("os-sessions-modal-thread-toggle-session-1");
    expect(toggle).toBeDefined();
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    await user.click(toggle!);
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(
      within(thread!).getByTestId("os-sessions-modal-session-session-child").closest("[inert]")
    ).not.toBeNull();
    await user.click(toggle!);
    expect(toggle).toHaveAttribute("aria-expanded", "true");
    expect(
      within(thread!).getByTestId("os-sessions-modal-session-session-child").closest("[inert]")
    ).toBeNull();
  });

  it("Should keep a thread's full ancestor path when only a descendant matches", async () => {
    const user = userEvent.setup();
    const shell = createShell();
    const parent = session({
      id: "session-child",
      name: "Digest references",
      agent_name: "webgen",
      lineage: {
        parent_session_id: "session-1",
        root_session_id: "session-1",
        spawn_depth: 1,
        auto_stop_on_parent: false,
        notify_creator: true,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: {
          tools: [],
          skills: [],
          mcp_servers: [],
          workspace_paths: [],
        },
      },
    });
    const grandchild = session({
      id: "session-grandchild",
      name: "Scrape pricing pages",
      agent_name: "webgen",
      lineage: {
        parent_session_id: parent.id,
        root_session_id: "session-1",
        spawn_depth: 2,
        auto_stop_on_parent: false,
        notify_creator: true,
        spawn_budget: { max_children: 0, max_depth: 0, ttl_seconds: 0 },
        permission_policy: {
          tools: [],
          skills: [],
          mcp_servers: [],
          workspace_paths: [],
        },
      },
    });
    render(
      <TestShell value={shell}>
        <OsSessionsModal
          open
          onOpenChange={() => {}}
          sessions={[...SESSIONS, parent, grandchild]}
          disconnected={false}
          view={listView()}
          onNewSession={vi.fn()}
          sessionActions={SESSION_ACTIONS}
        />
      </TestShell>
    );

    const filter = screen.getByRole("searchbox", { name: "Search sessions" });
    await user.type(filter, "scrape");
    expect(screen.getAllByTestId("os-sessions-modal-session-session-1")).not.toHaveLength(0);
    expect(screen.getAllByTestId("os-sessions-modal-session-session-child")).not.toHaveLength(0);
    expect(screen.getAllByTestId("os-sessions-modal-session-session-grandchild")).not.toHaveLength(
      0
    );
    expect(screen.queryByTestId("os-sessions-modal-session-session-2")).toBeNull();
  });

  it("Should filter live by title or agent and restore the full catalog when cleared (UT-067)", async () => {
    const user = userEvent.setup();
    const shell = createShell();
    renderModal(shell);

    const filter = screen.getByRole("searchbox", { name: "Search sessions" });
    await user.type(filter, "web");
    expect(screen.getAllByTestId("os-sessions-modal-session-session-1")).not.toHaveLength(0);
    expect(screen.getAllByTestId("os-sessions-modal-session-session-2")).not.toHaveLength(0);
    expect(screen.queryByTestId("os-sessions-modal-session-session-3")).toBeNull();

    await user.clear(filter);
    expect(screen.getAllByTestId("os-sessions-modal-session-session-3")).not.toHaveLength(0);
  });

  it("Should name the text that nothing matches, and the active profile when the archive is empty", async () => {
    const shell = createShell();
    renderModal(shell, true, listView({ scopeLabel: "marketing" }));

    fireEvent.change(screen.getByLabelText("Search sessions"), {
      target: { value: "does-not-exist" },
    });
    expect(screen.getByText("No sessions match “does-not-exist”")).toBeInTheDocument();

    renderModal(
      createShell(),
      true,
      listView({ shelf: "archive", scopeLabel: "marketing" }),
      vi.fn(),
      []
    );
    expect(screen.getByText("No archived sessions in marketing yet.")).toBeInTheDocument();
  });

  // #1846: picking a fold depth from the keyboard returns focus to the trigger without opening
  // its tooltip, so one Escape still closes the dialog.
  it("Should close the dialog with one Escape after a fold depth is chosen from the keyboard", async () => {
    const user = userEvent.setup();
    const onOpenChange = vi.fn();
    const setFoldAll = vi.fn();
    render(
      <TestShell value={createShell()}>
        <OsSessionsModal
          open
          onOpenChange={onOpenChange}
          sessions={SESSIONS}
          disconnected={false}
          view={listView({ setFoldAll })}
          onNewSession={vi.fn()}
          sessionActions={SESSION_ACTIONS}
        />
      </TestShell>
    );
    const fold = screen.getByRole("button", { name: "Expand or collapse" });
    act(() => fold.focus());
    await user.keyboard(" ");
    await waitFor(() =>
      expect(screen.getByRole("menuitemradio", { name: "Expand groups" })).toHaveFocus()
    );
    await user.keyboard("{Enter}");
    expect(setFoldAll).toHaveBeenCalledWith("groups");
    await waitFor(() => expect(fold).toHaveFocus());
    // Base UI tooltip popups carry no role; the slot is what marks an open tooltip.
    expect(document.querySelector('[data-slot="tooltip-content"]')).toBeNull();
    await user.keyboard("{Escape}");
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });

  it("Should dismiss the Dialog and restore focus to the opener (UT-084)", async () => {
    const user = userEvent.setup();
    const shell = createShell();

    function Harness() {
      const [open, setOpen] = useState(false);
      return (
        <TestShell value={shell}>
          <button type="button" onClick={() => setOpen(true)}>
            Open sessions
          </button>
          <OsSessionsModal
            open={open}
            onOpenChange={setOpen}
            sessions={SESSIONS}
            disconnected={false}
            view={listView()}
            onNewSession={vi.fn()}
            sessionActions={SESSION_ACTIONS}
          />
        </TestShell>
      );
    }

    render(<Harness />);

    const trigger = screen.getByRole("button", { name: "Open sessions" });
    await user.click(trigger);
    expect(screen.getByTestId("os-sessions-modal")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Close sessions" }));

    await waitFor(() => expect(screen.queryByTestId("os-sessions-modal")).toBeNull());
    expect(trigger).toHaveFocus();
  });

  it("Should switch the list to the archive and keep unarchive reachable", async () => {
    const user = userEvent.setup();
    const shell = createShell();
    const active = listView();
    const first = renderModal(shell, true, active);

    const archivedToggle = screen.getByTestId("os-sessions-modal-archived");
    expect(archivedToggle).toHaveAccessibleName("Archived");
    expect(archivedToggle).toHaveAttribute("aria-pressed", "false");
    await user.click(archivedToggle);
    expect(active.setShelf).toHaveBeenCalledWith("archive");

    first.unmount();
    const archivedSession = session({
      id: "session-archived",
      name: "Archived audit",
      state: "stopped",
      badge: "stopped",
      archived_at: "2026-08-04T12:00:00Z",
    });
    render(
      <TestShell value={shell}>
        <OsSessionsModal
          open
          onOpenChange={() => {}}
          sessions={[archivedSession]}
          disconnected={false}
          view={listView({ shelf: "archive" })}
          onNewSession={vi.fn()}
          sessionActions={SESSION_ACTIONS}
        />
      </TestShell>
    );

    expect(screen.getByTestId("os-sessions-modal-archived")).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(screen.getByTestId("os-sessions-modal-session-session-archived")).toHaveTextContent(
      "Archived"
    );
    fireEvent.click(screen.getByTestId("session-row-actions-session-archived"));
    expect(screen.getByTestId("session-row-unarchive-session-archived")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-archive-session-archived")).toBeNull();
  });

  // UT-074 with US-001.EC-1/EC-2: Continue, Fork and New session with same setup are offered on
  // user rows only (never spawned or archived) and hand the row to the host; Fork from a row is
  // the whole session (no fork point). Same setup (#1769) is its own verb, apart from Fork.
  // A remote row offers Continue and passes its computer to the host with the source session.
  it("Should offer Continue, Fork and same setup on user rows only and hand the row to the host", async () => {
    const shell = createShell();
    const requestContinue = vi.fn();
    const requestFork = vi.fn();
    const requestSameSetup = vi.fn();
    const rows = [
      session({ id: "session-user", name: "User row" }),
      session({ id: "session-remote", name: "Remote row", computerId: "cmp_remote" }),
      session({ id: "session-spawned", name: "Spawned row", type: "spawned" }),
      session({
        id: "session-archived",
        name: "Archived row",
        state: "stopped",
        badge: "stopped",
        archived_at: "2026-08-04T12:00:00Z",
      }),
    ];
    render(
      <TestShell value={shell}>
        <SessionDeriveContext value={requestContinue}>
          <SessionForkContext value={requestFork}>
            <SessionSameSetupContext value={requestSameSetup}>
              <OsSessionsModal
                open
                onOpenChange={() => {}}
                sessions={rows}
                disconnected={false}
                view={listView({ shelf: "archive" })}
                onNewSession={vi.fn()}
                sessionActions={SESSION_ACTIONS}
              />
            </SessionSameSetupContext>
          </SessionForkContext>
        </SessionDeriveContext>
      </TestShell>
    );

    // Continue and Fork live under New from this ▸, which a session that cannot derive lacks.
    fireEvent.click(screen.getByTestId("session-row-actions-session-spawned"));
    expect(screen.getByTestId("session-row-delete-session-spawned")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-derive-session-spawned")).toBeNull();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });

    fireEvent.click(screen.getByTestId("session-row-actions-session-archived"));
    expect(screen.getByTestId("session-row-delete-session-archived")).toBeInTheDocument();
    expect(screen.queryByTestId("session-row-derive-session-archived")).toBeNull();
    fireEvent.keyDown(document.activeElement ?? document.body, { key: "Escape" });

    fireEvent.click(screen.getByTestId("session-row-actions-session-user"));
    fireEvent.click(screen.getByTestId("session-row-derive-session-user"));
    const item = await screen.findByTestId("session-row-continue-session-user");
    expect(item).toHaveTextContent("Continue with another agent…");
    const labels = within(item.closest('[role="menu"]') as HTMLElement)
      .getAllByRole("menuitem")
      .map(entry => entry.textContent);
    expect(labels).toEqual([
      "Continue with another agent…",
      "Fork session…",
      "New session with same setup",
    ]);
    fireEvent.click(item);
    expect(requestContinue).toHaveBeenCalledExactlyOnceWith(rows[0]);

    fireEvent.click(screen.getByTestId("session-row-actions-session-user"));
    fireEvent.click(screen.getByTestId("session-row-derive-session-user"));
    fireEvent.click(await screen.findByTestId("session-row-fork-session-user"));
    expect(requestFork).toHaveBeenCalledExactlyOnceWith(rows[0]);

    fireEvent.click(screen.getByTestId("session-row-actions-session-user"));
    fireEvent.click(screen.getByTestId("session-row-derive-session-user"));
    fireEvent.click(await screen.findByTestId("session-row-same-setup-session-user"));
    expect(requestSameSetup).toHaveBeenCalledExactlyOnceWith(rows[0]);
    expect(requestFork).toHaveBeenCalledOnce();

    fireEvent.click(screen.getByTestId("session-row-actions-session-remote"));
    fireEvent.click(screen.getByTestId("session-row-derive-session-remote"));
    const remoteContinue = await screen.findByTestId("session-row-continue-session-remote");
    expect(screen.queryByTestId("session-row-fork-session-remote")).not.toBeInTheDocument();
    expect(screen.queryByTestId("session-row-same-setup-session-remote")).not.toBeInTheDocument();
    fireEvent.click(remoteContinue);
    expect(requestContinue).toHaveBeenCalledTimes(2);
    expect(requestContinue).toHaveBeenLastCalledWith(rows[1]);

    // Switching back must bind a fresh local submenu, including the local-only fork action.
    fireEvent.click(screen.getByTestId("session-row-actions-session-user"));
    fireEvent.click(screen.getByTestId("session-row-derive-session-user"));
    fireEvent.click(await screen.findByTestId("session-row-fork-session-user"));
    expect(requestFork).toHaveBeenCalledTimes(2);
    expect(requestFork).toHaveBeenLastCalledWith(rows[0]);
    expect(requestContinue).toHaveBeenCalledTimes(2);
  });

  it("Should resolve the menu title of a remote User row without the selected local project", async () => {
    const row = session({
      id: "sess-user",
      name: undefined,
      scope: "user",
      instance_id: "inst-remote",
      workspace_id: undefined,
      computerId: "cmp_remote",
      profile_name: "remote-profile",
    });
    const readCatalog = vi.fn<(url: URL) => void>();
    setActiveWorkspaceId("ws-local");
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [
        http.get("*/c/cmp_remote/api/agents", ({ request }) => {
          readCatalog(new URL(request.url));
          return HttpResponse.json({ agents: [] });
        }),
      ])
    );
    onTestFinished(() => {
      setActiveWorkspaceId(null);
      vi.unstubAllGlobals();
    });

    render(
      <TestShell value={createShell()}>
        <AgentIdentityProvider>
          <SessionRowActions session={row} actions={SESSION_ACTIONS} />
        </AgentIdentityProvider>
      </TestShell>
    );
    fireEvent.click(screen.getByTestId("session-row-actions-sess-user"));
    await waitFor(() => expect(readCatalog).toHaveBeenCalled());
    for (const [url] of readCatalog.mock.calls) {
      expect(url.searchParams.get("profile")).toBe(row.profile_name);
      expect(url.searchParams.has("workspace")).toBe(false);
    }
  });

  it("Should start a session from the toolbar instead of a footer action", async () => {
    const user = userEvent.setup();
    const onNewSession = vi.fn();
    renderModal(createShell(), true, listView(), onNewSession);

    await user.click(screen.getByTestId("os-sessions-modal-new"));
    await user.click(await screen.findByTestId("os-sessions-modal-new-session"));

    expect(onNewSession).toHaveBeenCalledOnce();
  });

  it("Should keep the catalog open when a row requests delete confirmation", async () => {
    const shell = createShell();
    const onDelete = vi.fn();
    const onOpenChange = vi.fn();

    render(
      <TestShell value={shell}>
        <OsSessionsModal
          open
          onOpenChange={onOpenChange}
          sessions={SESSIONS}
          disconnected={false}
          view={listView()}
          onNewSession={vi.fn()}
          sessionActions={{ ...SESSION_ACTIONS, onDelete }}
        />
      </TestShell>
    );

    fireEvent.click(screen.getAllByTestId("session-row-actions-session-1")[0]!);
    fireEvent.click(screen.getByTestId("session-row-delete-session-1"));

    expect(onDelete).toHaveBeenCalledWith(SESSIONS[0]);
    expect(onOpenChange).not.toHaveBeenCalled();
  });

  it("Should reject dismissal while a nested confirmation blocks it", async () => {
    const user = userEvent.setup();
    const shell = createShell();
    const onOpenChange = vi.fn();

    render(
      <TestShell value={shell}>
        <OsSessionsModal
          open
          onOpenChange={onOpenChange}
          dismissalBlocked
          sessions={SESSIONS}
          disconnected={false}
          view={listView()}
          onNewSession={vi.fn()}
          sessionActions={SESSION_ACTIONS}
        />
      </TestShell>
    );

    await user.keyboard("{Escape}");

    expect(onOpenChange).not.toHaveBeenCalled();
    expect(screen.getByTestId("os-sessions-modal")).toBeInTheDocument();
  });

  it("Should isolate a failing project group with a retry control while healthy projects render", async () => {
    const healthy = session({
      id: "session-healthy",
      name: "Healthy workspace session",
      workspace_id: "ws-healthy",
    });
    vi.stubGlobal(
      "fetch",
      createMswFetch(() => [
        http.get("*/api/sessions", ({ request }) => {
          const workspaceId = new URL(request.url).searchParams.get("workspace_id");
          if (workspaceId === "ws-unreachable") {
            return HttpResponse.json({ error: "workspace unreachable" }, { status: 500 });
          }
          if (workspaceId === "ws-healthy") {
            return HttpResponse.json({
              sessions: [healthy],
              page: { has_more: false, limit: 25, next_cursor: null, total: 1 },
            });
          }
          return HttpResponse.json({
            sessions: [],
            page: { has_more: false, limit: 25, next_cursor: null, total: 0 },
          });
        }),
      ])
    );
    onTestFinished(() => {
      vi.unstubAllGlobals();
    });

    const names = new Map([
      ["ws-healthy", "attention-healthy"],
      ["ws-unreachable", "attention-unreachable"],
    ]);
    const group = (workspaceId: string): SessionListGroupSpec => ({
      key: `project:${workspaceId}`,
      kind: "project",
      badge: workspaceBadgeIdentity(workspaceId, names),
      total: 1,
      working: 0,
      needsYou: 0,
      instancesNeedingAttention: 0,
      scope: { kind: "project", workspaceId },
      lens: { profile: "default" },
      pair: { workspaceId, profile: "default" },
    });
    const view = listView({
      groupBy: "project",
      groupByOptions: ["none", "project"],
      groups: [group("ws-healthy"), group("ws-unreachable")],
    });

    renderModal(createShell(), true, view, vi.fn(), []);

    expect(
      await screen.findByTestId("os-sessions-modal-group-project:ws-unreachable-retry")
    ).toBeVisible();
    expect(screen.getByText(/Couldn’t load sessions/)).toBeVisible();
    expect(await screen.findByTestId("os-sessions-modal-session-session-healthy")).toBeVisible();
  });

  it("Should render an unreporting session badge honestly as unknown", () => {
    const unreported = session({
      id: "session-unreported",
      name: "Unreporting provider",
      badge: "provider-state-unreported" as SessionPayload["badge"],
    });

    renderModal(createShell(), true, listView(), vi.fn(), [unreported]);

    const row = screen.getByTestId("os-sessions-modal-session-session-unreported");
    const badge = within(row).getByRole("img");
    expect(badge).toHaveAttribute("aria-label", "Session badge: unknown");
    expect(badge).toHaveAttribute("data-badge", "unknown");
  });
});
