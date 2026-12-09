// Suite: attention jump coordination (session kind of openTarget)
// Invariant: under All projects a session opens in place in the `global` desktop, bound to its
// own scope, and the destination never changes. With a project or User focused, a foreign
// session focuses its destination first — its project, or User for a session without one — and
// opens only after that partition's window manager is live. A User session resolves via `@user`.
// A jump that asks to reuse a Session window (a created session #825, a notification #1927)
// goes through the coordinator's Session-window reuse rule under every scope rule above.
// A remote session opens on the active desktop with its own computer and workspace in the route.
// Owning layer: OS navigation hook. No prior suite owned this coordination.
import { act, renderHook, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

const { ensureQueryData, focusDestination, notifyUser } = vi.hoisted(() => ({
  ensureQueryData: vi.fn(),
  focusDestination: vi.fn(),
  notifyUser: vi.fn(),
}));
type TestDataScope = { kind: "project"; workspaceId: string } | { kind: "user" } | { kind: "all" };
let dataScope: TestDataScope | null = { kind: "project", workspaceId: "ws-alpha" };
let commandWorkspaceId: string | null = "ws-alpha";
const userOpen = vi.fn(() => Promise.resolve("window-session"));
const userOpenCreatedSession = vi.fn(() => Promise.resolve("window-session"));

vi.mock("@tanstack/react-query", async importOriginal => {
  const actual = await importOriginal<typeof import("@tanstack/react-query")>();
  return { ...actual, useQueryClient: () => ({ ensureQueryData }) };
});

vi.mock("@/lib/user-feedback", () => ({ notifyUser }));

vi.mock("@/systems/session", () => ({
  SessionNotFoundError: class SessionNotFoundError extends Error {},
  sessionDetailOptions: (workspaceId: string, sessionId: string) => ({
    queryKey: ["sessions", "workspace", workspaceId, "detail", sessionId],
  }),
}));

vi.mock("@/systems/workspace", async () => {
  // The pure destination helpers only: loading the whole barrel here would evaluate the OS
  // hooks that import this mock before it resolves.
  const destination = await import("@/systems/workspace/lib/destination");
  const binding = await import("@/systems/workspace/lib/window-data-scope");
  return {
    ...destination,
    ...binding,
    focusDestination,
    useActiveWorkspace: () => ({
      dataScope,
      desktopWorkspaceId:
        dataScope?.kind === "all"
          ? "global"
          : dataScope?.kind === "user"
            ? "user"
            : (dataScope?.workspaceId ?? null),
    }),
  };
});

vi.mock("../use-desktop", () => ({
  useDesktop: (selector: (state: unknown) => unknown) =>
    selector({
      snapshot: commandWorkspaceId === null ? null : { workspaceId: commandWorkspaceId },
      client: commandWorkspaceId === null ? null : {},
      hydration: commandWorkspaceId === null ? "pending" : "live",
      connectionStatus: commandWorkspaceId === null ? "disconnected" : "connected",
    }),
}));

vi.mock("../use-os-shell", () => ({
  useOsShell: () => ({ coordinator: { userOpen, userOpenCreatedSession } }),
}));

import { useAttentionJump } from "../use-attention-jump";

describe("useAttentionJump", () => {
  beforeEach(() => {
    dataScope = { kind: "project", workspaceId: "ws-alpha" };
    commandWorkspaceId = "ws-alpha";
    vi.clearAllMocks();
    ensureQueryData.mockResolvedValue({ agent_name: "claude" });
  });

  it("Should wait for the target workspace manager before opening the session", async () => {
    const { result, rerender } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({
        sessionId: "sess-beta",
        agentName: "claude",
        workspaceId: "ws-beta",
      });
    });

    expect(focusDestination).toHaveBeenCalledExactlyOnceWith({
      kind: "project",
      workspaceId: "ws-beta",
    });
    expect(userOpen).not.toHaveBeenCalled();

    dataScope = { kind: "project", workspaceId: "ws-beta" };
    rerender();
    expect(userOpen).not.toHaveBeenCalled();

    commandWorkspaceId = "ws-beta";
    rerender();

    await waitFor(() => {
      expect(userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-beta",
        route: {
          pathname: "/agents/claude/sessions/sess-beta",
          search: {},
        },
      });
    });
  });

  it("Should focus User before opening a User session from a project", async () => {
    const { result, rerender } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({ sessionId: "sess-user", agentName: "claude", workspaceId: "" });
    });

    expect(focusDestination).toHaveBeenCalledExactlyOnceWith({ kind: "user" });
    expect(notifyUser).not.toHaveBeenCalled();

    dataScope = { kind: "user" };
    rerender();
    expect(userOpen).not.toHaveBeenCalled();

    commandWorkspaceId = "user";
    rerender();
    await waitFor(() => {
      expect(userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-user",
        route: { pathname: "/agents/claude/sessions/sess-user", search: {} },
      });
    });
  });

  it("Should split a remote session on the active desktop without switching local projects", async () => {
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({
        sessionId: "sess-child",
        agentName: "codex",
        workspaceId: "ws-remote",
        computerId: "cmp_remote",
        placement: "split",
      });
    });

    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "cmp_remote:sess-child",
        route: {
          pathname: "/agents/codex/sessions/sess-child",
          search: { computer: "cmp_remote", workspace: "ws-remote" },
        },
        placement: "split",
      })
    );
    expect(focusDestination).not.toHaveBeenCalled();
  });

  it.each([
    {
      label: "a project",
      scope: { kind: "project", workspaceId: "ws-alpha" } as const,
      partition: "ws-alpha",
    },
    { label: "All projects", scope: { kind: "all" } as const, partition: "global" },
    { label: "an unresolved destination", scope: null, partition: "ws-alpha" },
  ])(
    "Should hold a remote User session until the desktop is ready from $label",
    async ({ scope, partition }) => {
      dataScope = scope;
      commandWorkspaceId = null;
      const { result, rerender } = renderHook(() => useAttentionJump());
      act(() =>
        result.current({
          sessionId: "sess-user",
          agentName: "codex",
          workspaceId: "",
          computerId: "cmp_remote",
          placement: "split",
        })
      );
      expect(userOpen).not.toHaveBeenCalled();

      commandWorkspaceId = "ws-stale";
      rerender();
      expect(userOpen).not.toHaveBeenCalled();

      dataScope ??= { kind: "project", workspaceId: partition };
      commandWorkspaceId = partition;
      rerender();
      await waitFor(() =>
        expect(userOpen).toHaveBeenCalledExactlyOnceWith({
          app: "session",
          instanceKey: "cmp_remote:sess-user",
          route: {
            pathname: "/agents/codex/sessions/sess-user",
            search: { computer: "cmp_remote", workspace: "@user" },
          },
          placement: "split",
        })
      );
      expect(focusDestination).not.toHaveBeenCalled();
    }
  );

  it("Should resolve a User session's agent through @user and open it on the User desktop", async () => {
    dataScope = { kind: "user" };
    commandWorkspaceId = "user";
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({ sessionId: "sess-user", workspaceId: "" });
    });

    await waitFor(() => expect(userOpen).toHaveBeenCalledOnce());
    expect(ensureQueryData).toHaveBeenCalledWith({
      queryKey: ["sessions", "workspace", "@user", "detail", "sess-user"],
    });
    expect(focusDestination).not.toHaveBeenCalled();
  });

  it("Should open a foreign session in place under All projects without changing destination", async () => {
    dataScope = { kind: "all" };
    commandWorkspaceId = "global";
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({ sessionId: "sess-beta", agentName: "claude", workspaceId: "ws-beta" });
    });

    await waitFor(() => {
      expect(userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-beta",
        route: {
          pathname: "/agents/claude/sessions/sess-beta",
          search: { workspace: "ws-beta" },
        },
      });
    });
    expect(focusDestination).not.toHaveBeenCalled();
  });

  it("Should bind a User session opened under All projects to @user", async () => {
    dataScope = { kind: "all" };
    commandWorkspaceId = "global";
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({ sessionId: "sess-user", agentName: "claude", workspaceId: "" });
    });

    await waitFor(() => expect(userOpen).toHaveBeenCalledOnce());
    expect(userOpen).toHaveBeenCalledWith(
      expect.objectContaining({
        route: { pathname: "/agents/claude/sessions/sess-user", search: { workspace: "@user" } },
      })
    );
    expect(focusDestination).not.toHaveBeenCalled();
  });

  it("Should land a reusing jump through the Session-window reuse rule", async () => {
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({
        sessionId: "sess-new",
        agentName: "claude",
        workspaceId: "ws-alpha",
        desktopId: "desktop-origin",
        reuseSessionWindow: true,
      });
    });

    await waitFor(() => {
      expect(userOpenCreatedSession).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-new",
        route: { pathname: "/agents/claude/sessions/sess-new", search: {} },
        desktopId: "desktop-origin",
      });
    });
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("Should keep a reusing notification jump in All projects", async () => {
    dataScope = { kind: "all" };
    commandWorkspaceId = "global";
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({ sessionId: "sess-beta", workspaceId: "ws-beta", reuseSessionWindow: true });
    });

    await waitFor(() => {
      expect(userOpenCreatedSession).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-beta",
        route: {
          pathname: "/agents/claude/sessions/sess-beta",
          search: { workspace: "ws-beta" },
        },
      });
    });
    expect(focusDestination).not.toHaveBeenCalled();
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("Should switch project before a reusing jump lands a foreign session", async () => {
    const { result, rerender } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({
        sessionId: "sess-beta",
        agentName: "claude",
        workspaceId: "ws-beta",
        reuseSessionWindow: true,
      });
    });

    expect(focusDestination).toHaveBeenCalledExactlyOnceWith({
      kind: "project",
      workspaceId: "ws-beta",
    });
    expect(userOpenCreatedSession).not.toHaveBeenCalled();

    dataScope = { kind: "project", workspaceId: "ws-beta" };
    commandWorkspaceId = "ws-beta";
    rerender();

    await waitFor(() => {
      expect(userOpenCreatedSession).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-beta",
        route: { pathname: "/agents/claude/sessions/sess-beta", search: {} },
      });
    });
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("Should resolve the sending session before opening an agent notification", async () => {
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({ sessionId: "sess-alpha", workspaceId: "ws-alpha" });
    });

    await waitFor(() => {
      expect(userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-alpha",
        route: {
          pathname: "/agents/claude/sessions/sess-alpha",
          search: {},
        },
      });
    });
    expect(ensureQueryData).toHaveBeenCalledWith({
      queryKey: ["sessions", "workspace", "ws-alpha", "detail", "sess-alpha"],
    });
    expect(notifyUser).not.toHaveBeenCalled();
  });

  it("Should keep a requested placement through agent resolution", async () => {
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({ sessionId: "sess-alpha", workspaceId: "ws-alpha", placement: "split" });
    });

    await waitFor(() => {
      expect(userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-alpha",
        route: {
          pathname: "/agents/claude/sessions/sess-alpha",
          search: {},
        },
        placement: "split",
      });
    });
  });

  it("Should open a new session on the desktop it was started from", async () => {
    const { result } = renderHook(() => useAttentionJump());

    act(() => {
      result.current({
        sessionId: "sess-alpha",
        agentName: "claude",
        workspaceId: "ws-alpha",
        desktopId: "desktop-origin",
      });
    });

    await waitFor(() => {
      expect(userOpen).toHaveBeenCalledExactlyOnceWith({
        app: "session",
        instanceKey: "sess-alpha",
        route: {
          pathname: "/agents/claude/sessions/sess-alpha",
          search: {},
        },
        desktopId: "desktop-origin",
      });
    });
  });
});
