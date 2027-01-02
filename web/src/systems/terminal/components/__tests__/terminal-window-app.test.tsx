import { act, fireEvent, renderHook, screen, waitFor, within } from "@testing-library/react";
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { terminalStoreLogic } from "../../stores/terminal-store";
import { useTerminalScopeCleanup } from "../../hooks/use-terminal-scope-cleanup";
import { terminalOpenedByLabel, terminalRemoteOwner } from "../../lib/terminal-owner";
import { terminalScopeKey } from "../../lib/terminal-scope-key";

import * as terminalAPI from "../../adapters/terminal-api";
import * as terminalRunsAPI from "../../adapters/terminal-runs-api";

import { destroyTerminalInstances, Topbar, TopbarSlotProvider } from "@compozy/ui";

import {
  AGENT_RUNNING_TERMINAL,
  ANSWERED_PASSWORD_REQUEST,
  DEV_SERVER_TERMINAL,
  endedByRestart,
  markedServer,
  serverDidNotStart,
  JOURNAL_FIXTURES,
  exitedTerminal,
  MAKE_GATE_TERMINAL,
  PASSWORD_REQUEST,
  PSQL_TERMINAL,
  REMOTE_AGENT_TERMINAL,
  SSH_STAGING_TERMINAL,
  startedAgain,
  TERMINAL_FIXTURES,
  TERMINAL_FIXTURES_AT_CAP,
  TERMINAL_FIXTURE_PROFILE,
  TERMINAL_FIXTURE_VIEWER,
} from "../../mocks/terminal-fixtures";
import { TerminalHeader } from "../terminal-header";
import { TerminalWindowApp, type TerminalWindowAppProps } from "../terminal-window-app";
import { TERMINAL_CLIENT_OP, TERMINAL_SERVER_OP } from "../../lib/terminal-wire";
import type { TerminalExit, TerminalInfo } from "../../types";
import {
  recordingSocketFactory,
  renderTerminalWindow,
  silentSocketFactory,
  stubEngineLoader,
  stubTerminalTicketFetch,
  stubWindowActions,
} from "./terminal-window-harness";

/**
 * Canonical suite for the terminal window (UT-083, UT-118, UT-122).
 *
 * Invariant: one terminal per OS window — every S1 state renders with its
 * distinguishing behaviour, the id-less route resolves itself (adopt the newest
 * unwindowed running terminal, else create once, cap surfaced instead of a dead
 * create and the create taken as soon as a slot frees unless the cap dialog was
 * dismissed), and every interactive attachment is writable regardless of who
 * started the terminal. A pending question stays on screen for an aggregate
 * read, with the write row absent; resolved rows from the host projection,
 * including "by you", stay on the same stack. A terminal that a restart ended
 * shows its saved output and attaches nothing; Run again keeps the same window.
 */

const TERMINAL_LIMIT = 8;

function attachedPayload(overrides: Record<string, unknown> = {}) {
  return {
    seq: 0,
    truncated: false,
    mode: "pty",
    cols: 96,
    rows: 28,
    ...overrides,
  };
}

async function waitForTerminalRenderer(terminalId: string) {
  await act(async () => {
    await Promise.resolve();
  });
  await waitFor(() => {
    const view = screen
      .getByTestId(`terminal-pane-${terminalId}`)
      .querySelector('[data-slot="terminal-view"]');
    expect(view).toHaveAttribute("data-renderer");
  });
}

let restoreFetch: (() => void) | null = null;

afterEach(() => {
  restoreFetch?.();
  restoreFetch = null;
  destroyTerminalInstances(() => true);
  vi.restoreAllMocks();
});

function renderWindow(overrides: Partial<TerminalWindowAppProps> = {}) {
  restoreFetch = stubTerminalTicketFetch();
  const actions = overrides.actions ?? stubWindowActions();
  const view = renderTerminalWindow(
    <TerminalWindowApp
      actions={actions}
      engineLoader={stubEngineLoader}
      inputRequests={[]}
      journal={<div data-testid="journal-slot">journal</div>}
      limit={TERMINAL_LIMIT}
      profile={TERMINAL_FIXTURE_PROFILE}
      socketFactory={silentSocketFactory}
      terminals={TERMINAL_FIXTURES}
      viewerId={TERMINAL_FIXTURE_VIEWER}
      workspaceId="ws-atlas"
      {...overrides}
    />
  );
  return { ...view, actions };
}

/** The journal lives in the head's menu. */
async function openJournal() {
  await userEvent.click(screen.getByTestId("terminal-more"));
  await userEvent.click(await screen.findByTestId("terminal-journal-toggle"));
}

/** An emulator that a test can type into and read the focus of. */
async function typingEngine() {
  const engine = await stubEngineLoader();
  const renderer = engine.createTerminal({});
  const onData = vi.spyOn(renderer, "onData");
  engine.createTerminal = () => renderer;
  return {
    renderer,
    engineLoader: async () => engine,
    type: (data: string) =>
      act(() => {
        onData.mock.calls[0]![0](data);
      }),
  };
}

