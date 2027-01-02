// Suite: menubar bell row selection (Loop, automation, retired-hook, and terminal kinds of openTarget)
// Invariant: under All projects a bell Loop, automation, or terminal row opens in place in the `global`
// desktop, bound to its own scope (a project, or `@user` for an item without one), and the
// destination never changes. With a project focused, a foreign item focuses its destination first
// and opens only once that partition's window manager is live. A retired safety-hook row opens
// Settings → Hooks. A session or operator-notice row jumps through the shared attention jump
// asking to reuse a Session window (#1927). Only a notice about the browser logins opens
// Settings → Browser. A notice about a restart opens its report in Settings › General. An ended MCP sign-in opens Settings › MCP servers on
// its exact server: name, owner and credential scope (#2141). A terminal row of a session jumps to
// that session and asks for the card of its request; without a session it opens its terminal.
// Owning layer: OS navigation hook. No prior suite owned bell row selection.
import { act, renderHook } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { sessionTerminalInputFocusStore } from "@/systems/session/lib/session-terminal-input-focus";

import type { OsAttentionRow } from "../../lib/attention-model";

const { focusDestination, setActiveWorkspaceId, notifyUser, jumpToSession } = vi.hoisted(() => ({
  focusDestination: vi.fn(),
  jumpToSession: vi.fn(),
  setActiveWorkspaceId: vi.fn(),
  notifyUser: vi.fn(),
}));
type TestDataScope = { kind: "project"; workspaceId: string } | { kind: "user" } | { kind: "all" };
let dataScope: TestDataScope = { kind: "all" };
let commandWorkspaceId: string | null = "global";
const userOpen = vi.fn(() => Promise.resolve("window-loops"));

vi.mock("@/lib/user-feedback", () => ({ notifyUser }));

// Only the Loop request and terminal route builders; neither barrel's hook graph is exercised.
vi.mock("@/systems/loops", async () => await import("@/systems/loops/lib/loop-request-location"));
// Only the Settings deep-link builders; the barrel's hook graph is not exercised.
vi.mock("@/systems/settings", async () => ({
  ...(await import("@/systems/settings/lib/mcp-sign-in-notice-target")),
  ...(await import("@/systems/settings/lib/restart-notice-target")),
}));
vi.mock("@/systems/terminal", () => ({
  terminalAttentionLocation: (terminalId: string) => ({
    pathname: `/terminal/${terminalId}`,
    search: {},
  }),
}));

