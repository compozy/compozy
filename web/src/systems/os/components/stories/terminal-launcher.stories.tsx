import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { CenteredSurface } from "@/storybook/story-layout";
import type { TerminalActivity } from "@/systems/terminal";
import { TERMINAL_FIXTURES } from "@/systems/terminal/mocks/terminal-fixtures";

import {
  defaultTerminalLauncherDestination,
  runningTerminals,
  terminalLauncherDestinations,
  terminalLauncherProjectDestinations,
} from "../../lib/terminal-launcher-model";
import { TerminalWindowClose } from "../../lib/terminal-window-close";
import { TerminalCloseDialog } from "../terminal-close-dialog";
import { TerminalLauncher } from "../terminal-launcher";

const WORKSPACES = [
  { id: "ws-atlas", name: "atlas-api" },
  { id: "ws-beacon", name: "beacon-web" },
  { id: "ws-relay", name: "relay" },
];

const worktree = (id: string, workspaceId: string, name: string) => ({
  id,
  workspace_id: workspaceId,
  name,
  branch: `feat/${name}`,
  state: "ready",
  profile_name: "work",
});

const WORKTREES = [
  worktree("wt-login", "ws-atlas", "feature-login"),
  worktree("wt-retry", "ws-atlas", "fix-retry-backoff"),
  worktree("wt-docs", "ws-atlas", "docs-refresh"),
  worktree("wt-billing", "ws-atlas", "billing-export"),
  worktree("wt-landing", "ws-beacon", "landing-copy"),
  worktree("wt-login-web", "ws-beacon", "login-form"),
];

const meta: Meta<typeof TerminalLauncher> = {
  title: "systems/os/components/TerminalLauncher",
  component: TerminalLauncher,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "The All projects terminal picker. Each project's worktrees fold under it on the branched tree connector the session list uses for child sessions: the fold control or → and ← unfold and fold the selected project, and a search unfolds the projects holding a matching worktree.",
      },
    },
  },
  render: function Launcher(args) {
    const locale = useLocale();
    const destinations = terminalLauncherDestinations(WORKSPACES, WORKTREES, "work", locale);
    return (
      <TerminalLauncher
        {...args}
        destinations={destinations}
        defaultDestination={defaultTerminalLauncherDestination(destinations, "ws-atlas")}
      />
    );
  },
  args: {
    running: runningTerminals(TERMINAL_FIXTURES),
    projectNames: new Map(WORKSPACES.map(workspace => [workspace.id, workspace.name])),
    onOpenNew: fn(),
    onAttach: fn(),
    className: "w-[32rem] max-w-[calc(100dvw-5rem)] rounded-lg border border-line",
  },
  decorators: [
    Story => (
      <CenteredSurface className="p-6">
        <Story />
      </CenteredSurface>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** At rest: every project folded, the remembered one selected for a one-key open. */
export const Collapsed: Story = {};

/** The fold control unfolds a project: its worktrees hang from the project's rail. */
export const Expanded: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByTestId("terminal-launcher-fold-ws-atlas"));
    await expect(canvas.getByTestId("terminal-launcher-new-ws-atlas")).toHaveAttribute(
      "aria-expanded",
      "true"
    );
  },
};

/** A search unfolds the projects holding a match to the matching worktrees; a project that only holds a match is dimmed context, and the first matching worktree is selected. */
export const SearchExpanded: Story = {
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.type(canvas.getByPlaceholderText("Open a terminal in…"), "login");
    await expect(canvas.getByTestId("terminal-launcher-new-ws-beacon")).toHaveAttribute(
      "aria-expanded",
      "true"
    );
  },
};

/** One project (#1606): the dock opens the launcher on that project's root and its ready worktrees only; unfolded, a worktree is selected to start in. */
export const SingleProject: Story = {
  render: function Launcher(args) {
    const locale = useLocale();
    const destinations = terminalLauncherProjectDestinations(
      WORKSPACES[0],
      WORKTREES,
      "work",
      locale
    );
    return (
      <TerminalLauncher
        {...args}
        destinations={destinations}
        defaultDestination={defaultTerminalLauncherDestination(destinations, "ws-atlas")}
      />
    );
  },
  args: {
    running: runningTerminals(TERMINAL_FIXTURES).filter(
      terminal => terminal.workspace_id === "ws-atlas"
    ),
  },
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(canvas.getByTestId("terminal-launcher-fold-ws-atlas"));
    await userEvent.hover(await canvas.findByTestId("terminal-launcher-new-ws-atlas/wt-login"));
    await expect(canvas.getByTestId("terminal-launcher-new-ws-atlas")).toHaveAttribute(
      "aria-expanded",
      "true"
    );
  },
};

/** A captured close scope with long titles and enough rows to scroll. */
export const CloseRunningTerminals: Story = {
  render: function CloseScope() {
    const [controller] = useState(() => {
      const close = new TerminalWindowClose();
      close.confirmation.set({
        total: 10,
        items: Array.from({ length: 10 }, (_, index) => ({
          key: `terminal-${index}`,
          terminal: {
            ...TERMINAL_FIXTURES[0]!,
            id: `terminal-${index}`,
            title: `workspace/build-and-release/worker-${index + 1}`,
            profile_name: index % 2 ? "staging" : "work",
          },
          reasons: (index % 2
            ? ["recording"]
            : ["foreground_process"]) satisfies TerminalActivity["reasons"],
        })),
        answer: () => close.confirmation.set(null),
      });
      return close;
    });
    return <TerminalCloseDialog controller={controller} />;
  },
  tags: ["play-fn"],
  play: async ({ canvasElement }) => {
    const page = within(canvasElement.ownerDocument.body);
    const dialog = within(await page.findByRole("dialog", { name: "Close 10 running terminals?" }));
    await expect(
      dialog.getByRole("heading", { name: "Close 10 running terminals?" })
    ).toBeVisible();
    await expect(dialog.getAllByRole("listitem")).toHaveLength(10);
    await expect(dialog.getAllByText("Foreground process running")).toHaveLength(5);
    await expect(dialog.getAllByText("Recording in progress")).toHaveLength(5);
    await expect(dialog.getByRole("button", { name: "Terminate and close" })).toBeVisible();
    const cancel = dialog.getByRole("button", { name: "Cancel" });
    await waitFor(() => expect(cancel).toHaveFocus());
    const list = dialog.getByRole("list", { name: "Running terminals" });
    const viewport = list.closest<HTMLElement>('[data-slot="scroll-area-viewport"]');
    if (!viewport) throw new Error("Missing running terminals viewport");
    await waitFor(() =>
      expect(viewport.tabIndex).toBe(viewport.scrollHeight > viewport.clientHeight ? 0 : -1)
    );
    if (viewport.scrollHeight > viewport.clientHeight) {
      await userEvent.tab({ shift: true });
      await expect(viewport).toHaveFocus();
      await userEvent.tab();
      await expect(cancel).toHaveFocus();
    }
  },
};