describe("TerminalWindowApp — S1 states", () => {
  it("Should surface live work without replacing the title and translate an input cue", async () => {
    const previous = getLocalePreference();
    const terminal = { ...PSQL_TERMINAL, cwd: "/work/atlas", title: "Local DB" };
    vi.spyOn(terminalAPI, "fetchTerminalActivity").mockResolvedValue({
      state: "busy",
      reasons: ["foreground_process"],
      revision: "shell.2",
      command: "psql",
      cwd: "/work/atlas/db",
    });
    const actions = stubWindowActions({ workspaceRoot: "/work/atlas" });
    const view = renderWindow({ actions, terminals: [terminal] });
    try {
      const activity = await screen.findByTestId("terminal-activity");
      expect(activity).toHaveTextContent("psql");
      expect(within(activity).getByRole("img", { name: "Running psql" })).toBeInTheDocument();
      expect(screen.getByTestId("terminal-directory")).toHaveTextContent("db");
      expect(screen.getByTestId("terminal-header")).toHaveTextContent("Local DB");
      view.rerender(
        <TerminalWindowApp
          actions={actions}
          engineLoader={stubEngineLoader}
          inputRequests={[{ ...PASSWORD_REQUEST, requested_at: new Date().toISOString() }]}
          journal={null}
          profile={TERMINAL_FIXTURE_PROFILE}
          socketFactory={silentSocketFactory}
          terminals={[terminal]}
          viewerId={TERMINAL_FIXTURE_VIEWER}
          workspaceId="ws-atlas"
        />
      );
      expect(screen.getByTestId("terminal-activity")).toHaveTextContent("Input needed");
      await userEvent.click(screen.getByRole("button", { name: "Go to the input request" }));
      const input = screen.getByTestId(`terminal-input-request-field-${PASSWORD_REQUEST.id}`);
      expect(input).toHaveFocus();
      expect(input).toHaveAttribute("type", "password");
      expect(actions.onAnswerInputRequest).not.toHaveBeenCalled();
      act(() => setLocalePreference("pt-BR"));
      expect(screen.getByTestId("terminal-activity")).toHaveTextContent("Entrada necessária");
      expect(screen.getByTestId("terminal-directory")).toHaveAccessibleName(
        "Pasta atual, /work/atlas/db"
      );
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  it("Should open an editable error preview on demand and stage only the reviewed draft", async () => {
    const user = userEvent.setup();
    const terminal = exitedTerminal({
      cause: "exited",
      code: 1,
      signal: null,
      at: "2026-08-25T12:52:00Z",
    });
    const failure = JOURNAL_FIXTURES.find(row => row.exit_code === 1);
    if (!failure) throw new Error("Missing failed command fixture");
    const journal = vi.spyOn(terminalAPI, "fetchTerminalJournal").mockResolvedValue({
      entries: [{ ...failure, terminal_id: terminal.id }],
      next: null,
    });
    const output = vi
      .spyOn(terminalAPI, "fetchTerminalJournalOutput")
      .mockResolvedValue("invalid path");
    const { actions } = renderWindow({ terminals: [terminal] });
    const button = await screen.findByRole("button", { name: "Ask agent about this error" });
    expect(journal).not.toHaveBeenCalled();
    expect(output).not.toHaveBeenCalled();
    await user.click(button);
    const preview = await screen.findByRole("textbox", { name: "Error details" });
    expect(preview).toHaveValue(`${failure.command}\nExit code 1\ninvalid path`);
    expect(output).toHaveBeenCalledWith(
      "ws-atlas",
      failure.command_id,
      { profile: terminal.profile_name },
      expect.anything(),
      undefined
    );
    expect(actions.onSendSelection).not.toHaveBeenCalled();
    await user.clear(preview);
    await user.type(preview, "reviewed details");
    await user.click(screen.getByRole("button", { name: "Add to draft" }));
    expect(actions.onSendSelection).toHaveBeenCalledExactlyOnceWith(terminal.id, {
      source: "error_preview",
      origin: "terminal",
      text: "reviewed details",
    });
    expect(actions.onCopySelection).not.toHaveBeenCalled();
    expect(actions.onAnswerInputRequest).not.toHaveBeenCalled();
  });

  it("Should withhold the session handoff in a presentation view", async () => {
    const terminal = exitedTerminal({
      cause: "exited",
      code: 1,
      signal: null,
      at: "2026-08-25T12:52:00Z",
    });
    renderWindow({ terminals: [terminal], readOnly: true });
    const bar = within(await screen.findByTestId("terminal-exit-bar"));
    expect(bar.queryByRole("button", { name: "Ask agent about this error" })).toBeNull();
  });

  it("Should acknowledge a background bell on focus and ignore replay bells", async () => {
    const engine = await stubEngineLoader();
    const renderer = engine.createTerminal({});
    const bell = vi.spyOn(renderer, "onBell");
    engine.createTerminal = () => renderer;
    const socket = recordingSocketFactory();
    const actions = stubWindowActions({ focused: false });
    const props: TerminalWindowAppProps = {
      actions,
      engineLoader: async () => engine,
      inputRequests: [],
      journal: null,
      profile: TERMINAL_FIXTURE_PROFILE,
      socketFactory: socket.factory,
      terminals: [DEV_SERVER_TERMINAL],
      viewerId: TERMINAL_FIXTURE_VIEWER,
      workspaceId: "ws-atlas",
    };
    vi.spyOn(document, "hasFocus").mockReturnValue(true);
    const view = renderWindow(props);
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
    const ring = () =>
      act(() => {
        bell.mock.calls[0]![0]();
      });
    ring();
    expect(screen.queryByTestId("terminal-activity")).toBeNull();
    await socket.ready();
    await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());
    await waitFor(() => expect(screen.getByRole("log")).toHaveAttribute("data-readonly", "false"));
    ring();
    expect(screen.getByTestId("terminal-activity")).toHaveTextContent("Terminal bell");
    view.rerender(<TerminalWindowApp {...props} actions={{ ...actions, focused: true }} />);
    expect(screen.queryByTestId("terminal-activity")).toBeNull();
    view.rerender(<TerminalWindowApp {...props} />);
    expect(screen.queryByTestId("terminal-activity")).toBeNull();
  });

  it.each([
    { cwd: "/work/feature/src", expected: "/work/feature/src", path: "src" },
    { cwd: "/work/other", expected: "/work/feature", path: null },
  ])(
    "Should restart inside the original checkout after a cd to $cwd",
    async ({ cwd, expected, path }) => {
      const terminal = {
        ...SSH_STAGING_TERMINAL,
        cwd: "/work/feature",
        shell: "ssh",
        owner: {
          session_id: "sess-atlas",
          home_session_id: "sess-atlas",
          opened_by: "agent" as const,
        },
      };
      vi.spyOn(terminalAPI, "fetchTerminalActivity").mockResolvedValue({
        state: "unknown",
        reasons: ["unverified"],
        revision: "shell.6",
        cwd,
      });
      const actions = stubWindowActions({
        workspaceRoot: "/work/atlas",
        terminalWorktrees: [
          { id: "wt-api", profile: terminal.profile_name, label: "feature", path: terminal.cwd },
        ],
        onOpenDirectory: vi.fn(),
        onRestartTerminal: vi.fn(),
      });
      renderWindow({ actions, terminals: [terminal] });
      await waitFor(() =>
        expect(screen.getByTestId("terminal-directory")).toHaveAccessibleName(
          `Current directory, ${cwd}`
        )
      );
      const bar = within(screen.getByTestId("terminal-exit-bar"));
      await userEvent.click(screen.getByTestId("terminal-directory"));
      await screen.findByRole("menuitem", { name: "Copy directory path" });
      if (path) {
        await userEvent.click(screen.getByRole("menuitem", { name: "Open in Files" }));
        expect(actions.onOpenDirectory).toHaveBeenCalledExactlyOnceWith({
          worktreeId: "wt-api",
          path,
        });
      } else {
        expect(screen.queryByRole("menuitem", { name: "Open in Files" })).toBeNull();
        await userEvent.keyboard("{Escape}");
      }
      await userEvent.click(await bar.findByRole("button", { name: "Restart shell" }));
      expect(actions.onRestartTerminal).toHaveBeenCalledExactlyOnceWith({
        terminalId: terminal.id,
        worktreeId: "wt-api",
        cwd: expected,
        sessionId: "sess-atlas",
      });
    }
  );

  it("Should hold multiline paste for consent, restore focus and never submit a dropped path", async () => {
    const engine = await stubEngineLoader();
    const renderer = engine.createTerminal({});
    const paste = vi.spyOn(renderer, "paste");
    const focus = vi.spyOn(renderer, "focus");
    engine.createTerminal = () => renderer;
    const socket = recordingSocketFactory();
    renderWindow({
      socketFactory: socket.factory,
      terminals: [DEV_SERVER_TERMINAL],
      engineLoader: async () => engine,
    });
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
    await socket.ready();
    await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());
    const grid = screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title });
    await waitFor(() => expect(grid).toHaveAttribute("data-readonly", "false"));
    const text = "pwd\r\necho ok";
    const offer = () => fireEvent.paste(grid, { clipboardData: { getData: () => text } });
    offer();
    const prompt = await screen.findByRole("dialog");
    expect(prompt).toHaveTextContent("2 lines");
    const cancel = within(prompt).getByRole("button", { name: "Cancel" });
    await waitFor(() => expect(cancel).toHaveFocus());
    await userEvent.click(cancel);
    expect(paste).not.toHaveBeenCalled();
    await waitFor(() => expect(focus).toHaveBeenCalled());
    offer();
    await userEvent.click(
      within(await screen.findByRole("dialog")).getByRole("button", { name: "Paste" })
    );
    expect(paste).toHaveBeenCalledExactlyOnceWith(text);
    fireEvent.drop(grid, { dataTransfer: { files: [new File([""], "my notes.txt")] } });
    expect(paste).toHaveBeenLastCalledWith("'my notes.txt'");
    fireEvent.paste(grid, { clipboardData: { getData: () => "hello" } });
    expect(paste).toHaveBeenLastCalledWith("hello");
  });

  it("Should block viewer paste, file drops and recording changes", async () => {
    const engine = await stubEngineLoader();
    const renderer = engine.createTerminal({});
    const paste = vi.spyOn(renderer, "paste");
    engine.createTerminal = () => renderer;
    renderWindow({
      readOnly: true,
      actions: stubWindowActions({ onStartRecording: vi.fn() }),
      engineLoader: async () => engine,
    });
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
    const grid = screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title });
    fireEvent.paste(grid, { clipboardData: { getData: () => "echo ok" } });
    fireEvent.drop(grid, { dataTransfer: { files: [new File([""], "notes")] } });
    expect(paste).not.toHaveBeenCalled();
    fireEvent.contextMenu(grid);
    await screen.findByRole("menu");
    expect(screen.queryByRole("menuitem", { name: "Start recording" })).toBeNull();
    expect(screen.queryByRole("menuitem", { name: "New shell" })).toBeNull();
    await userEvent.click(screen.getByRole("menuitem", { name: "Reset font size" }));
    // The grid had the focus before the menu, so the menu gives it back and shortcuts still work.
    await waitFor(() => expect(grid).toHaveFocus());
    await userEvent.keyboard("{Control>}{Shift>}f{/Shift}{/Control}");
    expect(await screen.findByRole("searchbox", { name: "Find in terminal" })).toHaveFocus();
  });

  it("Should preserve TUI mouse reporting and offer Shift+right click for terminal actions", async () => {
    const engine = await stubEngineLoader();
    const renderer = engine.createTerminal({});
    Object.assign(renderer.modes, { mouseTrackingMode: "vt200" });
    renderer.getSelection = () => "test failed";
    renderer.getSelectionPosition = () => ({ start: { x: 0, y: 3 }, end: { x: 11, y: 3 } });
    engine.createTerminal = () => renderer;
    const actions = stubWindowActions({ onStartRecording: vi.fn() });
    renderWindow({ actions, engineLoader: async () => engine });
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
    const grid = screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title });
    fireEvent.contextMenu(grid, { button: 2 });
    expect(screen.queryByRole("menu")).toBeNull();
    fireEvent.contextMenu(grid, { button: 2, shiftKey: true });
    const menu = within(await screen.findByRole("menu"));
    expect(menu.getByRole("menuitem", { name: "Start recording" })).toBeInTheDocument();
    await userEvent.click(menu.getByRole("menuitem", { name: "Quote selection in session" }));
    expect(actions.onSendSelection).toHaveBeenCalledWith(DEV_SERVER_TERMINAL.id, {
      startLine: 4,
      endLine: 4,
      text: "test failed",
    });
  });

  it("Should search selected text incrementally, report invalid expressions and navigate both ways", async () => {
    const engine = await stubEngineLoader();
    const renderer = engine.createTerminal({});
    const search = engine.createSearchAddon();
    const next = vi.spyOn(search, "findNext");
    const previous = vi.spyOn(search, "findPrevious");
    const clear = vi.spyOn(search, "clearDecorations");
    renderer.getSelection = () => "build";
    engine.createTerminal = () => renderer;
    engine.createSearchAddon = () => search;
    renderWindow({ engineLoader: async () => engine });
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
    const grid = screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title });
    fireEvent.keyDown(grid, { key: "f", metaKey: true });
    const field = screen.getByRole("searchbox", { name: "Find in terminal" });
    expect(field).toHaveValue("build");
    expect(field).toHaveFocus();
    expect(next).toHaveBeenCalledWith("build", expect.objectContaining({ incremental: true }));
    await userEvent.click(screen.getByRole("button", { name: "Use regular expression" }));
    next.mockImplementationOnce(() => {
      throw new SyntaxError("invalid expression");
    });
    fireEvent.change(field, { target: { value: "[" } });
    expect(screen.getByText("Invalid expression")).toBeVisible();
    expect(clear).toHaveBeenCalled();
    fireEvent.change(field, { target: { value: "test.*" } });
    expect(screen.queryByText("Invalid expression")).toBeNull();
    fireEvent.keyDown(field, { key: "Enter", shiftKey: true });
    expect(previous).toHaveBeenCalledWith("test.*", expect.objectContaining({ regex: true }));
    fireEvent.keyDown(field, { key: "Enter" });
    expect(next).toHaveBeenLastCalledWith("test.*", expect.objectContaining({ regex: true }));
    next.mockClear();
    previous.mockClear();
    const regexToggle = screen.getByRole("button", { name: "Use regular expression" });
    expect(fireEvent.keyDown(regexToggle, { key: "g", code: "KeyG", metaKey: true })).toBe(false);
    expect(next).toHaveBeenCalledOnce();
    fireEvent.keyDown(field, { key: "G", code: "KeyG", metaKey: true, shiftKey: true });
    expect(previous).toHaveBeenCalledOnce();
    fireEvent.keyDown(field, { key: "Escape" });
    expect(screen.queryByRole("searchbox")).toBeNull();
    renderer.getSelection = () => "many\nlines";
    fireEvent.keyDown(grid, { key: "F", ctrlKey: true, shiftKey: true });
    expect(screen.getByRole("searchbox")).toHaveValue("");
  });

  it("Should show unread output until the terminal returns to the bottom", async () => {
    const engine = await stubEngineLoader();
    const renderer = engine.createTerminal({});
    const scroll = vi.spyOn(renderer, "scrollToBottom");
    Object.assign(renderer.buffer.active, { baseY: 20, viewportY: 4 });
    let parsed: () => void = vi.fn();
    renderer.onWriteParsed = listener => {
      parsed = () => listener();
      return { dispose: vi.fn() };
    };
    engine.createTerminal = () => renderer;
    renderWindow({ engineLoader: async () => engine });
    await screen.findByRole("button", { name: "Scroll to bottom" });
    parsed();
    await userEvent.click(await screen.findByRole("button", { name: "Show new output" }));
    expect(scroll).toHaveBeenCalledOnce();
    Object.assign(renderer.buffer.active, { viewportY: 20 });
    parsed();
    await waitFor(() =>
      expect(screen.queryByRole("button", { name: "Show new output" })).toBeNull()
    );
  });

  it("Should render a user-started terminal as an interactive shared surface", async () => {
    renderWindow();

    await waitFor(() =>
      expect(screen.getByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`)).toBeInTheDocument()
    );
    expect(screen.getByTestId("terminal-viewers")).toHaveAccessibleName("2 viewers");
    expect(screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title })).toBeInTheDocument();
  });

  it("Should render an agent-started terminal as an interactive shared surface", async () => {
    renderWindow({ terminals: [PSQL_TERMINAL] });

    await waitFor(() =>
      expect(screen.getByTestId(`terminal-pane-${PSQL_TERMINAL.id}`)).toBeInTheDocument()
    );
    await waitFor(() =>
      expect(screen.getByRole("log", { name: PSQL_TERMINAL.title })).toBeInTheDocument()
    );
    // A lone viewer is the default, so the head shows no viewer count.
    expect(screen.queryByTestId("terminal-viewers")).not.toBeInTheDocument();
  });

  it("Should render a pipe terminal as a log with no interactive affordance", async () => {
    renderWindow({
      terminals: [MAKE_GATE_TERMINAL],
      pipeOutput: {
        [MAKE_GATE_TERMINAL.id]: {
          firstLineNumber: 412,
          lines: ["ok   internal/store  4.021s", "web:test: 227 passed (14.2s)"],
        },
      },
    });

    expect(screen.getByTestId(`terminal-pipe-pane-${MAKE_GATE_TERMINAL.id}`)).toBeInTheDocument();
    expect(screen.getByText("412")).toBeInTheDocument();
    expect(screen.getByTestId("terminal-pipe-chip")).toHaveTextContent("read-only log");
    // Wait and Signal remain available; close belongs to the OS window.
    expect(screen.getByTestId("terminal-wait")).toBeInTheDocument();
    expect(screen.queryByTestId("terminal-close")).not.toBeInTheDocument();
    expect(screen.queryByTestId("terminal-signal")).not.toBeInTheDocument();
    await userEvent.click(screen.getByTestId("terminal-more"));
    expect(await screen.findByTestId("terminal-signal")).toBeInTheDocument();
    expect(screen.queryByTestId("terminal-stop")).not.toBeInTheDocument();
  });

  it("Should offer opening the first terminal when the project has none", async () => {
    const actions = stubWindowActions({ focused: true });
    renderWindow({ actions, terminals: [] });

    expect(screen.getByTestId("terminal-empty")).toBeInTheDocument();
    // The button holds the keyboard, so Enter opens one at once.
    expect(screen.getByTestId("terminal-empty-open")).toHaveFocus();
    await userEvent.click(screen.getByTestId("terminal-empty-open"));
    expect(actions.onOpenTerminal).toHaveBeenCalledOnce();
  });

  // Invariant (#1606): in a project with ready worktrees, New offers the project root
  // and each worktree, and opens the next tab where the operator chose.
  it("Should let New start the next terminal in the project root or a worktree", async () => {
    const actions = stubWindowActions({
      onOpenTerminalTab: vi.fn(),
      onOpenTerminalTabIn: vi.fn(),
      newTerminalWorktrees: [{ id: "wt-feature", label: "feature-login" }],
    });
    renderWindow({ actions });

    await userEvent.click(screen.getByTestId("terminal-new"));
    await userEvent.click(await screen.findByTestId("terminal-new-worktree-wt-feature"));
    expect(actions.onOpenTerminalTabIn).toHaveBeenCalledExactlyOnceWith("wt-feature");
    // A menu that closes takes no pointer, so the next click waits for its removal.
    await waitFor(() => expect(screen.queryByTestId("terminal-new-root")).not.toBeInTheDocument());

    await userEvent.click(screen.getByTestId("terminal-new"));
    await userEvent.click(await screen.findByTestId("terminal-new-root"));
    expect(actions.onOpenTerminalTabIn).toHaveBeenLastCalledWith(null);
    expect(actions.onOpenTerminalTab).not.toHaveBeenCalled();
  });

  // Invariant (#1606): a terminal whose cwd sits in a worktree checkout of its own profile names
  // that worktree in its head, also when New offers no worktree (All profiles). A project-root
  // terminal shows no worktree.
  it("Should name the worktree a terminal runs in", async () => {
    const checkouts = [
      { label: "other-login", path: "/work/atlas-api/feature-login", profile: "personal" },
      {
        label: "feature-login",
        path: "/work/atlas-api/feature-login",
        profile: DEV_SERVER_TERMINAL.profile_name,
      },
    ];
    const inWorktree = { ...DEV_SERVER_TERMINAL, cwd: "/work/atlas-api/feature-login/src" };
    const { rerender, actions } = renderWindow({
      actions: stubWindowActions({ newTerminalWorktrees: [], terminalWorktrees: checkouts }),
      terminals: [inWorktree],
    });

    expect(await screen.findByTestId("terminal-worktree-chip")).toHaveAccessibleName(
      "Worktree feature-login"
    );

    rerender(
      <TerminalWindowApp
        actions={actions}
        engineLoader={stubEngineLoader}
        inputRequests={[]}
        journal={<div data-testid="journal-slot">journal</div>}
        limit={TERMINAL_LIMIT}
        profile={TERMINAL_FIXTURE_PROFILE}
        socketFactory={silentSocketFactory}
        terminals={[{ ...inWorktree, cwd: "/work/atlas-api/feature-login-old" }]}
        viewerId={TERMINAL_FIXTURE_VIEWER}
        workspaceId="ws-atlas"
      />
    );
    expect(screen.queryByTestId("terminal-worktree-chip")).not.toBeInTheDocument();

    // A Windows daemon reports native paths: a subfolder of the checkout still names it.
    rerender(
      <TerminalWindowApp
        actions={stubWindowActions({
          terminalWorktrees: [
            {
              label: "feature-login",
              path: "C:\\work\\atlas-api\\feature-login",
              profile: DEV_SERVER_TERMINAL.profile_name,
            },
          ],
        })}
        engineLoader={stubEngineLoader}
        inputRequests={[]}
        journal={<div data-testid="journal-slot">journal</div>}
        limit={TERMINAL_LIMIT}
        profile={TERMINAL_FIXTURE_PROFILE}
        socketFactory={silentSocketFactory}
        terminals={[{ ...inWorktree, cwd: "C:\\work\\atlas-api\\feature-login\\src" }]}
        viewerId={TERMINAL_FIXTURE_VIEWER}
        workspaceId="ws-atlas"
      />
    );
    expect(await screen.findByTestId("terminal-worktree-chip")).toHaveAccessibleName(
      "Worktree feature-login"
    );
  });

  it("Should offer the way out of the project cap instead of a dead control", async () => {
    const actions = stubWindowActions();
    const terminals = [...TERMINAL_FIXTURES_AT_CAP.slice(0, -1), AGENT_RUNNING_TERMINAL];
    renderWindow({ actions, terminals });

    await userEvent.click(screen.getByTestId("terminal-new"));

    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
    const dialog = await screen.findByTestId("terminal-limit-dialog");
    expect(dialog).toHaveTextContent("This project is at its terminal limit");
    expect(dialog).toHaveTextContent(
      `${TERMINAL_FIXTURES_AT_CAP.length} of ${TERMINAL_LIMIT} terminals are open`
    );
    // The header already says it in words; no raw error code or config key below it.
    expect(dialog).not.toHaveTextContent("terminal_limit_reached");
    expect(dialog).not.toHaveTextContent("terminal.max_per_workspace");
    // Every running terminal you could close is listed — the list is the choice.
    for (const terminal of terminals) {
      expect(screen.getByTestId(`terminal-limit-row-${terminal.id}`)).toBeInTheDocument();
    }
    expect(
      screen.getByTestId(`terminal-limit-row-${TERMINAL_FIXTURES_AT_CAP[0].id}`)
    ).toHaveAttribute("aria-pressed", "true");
    // A row says what its window says: the program on screen, and the folder it runs in.
    const untitled = screen.getByTestId(`terminal-limit-row-${AGENT_RUNNING_TERMINAL.id}`);
    expect(untitled).toHaveTextContent("vitest");
    expect(untitled).toHaveTextContent("atlas-api");
    expect(untitled).not.toHaveTextContent(AGENT_RUNNING_TERMINAL.id);

    await userEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(dialog).not.toBeInTheDocument());
    expect(actions.onCloseTerminal).not.toHaveBeenCalled();

    await userEvent.click(screen.getByTestId("terminal-new"));
    await userEvent.click(await screen.findByTestId("terminal-limit-close"));
    expect(actions.onCloseTerminal).toHaveBeenCalledWith(TERMINAL_FIXTURES_AT_CAP[0].id);
  });

  it("Should say what the connection is doing, and never fake output for it", async () => {
    const socket = recordingSocketFactory();
    renderWindow({ socketFactory: socket.factory, terminals: [DEV_SERVER_TERMINAL] });

    // A connection that settles at once says nothing, so the first frame has no line.
    expect(screen.queryByTestId("terminal-connecting")).toBeNull();
    // Waiting is stated in one line over an unpainted grid — socket open is not attached.
    const connecting = await screen.findByTestId("terminal-connecting");
    expect(connecting).toHaveTextContent("Connecting…");
    expect(connecting).toHaveAttribute("data-status", "connecting");
    expect(screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title })).toHaveClass("opacity-0");

    await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());
    await waitFor(() => expect(screen.queryByTestId("terminal-connecting")).toBeNull());
    expect(screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title })).not.toHaveClass(
      "opacity-0"
    );

    const passesBeforeDrop = socket.connectionCount();
    await socket.drop();
    const reconnecting = await screen.findByTestId("terminal-connecting");
    expect(reconnecting).toHaveTextContent("Reconnecting…");
    expect(reconnecting).toHaveAttribute("data-status", "reconnecting");
    expect(screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title })).not.toHaveClass(
      "opacity-0"
    );
    expect(screen.getByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`)).toBeInTheDocument();
    await socket.readyForConnectionCount(passesBeforeDrop + 1);
    await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());

    // A gap rebuilds the screen from the server, and says so while it does.
    await socket.deliver(TERMINAL_SERVER_OP.gap, {
      from_seq: 100,
      to_seq: 49_252,
      dropped_bytes: 49_152,
    });
    await waitFor(() =>
      expect(screen.getByTestId("terminal-connecting")).toHaveTextContent("Catching up…")
    );
  });

  it("Should keep one attachment when the browser identity is unchanged", async () => {
    const socket = recordingSocketFactory();
    renderWindow({
      socketFactory: socket.factory,
      terminals: [DEV_SERVER_TERMINAL],
      viewerToken: "attachment-token",
    });

    await socket.readyForConnectionCount(1);
    await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());

    await waitFor(() =>
      expect(screen.getByRole("log", { name: DEV_SERVER_TERMINAL.title })).toBeInTheDocument()
    );
    expect(socket.connectionCount()).toBe(1);
  });

  it("Should offer a retry only where retrying is the remedy", async () => {
    const socket = recordingSocketFactory();
    const { rerender } = renderWindow({
      socketFactory: socket.factory,
      terminals: [DEV_SERVER_TERMINAL],
    });
    await screen.findByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`);

    for (const code of ["ticket_expired", "ticket_invalid", "attach_timeout"]) {
      await socket.deliver(TERMINAL_SERVER_OP.error, {
        error: { code, message: `refused: ${code}` },
      });
      const notice = await screen.findByTestId(`terminal-notice-${code}`);
      // A pass can be minted again (and a stalled open retried), so
      // reconnecting is a real remedy.
      expect(within(notice).getByRole("button", { name: "Reconnect" })).toBeInTheDocument();
    }

    await socket.deliver(TERMINAL_SERVER_OP.error, {
      error: {
        code: "subscriber_limit_reached",
        message: "16 viewers already attached",
      },
    });
    const full = await screen.findByTestId("terminal-notice-subscriber_limit_reached");
    // Nobody left, so retrying immediately would only fail again.
    expect(full).toHaveTextContent("subscriber_limit_reached");
    expect(within(full).queryByRole("button", { name: "Reconnect" })).not.toBeInTheDocument();
    rerender(<div />);
  });

  it("Should keep watching while a slow viewer is told it fell behind", async () => {
    const socket = recordingSocketFactory();
    renderWindow({ socketFactory: socket.factory, terminals: [DEV_SERVER_TERMINAL] });
    await screen.findByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`);

    await socket.deliver(TERMINAL_SERVER_OP.error, {
      error: { code: "slow_consumer", message: "viewer queue was full for 10s" },
    });

    const notice = await screen.findByTestId("terminal-notice-slow_consumer");
    expect(within(notice).getByRole("button", { name: "Reconnect" })).toBeInTheDocument();
    // The grid stays mounted: falling behind is not the same as disconnecting.
    expect(screen.getByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`)).toBeInTheDocument();
  });

  it("Should state a cause the daemon could not verify rather than invent a code", async () => {
    const unknownEnd = exitedTerminal({ cause: "unknown", at: "2026-08-25T12:41:00Z" });
    renderWindow({ terminals: [unknownEnd] });

    const bar = await screen.findByTestId("terminal-exit-bar");
    expect(bar).toHaveTextContent("Ended");
    expect(bar).toHaveTextContent("cause unknown");
    expect(bar).toHaveTextContent("CompozyOS couldn't see how this ended");
    // No exit code is shown, because none exists.
    expect(bar).not.toHaveTextContent(/exit \d/);
  });

  it("Should keep the cap dialog usable after the terminal it named is gone", async () => {
    const actions = stubWindowActions();
    const { rerender } = renderWindow({ actions, terminals: TERMINAL_FIXTURES_AT_CAP });
    const removed = TERMINAL_FIXTURES_AT_CAP[0];

    await userEvent.click(screen.getByTestId("terminal-new"));
    await userEvent.click(await screen.findByTestId(`terminal-limit-row-${removed.id}`));
    await userEvent.click(screen.getByTestId("terminal-limit-close"));

    // The chosen terminal is gone, and the project fills up again.
    const remaining = TERMINAL_FIXTURES_AT_CAP.filter(t => t.id !== removed.id);
    rerender(
      <TerminalWindowApp
        actions={actions}
        engineLoader={stubEngineLoader}
        inputRequests={[]}
        journal={<div data-testid="journal-slot">journal</div>}
        limit={remaining.length}
        profile={TERMINAL_FIXTURE_PROFILE}
        socketFactory={silentSocketFactory}
        terminals={remaining}
        viewerId={TERMINAL_FIXTURE_VIEWER}
        workspaceId="ws-atlas"
      />
    );
    await userEvent.click(screen.getByTestId("terminal-new"));

    // Reopening falls back to a terminal that still exists, so the way out of
    // the cap is still a way out.
    const close = await screen.findByTestId("terminal-limit-close");
    expect(close).toBeEnabled();
    await userEvent.click(close);
    expect(actions.onCloseTerminal).toHaveBeenCalledTimes(2);
    expect(actions.onCloseTerminal).toHaveBeenLastCalledWith(remaining[0].id);
  });

  // Invariant: a terminal the shell has not titled yet is named after its shell,
  // never left as an empty head. Owning layer: the window's identity row.
  it("Should name an untitled terminal after its shell", async () => {
    const untitled = { ...DEV_SERVER_TERMINAL, title: "", shell: "/bin/zsh" };
    renderWindow({ terminals: [untitled] });
    await waitForTerminalRenderer(untitled.id);

    expect(screen.getByTestId("terminal-header")).toHaveTextContent("zsh");
  });

  it("Should publish identity into the OS head instead of drawing a second row", async () => {
    renderWindow({ hostChrome: true });
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);

    expect(screen.queryByTestId("terminal-header")).not.toBeInTheDocument();
    expect(screen.queryByTestId("terminal-journal-head")).not.toBeInTheDocument();
    expect(screen.getByTestId("terminal-window")).toBeInTheDocument();
  });

  // Invariant: a live shell is not activity — the OS head of an open terminal
  // shows its title with no state mark, while an ended terminal keeps the mark
  // that says how it ended. Owning layer: the identity the window publishes.
  it("Should title a live terminal's OS head without a running mark and keep exit marks", async () => {
    const renderHead = (terminal: TerminalInfo) => {
      const actions = stubWindowActions();
      restoreFetch = stubTerminalTicketFetch();
      return renderTerminalWindow(
        <TopbarSlotProvider>
          <Topbar title="Terminal" glyph={<span data-testid="app-glyph" />} />
          <TerminalWindowApp
            actions={actions}
            engineLoader={stubEngineLoader}
            hostChrome
            inputRequests={[]}
            journal={<div data-testid="journal-slot">journal</div>}
            limit={TERMINAL_LIMIT}
            profile={TERMINAL_FIXTURE_PROFILE}
            socketFactory={silentSocketFactory}
            terminals={[terminal]}
            viewerId={TERMINAL_FIXTURE_VIEWER}
            workspaceId="ws-atlas"
          />
        </TopbarSlotProvider>
      );
    };
    const headGlyph = () =>
      document.querySelector('[data-slot="topbar-identity"] [data-slot="state-glyph"]');

    const live = renderHead(DEV_SERVER_TERMINAL);
    await waitFor(() => expect(screen.getByRole("heading", { name: "dev server" })).toBeVisible());
    expect(headGlyph()).toBeNull();
    expect(screen.getByTestId("app-glyph")).toBeInTheDocument();
    live.unmount();
    restoreFetch?.();

    const outcomes: [TerminalExit, string][] = [
      [{ cause: "exited", code: 0, signal: null, at: "2026-08-25T12:52:00Z" }, "done"],
      [{ cause: "signaled", code: null, signal: "INT", at: "2026-08-25T12:52:00Z" }, "stopped"],
      [{ cause: "exited", code: 1, signal: null, at: "2026-08-25T12:52:00Z" }, "idle"],
    ];
    for (const [exit, state] of outcomes) {
      const ended = renderHead(exitedTerminal(exit));
      await waitFor(() => expect(headGlyph()).toHaveAttribute("data-state", state));
      ended.unmount();
      restoreFetch?.();
    }
  });

  it("Should keep another profile window's mounted terminal buffer alive", async () => {
    restoreFetch = stubTerminalTicketFetch();
    const operationsTerminal = {
      ...DEV_SERVER_TERMINAL,
      id: "term-operations-window",
      profile_name: "operations",
      title: "Operations shell",
    };
    renderTerminalWindow(
      <>
        <TerminalWindowApp
          actions={stubWindowActions()}
          engineLoader={stubEngineLoader}
          inputRequests={[]}
          journal={<div>Marketing journal</div>}
          profile={TERMINAL_FIXTURE_PROFILE}
          socketFactory={silentSocketFactory}
          terminals={[DEV_SERVER_TERMINAL]}
          viewerId={TERMINAL_FIXTURE_VIEWER}
          workspaceId="ws-atlas"
        />
        <TerminalWindowApp
          actions={stubWindowActions()}
          engineLoader={stubEngineLoader}
          inputRequests={[]}
          journal={<div>Operations journal</div>}
          profile="operations"
          socketFactory={silentSocketFactory}
          terminals={[operationsTerminal]}
          viewerId={TERMINAL_FIXTURE_VIEWER}
          workspaceId="ws-atlas"
        />
      </>
    );

    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
    await waitForTerminalRenderer(operationsTerminal.id);

    expect(
      screen
        .getByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`)
        .querySelector('[data-slot="terminal-view-host"]')
    ).toBeInTheDocument();
    expect(
      screen
        .getByTestId(`terminal-pane-${operationsTerminal.id}`)
        .querySelector('[data-slot="terminal-view-host"]')
    ).toBeInTheDocument();
  });

  it("Should keep an exited terminal readable with its outcome", async () => {
    const read = vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue({
      content: "retained output\n",
      seq: 12n,
      busy: false,
      truncated: false,
      untrusted: true,
    });
    const write = vi.fn();
    const engine = await stubEngineLoader();
    const createTerminal = engine.createTerminal;
    engine.createTerminal = options => {
      const renderer = createTerminal(options);
      const originalWrite = renderer.write.bind(renderer);
      renderer.write = (...args) => {
        write(args[0]);
        return originalWrite(...args);
      };
      return renderer;
    };
    renderWindow({ terminals: [SSH_STAGING_TERMINAL], engineLoader: async () => engine });

    await waitFor(() =>
      expect(screen.getByTestId(`terminal-pane-${SSH_STAGING_TERMINAL.id}`)).toBeInTheDocument()
    );
    const bar = screen.getByTestId("terminal-exit-bar");
    expect(bar).toHaveTextContent("Succeeded");
    expect(bar).toHaveTextContent("exit 0");
    await waitFor(() => expect(write).toHaveBeenCalledWith("retained output\r\n"));
    expect(read).toHaveBeenCalledTimes(1);
    expect(read.mock.calls[0]?.[1]).toBe(SSH_STAGING_TERMINAL.id);
    expect(read.mock.calls[0]?.[2]).toMatchObject({ view: "tail" });
    expect(vi.mocked(fetch).mock.calls.some(([url]) => String(url).includes("attach-ticket"))).toBe(
      false
    );
  });

  it.each([true, false])(
    "Should reveal exactly one copy of hidden output after exit with a retained tail=%s",
    async retained => {
      const engine = await stubEngineLoader();
      const renderer = engine.createTerminal({});
      const write = vi.spyOn(renderer, "write");
      const reset = vi.spyOn(renderer, "reset");
      engine.createTerminal = () => renderer;
      const socket = recordingSocketFactory();
      const read = vi.spyOn(terminalAPI, "readTerminal");
      if (retained) {
        read.mockResolvedValue({
          content: "last\n",
          seq: 6n,
          busy: false,
          truncated: false,
          untrusted: true,
        });
      } else {
        read.mockRejectedValue(new Error("Retained tail unavailable"));
      }
      const props: TerminalWindowAppProps = {
        actions: stubWindowActions({ visible: false }),
        engineLoader: async () => engine,
        inputRequests: [],
        journal: null,
        profile: TERMINAL_FIXTURE_PROFILE,
        socketFactory: socket.factory,
        terminals: [DEV_SERVER_TERMINAL],
        viewerId: TERMINAL_FIXTURE_VIEWER,
        workspaceId: "ws-atlas",
      };
      const view = renderWindow(props);
      await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
      await socket.ready();
      await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());
      await socket.deliverOutput(1n, "last\n");
      await socket.deliver(TERMINAL_SERVER_OP.exit, {
        cause: "exited",
        exit_code: 0,
        signal: null,
        seq: "6",
      });
      await socket.drop();
      const terminals = [
        { ...DEV_SERVER_TERMINAL, state: "exited" as const, exit: SSH_STAGING_TERMINAL.exit },
      ];
      view.rerender(<TerminalWindowApp {...props} terminals={terminals} />);
      await waitFor(() => expect(read).toHaveBeenCalledOnce());
      if (retained) {
        await waitFor(() => expect(write).toHaveBeenCalledTimes(1));
        expect(write.mock.calls[0]?.[0]).toBe("last\r\n");
      } else {
        expect(write).not.toHaveBeenCalled();
      }
      const resets = reset.mock.calls.length;
      await act(async () => {
        view.rerender(
          <TerminalWindowApp
            {...props}
            actions={{ ...props.actions, visible: true }}
            terminals={terminals}
          />
        );
      });
      await waitFor(() => expect(write).toHaveBeenCalledTimes(1));
      if (retained) expect(reset).toHaveBeenCalledTimes(resets);
      else {
        const painted = write.mock.calls[0]?.[0];
        expect(typeof painted).not.toBe("string");
        expect(new TextDecoder().decode(typeof painted === "string" ? undefined : painted)).toBe(
          "last\n"
        );
      }
      expect(socket.connectionCount()).toBe(1);
    }
  );

  it.each([false, true])(
    "Should drain final output after catalog exit with earlier output=%s",
    async earlierOutput => {
      const read = vi.spyOn(terminalAPI, "readTerminal");
      const socket = recordingSocketFactory();
      const write = vi.fn();
      const reset = vi.fn();
      const engine = await stubEngineLoader();
      const createTerminal = engine.createTerminal;
      engine.createTerminal = options => {
        const renderer = createTerminal(options);
        const originalWrite = renderer.write.bind(renderer);
        renderer.write = (...args) => {
          write(args[0]);
          return originalWrite(...args);
        };
        renderer.reset = reset;
        return renderer;
      };
      const engineLoader = async () => engine;
      const view = renderWindow({
        terminals: [DEV_SERVER_TERMINAL],
        socketFactory: socket.factory,
        engineLoader,
      });
      await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
      await socket.ready();
      await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());
      if (earlierOutput) {
        await socket.deliverOutput(1n, "live output");
        await waitFor(() => expect(write).toHaveBeenCalled());
      }
      const resets = reset.mock.calls.length;
      view.rerender(
        <TerminalWindowApp
          actions={view.actions}
          engineLoader={engineLoader}
          inputRequests={[]}
          journal={<div />}
          limit={TERMINAL_LIMIT}
          profile={TERMINAL_FIXTURE_PROFILE}
          socketFactory={socket.factory}
          viewerId={TERMINAL_FIXTURE_VIEWER}
          workspaceId="ws-atlas"
          terminals={[{ ...DEV_SERVER_TERMINAL, state: "exited", exit: SSH_STAGING_TERMINAL.exit }]}
        />
      );
      await screen.findByTestId("terminal-exit-bar");
      expect(read).not.toHaveBeenCalled();
      await socket.deliverOutput(earlierOutput ? 12n : 1n, "final output");
      await waitFor(() =>
        expect(
          write.mock.calls
            .map(([data]) => (typeof data === "string" ? data : new TextDecoder().decode(data)))
            .join("")
        ).toBe(`${earlierOutput ? "live output" : ""}final output`)
      );
      await socket.deliver(TERMINAL_SERVER_OP.error, {
        error: { code: "slow_consumer", message: "viewer was slow" },
      });
      await userEvent.setup().click(screen.getByRole("button", { name: "Reconnect" }));
      expect(read).not.toHaveBeenCalled();
      await socket.deliver(TERMINAL_SERVER_OP.exit, {
        cause: "exited",
        exit_code: 0,
        signal: null,
        seq: earlierOutput ? "24" : "13",
      });
      expect(read).not.toHaveBeenCalled();
      expect(reset).toHaveBeenCalledTimes(resets);
      expect(socket.connectionCount()).toBe(1);
    }
  );

  it("Should pause commands while the journal cannot record, without stopping output", async () => {
    const socket = recordingSocketFactory();
    renderWindow({ socketFactory: socket.factory, terminals: [DEV_SERVER_TERMINAL] });
    await screen.findByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`);

    await socket.deliver(TERMINAL_SERVER_OP.error, {
      error: { code: "journal_unavailable", message: "journal_unavailable" },
    });

    const notice = await screen.findByTestId("terminal-notice-journal_unavailable");
    expect(notice).toHaveTextContent("New commands are paused.");
    // Watching continues: the grid is still mounted behind the stream warning.
    expect(screen.getByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`)).toBeInTheDocument();
  });

  it("Should let any destination-profile viewer answer directly", async () => {
    const request = { ...PASSWORD_REQUEST, requested_at: new Date().toISOString() };
    renderWindow({ inputRequests: [request], terminals: [PSQL_TERMINAL] });

    await waitFor(() =>
      expect(screen.getByTestId(`terminal-input-request-${request.id}`)).toBeInTheDocument()
    );
    expect(screen.getByText(request.reason)).toBeInTheDocument();
    expect(screen.getByTestId(`terminal-input-request-field-${request.id}`)).toBeInTheDocument();
    expect(screen.getByTestId(`terminal-input-request-send-${request.id}`)).toHaveTextContent(
      "Send"
    );
  });

  it("Should keep the question on an aggregate read without offering a write row", async () => {
    const request = { ...PASSWORD_REQUEST, terminal_id: DEV_SERVER_TERMINAL.id };
    renderWindow({
      inputRequests: [request],
      readOnly: true,
      terminals: [DEV_SERVER_TERMINAL],
    });

    await waitFor(() =>
      expect(screen.getByTestId(`terminal-input-request-${request.id}`)).toBeInTheDocument()
    );
    expect(screen.getByText(request.reason)).toBeInTheDocument();
    expect(
      screen.queryByTestId(`terminal-input-request-field-${request.id}`)
    ).not.toBeInTheDocument();
    expect(
      screen.queryByTestId(`terminal-input-request-send-${request.id}`)
    ).not.toBeInTheDocument();
  });

  it("Should send directly from an interactive destination profile", async () => {
    const request = {
      ...PASSWORD_REQUEST,
      requested_at: new Date().toISOString(),
      terminal_id: DEV_SERVER_TERMINAL.id,
    };
    renderWindow({
      inputRequestTitles: new Map([[DEV_SERVER_TERMINAL.id, DEV_SERVER_TERMINAL.title]]),
      inputRequests: [request],
      terminals: [DEV_SERVER_TERMINAL],
    });

    await waitFor(() =>
      expect(screen.getByTestId(`terminal-input-request-send-${request.id}`)).toHaveTextContent(
        "Send"
      )
    );
    expect(screen.getByTestId("terminal-input-request-stack")).toBeInTheDocument();
  });

  it("Should show a resolved answer as by you when the host passes the projection", async () => {
    renderWindow({
      resolvedInputRequests: [ANSWERED_PASSWORD_REQUEST],
      terminals: [PSQL_TERMINAL],
    });

    await waitFor(() =>
      expect(screen.getByTestId("terminal-input-resolved-answered")).toBeInTheDocument()
    );
    expect(screen.getByText("Answered by you")).toBeInTheDocument();
    expect(screen.getByTestId("terminal-input-request-stack")).toBeInTheDocument();
  });

  it("Should show a recording as running, with the way to stop it", async () => {
    const view = renderWindow({
      actions: stubWindowActions({ onStartRecording: vi.fn() }),
      recordings: { [DEV_SERVER_TERMINAL.id]: { elapsed: "02:14" } },
    });

    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);

    expect(screen.getByTestId("terminal-recording-chip")).toHaveTextContent("Recording 02:14");
    expect(screen.getByRole("button", { name: "Stop recording" })).toBeEnabled();
    await userEvent.click(screen.getByRole("button", { name: "Stop recording" }));
    expect(view.actions.onStopRecording).toHaveBeenCalledExactlyOnceWith(DEV_SERVER_TERMINAL.id);

    view.rerender(
      <TerminalWindowApp
        actions={view.actions}
        engineLoader={stubEngineLoader}
        inputRequests={[]}
        journal={<div data-testid="journal-slot">journal</div>}
        limit={TERMINAL_LIMIT}
        profile={TERMINAL_FIXTURE_PROFILE}
        recordings={{}}
        socketFactory={silentSocketFactory}
        terminals={TERMINAL_FIXTURES}
        viewerId={TERMINAL_FIXTURE_VIEWER}
        workspaceId="ws-atlas"
      />
    );
    expect(screen.queryByTestId("terminal-recording-chip")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Stop recording" })).not.toBeInTheDocument();
    await userEvent.click(screen.getByTestId("terminal-more"));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Start recording" }));
    expect(view.actions.onStartRecording).toHaveBeenCalledExactlyOnceWith(DEV_SERVER_TERMINAL.id);

    view.rerender(
      <TerminalWindowApp
        actions={view.actions}
        engineLoader={stubEngineLoader}
        inputRequests={[]}
        journal={<div data-testid="journal-slot">journal</div>}
        limit={TERMINAL_LIMIT}
        profile={TERMINAL_FIXTURE_PROFILE}
        recordings={{ [DEV_SERVER_TERMINAL.id]: { elapsed: "05:00" } }}
        socketFactory={silentSocketFactory}
        terminals={TERMINAL_FIXTURES}
        viewerId={TERMINAL_FIXTURE_VIEWER}
        workspaceId="ws-atlas"
      />
    );
    expect(screen.getByTestId("terminal-recording-chip")).toHaveTextContent("Recording 05:00");
    expect(screen.getByRole("button", { name: "Stop recording" })).toBeEnabled();
  });

  it("Should open the journal from the head and return from its back affordance", async () => {
    const onViewJournal = vi.fn();
    const onLeaveJournal = vi.fn();
    renderWindow({ onLeaveJournal, onViewJournal });

    await openJournal();

    expect(screen.getByTestId("journal-slot")).toBeVisible();
    expect(onViewJournal).toHaveBeenCalledOnce();

    await userEvent.click(screen.getByTestId("terminal-journal-back"));
    expect(screen.getByTestId("journal-slot")).not.toBeVisible();
    expect(onLeaveJournal).toHaveBeenCalledOnce();
  });
});

