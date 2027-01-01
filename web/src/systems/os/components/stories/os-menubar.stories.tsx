import { useEffect } from "react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { delay, http } from "msw";
import { fn, userEvent, within } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import type { ProviderProxyStatus, ProviderUsageEnvelope } from "@/systems/provider-usage";
import {
  codexOkTarget,
  checkingUsageEnvelope,
  defaultUsageEnvelope,
  hiddenUsageEnvelope,
  mixedUsageEnvelope,
  offlineUsageEnvelope,
  providerUsageHandlers,
  providerUsageStreamResponse,
  proxyStatus,
  statusTargets,
  usageEnvelope,
  usageTray,
} from "@/systems/provider-usage/mocks";
import type { ScheduledRestart, SettingsUpdateStatus } from "@/systems/settings";
import { settingsUpdateIndicatorState } from "@/systems/settings";
import {
  restartHandlers,
  restartImpactManyFixture,
  scheduledRestartFixture,
  scheduledUpdateFixture,
  settingsUpdateApplyingFixture,
  settingsUpdateBothAvailableFixture,
  settingsUpdateRolledBackFixture,
  settingsUpdateStatusFixture,
} from "@/systems/settings/mocks";

import { shortcutLabel } from "../../lib/window-manager-shortcuts";
import type { DesktopIndicatorItem } from "../../lib/desktop-indicator-controls";
import { OsMenuBar } from "../os-menubar";
import { OsHydrationStatus } from "../os-hydration-status";
import { DesktopShell } from "./_desktop";
import {
  WORKSPACES,
  MenubarFixture,
  MENUBAR_NEST_LISTING,
  READY_WORKTREE,
  MISSING_WORKTREE,
} from "./_menubar-fixture";

