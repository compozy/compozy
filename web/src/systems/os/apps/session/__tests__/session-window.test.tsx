// Suite: OS session-window live ownership and profile resolution
// Invariant: every visible session window on the active desktop owns a live tail, while operator
// presence additionally requires the shell window and browser document to hold focus; and the
// window resolves a session through the profile-enforced read before deciding it is gone.
// A window's data scope (its binding, else its partition: a project, or User) hides another
// scope's history without retiring the shared window; an All projects catalog window hides none.
// Owning layer: the OS session-window controller.
import { act, fireEvent, render as renderView, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

const session = {
  id: "sess-1",
  agent_name: "qa-agent",
  workspace_id: "ws-1",
  archived_at: null as string | null,
};
const desktop = {
  activeDesktopId: "desktop-1",
  focusedId: "session:sess-1",
  windows: {
    "session:sess-1": {
      desktopId: "desktop-1",
      shown: true,
      route: { pathname: "/agents/qa-agent/sessions/sess-1", search: {} },
    },
  },
};
const sessionWindowViewSpy = vi.fn((_props: Record<string, unknown>) => null);
const sessionWindowNoticeSpy = vi.fn((_props: Record<string, unknown>) => null);
const sessionWindowEmptySpy = vi.fn((_props: Record<string, unknown>) => null);
const queryOptionsSpy = vi.fn((_options: Record<string, unknown>) => undefined);
const userRetireSession = vi.fn(() => Promise.resolve(true));
const userClose = vi.fn(() => Promise.resolve(true));
const userOpen = vi.fn(() => Promise.resolve(null));
const coordinator = { userRetireSession, userClose, userOpen };
type TestDataScope = { kind: "project"; workspaceId: string } | { kind: "user" } | { kind: "all" };
const workspace: { dataScope: TestDataScope | null } = {
  dataScope: { kind: "project", workspaceId: "ws-1" },
};
const documentActivity = vi.hoisted(() => ({ active: true }));
const useSessionPresenceSpy = vi.hoisted(() => vi.fn());
const queryState: {
  data: typeof session | undefined;
  error: Error | null;
  isLoading: boolean;
  isFetching: boolean;
  isError: boolean;
} = { data: session, error: null, isLoading: false, isFetching: false, isError: false };

vi.mock("@tanstack/react-query", async importOriginal => ({
  ...(await importOriginal<typeof import("@tanstack/react-query")>()),
  useQuery: (options: Record<string, unknown>) => {
    queryOptionsSpy(options);
    return queryState;
  },
}));

const scopedDetailSpy = vi.fn((..._args: unknown[]) => ({}));
const foreignState: { current: Record<string, unknown> } = { current: { status: "disabled" } };
const profileScope = { aggregate: false };
let deletionPending = false;
let deletedByOperator = false;
const toastError = vi.hoisted(() => vi.fn());
const ownerViewSpy = vi.fn((_props: Record<string, unknown>) => null);

vi.mock("@/systems/session/lib/query-options", () => ({
  sessionScopedDetailOptions: (...args: unknown[]) => scopedDetailSpy(...args),
}));

vi.mock("@/systems/session", async importOriginal => {
  const actual = await importOriginal<Record<string, unknown>>();
  return {
    ...actual,
    sessionScopedDetailOptions: (...args: unknown[]) => scopedDetailSpy(...args),
    useForeignProfileSession: () => foreignState.current,
    useSessionDeletionPending: () => deletionPending,
    useSessionDeletedByOperator: () => deletedByOperator,
  };
});

vi.mock("@/systems/session/adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-api")>()),
  archiveSession: vi.fn(),
}));

vi.mock("sonner", () => ({ toast: { error: toastError } }));

vi.mock("@/systems/session/hooks/use-foreign-profile-session", () => ({
  useForeignProfileSession: () => foreignState.current,
}));

vi.mock("@/systems/profiles/hooks/use-profile-read-scope", () => ({
  useProfileReadScope: () => ({
    key: "marketing",
    aggregate: profileScope.aggregate,
    params: { profile: "marketing" },
  }),
}));