/**
 * Invariant: a person can type as soon as the window shows, and nothing typed reaches the shell
 * twice, out of order, or where a hidden answer is asked for.
 */
describe("TerminalWindowApp — keyboard", () => {
  const inputs = (socket: ReturnType<typeof recordingSocketFactory>) =>
    socket.sentWithOp(TERMINAL_CLIENT_OP.input).map(frame => frame.payload);

  async function connect(socket: ReturnType<typeof recordingSocketFactory>) {
    await socket.ready();
    await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());
    await waitFor(() => expect(screen.getByRole("log")).toHaveAttribute("data-readonly", "false"));
  }

  it("Should send the keys typed before the connection once and in order", async () => {
    const socket = recordingSocketFactory();
    const { engineLoader, type } = await typingEngine();
    renderWindow({ engineLoader, socketFactory: socket.factory, terminals: [DEV_SERVER_TERMINAL] });
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);

    type("l");
    // The emulator's own report is no key: the shell already had its answer.
    type("\u001b[?1;2c");
    type("s\r");
    expect(inputs(socket)).toEqual([]);
    await connect(socket);
    expect(inputs(socket)).toEqual(["ls\r"]);
    type("q");
    expect(inputs(socket)).toEqual(["ls\r", "q"]);
  });

  it("Should hold at most 4 KB and drop what comes after the limit", async () => {
    const socket = recordingSocketFactory();
    const { engineLoader, type } = await typingEngine();
    renderWindow({ engineLoader, socketFactory: socket.factory, terminals: [DEV_SERVER_TERMINAL] });
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);

    const line = "a".repeat(4095);
    type(line);
    type("bc");
    type("d");
    await connect(socket);
    expect(inputs(socket)).toEqual([line]);
  });

  it.each([
    {
      cause: "a hidden answer is asked for",
      interruption: {
        inputRequests: [{ ...PASSWORD_REQUEST, terminal_id: DEV_SERVER_TERMINAL.id }],
      },
    },
    {
      cause: "the terminal exits first",
      interruption: {
        terminals: [
          {
            ...DEV_SERVER_TERMINAL,
            state: "exited" as const,
            exit: SSH_STAGING_TERMINAL.exit,
          },
        ],
      },
    },
  ])("Should drop the held keys when $cause", async ({ interruption }) => {
    const socket = recordingSocketFactory();
    const { engineLoader, type } = await typingEngine();
    const props: TerminalWindowAppProps = {
      actions: stubWindowActions(),
      engineLoader,
      inputRequests: [],
      journal: null,
      profile: TERMINAL_FIXTURE_PROFILE,
      socketFactory: socket.factory,
      terminals: [DEV_SERVER_TERMINAL],
      viewerId: TERMINAL_FIXTURE_VIEWER,
      workspaceId: "ws-atlas",
    };
    const view = renderWindow(props);
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);

    type("before");
    view.rerender(<TerminalWindowApp {...props} {...interruption} />);
    type("during");
    view.rerender(<TerminalWindowApp {...props} />);
    await connect(socket);
    expect(inputs(socket)).toEqual([]);
  });

  it("Should give the keyboard to the grid of the focused window, but not take it from a field", async () => {
    const actions = stubWindowActions({ focused: true });
    const first = await typingEngine();
    const focus = vi.spyOn(first.renderer, "focus");
    const view = renderWindow({ actions, engineLoader: first.engineLoader });
    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
    await waitFor(() => expect(focus).toHaveBeenCalled());
    view.unmount();
    destroyTerminalInstances(() => true);
    restoreFetch?.();

    const second = await typingEngine();
    const stolen = vi.spyOn(second.renderer, "focus");
    const socket = recordingSocketFactory();
    const field = document.createElement("input");
    document.body.append(field);
    try {
      field.focus();
      renderWindow({
        actions,
        engineLoader: second.engineLoader,
        socketFactory: socket.factory,
        terminals: [DEV_SERVER_TERMINAL],
      });
      await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
      await connect(socket);
      expect(stolen).not.toHaveBeenCalled();
      expect(field).toHaveFocus();
    } finally {
      field.remove();
    }
  });

  it("Should restart an ended shell on a plain Enter in its grid, and close from the bar", async () => {
    const { engineLoader, renderer } = await typingEngine();
    const selection = vi.spyOn(renderer, "getSelection").mockReturnValue("logout");
    const actions = stubWindowActions({ onCloseWindow: vi.fn(), onRestartTerminal: vi.fn() });
    renderWindow({ actions, engineLoader, terminals: [SSH_STAGING_TERMINAL] });
    await waitForTerminalRenderer(SSH_STAGING_TERMINAL.id);
    const grid = screen.getByRole("log");

    // Enter belongs to the selection while there is one, and to the shortcut with a modifier.
    fireEvent.keyDown(grid, { key: "Enter" });
    selection.mockReturnValue("");
    fireEvent.keyDown(grid, { key: "Enter", shiftKey: true });
    fireEvent.keyDown(screen.getByTestId("terminal-exit-bar"), { key: "Enter" });
    expect(actions.onRestartTerminal).not.toHaveBeenCalled();
    fireEvent.keyDown(grid, { key: "Enter" });
    expect(actions.onRestartTerminal).toHaveBeenCalledOnce();

    await userEvent.click(screen.getByTestId("terminal-exit-close"));
    expect(actions.onCloseWindow).toHaveBeenCalledOnce();
  });
});

