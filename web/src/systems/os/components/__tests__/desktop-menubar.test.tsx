// Suite: DesktopMenubar scope-control wiring
// Invariant: while scope resolution is pending the globe control is
// aria-disabled, matching the runtime-workspace query lock at the root; once
// settled it is never locked, so zero projects can still turn All projects off.
// The command-palette control carries the live palette chord as
// aria-keyshortcuts once the keymap is known, and nothing before. The tray's
// All desktops control toggles the desktops overlay; Settings is not a tray
// control (it lives in the system menu). The Provider usage control sits
// right before the bell while the profile has usage targets, and holds that
// slot in its loading shape while the first usage read is pending; opening
// it asks for a background refresh of stale rows, and its footer opens the
// Usage app and the Provider usage settings (or their routes in a degraded
// shell). The panel has its own code: the popover keeps its name while that code
// loads and when it does not load. While the runtime resumes sessions after a restart, the tray shows
// one status pill with the recovery progress, and its tooltip lists the steps. The open bell shows
// the approval devices that wait on each connected computer, not only on this one.
// Owning layer: desktop-menubar.tsx. Canonical suite: this file.
// Boundary: daemon reads and refreshes run over a stubbed `fetch`.
import { onlineManager, QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { toast, UIProvider } from "@compozy/ui";
import { DAEMON_NETWORK_POLICY } from "@/integrations/tanstack-query/daemon-network-policy";
import { resetProfileViews } from "@/systems/profiles";
import type { ProviderUsageEnvelope } from "@/systems/provider-usage";
import { createDeferred } from "@/test/event-recorder";
import type { WorkspacePayload, WorktreeListingByWorkspace } from "@/systems/workspace";
import { primaryWorkspaceFixture, worktreeListingFixture } from "@/systems/workspace/mocks";
import {
  codexOkTarget,
  statusTargets,
  usageEnvelope,
  usageTarget,
  usageTray,
} from "@/systems/provider-usage/mocks";

import type { OsAttentionModel } from "../../hooks/use-os-attention";
import { CmdPaletteRegistryProvider } from "../../contexts/cmd-palette-registry-context";
import { paletteRegistryFixture, resolvedPaletteCommand } from "../../mocks/cmd-palette-fixtures";
import type { ResolvedPaletteCommand } from "../../lib/cmd-palette-types";
import type { DesktopOverlay } from "../../hooks/use-desktop-overlays";
import { computersListOptions } from "@/systems/computers/lib/query-options";
import { DEFAULT_COMPUTERS_LIST } from "@/systems/computers/mocks/handlers";
import { credentialKeysFor } from "@/systems/credentials";
import {
  pendingApproverFixture,
  signingContextFixture,
} from "@/systems/credentials/mocks/fixtures";
import { settingsKeys } from "@/systems/settings";
import { scheduledRestartFixture } from "@/systems/settings/mocks";
import { runtimeIdentityOptions, type RuntimeIdentityPayload } from "@/systems/status";
import { runtimeIdentityFixture } from "@/systems/status/mocks/fixtures";
import { DesktopMenubar } from "../desktop-menubar";

const shell = vi.hoisted(() => ({
  hydration: "live" as "live" | "loading",
  coordinator: { userOpen: vi.fn(), userNavigate: vi.fn() },
}));

vi.mock("../../hooks/use-desktop", () => ({
  useDesktop: (selector: (state: object) => unknown) =>
    selector({
      hydration: shell.hydration,
      snapshot: {},
      client: {},
      windowManagerConfig: {},
    }),
}));

vi.mock("../../hooks/use-os-shell", () => ({
  useOsShell: () => ({ coordinator: shell.coordinator }),
}));

/** The load of the code of the Usage panel. The app shares one load, so a test holds it here. */
const usagePanelCode = vi.hoisted((): { held: boolean; failure: Error | null } => ({
  held: false,
  failure: null,
}));

vi.mock("@/hooks/use-deferred-component", async importOriginal => {
  const original = await importOriginal<typeof import("@/hooks/use-deferred-component")>();
  const useDeferredComponent: typeof original.useDeferredComponent = source => {
    const result = original.useDeferredComponent(source);
    if (usagePanelCode.failure) throw usagePanelCode.failure;
    return usagePanelCode.held ? { component: null } : result;
  };
  return { ...original, useDeferredComponent };
});

vi.mock("../../hooks/use-menubar-actions", () => ({
  useMenubarActions: () => ({
    menusVisible: false,
    canOpenApps: false,
    openApp: vi.fn(),
    openUpdates: vi.fn(),
    newAgent: vi.fn(),
  }),
}));

const jumpToSession = vi.hoisted(() => vi.fn());

vi.mock("../../hooks/use-attention-jump", () => ({
  useAttentionJump: () => jumpToSession,
}));

vi.mock("../../hooks/use-open-target", () => ({
  useOpenTarget: () => vi.fn(),
}));

const ATTENTION: OsAttentionModel = {
  badges: {},
  notificationCount: 0,
  sections: { needsYou: [], finished: [] },
  sessions: [],
  attentionSessionsDisconnected: false,
  sessionsDisconnected: false,
  loopRequestsDisconnected: false,
  loading: false,
};

const NOW = Date.now();
const SECOND = 1_000;

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

/**
 * The daemon over `fetch`: usage reads and refreshes answer `envelope`, and the runtime identity
 * answers `identity` when one is given.
 */
function serveUsage(envelope: ProviderUsageEnvelope, identity?: RuntimeIdentityPayload) {
  vi.mocked(globalThis.fetch).mockImplementation(input => {
    const url = input instanceof Request ? input.url : String(input);
    if (url.includes("/api/provider-usage")) return Promise.resolve(jsonResponse(envelope));
    if (identity && url.includes("/api/status/identity")) {
      return Promise.resolve(jsonResponse(identity));
    }
    return Promise.resolve(jsonResponse({ error: "not found", code: "not_found" }, 404));
  });
}

function usageRequests(): Request[] {
  return vi
    .mocked(globalThis.fetch)
    .mock.calls.map(([input]) => input)
    .filter((input): input is Request => input instanceof Request)
    .filter(request => request.url.includes("/api/provider-usage"));
}

const codexWeekly = usageEnvelope([codexOkTarget(NOW)], { tray: usageTray({}, NOW) }, NOW);

beforeEach(() => {
  vi.stubGlobal("fetch", vi.fn());
  serveUsage(usageEnvelope([], { enabled: false }, NOW));
  shell.hydration = "live";
  usagePanelCode.held = false;
  usagePanelCode.failure = null;
  shell.coordinator.userOpen.mockReset();
  shell.coordinator.userNavigate.mockReset();
});

afterEach(() => {
  vi.unstubAllGlobals();
  resetProfileViews();
  vi.restoreAllMocks();
});

function renderMenubar({
  commands = [],
  scopePending = false,
  breadthMode = "focused",
  onToggleAllProjects = vi.fn(),
  activeOverlay = null,
  onOverlayOpenChange = vi.fn(),
  usage,
  workspaces = [],
  worktreesByWorkspace,
  seed,
}: {
  commands?: readonly ResolvedPaletteCommand[];
  scopePending?: boolean;
  breadthMode?: "all" | "focused";
  onToggleAllProjects?: () => void;
  activeOverlay?: DesktopOverlay | null;
  onOverlayOpenChange?: (overlay: DesktopOverlay, open: boolean) => void;
  /** Cached and served usage envelope for the default profile. */
  usage?: ProviderUsageEnvelope;
  workspaces?: WorkspacePayload[];
  /** Gives git-backed project rows their worktree submenu. */
  worktreesByWorkspace?: WorktreeListingByWorkspace;
  /** Puts more daemon answers in the cache. */
  seed?: (queryClient: QueryClient) => void;
} = {}) {
  const queryClient = new QueryClient({
    defaultOptions: {
      ...DAEMON_NETWORK_POLICY,
      queries: { ...DAEMON_NETWORK_POLICY.queries, enabled: false, retry: false },
    },
  });
  if (usage) {
    serveUsage(usage);
    queryClient.setQueryData(["computer", "local", "provider-usage", "envelope", "default"], usage);
  }
  seed?.(queryClient);
  const tree = (listed: WorkspacePayload[], overlay = activeOverlay) => (
    <QueryClientProvider client={queryClient}>
      <UIProvider reducedMotion="never" skipAnimations>
        <CmdPaletteRegistryProvider registry={paletteRegistryFixture(commands)}>
          <DesktopMenubar
            workspaces={listed}
            activeWorkspace={undefined}
            breadthMode={breadthMode}
            focus={{ kind: "user" }}
            scopePending={scopePending}
            onToggleAllProjects={onToggleAllProjects}
            onSelectWorkspace={vi.fn()}
            onAddWorkspace={vi.fn()}
            onRunCommand={vi.fn()}
            activeOverlay={overlay}
            onOverlayOpenChange={onOverlayOpenChange}
            attention={ATTENTION}
            update={{ state: "hidden" }}
            worktreesByWorkspace={worktreesByWorkspace}
            onCreateWorktree={worktreesByWorkspace ? vi.fn() : undefined}
          />
        </CmdPaletteRegistryProvider>
      </UIProvider>
    </QueryClientProvider>
  );
  const view = render(tree(workspaces));
  return {
    ...view,
    /** The catalog answers a new project list (archived or removed elsewhere). */
    setWorkspaces: (next: WorkspacePayload[]) => view.rerender(tree(next)),
    setOverlay: (next: DesktopOverlay | null) => view.rerender(tree(workspaces, next)),
  };
}

// #1029: a menubar menu cannot nest a context menu, so a context click on a project row closes
// the workspace menu and the host opens that project's actions at the point; the confirm
// outlives the menu that opened it.
describe("DesktopMenubar project context menu", () => {
  it("Should restore reachable focus after the source menu closes and the project menu is dismissed", async () => {
    const user = userEvent.setup();
    const project = { ...primaryWorkspaceFixture, archived_at: null };
    const { setOverlay } = renderMenubar({
      workspaces: [project],
      activeOverlay: "workspace-menu",
    });
    const row = await screen.findByTestId(`os-workspace-option-${project.id}`);
    act(() => row.focus());
    fireEvent.keyDown(row, { key: "F10", shiftKey: true });
    setOverlay(null);
    expect(await screen.findByTestId(`workspace-project-menu-${project.id}`)).toBeVisible();
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByTestId(`workspace-project-menu-${project.id}`)).toBeNull()
    );
    expect(document.querySelector('[data-slot="os-menubar-workspace"]')).toHaveFocus();
  });

  it("Should relay a project row's context click to that project's actions", async () => {
    const user = userEvent.setup();
    const onOverlayOpenChange = vi.fn();
    const project = { ...primaryWorkspaceFixture, archived_at: null };
    renderMenubar({ workspaces: [project], activeOverlay: "workspace-menu", onOverlayOpenChange });

    const row = await screen.findByTestId(`os-workspace-option-${project.id}`);
    // Shift+F10 on the focused row relays the same click from the keyboard.
    fireEvent.keyDown(row, { key: "F10", shiftKey: true });
    expect(onOverlayOpenChange).toHaveBeenCalledWith("workspace-menu", false);
    expect(await screen.findByTestId(`workspace-project-menu-${project.id}`)).toBeVisible();
    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByTestId(`workspace-project-menu-${project.id}`)).toBeNull()
    );
    expect(fireEvent.contextMenu(row, { clientX: 40, clientY: 60 })).toBe(false);
    const menu = await screen.findByTestId(`workspace-project-menu-${project.id}`);
    await user.click(within(menu).getByRole("menuitem", { name: "Archive project" }));
    expect(await screen.findByRole("dialog", { name: `Archive ${project.name}?` })).toBeVisible();
    await waitFor(() =>
      expect(screen.queryByTestId(`workspace-project-menu-${project.id}`)).toBeNull()
    );
  });

  it("Should drop the relayed menu and its idle confirm once the project leaves the catalog", async () => {
    const user = userEvent.setup();
    const project = { ...primaryWorkspaceFixture, archived_at: null };
    const { setWorkspaces } = renderMenubar({
      workspaces: [project],
      activeOverlay: "workspace-menu",
    });

    const row = await screen.findByTestId(`os-workspace-option-${project.id}`);
    const menuId = `workspace-project-menu-${project.id}`;
    // An open menu closes when its project leaves and stays closed when it returns.
    fireEvent.contextMenu(row, { clientX: 40, clientY: 60 });
    expect(await screen.findByTestId(menuId)).toBeVisible();
    setWorkspaces([]);
    await waitFor(() => expect(screen.queryByTestId(menuId)).toBeNull());
    setWorkspaces([project]);
    expect(screen.queryByTestId(menuId)).toBeNull();

    fireEvent.contextMenu(await screen.findByTestId(`os-workspace-option-${project.id}`), {
      clientX: 40,
      clientY: 60,
    });
    const menu = await screen.findByTestId(menuId);
    await user.click(within(menu).getByRole("menuitem", { name: "Archive project" }));
    expect(await screen.findByRole("dialog", { name: `Archive ${project.name}?` })).toBeVisible();

    // Archived from another window: the idle confirm closes and does not reopen on return.
    setWorkspaces([]);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    setWorkspaces([project]);
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.queryByTestId(`workspace-project-menu-${project.id}`)).toBeNull();
  });

  it("Should keep a failed removal readable, but not retryable, once its project leaves", async () => {
    const user = userEvent.setup();
    const project = { ...primaryWorkspaceFixture, archived_at: null };
    const { setWorkspaces } = renderMenubar({
      workspaces: [project],
      activeOverlay: "workspace-menu",
    });

    fireEvent.contextMenu(await screen.findByTestId(`os-workspace-option-${project.id}`), {
      clientX: 40,
      clientY: 60,
    });
    const menu = await screen.findByTestId(`workspace-project-menu-${project.id}`);
    await user.click(within(menu).getByRole("menuitem", { name: "Remove project" }));
    const dialog = await screen.findByRole("dialog", { name: `Remove ${project.name}?` });
    // The stubbed daemon refuses the removal.
    await user.click(within(dialog).getByRole("button", { name: "Remove project" }));
    const error = await within(dialog).findByRole("alert");

    setWorkspaces([]);
    expect(screen.getByRole("dialog", { name: `Remove ${project.name}?` })).toBeVisible();
    expect(error).toBeVisible();
    // Neither the confirm nor its Archive instead can act on a project the catalog dropped.
    expect(within(dialog).getByRole("button", { name: "Remove project" })).toBeDisabled();
    expect(within(dialog).getByRole("button", { name: "Archive instead" })).toBeDisabled();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
});