const meta: Meta<typeof OsMenuBar> = {
  title: "systems/os/components/OsMenuBar",
  component: OsMenuBar,
  args: { commandShortcutLabel: shortcutLabel("meta+KeyK") },
  parameters: {
    layout: "fullscreen",
    docs: {
      description: {
        component:
          'The desktop menubar: the CompozyOS system menu, the All projects globe, the workspace switcher, the static Session / Go / Window / Help set, then the tray: desktop pager dots, All desktops, Provider usage, the approvals bell, and the ⌘K button. Settings lives in the system menu on the mark. The mark and the workspace chip are separate `role="menubar"`s so the globe can sit between them without becoming a menu item. Compact chrome keeps mark + globe + chip after the app menus hide.',
      },
    },
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** The wired bar at rest, over a live desktop. */
export const Populated: Story = {
  args: { workspace: { name: "compozy" } },
  render: () => <MenubarFixture />,
};

/** All projects on: the chip names All projects and the globe is pressed. */
export const AllProjectsOn: Story = {
  render: () => (
    <MenubarFixture
      breadthMode="all"
      focus={{ kind: "project", workspaceId: WORKSPACES[0].id }}
      onToggleAllProjects={fn()}
    />
  ),
};

/** User focused: the chip reads User; the globe is off. */
export const UserFocused: Story = {
  render: () => (
    <MenubarFixture breadthMode="focused" focus={{ kind: "user" }} onToggleAllProjects={fn()} />
  ),
};

/** Zero projects: the switcher offers All projects and User; the globe is never locked. */
export const ZeroProjects: Story = {
  render: () => (
    <MenubarFixture
      overlay="workspace-menu"
      workspaces={[]}
      breadthMode="focused"
      focus={{ kind: "user" }}
      onToggleAllProjects={fn()}
    />
  ),
};

/** The system menu on the mark: identity plus the settings surfaces. */
export const CompozyMenuOpen: Story = {
  args: { workspace: { name: "compozy" } },
  render: () => <MenubarFixture overlay="compozy-menu" />,
};

/** Navigation grouped exactly like the dock strip. */
export const GoMenuOpen: Story = {
  args: { workspace: { name: "compozy" } },
  render: () => <MenubarFixture overlay="go-menu" />,
};

/** Window commands with a focused tiled window and a visible peer: all enabled. */
export const WindowMenuOpen: Story = {
  args: { workspace: { name: "compozy" } },
  render: () => <MenubarFixture overlay="window-menu" />,
};

/**
 * The same menu on a cold desktop: no live client, so every command is disabled
 * rather than hidden — the shape of the menu never changes under you.
 */
export const WindowMenuUnavailable: Story = {
  args: { workspace: { name: "compozy" } },
  render: () => <MenubarFixture overlay="window-menu" live={false} />,
};

/** Real help: the shortcut reference, the docs, and a support path. */
export const HelpMenuOpen: Story = {
  args: { workspace: { name: "compozy" } },
  render: () => <MenubarFixture overlay="help-menu" />,
};

/**
 * VC-15 — workspace menu with the shared nested worktree projection.
 * Every row stays in the nest — discovered and missing included.
 * Play hovers the git-backed parent so the side submenu is capturable.
 */
export const WorkspaceMenuOpen: Story = {
  args: { workspace: { name: "compozy" } },
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.hover(await body.findByTestId(`os-workspace-option-${WORKSPACES[0].id}`));
    await body.findByTestId(`os-worktree-submenu-${WORKSPACES[0].id}`);
  },
  render: () => <MenubarFixture overlay="workspace-menu" listing={MENUBAR_NEST_LISTING} />,
};

/** All projects on: the switcher checks All projects, then lists User and the projects. */
export const WorkspaceMenuOpenWhileAllProjects: Story = {
  render: () => (
    <MenubarFixture
      overlay="workspace-menu"
      breadthMode="all"
      focus={{ kind: "project", workspaceId: WORKSPACES[0].id }}
      onToggleAllProjects={fn()}
    />
  ),
};

/** VC-16 — the shell chip names only the workspace at its root scope. */
export const WorkspaceOnlyChip: Story = {
  args: { workspace: { name: "compozy" } },
  render: () => <MenubarFixture />,
};

/** VC-17 — an active worktree is part of the shell's visible scope identity. */
export const WorkspaceAndWorktreeChip: Story = {
  args: { workspace: { name: "compozy" } },
  render: () => (
    <MenubarFixture
      worktreeSelection={{
        selectedWorktreeId: READY_WORKTREE.id,
        activeWorktree: READY_WORKTREE,
        resolved: true,
        fallback: null,
      }}
    />
  ),
};

const NARROW_LONG_PROJECT = "customer-support-workflows-platform";
const NARROW_LONG_WORKTREE = "feature/customer-support-workflows";

const NARROW_SEVEN_DESKTOPS: DesktopIndicatorItem[] = [
  { id: "control", name: "Control" },
  { id: "build", name: "Build" },
  { id: "review", name: "Review", needsYou: true },
  { id: "research", name: "Research" },
  { id: "release", name: "Release" },
  { id: "incidents", name: "Incidents" },
  { id: "archive", name: "Archive" },
];

/**
 * Narrow viewport worst case (320/390 px): both the project and worktree names are long
 * and seven desktops compete for the trailing strip. The names stack and truncate inside
 * the focus outline, the bar never grows past the viewport, and the active indicator stays
 * revealed. The e2e narrow-fit spec drives this story at fixed widths.
 */
export const NarrowLongNames: Story = {
  args: { workspace: { name: NARROW_LONG_PROJECT } },
  render: () => (
    <MenubarFixture
      workspaces={[{ ...WORKSPACES[0], name: NARROW_LONG_PROJECT }, WORKSPACES[1]]}
      desktops={NARROW_SEVEN_DESKTOPS}
      worktreeSelection={{
        selectedWorktreeId: READY_WORKTREE.id,
        activeWorktree: { ...READY_WORKTREE, name: NARROW_LONG_WORKTREE },
        resolved: true,
        fallback: null,
      }}
    />
  ),
};

/**
 * VC-18 — a missing selection falls back to the parent and states why.
 * Play hovers the parent so the missing row and the bar notice are both
 * capturable.
 */
export const MissingWorktreeFallback: Story = {
  args: { workspace: { name: "compozy" } },
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.hover(await body.findByTestId(`os-workspace-option-${WORKSPACES[0].id}`));
    await body.findByTestId(`os-worktree-submenu-${WORKSPACES[0].id}`);
  },
  render: () => (
    <MenubarFixture
      overlay="workspace-menu"
      listing={MENUBAR_NEST_LISTING}
      worktreeSelection={{
        selectedWorktreeId: MISSING_WORKTREE.id,
        activeWorktree: null,
        resolved: true,
        fallback: {
          worktreeId: MISSING_WORKTREE.id,
          name: MISSING_WORKTREE.name,
          reason: "missing",
        },
      }}
    />
  ),
};

/** Presentation-only — no menu owners, so the bar renders as inert chrome. */
export const PresentationOnly: Story = {
  args: { workspace: { name: "compozy" }, notifications: 0 },
  render: args => <DesktopShell wallpaper="carbon" deskHint topbar={<OsMenuBar {...args} />} />,
};