describe("TerminalWindowApp — owner", () => {
  it("Should lead back to the session that opened the terminal and yield the folder first", async () => {
    const onOpen = vi.fn();
    const head = {
      directory: { cwd: "/work/atlas/src", label: "src", onCopy: vi.fn() },
      owner: { title: "Check the journal migration", mark: null, onOpen },
      terminal: DEV_SERVER_TERMINAL,
    };
    const view = renderTerminalWindow(<TerminalHeader {...head} />);
    await userEvent.click(
      screen.getByRole("button", { name: "Open session Check the journal migration" })
    );
    expect(onOpen).toHaveBeenCalledOnce();
    expect(screen.getByTestId("terminal-directory")).toBeInTheDocument();

    view.rerender(<TerminalHeader {...head} narrow />);
    expect(screen.getByTestId("terminal-owner")).toBeInTheDocument();
    expect(screen.queryByTestId("terminal-directory")).toBeNull();
    // Without an owner the folder has the room.
    view.rerender(<TerminalHeader {...head} narrow owner={undefined} />);
    expect(screen.getByTestId("terminal-directory")).toBeInTheDocument();
  });

  it("Should name the agent and computer that opened the terminal, with a link only when it opens", async () => {
    const onOpen = vi.fn();
    const owner = {
      title: "Cut the release",
      openedBy: terminalOpenedByLabel(terminalRemoteOwner(REMOTE_AGENT_TERMINAL)!, "en"),
    };
    const view = renderTerminalWindow(
      <TerminalHeader owner={{ ...owner, onOpen }} terminal={REMOTE_AGENT_TERMINAL} />
    );
    const name = "Opened by release-lead on Mac Studio";
    await userEvent.click(screen.getByRole("button", { name }));
    expect(onOpen).toHaveBeenCalledOnce();

    view.rerender(<TerminalHeader owner={owner} terminal={REMOTE_AGENT_TERMINAL} />);
    expect(screen.getByTestId("terminal-owner")).toHaveTextContent(name);
    expect(screen.queryByRole("button", { name })).toBeNull();
  });

  it("Should keep a recording in a narrow head before the folder and the session title", () => {
    const head = {
      directory: { cwd: "/work/atlas/src", label: "src", onCopy: vi.fn() },
      narrow: true,
      recording: { elapsed: "02:14" },
      terminal: DEV_SERVER_TERMINAL,
    };
    const title = "Check the journal migration";
    const view = renderTerminalWindow(<TerminalHeader {...head} />);
    expect(screen.getByTestId("terminal-recording-chip")).toHaveTextContent("Recording 02:14");
    expect(screen.queryByTestId("terminal-directory")).toBeNull();

    view.rerender(
      <TerminalHeader
        {...head}
        owner={{ title, mark: <i data-testid="face" />, onOpen: vi.fn() }}
      />
    );
    const owner = screen.getByRole("button", { name: `Open session ${title}` });
    expect(within(owner).getByTestId("face")).toBeInTheDocument();
    expect(owner).not.toHaveTextContent(title);

    // Without a face the title is the only sign of the session.
    view.rerender(<TerminalHeader {...head} owner={{ title, onOpen: vi.fn() }} />);
    expect(screen.getByTestId("terminal-owner")).toHaveTextContent(title);
  });
});