// #1057: Archive project closes the submenu with the workspace menu, so the host opens the same
// confirm the context menu uses, blockers included, and focus returns to the project trigger.
describe("DesktopMenubar project submenu archive", () => {
  it("Should open the archive confirm from the project submenu and return focus on cancel", async () => {
    const user = userEvent.setup();
    const onOverlayOpenChange = vi.fn();
    const project = { ...primaryWorkspaceFixture, archived_at: null };
    vi.mocked(globalThis.fetch).mockImplementation(input => {
      const url = input instanceof Request ? input.url : String(input);
      if (url.includes(`/api/workspaces/${project.id}/archive`)) {
        return Promise.resolve(
          jsonResponse(
            {
              error: "project has active work",
              code: "workspace_busy",
              blockers: [{ kind: "session", id: "sess-1", name: "Fix the build" }],
            },
            409
          )
        );
      }
      return Promise.resolve(jsonResponse({ error: "not found", code: "not_found" }, 404));
    });
    const { setOverlay } = renderMenubar({
      workspaces: [project],
      activeOverlay: "workspace-menu",
      onOverlayOpenChange,
      worktreesByWorkspace: { [project.id]: worktreeListingFixture },
    });

    const row = await screen.findByTestId(`os-workspace-option-${project.id}`);
    act(() => row.focus());
    await user.keyboard("{ArrowRight}");
    const submenu = await screen.findByTestId(`os-worktree-submenu-${project.id}`);
    // Archive alone: Remove project stays off the hover menu.
    expect(within(submenu).queryByRole("menuitem", { name: "Remove project" })).toBeNull();
    await user.click(within(submenu).getByRole("menuitem", { name: "Archive project" }));
    expect(onOverlayOpenChange).toHaveBeenCalledWith("workspace-menu", false);
    setOverlay(null);

    const dialog = await screen.findByRole("dialog", { name: `Archive ${project.name}?` });
    await user.click(within(dialog).getByRole("button", { name: "Archive project" }));
    expect(await within(dialog).findByText("session: Fix the build")).toBeVisible();
    await user.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(document.querySelector('[data-slot="os-menubar-workspace"]')).toHaveFocus();
  });

  it("Should close the confirm once the archive succeeds and drop the project row", async () => {
    const user = userEvent.setup();
    const project = { ...primaryWorkspaceFixture, archived_at: null };
    vi.mocked(globalThis.fetch).mockImplementation(input => {
      const url = input instanceof Request ? input.url : String(input);
      if (url.includes(`/api/workspaces/${project.id}/archive`)) {
        return Promise.resolve(
          jsonResponse({ workspace: { ...project, archived_at: "2026-10-30T19:00:00Z" } })
        );
      }
      return Promise.resolve(jsonResponse({ error: "not found", code: "not_found" }, 404));
    });
    const { setOverlay, setWorkspaces } = renderMenubar({
      workspaces: [project],
      activeOverlay: "workspace-menu",
      worktreesByWorkspace: { [project.id]: worktreeListingFixture },
    });

    act(() => screen.getByTestId(`os-workspace-option-${project.id}`).focus());
    await user.keyboard("{ArrowRight}");
    const submenu = await screen.findByTestId(`os-worktree-submenu-${project.id}`);
    await user.click(within(submenu).getByRole("menuitem", { name: "Archive project" }));
    setOverlay(null);
    const dialog = await screen.findByRole("dialog", { name: `Archive ${project.name}?` });
    await user.click(within(dialog).getByRole("button", { name: "Archive project" }));

    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(document.querySelector('[data-slot="os-menubar-workspace"]')).toHaveFocus();
    // The catalog refetch drops the archived project from the reopened top-bar list.
    setWorkspaces([]);
    await screen.findByTestId("os-workspace-menu");
    expect(screen.queryByTestId(`os-workspace-option-${project.id}`)).toBeNull();
  });
});