vi.mock("@/systems/workspace", async () => {
  // The pure destination helpers, without the barrel's hook graph.
  const destination = await import("@/systems/workspace/lib/destination");
  const binding = await import("@/systems/workspace/lib/window-data-scope");
  const partition = () =>
    dataScope.kind === "all"
      ? "global"
      : dataScope.kind === "user"
        ? "user"
        : dataScope.workspaceId;
  return {
    ...destination,
    ...binding,
    focusDestination,
    useActiveWorkspace: () => ({
      dataScope,
      desktopWorkspaceId: partition(),
      runtimeWorkspaceId: dataScope.kind === "project" ? dataScope.workspaceId : null,
      setActiveWorkspaceId,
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
  useOsShell: () => ({ coordinator: { userOpen, userOpenCreatedSession: userOpen } }),
}));

vi.mock("../use-attention-jump", () => ({ useAttentionJump: () => jumpToSession }));

import { useMenubarAttentionSelection } from "../use-menubar-attention-selection";

function automationRow(workspaceId: string): OsAttentionRow {
  return {
    kind: "automation-failure",
    id: "run-42",
    automationId: "morning/briefing",
    automationKind: "job",
    title: "Morning briefing",
    workspaceId,
    workspaceLabel: workspaceId ? "Beta" : "User",
    reason: "Run failed",
    occurredAt: "2026-11-18T11:30:00Z",
    stale: false,
  };
}

describe("useMenubarAttentionSelection", () => {
  beforeEach(() => {
    dataScope = { kind: "all" };
    commandWorkspaceId = "global";
    vi.clearAllMocks();
  });

  it("Should open Settings → Hooks for a retired safety-hook row", () => {
    const onOverlayOpenChange = vi.fn();
    const { result } = renderHook(() => useMenubarAttentionSelection(onOverlayOpenChange));

    act(() =>
      result.current({
        kind: "retired-hook",
        id: "retired_task_pre_claim_hook",
        notificationId: "retired-hook:1",
        title: "Safety hook retired: task.run.pre_claim",
        workspaceId: "",
        workspaceLabel: "User",
        reason: "Migrate to loop.execution.pre_claim.",
        occurredAt: "2026-11-18T11:30:00Z",
        stale: false,
      })
    );

    expect(onOverlayOpenChange).toHaveBeenCalledWith("bell", false);
    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "settings",
      route: { pathname: "/settings/hooks", search: {} },
    });
    expect(focusDestination).not.toHaveBeenCalled();
    expect(setActiveWorkspaceId).not.toHaveBeenCalled();
  });

  it("Should bind an automation failure without a project to User", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() => result.current(automationRow("")));

    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "automations",
      route: {
        pathname: "/automations/jobs/morning%2Fbriefing",
        search: { workspace: "@user", from_bell: true },
      },
    });
  });

  it("Should open a failed automation under All projects in its owning project", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() => result.current(automationRow("ws-beta")));

    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "automations",
      route: {
        pathname: "/automations/jobs/morning%2Fbriefing",
        search: { workspace: "ws-beta", from_bell: true },
      },
    });
    expect(focusDestination).not.toHaveBeenCalled();
  });

  it("Should focus a foreign automation's project first in project mode", () => {
    dataScope = { kind: "project", workspaceId: "ws-alpha" };
    commandWorkspaceId = "ws-alpha";
    const { result, rerender } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() => result.current(automationRow("ws-beta")));

    expect(focusDestination).toHaveBeenCalledExactlyOnceWith({
      kind: "project",
      workspaceId: "ws-beta",
    });
    expect(userOpen).not.toHaveBeenCalled();

    dataScope = { kind: "project", workspaceId: "ws-beta" };
    commandWorkspaceId = "ws-beta";
    rerender();

    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "automations",
      route: {
        pathname: "/automations/jobs/morning%2Fbriefing",
        search: { from_bell: true },
      },
    });
  });

  it("Should open an ended MCP sign-in on its exact server in Settings", () => {
    const onOverlayOpenChange = vi.fn();
    const { result } = renderHook(() => useMenubarAttentionSelection(onOverlayOpenChange));

    act(() =>
      result.current({
        kind: "mcp-auth",
        id: "mcp-occ-1",
        notificationId: "mcp-occ-1",
        title: "linear sign-in ended",
        workspaceId: "ws-beta",
        workspaceLabel: "Beta",
        reason: "Sign in again · HTTP 400 invalid_grant",
        occurredAt: "2026-12-09T12:00:00Z",
        stale: false,
        target: {
          server_name: "linear",
          owner: "extension:linear",
          scope: "workspace_profile",
          scope_id: "ws-beta@pf:work",
        },
      })
    );

    expect(onOverlayOpenChange).toHaveBeenCalledWith("bell", false);
    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "settings",
      route: {
        pathname: "/settings/mcp",
        search: {
          server: "linear",
          owner: "extension:linear",
          scope: "workspace_profile",
          scope_id: "ws-beta@pf:work",
          notice: "mcp-occ-1",
        },
      },
    });
    expect(focusDestination).not.toHaveBeenCalled();
    expect(jumpToSession).not.toHaveBeenCalled();
  });

  it("Should jump to the session of a terminal request and ask for its card", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() =>
      result.current({
        kind: "terminal-input",
        id: "req-1",
        notificationId: "terminal-input:1",
        sessionId: "sess-atlas",
        title: "Atlas migration",
        agentName: "claude",
        terminalId: "term-1",
        workspaceId: "ws-beta",
        workspaceLabel: "Beta",
        reason: "Password requested: [sudo] password for pedro:",
        requestedAt: "2026-11-18T11:30:00Z",
        redacted: true,
        stale: false,
      })
    );

    expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "sess-atlas",
      workspaceId: "ws-beta",
      reuseSessionWindow: true,
    });
    expect(sessionTerminalInputFocusStore.getSnapshot().context.request).toMatchObject({
      sessionId: "sess-atlas",
      requestId: "req-1",
    });
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("Should open a terminal input request in place bound to its terminal's scope", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() =>
      result.current({
        kind: "terminal-input",
        id: "req-1",
        terminalId: "term-1",
        workspaceId: "",
      } as OsAttentionRow)
    );

    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "terminal",
      instanceKey: "term-1",
      route: { pathname: "/terminal/term-1", search: { workspace: "@user" } },
    });
    expect(setActiveWorkspaceId).not.toHaveBeenCalled();
  });
});