describe("TerminalWindowApp — stream states", () => {
  it("Should offer the journal, not a retry, once the terminal is gone", async () => {
    const socket = recordingSocketFactory();
    renderWindow({ socketFactory: socket.factory, terminals: [DEV_SERVER_TERMINAL] });
    await screen.findByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`);

    await socket.ready();
    await socket.deliver(TERMINAL_SERVER_OP.error, {
      error: { code: "terminal_not_found", message: "no terminal term-4f21c9a03b7e" },
    });

    const gone = await screen.findByTestId("terminal-not-found");
    expect(gone).toHaveTextContent("terminal_not_found");
    expect(gone).not.toHaveTextContent("Reconnect");
    expect(gone).not.toHaveTextContent("It may have been closed");
    expect(screen.queryByTestId("terminal-notice-terminal_not_found")).not.toBeInTheDocument();
    await userEvent.click(within(gone).getByRole("button", { name: "View journal" }));
    expect(screen.getByTestId("journal-slot")).toBeVisible();
  });

  it("Should not offer terminal creation from a read-only gone state", async () => {
    const actions = stubWindowActions();
    const socket = recordingSocketFactory();
    renderWindow({
      actions,
      readOnly: true,
      socketFactory: socket.factory,
      terminals: [DEV_SERVER_TERMINAL],
    });
    await screen.findByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`);

    await socket.ready();
    await socket.deliver(TERMINAL_SERVER_OP.error, {
      error: { code: "terminal_not_found", message: "terminal was removed" },
    });

    const gone = await screen.findByTestId("terminal-not-found");
    expect(
      within(gone).queryByRole("button", { name: "Open a new terminal" })
    ).not.toBeInTheDocument();
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
  });

  it("Should state a reclaimed terminal from the stream with its idle period", async () => {
    const socket = recordingSocketFactory();
    renderWindow({
      detachedTtl: "24h",
      socketFactory: socket.factory,
      terminals: [DEV_SERVER_TERMINAL],
    });
    await screen.findByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`);

    await socket.ready();
    await socket.deliver(TERMINAL_SERVER_OP.error, {
      error: { code: "terminal_expired", message: "terminal expired" },
    });

    const expired = await screen.findByTestId("terminal-expired");
    expect(expired).toHaveTextContent("reclaimed after 24h without viewers");
    expect(expired).not.toHaveTextContent("Nobody was watching");
    expect(within(expired).getByRole("button", { name: "View journal" })).toBeInTheDocument();
    expect(
      within(expired).getByRole("button", { name: "Open a new terminal" })
    ).toBeInTheDocument();
    expect(screen.getByTestId("terminal-new")).toBeInTheDocument();
  });

  it.each([
    { code: "terminal_expired", testId: "terminal-expired" },
    { code: "terminal_not_found", testId: "terminal-not-found" },
  ] as const)("Should gate the $code create CTA at the project cap", async ({ code, testId }) => {
    const actions = stubWindowActions();
    const socket = recordingSocketFactory();
    const current = TERMINAL_FIXTURES_AT_CAP[0];
    if (!current) throw new Error("cap fixture must include a current terminal");
    renderWindow({
      actions,
      requestedTerminalId: current.id,
      socketFactory: socket.factory,
      terminals: TERMINAL_FIXTURES_AT_CAP,
    });
    await screen.findByTestId(`terminal-pane-${current.id}`);

    await socket.ready();
    await socket.deliver(TERMINAL_SERVER_OP.error, {
      error: { code, message: code },
    });

    const state = await screen.findByTestId(testId);
    await userEvent.click(within(state).getByRole("button", { name: "Open a new terminal" }));

    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
    expect(await screen.findByTestId("terminal-limit-dialog")).toBeInTheDocument();
  });

  it("Should say the routed terminal is gone with its history still reachable", () => {
    renderWindow({
      requestedTerminalId: "term-missing",
      terminals: TERMINAL_FIXTURES,
    });

    const gone = screen.getByTestId("terminal-not-found");
    expect(gone).toHaveTextContent("terminal_not_found");
    expect(within(gone).getByRole("button", { name: "View journal" })).toBeInTheDocument();
    expect(within(gone).getByRole("button", { name: "Open a new terminal" })).toBeInTheDocument();
  });

  it("Should show the daemon's own words for a refusal it has no copy for", async () => {
    const socket = recordingSocketFactory();
    renderWindow({ socketFactory: socket.factory, terminals: [DEV_SERVER_TERMINAL] });
    await screen.findByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`);

    await socket.ready();
    await socket.deliver(TERMINAL_SERVER_OP.error, {
      error: {
        code: "some_future_refusal",
        message: "The daemon refused for a reason this client predates.",
      },
    });

    expect(await screen.findByTestId("terminal-notice-some_future_refusal")).toHaveTextContent(
      "The daemon refused for a reason this client predates."
    );
  });

  it("Should state the grid the daemon settled on", async () => {
    const socket = recordingSocketFactory();
    renderWindow({ socketFactory: socket.factory, terminals: [DEV_SERVER_TERMINAL] });

    await waitForTerminalRenderer(DEV_SERVER_TERMINAL.id);
    await socket.ready();
    await socket.deliver(
      TERMINAL_SERVER_OP.attached,
      attachedPayload({
        cols: 80,
        rows: 24,
      })
    );
    // The bar states the settled size whenever the daemon has said one; the
    // presence frame also keeps the viewers chip truthful in the same pass.
    await socket.deliver(TERMINAL_SERVER_OP.presence, { viewers: 2 });
    await waitFor(() =>
      expect(screen.getByTestId("terminal-size-vote")).toHaveTextContent("80×24")
    );
  });

  it("Should not claim a cap number until settings.max_per_workspace is known", async () => {
    const actions = stubWindowActions();
    renderWindow({
      actions,
      limit: undefined,
      terminals: TERMINAL_FIXTURES_AT_CAP,
    });

    expect(screen.queryByTestId("terminal-cap-count")).not.toBeInTheDocument();
    await userEvent.click(screen.getByTestId("terminal-new"));
    expect(actions.onOpenTerminal).toHaveBeenCalledOnce();
    expect(screen.queryByTestId("terminal-limit-dialog")).not.toBeInTheDocument();
  });

  it("Should count only the destination profile for the cap trail and the limit dialog", async () => {
    const actions = stubWindowActions();
    const personal = {
      ...DEV_SERVER_TERMINAL,
      id: "term-personal-other",
      profile_name: "personal",
      title: "personal notes",
    };
    renderWindow({
      actions,
      terminals: [...TERMINAL_FIXTURES_AT_CAP, personal],
    });

    expect(screen.getByTestId("terminal-cap-count")).toHaveTextContent(
      `${TERMINAL_FIXTURES_AT_CAP.length} of ${TERMINAL_LIMIT}`
    );

    await userEvent.click(screen.getByTestId("terminal-new"));
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
    const dialog = await screen.findByTestId("terminal-limit-dialog");
    expect(dialog).toHaveTextContent(
      `${TERMINAL_FIXTURES_AT_CAP.length} of ${TERMINAL_LIMIT} terminals are open`
    );
    expect(screen.queryByTestId(`terminal-limit-row-${personal.id}`)).not.toBeInTheDocument();
    for (const terminal of TERMINAL_FIXTURES_AT_CAP) {
      expect(screen.getByTestId(`terminal-limit-row-${terminal.id}`)).toBeInTheDocument();
    }
  });

  it("Should keep the journal mounted while the terminal is the surface again", async () => {
    renderWindow();

    await openJournal();
    expect(screen.getByTestId("journal-slot")).toBeVisible();

    await userEvent.click(screen.getByTestId("terminal-journal-back"));
    expect(screen.getByTestId("journal-slot")).toBeInTheDocument();
    expect(screen.getByTestId("journal-slot")).not.toBeVisible();
  });
});