describe("DesktopMenubar scope control", () => {
  it("Should aria-disable the scope control while scope resolution is pending [RA0289]", () => {
    renderMenubar({ scopePending: true });

    expect(screen.getByTestId("os-global-scope-toggle")).toHaveAttribute("aria-disabled", "true");
  });

  it("Should leave the globe unlocked with zero projects so turning it off lands on User", async () => {
    const user = userEvent.setup();
    const onToggleAllProjects = vi.fn();
    renderMenubar({ breadthMode: "all", onToggleAllProjects });

    const globe = screen.getByTestId("os-global-scope-toggle");
    expect(globe).not.toHaveAttribute("aria-disabled");
    expect(globe).toHaveAttribute("aria-pressed", "true");
    expect(globe).toHaveAccessibleName("All projects");
    await user.click(globe);
    expect(onToggleAllProjects).toHaveBeenCalledOnce();
  });
});

describe("DesktopMenubar command palette control", () => {
  it("Should expose the live palette chord as aria-keyshortcuts", () => {
    const { container } = renderMenubar({
      commands: [
        resolvedPaletteCommand({
          id: "palette.open",
          title: "Command palette",
          bindings: ["meta+KeyK"],
          chords: ["⌘K"],
        }),
      ],
    });

    expect(container.querySelector('[data-slot="os-menubar-command"]')).toHaveAttribute(
      "aria-keyshortcuts",
      "Meta+K"
    );
  });

  it("Should omit aria-keyshortcuts until the palette keymap is known", () => {
    const { container } = renderMenubar();

    expect(container.querySelector('[data-slot="os-menubar-command"]')).not.toHaveAttribute(
      "aria-keyshortcuts"
    );
  });
});

