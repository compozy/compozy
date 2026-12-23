import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fn, screen } from "storybook/test";

import {
  DEV_SERVER_TERMINAL,
  PSQL_TERMINAL,
  SSH_STAGING_TERMINAL,
} from "../../mocks/terminal-fixtures";
import { TerminalExitBar } from "../terminal-exit-bar";
import { TerminalHeader } from "../terminal-header";
import { TerminalVisualStage } from "./terminal-visual-stage";

const meta: Meta<typeof TerminalHeader> = {
  title: "systems/terminal/components/TerminalIdentity",
  component: TerminalHeader,
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <TerminalVisualStage width="block">
        <Story />
      </TerminalVisualStage>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

const directory = {
  cwd: "/workspace/atlas-api/packages/server",
  label: "packages/server",
  onCopy: fn(),
  onOpen: fn(),
};

export const ForegroundCommand: Story = {
  args: {
    terminal: DEV_SERVER_TERMINAL,
    worktree: "api",
    directory,
    activity: {
      state: "busy",
      reasons: ["foreground_process"],
      command: "bun",
      revision: "shell.2",
    },
    onStartRecording: fn(),
    onStop: fn(),
    onNewTerminal: fn(),
    onViewJournal: fn(),
  },
  play: async ({ canvas, userEvent, args }) => {
    await expect(canvas.getByTestId("terminal-activity")).toHaveTextContent("bun");
    await userEvent.click(canvas.getByTestId("terminal-more"));
    await userEvent.click(await screen.findByTestId("terminal-start-recording"));
    await expect(args.onStartRecording).toHaveBeenCalledOnce();
  },
};

export const InputRequested: Story = {
  args: {
    terminal: PSQL_TERMINAL,
    directory,
    recording: { elapsed: "02:14" },
    needsInput: true,
    onFocusRequest: fn(),
    unreadBell: true,
    onStopRecording: fn(),
    onNewTerminal: fn(),
  },
};

export const BackgroundBell: Story = {
  args: {
    terminal: DEV_SERVER_TERMINAL,
    directory,
    unreadBell: true,
    onStartRecording: fn(),
    onNewTerminal: fn(),
  },
};

export const Restart: Story = {
  args: { terminal: SSH_STAGING_TERMINAL, directory },
  render: args => (
    <>
      <TerminalHeader {...args} />
      <TerminalExitBar
        terminal={args.terminal}
        onClose={fn()}
        onRestart={fn()}
        exit={{ cause: "exited", code: 0, signal: null }}
      />
    </>
  ),
};