/**
 * macOS Electron — the frameless window's traffic lights own the bar's leading
 * 84px (fallback when `env(titlebar-area-*)` is unavailable); the mark follows.
 */
export const TrafficLightsReserved: Story = {
  args: {
    workspace: { name: "compozy", worktree: "continue-fork" },
    notifications: 3,
    trafficLights: true,
    onCommandClick: fn(),
    onDesktopsClick: fn(),
  },
  render: args => <DesktopShell wallpaper="carbon" deskHint topbar={<OsMenuBar {...args} />} />,
};

/**
 * Degraded desktop sync — the warning stays non-blocking, names the state in
 * text, and leaves every shell command available.
 */
export const DegradedSync: Story = {
  args: {
    workspace: { name: "compozy" },
    status: <OsHydrationStatus hydration="degraded" />,
    notifications: 2,
    onCommandClick: fn(),
    onDesktopsClick: fn(),
  },
  render: args => <DesktopShell wallpaper="carbon" deskHint topbar={<OsMenuBar {...args} />} />,
};

/** Menubar update indicator (S2): one story per state the daemon can report. */
function updateIndicatorStory(snapshot: SettingsUpdateStatus): Story {
  return {
    args: { workspace: { name: "compozy" } },
    render: () => (
      <MenubarFixture
        update={{ state: settingsUpdateIndicatorState(snapshot, false), onUpdate: fn() }}
      />
    ),
  };
}

function FocusUpdateIndicatorSetup() {
  useEffect(() => {
    const frame = requestAnimationFrame(() => {
      document.querySelector<HTMLElement>("[data-testid='os-menubar-update']")?.focus();
    });
    return () => cancelAnimationFrame(frame);
  }, []);
  return null;
}

/** The host's reduced-motion toggle, published the way the desktop shell does. */
function ReducedMotionSetup() {
  useEffect(() => {
    const root = document.documentElement;
    const previous = root.getAttribute("data-reduce-motion");
    root.setAttribute("data-reduce-motion", "true");
    return () => {
      if (previous === null) root.removeAttribute("data-reduce-motion");
      else root.setAttribute("data-reduce-motion", previous);
    };
  }, []);
  return null;
}

/**
 * An update is offered: an accent "Update" pill rimmed by the animated brand
 * border joins the trailing cluster before the approvals bell. One click updates
 * CompozyOS and restarts it in place.
 */
export const UpdateIndicatorAvailable: Story = updateIndicatorStory(
  settingsUpdateBothAvailableFixture
);

/** Keyboard focus exposes the indicator's visible focus treatment. */
export const UpdateIndicatorFocused: Story = {
  ...updateIndicatorStory(settingsUpdateBothAvailableFixture),
  render: () => (
    <>
      <MenubarFixture update={{ state: "available", onUpdate: fn() }} />
      <FocusUpdateIndicatorSetup />
    </>
  ),
};

/** Reduced motion: the offer keeps the static brand-gradient rim, with no travelling glow. */
export const UpdateIndicatorReducedMotion: Story = {
  ...updateIndicatorStory(settingsUpdateBothAvailableFixture),
  render: () => (
    <>
      <ReducedMotionSetup />
      <MenubarFixture update={{ state: "available", onUpdate: fn() }} />
    </>
  ),
};

/** The calm default: nothing is offered, so the indicator is absent from the DOM. */
export const UpdateIndicatorHidden: Story = updateIndicatorStory(settingsUpdateStatusFixture);

/**
 * An operation is live: the pill holds a spinner and the still brand rim until the
 * app restarts updated.
 */
export const UpdateIndicatorUpdating: Story = updateIndicatorStory(settingsUpdateApplyingFixture);

/** The last update failed: the pill turns danger and opens Settings for the detail. */
export const UpdateIndicatorFailed: Story = updateIndicatorStory(settingsUpdateRolledBackFixture);

/** Usage in the tray: the shell's profile envelope served over MSW. */
function usageStory(
  envelope: (now: number) => ProviderUsageEnvelope,
  proxy?: () => ProviderProxyStatus
): Story {
  return {
    args: { workspace: { name: "compozy" } },
    parameters: storybookMswParameters({
      "provider-usage": providerUsageHandlers(() => envelope(Date.now()), proxy),
    }),
    render: () => <MenubarFixture />,
  };
}

/**
 * The popover over Claude and Codex: what is left of each sign-in, Refresh and
 * the options in the head, and Open Usage in the foot.
 */