describe("DesktopMenubar tray", () => {
  it("Should toggle the desktops overview from the All desktops control", async () => {
    const user = userEvent.setup();
    const onOverlayOpenChange = vi.fn();
    const view = renderMenubar({ onOverlayOpenChange });

    const allDesktops = screen.getByRole("button", { name: "All desktops" });
    expect(allDesktops).toHaveAttribute("aria-expanded", "false");
    await user.click(allDesktops);
    expect(onOverlayOpenChange).toHaveBeenLastCalledWith("desktops", true);

    view.unmount();
    renderMenubar({ activeOverlay: "desktops", onOverlayOpenChange });
    const expanded = screen.getByRole("button", { name: "All desktops" });
    expect(expanded).toHaveAttribute("aria-expanded", "true");
    await user.click(expanded);
    expect(onOverlayOpenChange).toHaveBeenLastCalledWith("desktops", false);
  });

  it("Should show what a scheduled restart waits for and open that session", async () => {
    const user = userEvent.setup();
    renderMenubar({
      seed: queryClient =>
        queryClient.setQueryData(
          settingsKeys.forComputer().restartSchedule({ profile: "default" }),
          {
            supported: true,
            schedule: { ...scheduledRestartFixture, hidden: { items: 1 } },
          }
        ),
    });

    expect(screen.queryByTestId("os-menubar-update")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Restarts when idle" }));
    const details = await screen.findByTestId("os-menubar-restart-wait-details");
    expect(details).toHaveTextContent("Agent working · docs-site");
    expect(details).toHaveTextContent("1 more item belongs to other profiles.");

    await user.click(within(details).getByRole("button", { name: /Translate the update page/ }));
    expect(jumpToSession).toHaveBeenCalledWith({
      sessionId: "sess_translate",
      workspaceId: "ws_docs",
      reuseSessionWindow: true,
    });
    await waitFor(() => expect(screen.queryByTestId("os-menubar-restart-wait-details")).toBeNull());
  });

  it("Should leave Settings out of the tray and every tray control outside the menubars", () => {
    renderMenubar();

    expect(screen.queryByRole("button", { name: "Settings" })).not.toBeInTheDocument();
    for (const name of ["All desktops", "Attention", "Command palette"]) {
      expect(screen.getByRole("button", { name }).closest('[role="menubar"]')).toBeNull();
    }
  });
});

describe("DesktopMenubar devices to confirm", () => {
  it("Should show a device that waits on another connected computer", async () => {
    const studio = "cmp_studio";
    const [computer] = DEFAULT_COMPUTERS_LIST.computers;
    renderMenubar({
      activeOverlay: "bell",
      seed: queryClient => {
        queryClient.setQueryData(computersListOptions().queryKey, {
          ...DEFAULT_COMPUTERS_LIST,
          computers: [{ ...computer!, id: studio, name: "Mac Studio" }],
        });
        queryClient.setQueryData(runtimeIdentityOptions(true, studio).queryKey, {
          ...runtimeIdentityFixture,
          capabilities: ["credentials.v1"],
        });
        const credentialKeys = credentialKeysFor(studio);
        queryClient.setQueryData(
          credentialKeys.signingContext(),
          signingContextFixture({ device_id: "macbook" })
        );
        queryClient.setQueryData(credentialKeys.approvers(), [pendingApproverFixture()]);
      },
    });

    const section = within(await screen.findByTestId("os-bell-credential-devices"));
    expect(section.getByText("Let MacBook Pro approve passwords?")).toBeVisible();
    expect(section.getByText(/for agents on Mac Studio/)).toBeVisible();
  });
});

function identityInPhase(phase: string, step?: string): RuntimeIdentityPayload {
  const readiness = { phase, step, since: "2026-11-30T00:00:00Z" };
  return { ...runtimeIdentityFixture, daemon: { ...runtimeIdentityFixture.daemon, readiness } };
}

describe("DesktopMenubar runtime recovery status", () => {
  it("Should show the recovery progress and list every step while sessions resume", async () => {
    const user = userEvent.setup();
    serveUsage(
      usageEnvelope([], { enabled: false }, NOW),
      identityInPhase("serving", "resumeBootInterruptedSessions")
    );
    renderMenubar();

    const pill = await screen.findByRole("status", {
      name: "Resuming interrupted sessions, step 3 of 5",
    });
    expect(pill).toHaveTextContent("Resuming3/5");

    await user.hover(pill);
    const details = await screen.findByTestId("daemon-recovery-status-details");
    expect(details).toHaveTextContent(
      "You can read your sessions now. Sending opens again when this finishes."
    );
    const steps = within(details).getAllByRole("listitem");
    expect(steps.map(step => step.dataset.state)).toEqual([
      "done",
      "done",
      "running",
      "idle",
      "idle",
    ]);
    expect(steps[2]).toHaveAttribute("aria-current", "step");
  });

  it("Should keep recovery details open after a tap until the user dismisses them", async () => {
    const user = userEvent.setup();
    serveUsage(
      usageEnvelope([], { enabled: false }, NOW),
      identityInPhase("serving", "recoverBootMonitors")
    );
    renderMenubar();

    const pill = await screen.findByRole("status", { name: "Restoring monitors, step 4 of 5" });
    await user.pointer({ keys: "[TouchA]", target: pill });
    fireEvent.mouseLeave(pill, { relatedTarget: document.body });
    const details = await screen.findByTestId("daemon-recovery-status-details");
    expect(within(details).getAllByRole("listitem")[3]).toHaveAttribute("aria-current", "step");
    expect(pill).toHaveAttribute("data-popup-open");

    await user.pointer({ keys: "[TouchA]", target: document.body });
    await waitFor(() => expect(details).not.toBeInTheDocument());
  });

  it("Should open the recovery steps from the keyboard", async () => {
    serveUsage(
      usageEnvelope([], { enabled: false }, NOW),
      identityInPhase("serving", "recoverBootMonitors")
    );
    renderMenubar();

    const pill = await screen.findByRole("status", {
      name: "Restoring monitors, step 4 of 5",
    });
    act(() => pill.focus());
    expect(pill).toHaveFocus();
    const details = await screen.findByTestId("daemon-recovery-status-details");
    expect(within(details).getAllByRole("listitem")[3]).toHaveAttribute("aria-current", "step");
  });

  it("Should show no count for a recovery step with no name", async () => {
    serveUsage(usageEnvelope([], { enabled: false }, NOW), identityInPhase("serving"));
    renderMenubar();

    const pill = await screen.findByRole("status", { name: "Resuming your sessions" });
    expect(pill).toHaveTextContent(/^Resuming$/);
  });

  it("Should show no recovery status once the runtime is ready", async () => {
    serveUsage(usageEnvelope([], { enabled: false }, NOW), identityInPhase("ready"));
    renderMenubar();

    await waitFor(() =>
      expect(
        vi
          .mocked(globalThis.fetch)
          .mock.calls.some(([input]) =>
            String(input instanceof Request ? input.url : input).includes("/api/status/identity")
          )
      ).toBe(true)
    );
    expect(screen.queryByTestId("daemon-recovery-status")).not.toBeInTheDocument();
  });
});

describe("DesktopMenubar provider usage control", () => {
  function trayOrder(container: HTMLElement): string[] {
    return Array.from(
      container.querySelectorAll('[data-slot="os-menubar-tray"] [data-slot^="os-menubar-"]')
    ).map(element => element.getAttribute("data-slot") ?? "");
  }

  // The control sits right before the bell; the pager and All desktops lead the tray. DOM order is
  // the visual and tab order.
  it("Should sit right before the bell while the profile has targets", () => {
    const { container } = renderMenubar({ usage: codexWeekly });

    expect(
      screen.getByRole("button", { name: /^Usage, Codex, Weekly 28% left, resets in / })
    ).toHaveAttribute("aria-haspopup", "dialog");
    expect(trayOrder(container)).toEqual([
      "os-menubar-desktops",
      "os-menubar-usage",
      "os-menubar-bell",
      "os-menubar-command",
    ]);
  });

  function holdUsageRead(): () => ((response: Response) => void) | undefined {
    let answer: ((response: Response) => void) | undefined;
    vi.mocked(globalThis.fetch).mockImplementation(
      input =>
        new Promise<Response>(resolve => {
          const url = input instanceof Request ? input.url : String(input);
          if (url.includes("/api/provider-usage") && !url.includes("/stream")) answer = resolve;
          else resolve(jsonResponse({ error: "not found", code: "not_found" }, 404));
        })
    );
    return () => answer;
  }

  // Invariant: the slot before the bell is held while the first read is pending, so a target
  // answer lands in place and the controls already on screen do not move.
  it("Should hold the usage slot while the first read is pending", async () => {
    const answer = holdUsageRead();
    const { container } = renderMenubar();

    await waitFor(() => expect(answer()).toBeTypeOf("function"));
    const pending = screen.getByRole("button", { name: "Usage, reading" });
    expect(pending).toHaveAttribute("data-loading", "true");
    expect(trayOrder(container)).toEqual([
      "os-menubar-desktops",
      "os-menubar-usage",
      "os-menubar-bell",
      "os-menubar-command",
    ]);

    answer()?.(jsonResponse(codexWeekly));
    const settled = await screen.findByRole("button", { name: /^Usage, Codex, Weekly/ });
    expect(settled).not.toHaveAttribute("data-loading");
    expect(trayOrder(container)).toEqual([
      "os-menubar-desktops",
      "os-menubar-usage",
      "os-menubar-bell",
      "os-menubar-command",
    ]);
  });

  it("Should release the held slot when the first read answers without a target", async () => {
    const answer = holdUsageRead();
    const { container } = renderMenubar();

    await waitFor(() => expect(answer()).toBeTypeOf("function"));
    expect(container.querySelector('[data-slot="os-menubar-usage"]')).not.toBeNull();

    answer()?.(jsonResponse(usageEnvelope([], { enabled: false }, NOW)));
    await waitFor(() =>
      expect(container.querySelector('[data-slot="os-menubar-usage"]')).toBeNull()
    );
    expect(trayOrder(container)).toEqual([
      "os-menubar-desktops",
      "os-menubar-bell",
      "os-menubar-command",
    ]);
  });

  it.each([
    ["the feature is off", usageEnvelope([], { enabled: false }, NOW)],
    ["the profile has no target", usageEnvelope([], {}, NOW)],
  ])("Should leave the control out when %s (UT-052)", (_case, usage) => {
    const { container } = renderMenubar({ usage });

    expect(container.querySelector('[data-slot="os-menubar-usage"]')).toBeNull();
    expect(trayOrder(container)).toEqual([
      "os-menubar-desktops",
      "os-menubar-bell",
      "os-menubar-command",
    ]);
  });

  it("Should show the glyph without a number when no window is known (UT-051)", () => {
    const { container } = renderMenubar({
      usage: usageEnvelope([statusTargets(NOW).unsupported], {}, NOW),
    });

    const control = screen.getByRole("button", { name: "Usage, no numbers" });
    expect(control.closest('[data-slot="os-menubar-usage"]')).not.toBeNull();
    expect(control).not.toHaveTextContent(/\d/);
    expect(container.querySelector('[data-slot="os-menubar-usage"] [role="menubar"]')).toBeNull();
  });

  it("Should ask for a background refresh of rows older than 60 s on open (UT-054)", async () => {
    const user = userEvent.setup();
    const onOverlayOpenChange = vi.fn();
    const fresh = usageTarget({
      provider_id: "claude",
      provider_name: "Claude",
      measured_at: new Date(NOW - 30 * SECOND).toISOString(),
    });
    const old = { ...codexOkTarget(NOW), measured_at: new Date(NOW - 90 * SECOND).toISOString() };
    renderMenubar({
      onOverlayOpenChange,
      usage: usageEnvelope([fresh, old], { tray: usageTray({}, NOW) }, NOW),
    });

    await user.click(screen.getByRole("button", { name: /^Usage, Codex, Weekly/ }));

    expect(onOverlayOpenChange).toHaveBeenLastCalledWith("usage", true);
    await waitFor(() =>
      expect(usageRequests().filter(request => request.method === "POST")).toHaveLength(1)
    );
    const refresh = usageRequests().find(request => request.method === "POST");
    expect(await refresh?.clone().json()).toEqual({
      profile: "default",
      intent: "background",
      provider_ids: ["codex"],
      max_age_seconds: 60,
    });
  });

  it("Should open the Usage app from the popover footer and close the popover (UT-064)", async () => {
    const user = userEvent.setup();
    const onOverlayOpenChange = vi.fn();
    renderMenubar({ activeOverlay: "usage", onOverlayOpenChange, usage: codexWeekly });

    const popover = await screen.findByTestId("os-usage-popover");
    await user.click(await within(popover).findByRole("button", { name: "Open Usage" }));

    expect(onOverlayOpenChange).toHaveBeenCalledWith("usage", false);
    expect(shell.coordinator.userOpen).toHaveBeenCalledWith({ app: "usage" });
  });

  it("Should keep the popover and its name while the code of the panel loads", async () => {
    usagePanelCode.held = true;
    const { setOverlay } = renderMenubar({ activeOverlay: "usage", usage: codexWeekly });

    const popover = await screen.findByRole("dialog", { name: "Usage" });
    expect(within(popover).getByRole("status")).toHaveTextContent("Loading provider usage");
    expect(within(popover).queryByRole("button", { name: "Open Usage" })).toBeNull();

    usagePanelCode.held = false;
    setOverlay("usage");
    expect(await within(popover).findByRole("button", { name: "Open Usage" })).toBeInTheDocument();
    expect(screen.getByRole("dialog", { name: "Usage" })).toBe(popover);
  });

  it("Should keep the menu bar when the panel does not load, and load it at the next open", async () => {
    // React reports the contained failure.
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    usagePanelCode.failure = new TypeError("Failed to fetch dynamically imported module: usage.js");
    const { container, setOverlay } = renderMenubar({
      activeOverlay: "usage",
      usage: codexWeekly,
    });

    const failed = await screen.findByRole("dialog", { name: "Usage couldn't open" });
    expect(within(failed).getByRole("alert")).toHaveTextContent("Reload CompozyOS to try again.");
    expect(within(failed).getByRole("button", { name: "Reload" })).toBeInTheDocument();
    expect(trayOrder(container)).toContain("os-menubar-usage");

    setOverlay(null);
    await waitFor(() => expect(screen.queryByTestId("os-usage-popover")).toBeNull());
    usagePanelCode.failure = null;
    setOverlay("usage");
    const popover = await screen.findByRole("dialog", { name: "Usage" });
    expect(await within(popover).findByRole("button", { name: "Open Usage" })).toBeInTheDocument();
  });

  it("Should navigate to the Usage route while window commands are unavailable (UT-064)", async () => {
    const user = userEvent.setup();
    shell.hydration = "loading";
    renderMenubar({ activeOverlay: "usage", usage: codexWeekly });

    const popover = await screen.findByTestId("os-usage-popover");
    await user.click(await within(popover).findByRole("button", { name: "Open Usage" }));

    expect(shell.coordinator.userOpen).not.toHaveBeenCalled();
    expect(shell.coordinator.userNavigate).toHaveBeenCalledWith({ pathname: "/usage", search: {} });
  });

  it("Should open Settings at Provider usage from the menu and from a configure row", async () => {
    const user = userEvent.setup();
    const onOverlayOpenChange = vi.fn();
    renderMenubar({
      activeOverlay: "usage",
      onOverlayOpenChange,
      usage: usageEnvelope([codexOkTarget(NOW), statusTargets(NOW).noPlan], {}, NOW),
    });
    const settings = {
      app: "settings",
      route: { pathname: "/settings/provider-usage", search: {} },
    };

    const popover = await screen.findByTestId("os-usage-popover");
    await user.click(await within(popover).findByRole("button", { name: "Usage options" }));
    await user.click(await screen.findByRole("menuitem", { name: "Usage settings" }));
    expect(shell.coordinator.userOpen).toHaveBeenLastCalledWith(settings);
    expect(onOverlayOpenChange).toHaveBeenLastCalledWith("usage", false);

    shell.coordinator.userOpen.mockClear();
    onOverlayOpenChange.mockClear();
    await user.click(
      await within(popover).findByRole("button", { name: "1 provider without usage data" })
    );
    await user.click(within(popover).getByRole("button", { name: "Open settings, Z.ai" }));
    expect(shell.coordinator.userOpen).toHaveBeenLastCalledWith(settings);
    expect(onOverlayOpenChange).toHaveBeenLastCalledWith("usage", false);
    expect(usageRequests().filter(request => request.method === "POST")).toHaveLength(0);
  });

  it.each([
    [true, 1],
    [false, 0],
  ])(
    "Should offer Allow only when the daemon supports Keychain consent (%s)",
    async (keychain_supported, allowCount) => {
      renderMenubar({
        activeOverlay: "usage",
        usage: usageEnvelope(
          [codexOkTarget(NOW), statusTargets(NOW).needsConsent],
          { keychain_supported },
          NOW
        ),
      });

      const popover = await screen.findByTestId("os-usage-popover");
      expect(
        await within(popover).findByText("Needs access to its login in Keychain")
      ).toBeInTheDocument();
      expect(within(popover).queryAllByRole("button", { name: "Allow, Claude" })).toHaveLength(
        allowCount
      );
    }
  );

  it.each([false, true])("Should report consent save failures once (%s)", async failed => {
    const notify = vi.spyOn(toast, "error").mockReturnValue("consent-error");
    const user = userEvent.setup();
    const consent = usageEnvelope(
      [codexOkTarget(NOW), statusTargets(NOW).needsConsent],
      { profile_id: "work", keychain_supported: true },
      NOW
    );
    vi.mocked(globalThis.fetch).mockImplementation(input => {
      const request = input as Request;
      const { pathname } = new URL(request.url);
      if (pathname === "/api/profiles/selection") {
        return Promise.resolve(jsonResponse([{ scope: "global", profile: "work" }]));
      }
      if (pathname === "/api/settings/provider-usage") {
        if (failed && request.method === "PATCH") {
          return Promise.resolve(
            jsonResponse({ error: "Consent save refused", code: "validation_error" }, 400)
          );
        }
        return Promise.resolve(
          jsonResponse(
            request.method === "PATCH"
              ? {
                  section: "provider-usage",
                  scope: "user",
                  restart_required: false,
                  warnings: [],
                }
              : {
                  section: "provider-usage",
                  scope: "user",
                  available_scopes: ["user"],
                  keychain_supported: true,
                  config: { enabled: true, refresh_interval: "5m0s", providers: {} },
                }
          )
        );
      }
      if (pathname.startsWith("/api/provider-usage")) return Promise.resolve(jsonResponse(consent));
      return Promise.resolve(jsonResponse({ error: "not found", code: "not_found" }, 404));
    });
    const queryClient = new QueryClient({
      defaultOptions: { queries: { enabled: false, retry: false } },
    });
    queryClient.setQueryData(["computer", "local", "provider-usage", "envelope", "work"], consent);
    render(
      <QueryClientProvider client={queryClient}>
        <UIProvider reducedMotion="never" skipAnimations>
          <CmdPaletteRegistryProvider registry={paletteRegistryFixture([])}>
            <DesktopMenubar
              workspaces={[]}
              activeWorkspace={undefined}
              breadthMode="focused"
              focus={{ kind: "user" }}
              onSelectWorkspace={vi.fn()}
              onAddWorkspace={vi.fn()}
              onRunCommand={vi.fn()}
              activeOverlay="usage"
              onOverlayOpenChange={vi.fn()}
              attention={ATTENTION}
              update={{ state: "hidden" }}
            />
          </CmdPaletteRegistryProvider>
        </UIProvider>
      </QueryClientProvider>
    );

    const popover = await screen.findByTestId("os-usage-popover");
    await user.click(await within(popover).findByRole("button", { name: "Allow, Claude" }));

    // Reads that pass a URL string carry their method in `init`; only writes count here.
    const requests = () =>
      vi
        .mocked(globalThis.fetch)
        .mock.calls.filter(
          ([input, init]) =>
            (input instanceof Request ? input.method : (init?.method ?? "GET")) !== "GET"
        )
        .map(([input]) => input as Request);
    await waitFor(() => expect(requests()).toHaveLength(1));
    const [save] = requests();
    expect(save?.method).toBe("PATCH");
    expect(new URL(save?.url ?? "").searchParams.get("collection_profile")).toBe("work");
    expect(usageRequests().filter(request => request.method === "POST")).toHaveLength(0);
    if (failed) {
      await waitFor(() =>
        expect(notify).toHaveBeenCalledWith("Couldn't allow Keychain access: Consent save refused")
      );
      expect(notify).toHaveBeenCalledTimes(1);
    } else {
      expect(notify).not.toHaveBeenCalled();
    }
  });

  it("Should preserve overlapping Keychain grants when the browser is offline", async () => {
    const user = userEvent.setup();
    const claude = statusTargets(NOW).needsConsent;
    const agy = { ...claude, provider_id: "agy", provider_name: "Antigravity" };
    const usage = usageEnvelope([claude, agy], { keychain_supported: true }, NOW);
    renderMenubar({ activeOverlay: "usage", usage });

    type Providers = Record<string, { keychain_access?: boolean }>;
    let providers: Providers = {};
    const saves: Providers[] = [];
    const firstSave = createDeferred<void>();
    vi.mocked(globalThis.fetch).mockImplementation(async input => {
      const request = input as Request;
      const { pathname } = new URL(request.url);
      if (pathname.startsWith("/api/provider-usage")) return jsonResponse(usage);
      if (pathname !== "/api/settings/provider-usage") return jsonResponse({}, 404);
      if (request.method === "PATCH") {
        const { config } = (await request.json()) as { config: { providers: Providers } };
        saves.push(config.providers);
        if (saves.length === 1) await firstSave.promise;
        providers = config.providers;
        return jsonResponse({
          section: "provider-usage",
          scope: "user",
          restart_required: false,
          warnings: [],
        });
      }
      return jsonResponse({
        section: "provider-usage",
        scope: "user",
        available_scopes: ["user"],
        keychain_supported: true,
        config: { enabled: true, refresh_interval: "5m0s", providers },
      });
    });

    const popover = within(await screen.findByTestId("os-usage-popover"));
    const wasOnline = onlineManager.isOnline();
    onTestFinished(() => onlineManager.setOnline(wasOnline));
    onlineManager.setOnline(false);
    await user.click(await popover.findByRole("button", { name: "Allow, Claude" }));
    try {
      await waitFor(() => expect(saves).toHaveLength(1));
      await user.click(popover.getByRole("button", { name: "Allow, Antigravity" }));
    } finally {
      firstSave.resolve();
    }
    await waitFor(() =>
      expect(saves[1]).toEqual({
        claude: { keychain_access: true },
        agy: { keychain_access: true },
      })
    );
  });
});