vi.mock("../session-profile-owner-notice", () => ({
  SessionProfileOwnerNotice: (props: Record<string, unknown>) => ownerViewSpy(props),
}));

vi.mock("@/systems/workspace/hooks/use-active-workspace", () => ({
  useActiveWorkspace: () => ({ activeWorkspaceId: "ws-1", ...workspace }),
}));

vi.mock("@/systems/workspace/hooks/use-window-data-workspace", () => ({
  // The window's own data scope: its binding, else its partition.
  useWindowDataWorkspace: () => workspace.dataScope,
}));

vi.mock("@/hooks/use-document-active", () => ({
  useDocumentActive: () => documentActivity.active,
}));

vi.mock("@/systems/session/hooks/use-session-presence", () => ({
  useSessionPresence: (...args: unknown[]) => useSessionPresenceSpy(...args),
}));

vi.mock("../../../hooks/use-desktop", () => ({
  useDesktop: (selector: (state: typeof desktop) => unknown) => selector(desktop),
}));

vi.mock("../../../hooks/use-os-shell", () => ({
  useOsShell: () => ({
    coordinator,
    projection: shell.projection,
  }),
}));

vi.mock("../session-window-empty", () => ({
  SessionWindowEmpty: (props: Record<string, unknown>) => sessionWindowEmptySpy(props),
}));

vi.mock("../session-window-view", () => ({
  SessionWindowNotice: (props: Record<string, unknown>) => sessionWindowNoticeSpy(props),
  SessionWindowView: (props: Record<string, unknown>) => sessionWindowViewSpy(props),
}));

import { SessionWindow } from "../session-window";
import { LIVE_DATA_SETTLE_MS } from "../../../hooks/use-window-live-data-enabled";
import {
  createWindowManagerProjectionAtom,
  type WindowManagerProjectionAtom,
} from "../../../lib/window-manager-projection";
import type { OsDesktopRuntimeStore } from "../../../lib/os-types";
import { SessionNotFoundError, useArchiveSession, type SessionPayload } from "@/systems/session";
import { archiveSession } from "@/systems/session/adapters/session-api";
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import { computerMoveFixture } from "@/systems/session/mocks/session-move-fixtures";

let queryClient: QueryClient;

/** The desk projection the live-data lease follows; publish after mutating `desktop`. */
const shell: { projection: WindowManagerProjectionAtom } = {
  projection: createWindowManagerProjectionAtom(desktopState()),
};

function desktopState(): OsDesktopRuntimeStore {
  return { ...desktop, windows: { ...desktop.windows } } as unknown as OsDesktopRuntimeStore;
}

function publishDesktop() {
  act(() => shell.projection.set(desktopState()));
}

function render(ui: ReactNode) {
  return renderView(ui, {
    wrapper: ({ children }) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  });
}