describe("TerminalWindowApp — id-less route resolver and close", () => {
  /** An id-less window whose every running terminal already has a window: nothing to adopt. */
  function waitingAtCapProps(
    actions: TerminalWindowAppProps["actions"],
    terminals: readonly TerminalInfo[]
  ): TerminalWindowAppProps {
    return {
      actions,
      engineLoader: stubEngineLoader,
      inputRequests: [],
      journal: <div data-testid="journal-slot">journal</div>,
      limit: TERMINAL_LIMIT,
      profile: TERMINAL_FIXTURE_PROFILE,
      requestedTerminalId: null,
      socketFactory: silentSocketFactory,
      terminals,
      viewerId: TERMINAL_FIXTURE_VIEWER,
      windowedTerminalIds: new Set(TERMINAL_FIXTURES_AT_CAP.map(terminal => terminal.id)),
      workspaceId: "ws-atlas",
    };
  }

  it("Should adopt the newest running terminal no other window shows", async () => {
    const retargetTerminal = vi.fn();
    const actions = stubWindowActions({ retargetTerminal });
    renderWindow({
      actions,
      requestedTerminalId: null,
      terminals: TERMINAL_FIXTURES,
      windowedTerminalIds: new Set([DEV_SERVER_TERMINAL.id]),
    });

    // PSQL is the latest running fixture without a window; SSH has exited.
    await waitFor(() => expect(retargetTerminal).toHaveBeenCalledExactlyOnceWith(PSQL_TERMINAL.id));
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
  });

  it("Should open a fresh terminal when every running one already has a window", async () => {
    const retargetTerminal = vi.fn();
    const actions = stubWindowActions({ retargetTerminal });
    const { rerender, actions: renderedActions } = renderWindow({
      actions,
      requestedTerminalId: null,
      terminals: [DEV_SERVER_TERMINAL, SSH_STAGING_TERMINAL],
      windowedTerminalIds: new Set([DEV_SERVER_TERMINAL.id]),
    });

    await waitFor(() => expect(actions.onOpenTerminal).toHaveBeenCalledOnce());
    expect(retargetTerminal).not.toHaveBeenCalled();

    // A re-render on the same arrival must not open a second terminal.
    rerender(
      <TerminalWindowApp
        actions={renderedActions}
        engineLoader={stubEngineLoader}
        inputRequests={[]}
        journal={<div data-testid="journal-slot">journal</div>}
        limit={TERMINAL_LIMIT}
        profile={TERMINAL_FIXTURE_PROFILE}
        requestedTerminalId={null}
        socketFactory={silentSocketFactory}
        terminals={[DEV_SERVER_TERMINAL, SSH_STAGING_TERMINAL]}
        viewerId={TERMINAL_FIXTURE_VIEWER}
        windowedTerminalIds={new Set([DEV_SERVER_TERMINAL.id])}
        workspaceId="ws-atlas"
      />
    );
    expect(actions.onOpenTerminal).toHaveBeenCalledOnce();
  });

  it("Should wait for a fresh catalog before resolving the id-less route", async () => {
    const retargetTerminal = vi.fn();
    const actions = stubWindowActions({ retargetTerminal });
    const { rerender, actions: renderedActions } = renderWindow({
      actions,
      requestedTerminalId: null,
      resolveReady: false,
      terminals: [],
    });

    // A cached, pre-mount catalog must not trigger a duplicate create.
    await act(async () => {});
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
    // While it waits the window says so in one busy region, never "No terminals yet".
    expect(screen.getByRole("status")).toHaveTextContent("Opening a terminal");
    expect(screen.queryByTestId("terminal-empty")).not.toBeInTheDocument();

    rerender(
      <TerminalWindowApp
        actions={renderedActions}
        engineLoader={stubEngineLoader}
        inputRequests={[]}
        journal={<div data-testid="journal-slot">journal</div>}
        limit={TERMINAL_LIMIT}
        profile={TERMINAL_FIXTURE_PROFILE}
        requestedTerminalId={null}
        resolveReady
        socketFactory={silentSocketFactory}
        terminals={[PSQL_TERMINAL]}
        viewerId={TERMINAL_FIXTURE_VIEWER}
        workspaceId="ws-atlas"
      />
    );
    // Once the catalog is fresh, the running terminal is adopted, not duplicated.
    await waitFor(() => expect(retargetTerminal).toHaveBeenCalledExactlyOnceWith(PSQL_TERMINAL.id));
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
  });

  it("Should create instead of adopting when the arrival asked for a fresh terminal", async () => {
    const retargetTerminal = vi.fn();
    const actions = stubWindowActions({ retargetTerminal });
    renderWindow({
      actions,
      createIntent: true,
      requestedTerminalId: null,
      terminals: TERMINAL_FIXTURES,
      windowedTerminalIds: new Set<string>(),
    });

    await waitFor(() => expect(actions.onOpenTerminal).toHaveBeenCalledOnce());
    expect(retargetTerminal).not.toHaveBeenCalled();
  });

  it("Should surface the cap instead of creating when the id-less route lands full", async () => {
    const actions = stubWindowActions();
    renderWindow({
      actions,
      requestedTerminalId: null,
      terminals: TERMINAL_FIXTURES_AT_CAP,
      windowedTerminalIds: new Set(TERMINAL_FIXTURES_AT_CAP.map(terminal => terminal.id)),
    });

    expect(await screen.findByTestId("terminal-limit-dialog")).toBeInTheDocument();
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
  });

  it("Should open the waiting terminal once the dialog's Close frees a slot", async () => {
    const actions = stubWindowActions();
    const { rerender } = renderWindow(waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP));

    await screen.findByTestId("terminal-limit-dialog");
    await userEvent.click(screen.getByTestId("terminal-limit-close"));
    expect(actions.onCloseTerminal).toHaveBeenCalledWith(TERMINAL_FIXTURES_AT_CAP[0].id);
    // The daemon accepted the Close; its answer settles without bringing the dialog back.
    await act(async () => {});
    expect(screen.queryByTestId("terminal-limit-dialog")).not.toBeInTheDocument();
    // Still waiting for the catalog to show the slot free — no create refused at the cap.
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent("Opening a terminal");

    const freed = TERMINAL_FIXTURES_AT_CAP.slice(1);
    rerender(<TerminalWindowApp {...waitingAtCapProps(actions, freed)} />);
    await waitFor(() => expect(actions.onOpenTerminal).toHaveBeenCalledOnce());

    // The next catalog push on the same arrival must not open a second one.
    rerender(<TerminalWindowApp {...waitingAtCapProps(actions, freed.slice(1))} />);
    expect(actions.onOpenTerminal).toHaveBeenCalledOnce();
  });

  // Invariant: a limit-dialog Close the daemon refuses frees no slot, so the waiting
  // window returns to the dialog instead of staying on "Opening a terminal".
  it("Should return to the cap dialog when the daemon refuses the dialog's Close", async () => {
    const actions = stubWindowActions({ onCloseTerminal: vi.fn(async () => false) });
    const { rerender } = renderWindow(waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP));

    await screen.findByTestId("terminal-limit-dialog");
    await userEvent.click(screen.getByTestId("terminal-limit-close"));
    expect(actions.onCloseTerminal).toHaveBeenCalledWith(TERMINAL_FIXTURES_AT_CAP[0].id);

    // Back to the waiting state it started in: the dialog over the pending window.
    expect(await screen.findByTestId("terminal-limit-dialog")).toBeInTheDocument();
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();

    // The reopened dialog is the same wait: a slot freed now still opens the terminal.
    rerender(
      <TerminalWindowApp {...waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP.slice(1))} />
    );
    await waitFor(() => expect(actions.onOpenTerminal).toHaveBeenCalledOnce());
  });

  it("Should end the wait on the empty state when the reopened cap dialog is dismissed", async () => {
    const actions = stubWindowActions({ onCloseTerminal: vi.fn(async () => false) });
    renderWindow(waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP));

    await screen.findByTestId("terminal-limit-dialog");
    await userEvent.click(screen.getByTestId("terminal-limit-close"));
    await screen.findByTestId("terminal-limit-dialog");
    await userEvent.keyboard("{Escape}");

    await waitFor(() =>
      expect(screen.queryByTestId("terminal-limit-dialog")).not.toBeInTheDocument()
    );
    expect(screen.getByTestId("terminal-empty-open")).toBeInTheDocument();
    expect(screen.queryByText(/Opening a terminal/)).not.toBeInTheDocument();
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
  });

  it("Should open the waiting terminal when another window or the CLI frees a slot", async () => {
    const actions = stubWindowActions();
    const { rerender } = renderWindow(waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP));

    await screen.findByTestId("terminal-limit-dialog");
    rerender(
      <TerminalWindowApp {...waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP.slice(1))} />
    );

    await waitFor(() => expect(actions.onOpenTerminal).toHaveBeenCalledOnce());
    await waitFor(() =>
      expect(screen.queryByTestId("terminal-limit-dialog")).not.toBeInTheDocument()
    );
    expect(actions.onCloseTerminal).not.toHaveBeenCalled();
  });

  it("Should fall back to the empty state when the claimed create is refused", async () => {
    // An earlier create of this window was refused; that stale answer must not end the next claim.
    const actions = stubWindowActions({ openTerminalRefusal: 1 });
    const { rerender } = renderWindow(waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP));

    await screen.findByTestId("terminal-limit-dialog");
    rerender(
      <TerminalWindowApp {...waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP.slice(1))} />
    );
    await waitFor(() => expect(actions.onOpenTerminal).toHaveBeenCalledOnce());
    expect(screen.queryByTestId("terminal-empty-open")).not.toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent("Opening a terminal");

    // Another waiting window took the freed slot first: the daemon refuses this claim's create.
    const refused = { ...actions, openTerminalRefusal: 2 };
    rerender(<TerminalWindowApp {...waitingAtCapProps(refused, TERMINAL_FIXTURES_AT_CAP)} />);

    expect(await screen.findByTestId("terminal-empty-open")).toBeInTheDocument();
    expect(screen.queryByText(/Opening a terminal/)).not.toBeInTheDocument();
  });

  it("Should fall back to the empty state when the cap dialog is dismissed", async () => {
    const actions = stubWindowActions();
    const { rerender } = renderWindow(waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP));

    await screen.findByTestId("terminal-limit-dialog");
    await userEvent.keyboard("{Escape}");

    await waitFor(() =>
      expect(screen.queryByTestId("terminal-limit-dialog")).not.toBeInTheDocument()
    );
    expect(screen.getByTestId("terminal-empty-open")).toBeInTheDocument();
    expect(screen.queryByText(/Opening a terminal/)).not.toBeInTheDocument();

    // Dismissing ended the wait: a slot freed later does not open one unasked.
    rerender(
      <TerminalWindowApp {...waitingAtCapProps(actions, TERMINAL_FIXTURES_AT_CAP.slice(1))} />
    );
    await act(async () => {});
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
    expect(actions.onCloseTerminal).not.toHaveBeenCalled();
  });

  it("Should neither adopt nor create on an aggregate profile read", async () => {
    const retargetTerminal = vi.fn();
    const actions = stubWindowActions({ retargetTerminal });
    renderWindow({
      actions,
      readOnly: true,
      requestedTerminalId: null,
      terminals: [],
    });

    expect(screen.getByTestId("terminal-empty")).toBeInTheDocument();
    expect(retargetTerminal).not.toHaveBeenCalled();
    expect(actions.onOpenTerminal).not.toHaveBeenCalled();
  });

  it("Should keep Stop available without a redundant terminal close action", async () => {
    const actions = stubWindowActions();
    renderWindow({ actions, terminals: [DEV_SERVER_TERMINAL] });

    expect(screen.queryByTestId("terminal-overflow")).not.toBeInTheDocument();
    expect(screen.queryByTestId("terminal-close")).not.toBeInTheDocument();
    await userEvent.click(screen.getByTestId("terminal-stop"));
    expect(actions.onStop).toHaveBeenCalledExactlyOnceWith(DEV_SERVER_TERMINAL.id);
    expect(actions.onCloseTerminal).not.toHaveBeenCalled();
    expect(screen.getByTestId(`terminal-pane-${DEV_SERVER_TERMINAL.id}`)).toBeInTheDocument();
  });
});