export const UsagePopoverOpen: Story = {
  ...usageStory(defaultUsageEnvelope),
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const control = await within(canvasElement).findByRole("button", {
      name: /^Usage, Claude, Opus/,
    });
    await userEvent.click(control);
  },
};

/**
 * The first usage read has not answered: the item already holds its slot, unmeasured, so the
 * controls beside it move little when the number lands.
 */
export const UsageTrayLoading: Story = {
  args: { workspace: { name: "compozy" } },
  parameters: storybookMswParameters({
    "provider-usage": [
      http.get("*/api/provider-usage/stream", () => providerUsageStreamResponse()),
      http.get("*/api/provider-usage", async () => {
        await delay("infinite");
        return new Response(null, { status: 204 });
      }),
    ],
  }),
  render: () => <MenubarFixture />,
};

/** More than 10 % left: the provider mark and the percent. */
export const UsageTrayNeutral: Story = usageStory(now =>
  usageEnvelope([codexOkTarget(now)], { tray: usageTray({}, now) }, now)
);

/** Almost at its end: the warning mark joins the percent. */
export const UsageTrayEnding: Story = usageStory(now =>
  usageEnvelope(
    [codexOkTarget(now)],
    { tray: usageTray({ used_percent: 96, severity: "warning" }, now) },
    now
  )
);

/** The reading behind the number is old: the percent is dim and the name says why. */
export const UsageTrayStale: Story = usageStory(now =>
  usageEnvelope(
    [{ ...codexOkTarget(now), status: "stale" }],
    { tray: usageTray({ stale: true }, now) },
    now
  )
);

/** Targets exist but none has a known window: the glyph alone. */
export const UsageTrayNoNumber: Story = usageStory(now =>
  usageEnvelope([statusTargets(now).unsupported], {}, now)
);

/** With a provider proxy: how many of its accounts can work now, and a provider with none. */
export const UsageTrayAccounts: Story = usageStory(mixedUsageEnvelope);

/** The proxy does not answer: the last count is dim and the warning mark stays. */
export const UsageTrayProxyOffline: Story = usageStory(offlineUsageEnvelope, () =>
  proxyStatus({ state: "unreachable" })
);

/** The daemon has no answer from the proxy yet: the last count is dim, without a warning mark. */
export const UsageTrayProxyChecking: Story = usageStory(checkingUsageEnvelope, () =>
  proxyStatus({ state: "checking" })
);

/** Without the management key there is no count: the glyph alone. */
export const UsageTrayAccountsNotVisible: Story = usageStory(
  now => hiddenUsageEnvelope("no-key", now),
  () => proxyStatus({ has_management_key: false })
);

/** Feature off: the control is absent from the tray, not disabled. */
export const UsageTurnedOff: Story = usageStory(now => usageEnvelope([], { enabled: false }, now));

function restartWaitStory(schedule: ScheduledRestart, version?: string): Story {
  return {
    args: { workspace: { name: "compozy" } },
    parameters: storybookMswParameters({ settings: restartHandlers({ schedule }) }),
    render: () => (
      <MenubarFixture
        update={{ state: "available", onUpdate: fn(), ...(version && { version }) }}
      />
    ),
  };
}

const openRestartWait: Story["play"] = async ({ canvasElement }) => {
  await userEvent.click(await within(canvasElement).findByTestId("os-menubar-restart-wait"));
};

/** An update waits until CompozyOS is idle. The wait replaces the offer. */
export const RestartWait: Story = restartWaitStory(scheduledUpdateFixture, "0.5.1");

/** A plain restart waits. */
export const RestartWaitPlain: Story = restartWaitStory(scheduledRestartFixture);

/** What the update waits for, with a link to each session. */
export const RestartWaitDetails: Story = {
  ...restartWaitStory(scheduledUpdateFixture, "0.5.1"),
  play: openRestartWait,
};

/** A person types in a terminal, so the restart waits a little longer. */
export const RestartWaitTyping: Story = {
  ...restartWaitStory(
    {
      ...scheduledUpdateFixture,
      waits_for: [
        {
          reason: "terminal_typing",
          label: "zsh",
          workspace_id: WORKSPACES[0].id,
          workspace_name: WORKSPACES[0].name,
        },
      ],
    },
    "0.5.1"
  ),
  play: openRestartWait,
};

/** Thirteen waits: five show first. */
export const RestartWaitMany: Story = {
  ...restartWaitStory(
    { ...scheduledUpdateFixture, waits_for: restartImpactManyFixture.waits_for },
    "0.5.1"
  ),
  play: openRestartWait,
};