describe("useMenubarAttentionSelection (Loop rows)", () => {
  beforeEach(() => {
    dataScope = { kind: "all" };
    commandWorkspaceId = "global";
    vi.clearAllMocks();
  });

  const requestRow = (workspaceId: string): OsAttentionRow => ({
    kind: "loop-request",
    id: `${workspaceId}:run-1:review:0`,
    title: "review",
    workspaceId,
    workspaceLabel: "beta",
    runId: "run-1",
    loopName: "triage",
    nodeId: "review",
    itemIndex: 0,
    requestKind: "ask",
    openedAt: "2026-10-21T10:00:00Z",
    stale: false,
  });

  it("Should open another project's Loop request in place under All projects", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() => result.current(requestRow("ws-beta")));

    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "loops",
      route: {
        pathname: "/loop-runs/run-1",
        search: { workspace: "ws-beta", request_node: "review", request_item: 0 },
      },
    });
    expect(focusDestination).not.toHaveBeenCalled();
    expect(setActiveWorkspaceId).not.toHaveBeenCalled();
  });

  it("Should bind a User Loop node row to @user", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() =>
      result.current({
        kind: "loop-node",
        id: "node-1",
        title: "build",
        workspaceId: "",
        runId: "run-u",
        state: "waiting",
      })
    );

    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "loops",
      route: { pathname: "/loop-runs/run-u", search: { workspace: "@user" } },
    });
  });

  it("Should focus a foreign Loop request's project first in project mode", () => {
    dataScope = { kind: "project", workspaceId: "ws-alpha" };
    commandWorkspaceId = "ws-alpha";
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() => result.current(requestRow("ws-beta")));

    expect(focusDestination).toHaveBeenCalledExactlyOnceWith({
      kind: "project",
      workspaceId: "ws-beta",
    });
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("Should jump to a session row's session reusing a Session window", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() =>
      result.current({
        kind: "session",
        id: "sess-beta",
        title: "Fix the build",
        agentName: "claude",
        workspaceId: "ws-beta",
        workspaceLabel: "Beta",
        badge: "waiting-for-input",
        reason: "Waiting for approval",
        changedAt: "2026-11-21T12:00:00Z",
        muted: false,
        stale: false,
      })
    );

    expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "sess-beta",
      agentName: "claude",
      workspaceId: "ws-beta",
      reuseSessionWindow: true,
    });
  });

  it("Should jump to an operator notice's session reusing a Session window", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() =>
      result.current({
        kind: "operator-notice",
        id: "notice-1",
        sessionId: "sess-beta",
        title: "Build finished",
        workspaceId: "ws-beta",
        workspaceLabel: "Beta",
        reason: "Finished",
        occurredAt: "2026-11-21T12:00:00Z",
        stale: false,
      })
    );

    expect(jumpToSession).toHaveBeenCalledExactlyOnceWith({
      sessionId: "sess-beta",
      workspaceId: "ws-beta",
      reuseSessionWindow: true,
    });
  });

  it("Should open Settings → Browser for a notice about the browser logins", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() =>
      result.current({
        kind: "operator-notice",
        id: "notice-2",
        sessionId: "",
        resource: "browser_logins",
        title: "Browser logins imported",
        workspaceId: "",
        workspaceLabel: "User",
        reason: "Agents can use these accounts.",
        occurredAt: "2026-12-23T12:00:00Z",
        stale: false,
      })
    );

    expect(jumpToSession).not.toHaveBeenCalled();
    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "settings",
      route: { pathname: "/settings/browser", search: {} },
    });
  });

  it.each([
    { action: "restart_report", resource: "rst-9f2c10", restart: "rst-9f2c10" },
    { action: "restart_paused", resource: "rst-9f2c10", restart: "rst-9f2c10" },
    // An earlier version named no restart.
    { action: "restart_paused", resource: "daemon", restart: "newest" },
  ])("Should open the report for $action about $resource", ({ action, resource, restart }) => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() =>
      result.current({
        kind: "operator-notice",
        id: "notice-restart",
        sessionId: "",
        action,
        resource,
        title: "Last restart",
        workspaceId: "",
        workspaceLabel: "User",
        reason: "1 needs you.",
        occurredAt: "2027-01-01T15:04:00Z",
        stale: false,
      })
    );

    expect(jumpToSession).not.toHaveBeenCalled();
    expect(userOpen).toHaveBeenCalledExactlyOnceWith({
      app: "settings",
      route: { pathname: "/settings/general", search: { restart, notice: "notice-restart" } },
    });
  });

  it("Should not open Settings for another notice without a session", () => {
    const { result } = renderHook(() => useMenubarAttentionSelection(vi.fn()));

    act(() =>
      result.current({
        kind: "operator-notice",
        id: "notice-3",
        sessionId: "",
        resource: "agent_instance",
        title: "Daily budget almost used",
        workspaceId: "",
        workspaceLabel: "User",
        reason: "The agent used 80% of its budget.",
        occurredAt: "2026-12-23T12:00:00Z",
        stale: false,
      })
    );

    expect(userOpen).not.toHaveBeenCalled();
    expect(jumpToSession).toHaveBeenCalledOnce();
  });
});
