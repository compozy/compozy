// Suite: SessionWindowEmpty derive & label-picker host ownership (#68, #70), and its head.
// Invariant: Initial /sessions without a selected session mounts OsSessionsDeriveHost once so
//            root label marks and row menus can open the label picker; when an enclosing
//            SessionDeriveContext already exists (e.g. inside SessionBoardWindow), no duplicate
//            host is mounted. The head's start edge spans the open rail with the inline view
//            controls, folds them into a menu while the rail is closed, and leaves them to the
//            rail in a phone-width window. A row's rename dialog is there with its request.
// Owning layer: OS session app (systems/os/apps/session)
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useTopbarSlot, type TopbarSlotValue } from "@compozy/ui";
import { SessionDeriveContext } from "@/systems/session";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";

const hostSpy = vi.fn();
const openSettingsSection = vi.fn();
let railOpen = true;
const setOpen = vi.fn((open: boolean) => {
  railOpen = open;
});
let savedRailWidth = 360;
let renameOpen = false;
let mockScope: { kind: "project"; workspaceId: string } | { kind: "all" } | null = {
  kind: "project",
  workspaceId: "ws-empty-test",
};

vi.mock("@compozy/ui", async importOriginal => {
  const actual = await importOriginal<typeof import("@compozy/ui")>();
  return {
    ...actual,
    useTopbarSlot: vi.fn(),
  };
});

vi.mock("@/systems/workspace", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/workspace")>();
  return {
    ...actual,
    useDataScope: () => mockScope,
  };
});

vi.mock("../../../hooks/use-os-app-launcher", () => ({
  useOsAppLauncher: () => ({ openSettingsSection }),
}));

vi.mock("../use-session-window-sidebar", () => ({
  useSessionWindowSidebar: () => ({
    open: railOpen,
    toggle: vi.fn(),
    sessions: [],
    disconnected: false,
    collapsedThreadIds: new Set<string>(),
    subagentThreadIds: { has: () => false },
    view: {},
    onThreadBranchChange: vi.fn(),
    onSelectSession: vi.fn(),
    onNewSession: vi.fn(),
    sessionActions: {},
    rowProcessDialog: { open: false },
    rowLaterDialog: { open: false },
    rowRenameDialog: {
      open: renameOpen,
      session: renameOpen ? primarySessionFixture : null,
      isRenaming: false,
      onOpenChange: vi.fn(),
      onConfirm: vi.fn(),
    },
  }),
}));

vi.mock("@/systems/session/components/session-panel-toggle", () => ({
  SessionPanelToggle: ({ open }: { open: boolean }) => (
    <button data-testid="mock-rail-toggle" data-open={String(open)} type="button" />
  ),
}));
vi.mock("@/systems/session/components/session-board/session-window-view-controls", () => ({
  SessionWindowViewControls: ({ compact }: { compact?: boolean }) => (
    <div data-testid="mock-view-controls" data-compact={String(compact === true)} />
  ),
}));

vi.mock("@/systems/session", async importOriginal => {
  const actual = await importOriginal<typeof import("@/systems/session")>();
  return {
    ...actual,
    useSessionWindowViewState: () => ({ view: "list", setView: vi.fn() }),
    useSessionSidebarState: () => ({ width: savedRailWidth, setOpen }),
    SessionSidebarLayout: ({ sidebar, children }: { sidebar: ReactNode; children: ReactNode }) => (
      <div>
        {sidebar}
        {children}
      </div>
    ),
    SessionSidebar: ({
      open,
      onManageComputers,
    }: {
      open: boolean;
      onManageComputers?: () => void;
    }) => (
      <div data-testid="mock-empty-sidebar" hidden={!open}>
        <button type="button" onClick={onManageComputers}>
          Manage computers
        </button>
      </div>
    ),
  };
});

vi.mock("../../../components/os-sessions-derive-host", () => ({
  OsSessionsDeriveHost: ({
    workspaceId,
    children,
  }: {
    workspaceId: string | null;
    children: (state: { deriveOpen: boolean }) => ReactNode;
  }) => {
    hostSpy(workspaceId);
    return <div data-testid="os-sessions-derive-host">{children({ deriveOpen: false })}</div>;
  },
}));

import { SessionWindowEmpty } from "../session-window-empty";