describe("SessionWindow", () => {
  beforeEach(() => {
    queryClient = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    desktop.activeDesktopId = "desktop-1";
    desktop.focusedId = "session:sess-1";
    desktop.windows["session:sess-1"].desktopId = "desktop-1";
    desktop.windows["session:sess-1"].shown = true;
    desktop.windows["session:sess-1"].route.pathname = "/agents/qa-agent/sessions/sess-1";
    desktop.windows["session:sess-1"].route.search = {};
    queryState.data = session;
    queryState.error = null;
    queryState.isLoading = false;
    queryState.isError = false;
    workspace.dataScope = { kind: "project", workspaceId: "ws-1" };
    documentActivity.active = true;
    sessionWindowViewSpy.mockClear();
    sessionWindowNoticeSpy.mockClear();
    sessionWindowEmptySpy.mockClear();
    shell.projection = createWindowManagerProjectionAtom(desktopState());
    queryOptionsSpy.mockClear();
    scopedDetailSpy.mockClear();
    ownerViewSpy.mockClear();
    foreignState.current = { status: "disabled" };
    queryState.isFetching = false;
    profileScope.aggregate = false;
    deletionPending = false;
    deletedByOperator = false;
    toastError.mockClear();
    userRetireSession.mockClear();
    userRetireSession.mockResolvedValue(true);
    userClose.mockClear();
    userClose.mockResolvedValue(true);
    userOpen.mockClear();
    useSessionPresenceSpy.mockClear();
  });

  it.each([
    {
      name: "another desktop becomes active",
      arrange: () => {
        desktop.activeDesktopId = "desktop-2";
      },
    },
    {
      name: "another tab becomes active",
      arrange: () => {
        desktop.windows["session:sess-1"].shown = false;
      },
    },
  ])("Should release live-tail ownership once $name settles", ({ arrange }) => {
    vi.useFakeTimers();
    onTestFinished(() => {
      vi.useRealTimers();
    });
    const view = render(<SessionWindow windowId="session:sess-1" />);
    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ liveTailEnabled: true })
    );

    arrange();
    publishDesktop();
    view.rerender(<SessionWindow windowId="session:sess-1" />);
    // A switch the operator may only be passing through keeps the tail until it settles.
    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ liveTailEnabled: true })
    );

    void act(() => vi.advanceTimersByTime(LIVE_DATA_SETTLE_MS));
    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ liveTailEnabled: false })
    );
  });

  // Invariant: an accepted retarget owns the view and presence immediately. Streaming updates
  // from the departing session cannot leave its conversation interactive under the new route.
  // Owner: OS session-window controller; canonical suite: SessionWindow.
  it.each([false, true])(
    "Should bind every retarget render to the new session with loading=%s",
    isLoading => {
      const view = render(<SessionWindow windowId="session:sess-1" />);
      sessionWindowViewSpy.mockClear();
      useSessionPresenceSpy.mockClear();
      scopedDetailSpy.mockClear();

      desktop.windows["session:sess-1"].route.pathname = "/agents/qa-agent/sessions/sess-2";
      queryState.data = isLoading ? undefined : { ...session, id: "sess-2" };
      queryState.isLoading = isLoading;
      view.rerender(<SessionWindow windowId="session:sess-1" />);

      const viewedIds = sessionWindowViewSpy.mock.calls.map(([props]) => props.id);
      expect(viewedIds.length).toBeGreaterThan(0);
      expect(new Set(viewedIds)).toEqual(new Set(["sess-2"]));
      expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
        expect.objectContaining({ id: "sess-2", session: queryState.data, isLoading })
      );
      expect(scopedDetailSpy.mock.calls.every(([id]) => id === "sess-2")).toBe(true);
      expect(useSessionPresenceSpy.mock.calls.every(([, id]) => id === "sess-2")).toBe(true);
      expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("ws-1", "sess-2", !isLoading);
    }
  );

  it("Should retain live-tail ownership when another visible window gains focus", () => {
    const view = render(<SessionWindow windowId="session:sess-1" />);

    desktop.focusedId = "app:marketplace";
    publishDesktop();
    view.rerender(<SessionWindow windowId="session:sess-1" />);

    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ liveTailEnabled: true })
    );
  });

  it("Should release operator presence when the browser document loses focus", () => {
    const view = render(<SessionWindow windowId="session:sess-1" />);
    expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("ws-1", "sess-1", true);

    documentActivity.active = false;
    view.rerender(<SessionWindow windowId="session:sess-1" />);

    expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("ws-1", "sess-1", false);
    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ liveTailEnabled: true })
    );
  });

  it("Should render a session from its authoritative workspace under All projects", () => {
    workspace.dataScope = { kind: "all" };

    render(<SessionWindow windowId="session:sess-1" />);

    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ session, workspaceId: "ws-1" })
    );
    expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("ws-1", "sess-1", true);
    expect(sessionWindowNoticeSpy).not.toHaveBeenCalled();
  });

  it("Should keep User history in the shared layout while this document views a project", async () => {
    queryState.data = { ...session, workspace_id: "" };
    documentActivity.active = false;
    const view = render(<SessionWindow windowId="session:sess-1" />);

    await waitFor(() => expect(sessionWindowNoticeSpy).toHaveBeenCalled());
    expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("", "sess-1", false);
    expect(sessionWindowViewSpy).not.toHaveBeenCalled();
    expect(userRetireSession).not.toHaveBeenCalled();

    workspace.dataScope = { kind: "user" };
    view.rerender(<SessionWindow windowId="session:sess-1" />);
    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ session: queryState.data, workspaceId: "" })
    );
    expect(userRetireSession).not.toHaveBeenCalled();
  });

  it("Should hide a project's session on the User desktop without retiring the window", async () => {
    workspace.dataScope = { kind: "user" };
    render(<SessionWindow windowId="session:sess-1" />);

    await waitFor(() => expect(sessionWindowNoticeSpy).toHaveBeenCalled());
    expect(sessionWindowViewSpy).not.toHaveBeenCalled();
    expect(userRetireSession).not.toHaveBeenCalled();
  });

  it.each([
    new SessionApiError("Starting", 503, "sess-1", { code: "daemon_starting" }),
    new SessionApiError("404 page not found", 404, "sess-1"),
  ])(
    "Should keep a remote window open through %s until the session is actually deleted",
    async error => {
      desktop.windows["session:sess-1"].route.search = { computer: "cmp_remote" };
      publishDesktop();
      const { rerender } = render(<SessionWindow windowId="session:sess-1" />);
      expect(scopedDetailSpy).toHaveBeenLastCalledWith(
        "sess-1",
        { all_profiles: true },
        expect.objectContaining({ computerId: "cmp_remote" })
      );
      queryState.error = error;
      queryState.isError = true;
      rerender(<SessionWindow windowId="session:sess-1" />);
      expect(userRetireSession).not.toHaveBeenCalled();
      expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
        expect.objectContaining({ session, liveTailEnabled: true })
      );

      queryState.error = new SessionNotFoundError("sess-1");
      rerender(<SessionWindow windowId="session:sess-1" />);
      await waitFor(() =>
        expect(userRetireSession).toHaveBeenCalledExactlyOnceWith(
          "session:sess-1",
          "cmp_remote:sess-1"
        )
      );
      expect(toastError).toHaveBeenCalledOnce();
    }
  );

  it.each([404, 410])(
    "Should retire a restored missing session after HTTP %s (UT-087)",
    async status => {
      queryState.data = undefined;
      queryState.error =
        status === 404
          ? new SessionNotFoundError("sess-1")
          : new SessionApiError("Session unavailable", status, "sess-1");
      queryState.isError = true;
      foreignState.current = { status: "missing" };
      render(<SessionWindow windowId="session:sess-1" />);

      await waitFor(() =>
        expect(userRetireSession).toHaveBeenCalledExactlyOnceWith("session:sess-1", "sess-1")
      );
      expect(userClose).not.toHaveBeenCalled();
      expect(userOpen).not.toHaveBeenCalled();
      expect(sessionWindowEmptySpy).toHaveBeenLastCalledWith(
        expect.objectContaining({ windowId: "session:sess-1" })
      );
    }
  );

  it.each([404, 410])(
    "Should retire an aggregate HTTP %s without rendering the missing-session notice",
    async status => {
      profileScope.aggregate = true;
      queryState.data = undefined;
      queryState.error =
        status === 404
          ? new SessionNotFoundError("sess-1")
          : new SessionApiError("Session unavailable", status, "sess-1");
      queryState.isError = true;
      render(<SessionWindow windowId="session:sess-1" />);
      await waitFor(() =>
        expect(userRetireSession).toHaveBeenCalledExactlyOnceWith("session:sess-1", "sess-1")
      );
      expect(sessionWindowEmptySpy).toHaveBeenCalled();
      expect(sessionWindowNoticeSpy).not.toHaveBeenCalled();
    }
  );

  it.each([false, true])("Should preserve transport errors with aggregate=%s", aggregate => {
    profileScope.aggregate = aggregate;
    queryState.data = undefined;
    queryState.error = new Error("Network unavailable");
    queryState.isError = true;
    render(<SessionWindow windowId="session:sess-1" />);
    expect(userRetireSession).not.toHaveBeenCalled();
    expect(sessionWindowEmptySpy).not.toHaveBeenCalled();
  });

  it("Should suspend window reads during deletion and restore them after rollback", () => {
    deletionPending = true;
    const { rerender } = render(<SessionWindow windowId="session:sess-1" />);
    expect(scopedDetailSpy).toHaveBeenLastCalledWith(
      "sess-1",
      { profile: "marketing" },
      expect.objectContaining({ enabled: false, liveTail: false })
    );
    expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("ws-1", "sess-1", false);
    deletionPending = false;
    rerender(<SessionWindow windowId="session:sess-1" />);
    expect(scopedDetailSpy).toHaveBeenLastCalledWith(
      "sess-1",
      { profile: "marketing" },
      expect.objectContaining({ enabled: true, liveTail: true })
    );
    expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("ws-1", "sess-1", true);
  });

  it("Should defer remote retirement while an operator deletion owns the window", async () => {
    profileScope.aggregate = true;
    deletionPending = true;
    queryState.data = undefined;
    queryState.error = new SessionNotFoundError("sess-1");
    queryState.isError = true;
    const { rerender } = render(<SessionWindow windowId="session:sess-1" />);
    expect(userRetireSession).not.toHaveBeenCalled();
    expect(sessionWindowEmptySpy).toHaveBeenCalled();
    deletionPending = false;
    rerender(<SessionWindow windowId="session:sess-1" />);
    await waitFor(() => expect(userRetireSession).toHaveBeenCalledOnce());
  });

  // #1110: the list's archive retires this client's windows; a window also follows an archive
  // from anywhere else, which reaches it as a detail reread.
  it("Should retire the window when its open session is archived, without reporting it missing", async () => {
    const { rerender } = render(<SessionWindow windowId="session:sess-1" />);
    expect(userRetireSession).not.toHaveBeenCalled();

    queryState.data = { ...session, archived_at: "2026-10-31T12:00:00Z" };
    rerender(<SessionWindow windowId="session:sess-1" />);

    await waitFor(() =>
      expect(userRetireSession).toHaveBeenCalledExactlyOnceWith("session:sess-1", "sess-1")
    );
    expect(toastError).not.toHaveBeenCalled();
  });

  // Invariant: only the window owning the archive request waits through an early catalog wake.
  // Owner: OS session-window retirement; canonical suite: SessionWindow, using the real mutation.
  it.each([true, false])(
    "Should defer archival retirement only for the request owner (owner=%s)",
    async ownsRequest => {
      let resolveResponse!: (session: SessionPayload) => void;
      const response = new Promise<SessionPayload>(resolve => {
        resolveResponse = resolve;
      });
      vi.mocked(archiveSession).mockReturnValue(response);
      function RequestOwner() {
        const archive = useArchiveSession({
          requestOwnerId: ownsRequest ? "session:sess-1" : "session:other",
        });
        return (
          <>
            <button
              type="button"
              onClick={() =>
                archive.mutate({
                  id: "parent-session",
                  workspace_id: session.workspace_id,
                  profile_name: "marketing",
                })
              }
            >
              Archive parent
            </button>
            <SessionWindow windowId="session:sess-1" />
          </>
        );
      }
      const view = render(<RequestOwner />);
      fireEvent.click(view.getByRole("button", { name: "Archive parent" }));
      await waitFor(() => expect(archiveSession).toHaveBeenCalledOnce());
      queryState.data = { ...session, archived_at: "2026-11-08T16:29:12Z" };
      view.rerender(<RequestOwner />);
      if (ownsRequest) {
        expect(userRetireSession).not.toHaveBeenCalled();
        expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
          expect.objectContaining({ session: queryState.data })
        );
      } else {
        await waitFor(() => expect(userRetireSession).toHaveBeenCalledOnce());
      }
      await act(async () => {
        resolveResponse(queryState.data as SessionPayload);
      });
      await waitFor(() =>
        expect(userRetireSession).toHaveBeenCalledExactlyOnceWith("session:sess-1", "sess-1")
      );
      expect(toastError).not.toHaveBeenCalled();
    }
  );

  it("Should retire a window showing another profile's session when it is archived", async () => {
    queryState.data = undefined;
    queryState.error = new SessionNotFoundError("sess-1");
    queryState.isError = true;
    const owner = { profile: "finance", label: "finance" };
    foreignState.current = { status: "found", session, owner, isFetching: false };
    const { rerender } = render(<SessionWindow windowId="session:sess-1" />);
    expect(userRetireSession).not.toHaveBeenCalled();

    foreignState.current = {
      status: "found",
      session: { ...session, archived_at: "2026-10-31T12:00:00Z" },
      owner,
      isFetching: false,
    };
    rerender(<SessionWindow windowId="session:sess-1" />);

    await waitFor(() =>
      expect(userRetireSession).toHaveBeenCalledExactlyOnceWith("session:sess-1", "sess-1")
    );
    expect(toastError).not.toHaveBeenCalled();
  });

  // Session move S5/S8: the move archives the sealed source copy. The window keeps it readable
  // until its host follows the move to the new computer.
  it("Should keep the window on a copy a move sealed and archived", async () => {
    const { rerender } = render(<SessionWindow windowId="session:sess-1" />);

    const sealed = {
      ...session,
      archived_at: "2026-12-08T21:30:14Z",
      computer_move: computerMoveFixture(),
    };
    queryState.data = sealed;
    rerender(<SessionWindow windowId="session:sess-1" />);

    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ session: queryState.data })
    );
    expect(userRetireSession).not.toHaveBeenCalled();
  });

  it("Should keep a session opened already archived", async () => {
    queryState.data = { ...session, archived_at: "2026-10-31T12:00:00Z" };
    const { rerender } = render(<SessionWindow windowId="session:sess-1" />);
    rerender(<SessionWindow windowId="session:sess-1" />);

    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ session: queryState.data })
    );
    expect(userRetireSession).not.toHaveBeenCalled();
  });

  it("Should keep an archived session whose stale cache said unarchived when it opened", async () => {
    queryState.isFetching = true;
    const { rerender } = render(<SessionWindow windowId="session:sess-1" />);

    queryState.data = { ...session, archived_at: "2026-10-31T12:00:00Z" };
    queryState.isFetching = false;
    rerender(<SessionWindow windowId="session:sess-1" />);

    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ session: queryState.data })
    );
    expect(userRetireSession).not.toHaveBeenCalled();
  });

  it("Should retire a session unarchived in the window and archived again", async () => {
    queryState.data = { ...session, archived_at: "2026-10-31T12:00:00Z" };
    const { rerender } = render(<SessionWindow windowId="session:sess-1" />);

    queryState.data = session;
    rerender(<SessionWindow windowId="session:sess-1" />);
    expect(userRetireSession).not.toHaveBeenCalled();

    queryState.data = { ...session, archived_at: "2026-10-31T12:05:00Z" };
    rerender(<SessionWindow windowId="session:sess-1" />);
    await waitFor(() => expect(userRetireSession).toHaveBeenCalledOnce());
  });

  // #952: rename/delete run through the session list's row lifecycle, which retires the window
  // itself. If that retarget was refused, the window still stops reading the session and retires
  // quietly: an operator-deleted session is never announced as missing.
  it("Should retire a window whose session this client deleted without reporting it missing", async () => {
    deletedByOperator = true;
    render(<SessionWindow windowId="session:sess-1" />);
    await waitFor(() =>
      expect(userRetireSession).toHaveBeenCalledExactlyOnceWith("session:sess-1", "sess-1")
    );
    expect(scopedDetailSpy).toHaveBeenLastCalledWith(
      "sess-1",
      { profile: "marketing" },
      expect.objectContaining({ liveTail: false })
    );
    expect(sessionWindowEmptySpy).toHaveBeenCalled();
    expect(toastError).not.toHaveBeenCalled();
  });

  it("Should read the session through the profile-enforced route, keyed by the active lens", () => {
    render(<SessionWindow windowId="session:sess-1" />);

    // Not the workspace detail route: that one answers 200 for any profile, so a
    // boundary resting on it would never see a foreign session as foreign.
    expect(scopedDetailSpy).toHaveBeenLastCalledWith(
      "sess-1",
      { profile: "marketing" },
      expect.objectContaining({ enabled: true })
    );
  });

  it("Should hold the window open while the aggregate lookup is still in flight", async () => {
    queryState.data = undefined;
    queryState.error = new SessionNotFoundError("sess-1");
    queryState.isError = true;
    foreignState.current = { status: "loading" };

    render(<SessionWindow windowId="session:sess-1" />);
    await waitFor(() => expect(sessionWindowViewSpy).toHaveBeenCalled());

    // Closing here is what made a visible session look deleted: the scoped miss
    // alone does not mean gone, only "not in this profile".
    expect(userRetireSession).not.toHaveBeenCalled();
    expect(userClose).not.toHaveBeenCalled();
    expect(userOpen).not.toHaveBeenCalled();
    expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("ws-1", "sess-1", false);
    expect(sessionWindowViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({ isLoading: true })
    );
  });

  it("Should render a foreign session under its owner banner instead of bouncing", async () => {
    queryState.data = undefined;
    queryState.error = new SessionNotFoundError("sess-1");
    queryState.isError = true;
    foreignState.current = {
      status: "found",
      session,
      owner: { id: "01J9CONSULTING000000000000", name: "consulting", archived: false },
    };

    render(<SessionWindow windowId="session:sess-1" />);

    await waitFor(() => expect(ownerViewSpy).toHaveBeenCalled());
    expect(ownerViewSpy).toHaveBeenLastCalledWith(
      expect.objectContaining({
        owner: expect.objectContaining({ name: "consulting" }),
        session,
      })
    );
    expect(userRetireSession).not.toHaveBeenCalled();
    expect(userClose).not.toHaveBeenCalled();
    expect(sessionWindowNoticeSpy).not.toHaveBeenCalled();
  });

  it("Should hide a foreign session from another workspace without retiring the shared window", async () => {
    queryState.data = undefined;
    queryState.error = new SessionNotFoundError("sess-1");
    queryState.isError = true;
    foreignState.current = {
      status: "found",
      session: { ...session, workspace_id: "ws-2" },
      owner: { id: "01J9CONSULTING000000000000", name: "consulting", archived: false },
    };

    render(<SessionWindow windowId="session:sess-1" />);

    expect(useSessionPresenceSpy).toHaveBeenLastCalledWith("ws-2", "sess-1", false);
    expect(ownerViewSpy).not.toHaveBeenCalled();
    await waitFor(() => expect(sessionWindowNoticeSpy).toHaveBeenCalled());
    expect(userRetireSession).not.toHaveBeenCalled();
    expect(userClose).not.toHaveBeenCalled();
    expect(sessionWindowViewSpy).not.toHaveBeenCalled();
  });

  it("Should surface a failed owner lookup instead of claiming the session is gone", async () => {
    queryState.data = undefined;
    queryState.error = new SessionNotFoundError("sess-1");
    queryState.isError = true;
    foreignState.current = { status: "error", error: new Error("Owner lookup failed") };

    render(<SessionWindow windowId="session:sess-1" />);

    await waitFor(() =>
      expect(sessionWindowNoticeSpy).toHaveBeenLastCalledWith({
        title: "Couldn't open this session",
        detail: "Owner lookup failed",
      })
    );
    expect(userRetireSession).not.toHaveBeenCalled();
    expect(userClose).not.toHaveBeenCalled();
  });
});
