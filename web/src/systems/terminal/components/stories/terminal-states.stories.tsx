import type { Meta, StoryObj } from "@storybook/react-vite";
import { useState } from "react";
import { fn } from "storybook/test";

import { TerminalSquare } from "@compozy/ui/icons";
import { AgentIdentityMark } from "@/systems/agent";
import { OsWindowSurface } from "@/systems/os";

import type { TerminalSocket, TerminalSocketFactory } from "../../adapters/terminal-socket";
import { TerminalStoreProvider } from "../../contexts/terminal-store-context";
import type { TerminalOwnerSession } from "../../lib/terminal-window-actions";
import {
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  DETECTED_PASSWORD_REQUEST,
  DEV_SERVER_TERMINAL,
  TERMINAL_FIXTURE_PROFILE,
  TERMINAL_FIXTURE_VIEWER,
} from "../../mocks/terminal-fixtures";
import type { TerminalExit, TerminalInfo } from "../../types";
import { TerminalWindowApp, type TerminalWindowAppProps } from "../terminal-window-app";
import { DEV_SERVER_SCREEN, endedScreen, scriptedSocketFactory } from "./terminal-scripted-socket";
import {
  editorScreen,
  FAILED_BUILD_SCREEN,
  GIT_DIFF_SCREEN,
  monitorScreen,
  SUCCESS_SCREEN,
  SUDO_SCREEN,
  TEST_RUN_SCREEN,
} from "./terminal-story-screens";

const COLS = 104;
/** A shell keeps the padding, a full-screen program takes the whole ground. */
const SHELL_ROWS = 28;
const FULL_ROWS = 30;

const ACTIONS: TerminalWindowAppProps["actions"] = {
  onOpenTerminal: fn(),
  onOpenTerminalTab: fn(),
  onCloseTerminal: fn(async () => true),
  onCloseWindow: fn(),
  onRestartTerminal: fn(),
  onStop: fn(),
  onWait: fn(),
  onStartRecording: fn(),
  onStopRecording: fn(),
  onAnswerInputRequest: fn(),
  onRejectInputRequest: fn(),
  onSendSelection: fn(),
  onCopySelection: fn(),
  onChooseSession: fn(),
  onStartSession: fn(),
  onOpenDirectory: fn(),
  onOpenSettings: fn(),
  hasActiveSession: true,
  workspaceRoot: "~/dev/atlas-api",
  focused: true,
  visible: true,
};

const OWNER: TerminalOwnerSession = {
  title: "Check the journal migration",
  mark: <AgentIdentityMark aria-hidden="true" name="claude-code" quietIdle size={16} />,
  onOpen: fn(),
};

/** A person's own shell. One viewer, so no size bar takes a row. */
function shell(id: string, command?: string, overrides: Partial<TerminalInfo> = {}): TerminalInfo {
  return {
    ...DEV_SERVER_TERMINAL,
    id,
    title: "",
    viewers: 1,
    ...(command ? { foreground: { command, started_at: "2026-08-25T12:46:10Z" } } : {}),
    ...overrides,
  };
}

function ended(id: string, exit: Omit<TerminalExit, "at">): TerminalInfo {
  return shell(id, undefined, {
    state: "exited",
    viewers: 0,
    exit: { ...exit, at: "2026-08-25T12:42:14Z" },
  });
}

function screenSocket(output: string, rows = SHELL_ROWS): TerminalSocketFactory {
  return scriptedSocketFactory({ cols: COLS, rows, mode: "pty", output });
}

/** A connection that never answers. */
function silentSocket(): TerminalSocket {
  return {
    close: () => undefined,
    send: () => undefined,
    onopen: null,
    onmessage: null,
    onclose: null,
    onerror: null,
  };
}

/** The first connection paints and then drops. The next ones never answer. */
function droppingSocket(output: string): TerminalSocketFactory {
  const first = screenSocket(output);
  let connected = false;
  return path => {
    if (connected) return silentSocket();
    connected = true;
    const socket = first(path);
    setTimeout(() => socket.onclose?.(new CloseEvent("close", { code: 1006 })), 400);
    return socket;
  };
}

interface TerminalStateProps extends Partial<Omit<TerminalWindowAppProps, "terminals">> {
  terminal?: TerminalInfo;
  width?: number;
}

/** The app window as the desktop draws it: one head, the terminal and nothing between them. */
function TerminalState({ terminal, width = 880, ...overrides }: TerminalStateProps) {
  return (
    <TerminalStoreProvider>
      <div className="flex min-h-screen items-center justify-center bg-rail p-6">
        <div
          className="flex h-[560px] max-w-full overflow-hidden rounded-lg border border-line"
          data-testid="terminal-visual-stage"
          style={{ width }}
        >
          <OsWindowSurface glyph={<TerminalSquare />} onClose={fn()} title="Terminal">
            <TerminalWindowApp
              actions={ACTIONS}
              exitRetentionMs={15 * 60 * 1000}
              hostChrome
              inputRequests={[]}
              journal={null}
              limit={8}
              profile={TERMINAL_FIXTURE_PROFILE}
              requestedTerminalId={terminal?.id ?? null}
              socketFactory={silentSocket}
              terminals={terminal ? [terminal] : []}
              viewerId={TERMINAL_FIXTURE_VIEWER}
              workspaceId="ws-atlas"
              {...overrides}
            />
          </OsWindowSurface>
        </div>
      </div>
    </TerminalStoreProvider>
  );
}