describe("SessionWindowEmpty", () => {
  beforeEach(() => {
    hostSpy.mockClear();
    setOpen.mockClear();
    openSettingsSection.mockClear();
    railOpen = true;
    savedRailWidth = 360;
    renameOpen = false;
    mockScope = { kind: "project", workspaceId: "ws-empty-test" };
  });

  it("Should mount OsSessionsDeriveHost with the active project workspaceId when no host encloses it", () => {
    render(<SessionWindowEmpty windowId="win-empty-1" />);

    expect(hostSpy).toHaveBeenCalledTimes(1);
    expect(hostSpy).toHaveBeenCalledWith("ws-empty-test");
    expect(screen.getByTestId("os-sessions-derive-host")).toBeInTheDocument();
    expect(screen.getByTestId("mock-empty-sidebar")).toBeInTheDocument();
    expect(screen.getByTestId("session-window-empty")).toBeInTheDocument();
  });

  it("Should pass null workspaceId to OsSessionsDeriveHost under All projects scope", () => {
    mockScope = { kind: "all" };
    render(<SessionWindowEmpty windowId="win-empty-all" />);

    expect(hostSpy).toHaveBeenCalledTimes(1);
    expect(hostSpy).toHaveBeenCalledWith(null);
  });

  it("Should not mount a duplicate OsSessionsDeriveHost when an enclosing SessionDeriveContext exists", () => {
    render(
      <SessionDeriveContext value={vi.fn()}>
        <SessionWindowEmpty windowId="win-empty-nested" />
      </SessionDeriveContext>
    );

    expect(hostSpy).not.toHaveBeenCalled();
    expect(screen.queryByTestId("os-sessions-derive-host")).not.toBeInTheDocument();
    expect(screen.getByTestId("mock-empty-sidebar")).toBeInTheDocument();
    expect(screen.getByTestId("session-window-empty")).toBeInTheDocument();
  });

  it("Should show the rename dialog in the same commit as a row's request", () => {
    const view = render(<SessionWindowEmpty windowId="win-empty-rename" />);
    expect(screen.queryByTestId("session-rename-dialog")).not.toBeInTheDocument();

    renameOpen = true;
    view.rerender(<SessionWindowEmpty windowId="win-empty-rename" />);

    expect(screen.getByTestId("session-rename-dialog")).toBeInTheDocument();
  });

  describe("head", () => {
    let measured: { mockRestore: () => void } | null = null;
    afterEach(() => {
      measured?.mockRestore();
      measured = null;
    });

    const renderHeadStart = () => {
      const slot = vi.mocked(useTopbarSlot).mock.lastCall?.[0] as TopbarSlotValue | undefined;
      render(<>{slot?.start}</>);
      return screen.getByTestId("session-window-head-start");
    };
    const measureWindow = (width: number) => {
      measured = vi
        .spyOn(HTMLElement.prototype, "getBoundingClientRect")
        .mockReturnValue(DOMRect.fromRect({ width, height: 600 }));
    };

    it("Should span the open rail with the rail toggle and the inline view controls", () => {
      render(<SessionWindowEmpty windowId="win-empty-head" />);

      const start = renderHeadStart();
      expect(start.style.width).toBe("calc(360px - 1rem)");
      expect(screen.getByTestId("mock-rail-toggle")).toHaveAttribute("data-open", "true");
      expect(screen.getByTestId("mock-view-controls")).toHaveAttribute("data-compact", "false");
    });

    it("Should keep the head's divider within half a narrow window, as the rail is", () => {
      savedRailWidth = 480;
      measureWindow(800);
      render(<SessionWindowEmpty windowId="win-empty-half" />);

      expect(renderHeadStart().style.width).toBe("calc(400px - 1rem)");
    });

    it("Should fold the view controls into a menu while the rail is closed", () => {
      railOpen = false;
      render(<SessionWindowEmpty windowId="win-empty-closed" />);

      const start = renderHeadStart();
      expect(start.style.width).toBe("");
      expect(screen.getByTestId("mock-rail-toggle")).toHaveAttribute("data-open", "false");
      expect(screen.getByTestId("mock-view-controls")).toHaveAttribute("data-compact", "true");
    });

    it("Should leave the view controls to the rail in a phone-width window", async () => {
      const user = userEvent.setup();
      measureWindow(600);
      railOpen = false;
      const view = render(<SessionWindowEmpty windowId="win-empty-phone" />);

      renderHeadStart();
      expect(screen.getByTestId("mock-rail-toggle")).toBeInTheDocument();
      expect(screen.queryByTestId("mock-view-controls")).not.toBeInTheDocument();
      expect(screen.queryByText(/Pick one from the list/)).not.toBeInTheDocument();
      expect(screen.getByTestId("mock-empty-sidebar")).not.toBeVisible();
      await user.click(screen.getByRole("button", { name: "Show sessions" }));
      expect(setOpen).toHaveBeenCalledWith(true);
      view.rerender(<SessionWindowEmpty windowId="win-empty-phone" />);
      expect(screen.getByTestId("mock-empty-sidebar")).toBeVisible();
      expect(screen.queryByRole("button", { name: "Show sessions" })).not.toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "Manage computers" }));
      expect(openSettingsSection).toHaveBeenCalledWith("computers");
    });
  });
});
