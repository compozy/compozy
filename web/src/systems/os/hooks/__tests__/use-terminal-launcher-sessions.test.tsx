// Suite: terminal launcher attach
// Invariant: a terminal opens beside its session while that session is on screen, with the session
// focused first so the split lands next to it. It opens where any other item opens when its
// session is not on screen or it has no session. An open terminal window only takes the focus.
// Boundary IN: useTerminalLauncherAttach over the live window projection.
// Boundary OUT: split placement (routing-coordinator.test.ts) and scope changes (use-attention-jump.test.tsx).
import { act, renderHook, waitFor } from "@testing-library/react";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import {
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  DEV_SERVER_TERMINAL,
  TERMINAL_FIXTURE_SESSION,
  TERMINAL_FIXTURE_SUBAGENT_SESSION,
} from "@/systems/terminal/mocks/terminal-fixtures";
import type { TerminalInfo } from "@/systems/terminal";

import { OsShellContext, type OsShellHandle } from "../../contexts/os-shell-context";
import type { OsWindow } from "../../lib/os-types";

const { openItem, notifyUser } = vi.hoisted(() => ({ openItem: vi.fn(), notifyUser: vi.fn() }));
vi.mock("../use-open-target", () => ({ useOpenTarget: () => openItem }));
vi.mock("@/lib/user-feedback", () => ({ notifyUser }));

import { useTerminalLauncherAttach } from "../use-terminal-launcher-sessions";

const coordinator = {
  userFocus: vi.fn(),
  userOpen: vi.fn(),
  userRetarget: vi.fn(),
};

function windowFixture(
  id: string,
  app: OsWindow["app"],
  instanceKey: string,
  overrides: Partial<OsWindow> = {}
): OsWindow {
  return {
    id,
    app,
    instanceKey,
    route: { pathname: app === "terminal" ? `/terminal/${instanceKey}` : `/${app}`, search: {} },
    navStack: [],
    desktopId: "desktop:one",
    tabId: `tab:${id}`,
    nodeId: `leaf:${id}`,
    pinned: false,
    inSplit: false,
    tabActive: true,
    shown: true,
    ...overrides,
  };
}

function attach(
  terminal: TerminalInfo,
  windows: readonly OsWindow[],
  focusedId: string | null = null
) {
  const state = {
    snapshot: {},
    client: {},
    windowManagerConfig: {},
    hydration: "live",
    windows: Object.fromEntries(windows.map(window => [window.id, window])),
    activeDesktopId: "desktop:one",
    focusedId,
  };
  const shell = {
    manager: { getState: () => state },
    projection: { get: () => state },
    coordinator,
  } as unknown as OsShellHandle;
  const { result } = renderHook(
    () =>
      useTerminalLauncherAttach([AGENT_RUNNING_TERMINAL, AGENT_SUDO_TERMINAL, DEV_SERVER_TERMINAL]),
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <OsShellContext.Provider value={shell}>{children}</OsShellContext.Provider>
      ),
    }
  );
  act(() => result.current(terminal));
}

const homeSession = windowFixture("window:home", "session", TERMINAL_FIXTURE_SESSION);
const split = expect.objectContaining({
  app: "terminal",
  instanceKey: AGENT_SUDO_TERMINAL.id,
  placement: "split",
});

describe("useTerminalLauncherAttach", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    coordinator.userFocus.mockResolvedValue(true);
    coordinator.userOpen.mockResolvedValue("window:terminal");
    coordinator.userRetarget.mockResolvedValue(true);
  });

  it("Should focus the session on screen and then open its terminal in a split", async () => {
    attach(AGENT_SUDO_TERMINAL, [homeSession]);

    await waitFor(() => expect(coordinator.userOpen).toHaveBeenCalledExactlyOnceWith(split));
    expect(coordinator.userFocus).toHaveBeenCalledExactlyOnceWith(homeSession.id);
    expect(coordinator.userFocus).toHaveBeenCalledBefore(coordinator.userOpen);
    expect(openItem).not.toHaveBeenCalled();
  });

  it("Should prefer the session that opened the terminal over the session above it", async () => {
    const subagent = windowFixture("window:subagent", "session", TERMINAL_FIXTURE_SUBAGENT_SESSION);
    attach(AGENT_SUDO_TERMINAL, [homeSession, subagent]);

    await waitFor(() => expect(coordinator.userOpen).toHaveBeenCalledExactlyOnceWith(split));
    expect(coordinator.userFocus).toHaveBeenCalledExactlyOnceWith(subagent.id);
  });

  it("Should give a terminal of the same session its place on screen", async () => {
    const sibling = windowFixture("window:sibling", "terminal", AGENT_RUNNING_TERMINAL.id);
    attach(AGENT_SUDO_TERMINAL, [homeSession, sibling]);

    await waitFor(() =>
      expect(coordinator.userRetarget).toHaveBeenCalledExactlyOnceWith(
        sibling.id,
        expect.objectContaining({ instanceKey: AGENT_SUDO_TERMINAL.id })
      )
    );
    expect(coordinator.userOpen).not.toHaveBeenCalled();
  });

  it("Should only go to a terminal that already has a window", async () => {
    const open = windowFixture("window:sudo", "terminal", AGENT_SUDO_TERMINAL.id);
    attach(AGENT_SUDO_TERMINAL, [homeSession, open]);

    await waitFor(() => expect(coordinator.userOpen).toHaveBeenCalledOnce());
    expect(coordinator.userFocus).not.toHaveBeenCalled();
    expect(coordinator.userRetarget).not.toHaveBeenCalled();
  });

  it.each([
    { name: "has no window", terminal: AGENT_SUDO_TERMINAL, windows: [] },
    {
      name: "is behind another tab",
      terminal: AGENT_SUDO_TERMINAL,
      windows: [{ ...homeSession, shown: false }],
    },
    {
      name: "is on another desktop",
      terminal: AGENT_SUDO_TERMINAL,
      windows: [{ ...homeSession, desktopId: "desktop:two" }],
    },
    { name: "does not exist", terminal: DEV_SERVER_TERMINAL, windows: [homeSession] },
  ])("Should open where other items open when its session $name", ({ terminal, windows }) => {
    attach(terminal, windows);

    expect(openItem).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ app: "terminal", instanceKey: terminal.id }),
      expect.any(String)
    );
    expect(coordinator.userFocus).not.toHaveBeenCalled();
    expect(coordinator.userOpen).not.toHaveBeenCalled();
  });

  it("Should say so when the terminal does not open", async () => {
    coordinator.userOpen.mockRejectedValue(new Error("stale layout"));
    attach(AGENT_SUDO_TERMINAL, [homeSession]);

    await waitFor(() =>
      expect(notifyUser).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ tone: "error" }))
    );
  });
});