/**
 * One story for each state of the Terminal window, with the output of a real program. The head is
 * the window's own, so a capture shows the whole composition.
 */
const meta = {
  title: "systems/terminal/routes/TerminalStates",
  component: TerminalState,
  parameters: { layout: "fullscreen" },
} satisfies Meta<typeof TerminalState>;

export default meta;
type Story = StoryObj<typeof meta>;

// Module scope: a factory with a new identity on each render attaches again.
const SOCKETS = {
  tests: screenSocket(TEST_RUN_SCREEN),
  devServer: screenSocket(DEV_SERVER_SCREEN),
  diff: screenSocket(GIT_DIFF_SCREEN),
  scrollback: screenSocket(Array.from({ length: 6 }, () => TEST_RUN_SCREEN).join("\r\n")),
  editor: screenSocket(editorScreen(COLS, FULL_ROWS), FULL_ROWS),
  monitor: screenSocket(monitorScreen(COLS, FULL_ROWS), FULL_ROWS),
  sudo: screenSocket(SUDO_SCREEN),
  failed: screenSocket(FAILED_BUILD_SCREEN),
  success: screenSocket(SUCCESS_SCREEN),
  narrow: scriptedSocketFactory({ cols: 56, rows: SHELL_ROWS, mode: "pty", output: SUDO_SCREEN }),
};

export const TestRun: Story = {
  args: { terminal: shell("term-story-tests", "vitest"), socketFactory: SOCKETS.tests },
};

export const DevServer: Story = {
  args: { terminal: shell("term-story-dev", "bun"), socketFactory: SOCKETS.devServer },
};

/** At the prompt again: the head names the shell and shows no activity. */
export const GitDiff: Story = {
  args: { terminal: shell("term-story-diff"), socketFactory: SOCKETS.diff },
};

/** The scrollbar shows while the screen moves, then hides. */
export const Scrollback: Story = {
  args: { terminal: shell("term-story-scroll", "vitest"), socketFactory: SOCKETS.scrollback },
};

/** The alternate screen has no padding: the status bar reaches both edges. */
export const FullScreenEditor: Story = {
  args: { terminal: shell("term-story-vim", "nvim"), socketFactory: SOCKETS.editor },
};

export const FullScreenMonitor: Story = {
  args: { terminal: shell("term-story-htop", "htop"), socketFactory: SOCKETS.monitor },
};

export const SudoPrompt: Story = {
  args: {
    terminal: AGENT_SUDO_TERMINAL,
    owner: OWNER,
    inputRequests: [DETECTED_PASSWORD_REQUEST],
    socketFactory: SOCKETS.sudo,
  },
};

export const FailedExit: Story = {
  parameters: endedScreen(FAILED_BUILD_SCREEN),
  args: {
    terminal: ended("term-story-failed", { cause: "exited", code: 1, signal: null }),
    socketFactory: SOCKETS.failed,
  },
};

export const SuccessfulExit: Story = {
  parameters: endedScreen(SUCCESS_SCREEN),
  args: {
    terminal: ended("term-story-success", { cause: "exited", code: 0, signal: null }),
    socketFactory: SOCKETS.success,
  },
};

export const StoppedBySignal: Story = {
  parameters: endedScreen(DEV_SERVER_SCREEN),
  args: {
    terminal: ended("term-story-stopped", { cause: "signaled", signal: "TERM" }),
    socketFactory: SOCKETS.devServer,
  },
};

/**
 * No terminal in the project. The button holds the focus, so Enter opens one. A window that arrives
 * without a terminal opens one by itself, so this story leaves the terminal route out.
 */
export const Empty: Story = { args: { requestedTerminalId: undefined } };

/** The daemon does not have the terminal that the window names. */
export const Gone: Story = { args: { requestedTerminalId: "term-story-gone" } };

/** Nothing for 150 ms, then one line where the prompt will be. */
export const Connecting: Story = {
  args: { terminal: shell("term-story-connecting") },
};

function DroppedConnection() {
  const [socketFactory] = useState(() => droppingSocket(TEST_RUN_SCREEN));
  return (
    <TerminalState socketFactory={socketFactory} terminal={shell("term-story-dropped", "vitest")} />
  );
}

/** The connection dropped under a screen that a person still reads: a mark, and no new row. */
export const Reconnecting: Story = { render: () => <DroppedConnection /> };

/** An agent opened it: its session leads back to the conversation. */
export const OpenedByAgent: Story = {
  args: { terminal: AGENT_RUNNING_TERMINAL, owner: OWNER, socketFactory: SOCKETS.tests },
};

/** A narrow split keeps the session and drops the folder. */
export const OpenedByAgentNarrow: Story = {
  args: {
    terminal: AGENT_SUDO_TERMINAL,
    owner: OWNER,
    socketFactory: SOCKETS.narrow,
    width: 480,
  },
};

export const Recording: Story = {
  args: {
    terminal: shell("term-story-recording", "bun"),
    recordings: { "term-story-recording": { elapsed: "02:14" } },
    socketFactory: SOCKETS.devServer,
  },
};