describe("terminal catalog pane lifetime", () => {
  it("Should release removed pane state while preserving a live connection in the same scope", () => {
    const store = terminalStoreLogic.createStore();
    const scopeKey = terminalScopeKey("ws-atlas", TERMINAL_FIXTURE_PROFILE);
    store.trigger.scopeBound({ scopeKey });
    store.trigger.paneOpened({ terminalId: DEV_SERVER_TERMINAL.id });
    store.trigger.attached({ terminalId: DEV_SERVER_TERMINAL.id, mode: "pty", cols: 96, rows: 28 });
    store.trigger.paneOpened({ terminalId: PSQL_TERMINAL.id });
    const live = store.getSnapshot().context.panes[DEV_SERVER_TERMINAL.id];
    const { rerender } = renderHook(
      ({ terminals }: { terminals: TerminalInfo[] }) =>
        useTerminalScopeCleanup({
          workspaceId: "ws-atlas",
          profile: TERMINAL_FIXTURE_PROFILE,
          terminals,
          store,
        }),
      { initialProps: { terminals: [DEV_SERVER_TERMINAL, PSQL_TERMINAL] } }
    );

    rerender({ terminals: [DEV_SERVER_TERMINAL] });

    expect(Object.keys(store.getSnapshot().context.panes)).toEqual([DEV_SERVER_TERMINAL.id]);
    expect(store.getSnapshot().context.panes[DEV_SERVER_TERMINAL.id]).toBe(live);
    act(() => store.trigger.presenceObserved({ terminalId: PSQL_TERMINAL.id, viewers: 5 }));
    expect(Object.keys(store.getSnapshot().context.panes)).toEqual([DEV_SERVER_TERMINAL.id]);
  });
});

