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
  endedByRestart,
  markedServer,
  serverDidNotStart,
  startedAgain,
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
/** The room under the earlier output of a command that runs again. */
const SPLIT_ROWS = 16;
const NEW_TEST_RUN = [
  "~/dev/storefront $ go test ./...",
  "ok      storefront/internal/cart        4.102s",
  "ok      storefront/internal/catalog     11.377s",
  "",
].join("\r\n");

const NEW_SERVER_RUN = [
  "~/dev/storefront $ bun dev",
  "$ vite --port 5173",
  "  VITE v7.1.4  ready in 388 ms",
  "  ➜  Local:   http://localhost:5173/",
  "",
].join("\r\n");
const SLOW_SERVER_RUN = [
  "~/dev/storefront $ bun dev",
  "$ vite --port 5173",
  "Re-optimizing dependencies because lockfile has changed",
  "",
].join("\r\n");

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
  again: screenSocket(NEW_TEST_RUN, SPLIT_ROWS),
  devServer: screenSocket(DEV_SERVER_SCREEN),
  serverBack: screenSocket(NEW_SERVER_RUN, SPLIT_ROWS),
  serverSlow: screenSocket(SLOW_SERVER_RUN, SPLIT_ROWS),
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

const SAVED_TEST_RUN = [
  "ok      storefront/internal/cart        4.218s",
  "ok      storefront/internal/catalog     11.904s",
  "ok      storefront/internal/checkout    38.112s",
  "--- FAIL: TestShippingQuote/express (0.03s)",
  "    quote_test.go:88: got 2490, want 2390",
  "FAIL",
  "FAIL    storefront/internal/shipping    6.377s",
  "ok      storefront/internal/search      52.640s",
].join("\n");
const SAVED_LONG_RUN = [
  ...Array.from({ length: 40 }, (_, index) => {
    const name = `storefront/internal/package-${String(index + 1).padStart(2, "0")}`;
    return `ok      ${name}      ${(2.1 + index * 1.37).toFixed(3)}s`;
  }),
  SAVED_TEST_RUN,
].join("\n");
const SAVED_SHELL = [
  "~/dev/storefront $ git status --short",
  " M internal/cart/summary.go",
  "~/dev/storefront $",
].join("\n");

/** A restart ended the command. Its saved output is text, without a cursor. */
export const EndedByRestart: Story = {
  parameters: endedScreen(SAVED_TEST_RUN),
  args: { terminal: endedByRestart(), owner: OWNER },
};

/** The daemon kept only the end of a long output. */
export const EndedClippedOutput: Story = {
  parameters: endedScreen(SAVED_LONG_RUN),
  args: { terminal: endedByRestart({ clipped: true }), owner: OWNER },
};

export const EndedByCrash: Story = {
  args: {
    terminal: endedByRestart({ reason: "daemon_crashed", output: "not_saved" }),
    owner: OWNER,
  },
};

export const EndedSavingOff: Story = {
  args: { terminal: endedByRestart({ output: "off" }), owner: OWNER },
};

/** A shell has no command to run again, so the action opens a new shell in its folder. */
export const EndedShell: Story = {
  parameters: endedScreen(SAVED_SHELL),
  args: { terminal: endedByRestart({ command: "" }, { title: "zsh", owner: undefined }) },
};

/** The record never holds a secret, so the command cannot repeat. */
export const EndedCommandWithSecret: Story = {
  parameters: endedScreen("> Ready! You are using Stripe API Version 2026-11-18"),
  args: {
    terminal: endedByRestart(
      {
        command: "stripe listen --api-key •••••••",
        can_run_again: false,
        not_runnable_reason: "secret",
      },
      { title: "stripe listen" }
    ),
    owner: OWNER,
  },
};

/** The earlier output stays over the new run until that run ends. */
export const RunningAgain: Story = {
  parameters: endedScreen(SAVED_TEST_RUN),
  args: {
    terminal: startedAgain(endedByRestart(), {
      foreground: { command: "go", started_at: "2026-08-25T13:03:02Z" },
    }),
    owner: OWNER,
    socketFactory: SOCKETS.again,
  },
};

const SAVED_SERVER = [
  "$ vite --port 5173",
  "  VITE v7.1.4  ready in 412 ms",
  "  ➜  Local:   http://localhost:5173/",
  "14:59:07 [vite] hmr update /src/cart/summary.tsx",
].join("\n");
const SAVED_BROKEN_SERVER = [
  "$ vite --port 5173",
  'error when starting dev server: Cannot find module "@vitejs/plugin-react"',
  'error: script "dev" exited with code 1',
].join("\n");
const SERVER_PARAMETERS = endedScreen(SAVED_SERVER);

/** The head says that CompozyOS starts this command again after a restart. */
export const ServerMarked: Story = {
  args: { terminal: markedServer(), owner: OWNER, socketFactory: SOCKETS.devServer },
};

/** CompozyOS started the marked command again, over its earlier output. */
export const ServerCameBack: Story = {
  parameters: SERVER_PARAMETERS,
  args: {
    terminal: markedServer({ run: 2, relaunch: { state: "ready", port: 5173 } }),
    owner: OWNER,
    socketFactory: SOCKETS.serverBack,
  },
};

/** It runs, but its port did not answer in time. The process stays. */
export const ServerNotConfirmed: Story = {
  parameters: SERVER_PARAMETERS,
  args: {
    terminal: markedServer({ run: 2, relaunch: { state: "unconfirmed", port: 5173 } }),
    owner: OWNER,
    socketFactory: SOCKETS.serverSlow,
  },
};

export const ServerStartingAgain: Story = {
  parameters: SERVER_PARAMETERS,
  args: { terminal: serverDidNotStart({ state: "pending" }), owner: OWNER },
};

export const ServerPortInUse: Story = {
  parameters: SERVER_PARAMETERS,
  args: {
    terminal: serverDidNotStart({ reason: "port_in_use", port: 5173, process: "node" }),
    owner: OWNER,
  },
};

export const ServerPreviousProcess: Story = {
  parameters: SERVER_PARAMETERS,
  args: {
    terminal: serverDidNotStart({ reason: "previous_process_uncertain", port: 5173 }),
    owner: OWNER,
  },
};

/** The window keeps the output of the last try. */
export const ServerFailedThreeTimes: Story = {
  parameters: endedScreen(SAVED_BROKEN_SERVER),
  args: {
    terminal: serverDidNotStart(
      { reason: "attempt_limit", port: 5173 },
      { reason: "did_not_start" },
      { exit: { cause: "exited", code: 1, signal: null, at: "2026-08-25T13:02:48Z" } }
    ),
    owner: OWNER,
  },
};

export const ServerNeedsApproval: Story = {
  parameters: SERVER_PARAMETERS,
  args: { terminal: serverDidNotStart({ reason: "approval_required", port: 5173 }), owner: OWNER },
};

/** A reason of a newer daemon shows the general text, never its code. */
export const ServerUnknownReason: Story = {
  parameters: SERVER_PARAMETERS,
  args: { terminal: serverDidNotStart({ reason: "a_later_reason" }), owner: OWNER },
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