describe("TerminalWindowApp — ended by a restart", () => {
  const ended = endedByRestart();
  const savedOutput = (content: string) => ({
    content,
    seq: 64n,
    truncated: false,
    busy: false,
    untrusted: true,
    ended: true,
    run: 1,
  });

  it("Should show the saved output as text, say what happened, and attach nothing", async () => {
    const socket = recordingSocketFactory();
    const read = vi
      .spyOn(terminalAPI, "readTerminal")
      .mockResolvedValue(savedOutput("FAIL storefront/internal/shipping"));
    const { actions } = renderWindow({
      actions: stubWindowActions({ onCloseWindow: vi.fn() }),
      socketFactory: socket.factory,
      terminals: [ended],
      requestedTerminalId: ended.id,
    });

    const output = await screen.findByRole("log", { name: ended.title });
    await waitFor(() => expect(output).toHaveTextContent("FAIL storefront/internal/shipping"));
    expect(output).toHaveTextContent("~/dev/storefront $ go test ./...");
    expect(read.mock.calls[0]?.[2]).toMatchObject({ view: "tail" });
    expect(read.mock.calls[0]?.[2]).not.toHaveProperty("run");
    const bar = screen.getByTestId("terminal-ended-bar");
    expect(bar).toHaveTextContent("Ended by a restart");
    expect(bar).toHaveTextContent("No exit code");
    expect(socket.connectionCount()).toBe(0);

    await userEvent.click(within(bar).getByRole("button", { name: "Close" }));
    expect(actions.onCloseWindow).toHaveBeenCalledOnce();
  });

  it("Should show the clipped output of run 1 after three failed starts", async () => {
    const terminal = endedByRestart({ reason: "did_not_start", clipped: true }, { run: 4 });
    const read = vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue({
      ...savedOutput("last line of run 1"),
      truncated: true,
    });
    renderWindow({ terminals: [terminal], requestedTerminalId: terminal.id });
    const output = await screen.findByRole("log", { name: terminal.title });
    await waitFor(() => expect(output).toHaveTextContent("last line of run 1"));
    expect(read.mock.calls[0]?.[2]).not.toHaveProperty("run");
    expect(output).toHaveTextContent("Only the end was kept.");
    expect(screen.getByRole("button", { name: /Run again/ })).toBeEnabled();
  });

  it.each([
    [
      "clipped",
      { clipped: true },
      "The start of this output is gone. Only the end was kept.",
      "Run again",
    ],
    [
      "not saved after a crash",
      { reason: "daemon_crashed", output: "not_saved" },
      "CompozyOS stopped unexpectedly, before it could keep the screen.",
      "Run again",
    ],
    ["off", { output: "off" }, "You turned off saving terminal output.", "Run again"],
    ["of a shell", { command: "" }, "Ended by a restart", "New shell here"],
    [
      "of a command with a secret",
      { can_run_again: false, not_runnable_reason: "secret" },
      "It can't run again because the command had a secret in it.",
      null,
    ],
    [
      "with a reason of a later daemon",
      { reason: "later", can_run_again: false, not_runnable_reason: "later" },
      "It can't run again.",
      null,
    ],
  ])("Should explain output %s", async (_case, facts, text, action) => {
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("ok"));
    const terminal = endedByRestart(facts);
    renderWindow({ terminals: [terminal], requestedTerminalId: terminal.id });
    const pane = await screen.findByTestId(`terminal-ended-${terminal.id}`);
    await waitFor(() => expect(pane).toHaveTextContent(text));
    const again = within(pane).queryByRole("button", { name: /Run again|New shell here/ });
    if (action) expect(again).toHaveAccessibleName(new RegExp(action));
    else expect(again).toBeNull();
  });

  it.each([
    ["this click starts it", null],
    [
      "another client started it first",
      new terminalAPI.TerminalApiError("changed", 409, "terminal_run_changed"),
    ],
  ])("Should run again in the same window when %s", async (_case, refused) => {
    const next = startedAgain(ended);
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("output of the first run"));
    const fetchTerminal = vi.spyOn(terminalAPI, "fetchTerminal").mockResolvedValue(next);
    const runAgain = vi.spyOn(terminalRunsAPI, "runTerminalAgain");
    if (refused) runAgain.mockRejectedValue(refused);
    else runAgain.mockResolvedValue(next);
    const socket = recordingSocketFactory();
    const props = { socketFactory: socket.factory, requestedTerminalId: ended.id };
    const { rerender, actions } = renderWindow({ ...props, terminals: [ended] });

    await userEvent.click(await screen.findByRole("button", { name: /Run again/ }));
    const bar = await screen.findByTestId("terminal-ended-bar");
    await waitFor(() => expect(bar).toHaveTextContent("Starting again…"));
    expect(runAgain).toHaveBeenCalledOnce();
    expect(runAgain.mock.calls[0]?.slice(1, 3)).toEqual([ended.id, 1]);
    expect(fetchTerminal).toHaveBeenCalledTimes(refused ? 1 : 0);
    expect(screen.queryByRole("button", { name: /Run again/ })).toBeNull();

    rerender(
      <TerminalWindowApp
        actions={actions}
        engineLoader={stubEngineLoader}
        inputRequests={[]}
        journal={<div data-testid="journal-slot">journal</div>}
        limit={TERMINAL_LIMIT}
        profile={TERMINAL_FIXTURE_PROFILE}
        terminals={[next]}
        viewerId={TERMINAL_FIXTURE_VIEWER}
        workspaceId="ws-atlas"
        {...props}
      />
    );
    await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());
    expect(screen.getByTestId(`terminal-pane-${ended.id}`)).toBeInTheDocument();
    const earlier = await screen.findByTestId("terminal-earlier-output");
    expect(earlier).toHaveTextContent("output of the first run");
    expect(earlier).toHaveTextContent("Started again");
    expect(screen.queryByTestId("terminal-ended-bar")).toBeNull();
  });

  it.each([
    [
      { reason: "port_in_use", port: 5173, process: "node" },
      ["Did not start again", "Port 5173 is in use by node."],
    ],
    [{ reason: "port_in_use", port: 5173 }, ["Did not start again", "Port 5173 is in use."]],
    [
      { reason: "previous_process_uncertain" },
      ["Did not start again", "The process from before the restart may still run."],
    ],
    [
      { reason: "approval_required" },
      ["Needs your approval", "The permissions of this session changed."],
    ],
    [
      { reason: "attempt_limit" },
      ["Did not start again", "Exit code 1", "CompozyOS tried 3 times."],
    ],
    [{ reason: "operator_stop" }, ["Ended by a restart"]],
    [{ reason: "a_reason_of_a_later_daemon" }, ["Did not start again"]],
  ])("Should say why a marked command did not come back: %o", async (relaunch, texts) => {
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("ok"));
    const server = serverDidNotStart(
      relaunch,
      {},
      { exit: { cause: "exited", code: 1, signal: null, at: "2026-08-25T13:02:11Z" } }
    );
    renderWindow({ terminals: [server], requestedTerminalId: server.id });
    const bar = await screen.findByTestId("terminal-ended-bar");
    for (const text of texts) expect(bar).toHaveTextContent(text);
    // A code that this client does not know stays out of the text.
    expect(bar).not.toHaveTextContent(relaunch.reason);
    expect(within(bar).getByRole("button", { name: /Run again/ })).toBeEnabled();
  });

  it("Should wait without an action while CompozyOS starts the command", async () => {
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("ok"));
    const server = serverDidNotStart(
      { state: "pending" },
      { reason: "did_not_start", can_run_again: false, not_runnable_reason: "relaunch_active" }
    );
    renderWindow({ terminals: [server], requestedTerminalId: server.id });
    const bar = await screen.findByTestId("terminal-ended-bar");
    expect(bar).toHaveTextContent("Starting again…");
    expect(bar).not.toHaveTextContent("It can't run again");
    expect(within(bar).queryByRole("button")).toBeNull();
  });

  it("Should keep Run again after a click that met an automatic start", async () => {
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("ok"));
    const server = serverDidNotStart({ reason: "crash_loop" });
    const fetchTerminal = vi
      .spyOn(terminalAPI, "fetchTerminal")
      .mockResolvedValue({ ...server, relaunch: { state: "pending" } });
    vi.spyOn(terminalRunsAPI, "runTerminalAgain").mockRejectedValue(
      new terminalAPI.TerminalApiError("starting", 409, "run_again_unavailable", {
        reason: "relaunch_active",
      })
    );
    renderWindow({ terminals: [server], requestedTerminalId: server.id });
    await userEvent.click(await screen.findByRole("button", { name: /Run again/ }));
    await waitFor(() => expect(fetchTerminal).toHaveBeenCalledOnce());
    const bar = await screen.findByTestId("terminal-ended-bar");
    await waitFor(() =>
      expect(within(bar).getByRole("button", { name: /Run again/ })).toBeEnabled()
    );
    expect(bar).not.toHaveTextContent("It can't run again");
  });

  it.each([
    [{ state: "ready", port: 5173 }, null],
    [{ state: "unconfirmed", port: 5173 }, "Port 5173 did not answer within 60 seconds."],
    [{ state: "unconfirmed" }, "The expected output did not appear within 60 seconds."],
  ])("Should show a command that came back over its earlier output: %o", async (relaunch, note) => {
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("VITE ready in 412 ms"));
    const socket = recordingSocketFactory();
    const server = markedServer({ run: 2, relaunch });
    renderWindow({
      terminals: [server],
      requestedTerminalId: server.id,
      socketFactory: socket.factory,
    });
    await socket.deliver(TERMINAL_SERVER_OP.attached, attachedPayload());
    const earlier = await screen.findByTestId("terminal-earlier-output");
    expect(earlier).toHaveTextContent("VITE ready in 412 ms");
    expect(earlier).toHaveTextContent("Started again after the restart");
    expect(screen.getByTestId("terminal-starts-again")).toHaveTextContent(
      "Starts again after a restart"
    );
    const bar = screen.queryByTestId("terminal-ended-bar");
    if (note === null) {
      expect(bar).toBeNull();
      return;
    }
    expect(bar).toHaveTextContent("Running, not confirmed ready");
    expect(bar).toHaveTextContent(note);
    // The process stays, so the bar has nothing to start and nothing to close.
    expect(within(bar!).queryByRole("button")).toBeNull();
  });

  // UT-018
  it("Should open the limit dialog when Run again finds the project at its limit", async () => {
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("ok"));
    vi.spyOn(terminalRunsAPI, "runTerminalAgain").mockRejectedValue(
      new terminalAPI.TerminalApiError("limit", 409, "terminal_limit_reached", {
        current: TERMINAL_LIMIT,
        max: TERMINAL_LIMIT,
      })
    );
    renderWindow({
      terminals: [...TERMINAL_FIXTURES_AT_CAP, ended],
      requestedTerminalId: ended.id,
    });
    await userEvent.click(await screen.findByRole("button", { name: /Run again/ }));
    const dialog = await screen.findByTestId("terminal-limit-dialog");
    expect(dialog).toHaveTextContent("This project is at its terminal limit");
    // The ended terminal holds no place, so closing it would free none.
    expect(screen.queryByTestId(`terminal-limit-row-${ended.id}`)).toBeNull();
    await userEvent.click(within(dialog).getByRole("button", { name: "Cancel" }));
    expect(await screen.findByRole("button", { name: /Run again/ })).toBeEnabled();
  });

  it.each([
    [
      "the folder is gone",
      new terminalAPI.TerminalApiError("invalid", 400, "invalid_cwd"),
      "It can't run again because its folder is gone.",
      false,
    ],
    [
      "the process from before may still run",
      new terminalAPI.TerminalApiError("uncertain", 409, "run_again_unavailable", {
        reason: "previous_process_uncertain",
      }),
      "The process from before the restart may still run. End it first.",
      true,
    ],
    [
      "the policy refuses the command",
      new terminalAPI.TerminalApiError("rejected", 403, "approval_rejected"),
      "The current permissions do not allow this command.",
      true,
    ],
  ])("Should say that %s, and offer another try only when it can help", async (...variant) => {
    const [, error, text, canRetry] = variant;
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("ok"));
    vi.spyOn(terminalRunsAPI, "runTerminalAgain").mockRejectedValue(error);
    renderWindow({ terminals: [ended], requestedTerminalId: ended.id });
    await userEvent.click(await screen.findByRole("button", { name: /Run again/ }));
    const bar = await screen.findByTestId("terminal-ended-bar");
    await waitFor(() => expect(bar).toHaveTextContent(text));
    expect(within(bar).queryAllByRole("button", { name: /Run again/ })).toHaveLength(
      canRetry ? 1 : 0
    );
  });

  it("Should ask for the approval that a policy change needs, and take the next click as it", async () => {
    vi.spyOn(terminalAPI, "readTerminal").mockResolvedValue(savedOutput("ok"));
    const runAgain = vi
      .spyOn(terminalRunsAPI, "runTerminalAgain")
      .mockRejectedValueOnce(new terminalAPI.TerminalApiError("approval", 403, "approval_required"))
      .mockResolvedValue(startedAgain(ended));
    renderWindow({ terminals: [ended], requestedTerminalId: ended.id });
    await userEvent.click(await screen.findByRole("button", { name: /Run again/ }));
    const bar = await screen.findByTestId("terminal-ended-bar");
    await waitFor(() => expect(bar).toHaveTextContent("Needs your approval"));
    await userEvent.click(screen.getByRole("button", { name: /Run again/ }));
    await waitFor(() => expect(runAgain).toHaveBeenCalledTimes(2));
  });
});
