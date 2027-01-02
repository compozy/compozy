// Suite: the session header's Terminal button
// Invariant: the button shows, opens, hides, creates and stops the terminals of its own session and
// its subagents. Hiding never ends a process, and only the daemon decides that a shell is idle.
// Terminals that ended stay in the list until somebody removes them, and never count as open.
// The conversation names the ones of its own session in one row, until they run again.
// Boundary IN: the button, its list, the row in the conversation, the shortcut target and the stop rules.
// Boundary OUT: catalog projection (session-terminals.test.ts), window commands (routing coordinator).
import {
  AssistantRuntimeProvider,
  useExternalStoreRuntime,
  type ThreadMessageLike,
} from "@assistant-ui/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createAtom } from "@xstate/store";
import { toast } from "@compozy/ui";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { WindowScopeContext } from "@/hooks/use-window-scope";
import { OsShellContext, type OsShellHandle } from "@/systems/os";
import { resetProfileViews, setProfileView } from "@/systems/profiles";
import type { TerminalInfo, TerminalInputRequest } from "@/systems/terminal";
import {
  closeTerminal,
  createTerminal,
  fetchTerminal,
  fetchTerminalActivity,
  fetchTerminalInputRequestProjection,
  fetchTerminals,
  signalTerminal,
  TerminalApiError,
  waitTerminal,
} from "@/systems/terminal/adapters/terminal-api";
import {
  dismissTerminalRecord,
  runTerminalAgain,
  setTerminalRestartable,
} from "@/systems/terminal/adapters/terminal-runs-api";
import {
  AGENT_IDLE_TERMINAL,
  AGENT_RUNNING_TERMINAL,
  AGENT_SUDO_TERMINAL,
  DETECTED_PASSWORD_REQUEST,
  endedByRestart,
  markedServer,
  serverDidNotStart,
  startedAgain,
  TERMINAL_FIXTURE_PROFILE,
  TERMINAL_FIXTURE_SESSION,
  TERMINAL_FIXTURE_SUBAGENT_SESSION,
  TERMINAL_FIXTURE_WORKSPACE,
} from "@/systems/terminal/mocks/terminal-fixtures";

import { sessionKeys } from "../../lib/query-keys";
import { stopTerminal, TERMINAL_INTERRUPT_GRACE_MS } from "../../lib/session-terminal-stop";
import { requestSessionTerminalToggle } from "../../lib/session-terminal-toggle-request";
import type { SubagentRoster } from "../../lib/subagent-roster";
import { primarySessionFixture } from "../../mocks/fixtures";
import { endedTerminalFixture, idleTerminalFixture } from "../../mocks/session-terminal-fixtures";
import { SessionEndedTerminals } from "../session-ended-terminals";
import { SessionTerminalActions, type SessionTerminalProps } from "../session-terminal-actions";

vi.mock("@/lib/ticketed-event-source", async importOriginal => ({
  ...(await importOriginal<typeof import("@/lib/ticketed-event-source")>()),
  createStreamEventSource: () => Object.assign(new EventTarget(), { close: () => undefined }),
}));

vi.mock("@/systems/terminal/adapters/terminal-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/terminal/adapters/terminal-api")>()),
  closeTerminal: vi.fn(),
  createTerminal: vi.fn(),
  fetchTerminal: vi.fn(),
  fetchTerminalActivity: vi.fn(),
  fetchTerminalInputRequestProjection: vi.fn(),
  fetchTerminals: vi.fn(),
  signalTerminal: vi.fn(),
  waitTerminal: vi.fn(),
}));

vi.mock("@/systems/terminal/adapters/terminal-runs-api", () => ({
  dismissTerminalRecord: vi.fn(),
  runTerminalAgain: vi.fn(),
  setTerminalRestartable: vi.fn(),
}));

const scope = {
  workspaceId: TERMINAL_FIXTURE_WORKSPACE,
  profile: TERMINAL_FIXTURE_PROFILE,
  computerId: "local",
};
const profileScope = { profile: scope.profile };
const running = AGENT_RUNNING_TERMINAL;
const idle = AGENT_IDLE_TERMINAL;
const CHAT = "chat";

type Activity = Awaited<ReturnType<typeof fetchTerminalActivity>>;
const IDLE_ACTIVITY: Activity = { state: "idle", reasons: [], revision: "rev-idle" };
const BUSY_ACTIVITY: Activity = {
  state: "busy",
  reasons: ["foreground_process"],
  revision: "rev-busy",
};

const roster: SubagentRoster = {
  rows: [
    {
      id: "sub-reviewer",
      parent_session_id: TERMINAL_FIXTURE_SESSION,
      child_session_id: TERMINAL_FIXTURE_SUBAGENT_SESSION,
      title: "Checkout reviewer",
      status: "running",
      origin: "delegated",
      progress: "",
      result_preview: "",
      error: null,
      runtime: { agent: "reviewer", provider: "codex", model: "", reasoning_effort: "", speed: "" },
      delivery: "none",
      created_at: "2026-12-01T12:00:00Z",
      started_at: "2026-12-01T12:00:00Z",
      settled_at: null,
      updated_at: "2026-12-01T12:00:00Z",
    },
  ],
  staleIds: new Set(),
};

function windowOf(terminalId: string) {
  return {
    id: `window:${terminalId}`,
    app: "terminal",
    shown: true,
    desktopId: "desk",
    instanceKey: terminalId,
    route: { pathname: `/terminal/${terminalId}`, search: {} },
  };
}

/** The button in a shell that opens and closes terminal windows, as the desktop does. */
function renderButton(
  {
    terminals = [],
    requests = [],
  }: { terminals?: TerminalInfo[]; requests?: TerminalInputRequest[] },
  {
    shown = [],
    conversation,
    ...props
  }: Partial<SessionTerminalProps> & { shown?: string[]; conversation?: ReactNode } = {}
) {
  vi.mocked(fetchTerminals).mockResolvedValue(terminals);
  vi.mocked(fetchTerminalInputRequestProjection).mockResolvedValue({
    pending: requests,
    resolved: [],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(
    sessionKeys.forComputer("local").subagentRoster(scope.workspaceId, TERMINAL_FIXTURE_SESSION),
    roster
  );
  const projection = createAtom({
    windows: Object.fromEntries(shown.map(id => [`window:${id}`, windowOf(id)])),
    activeDesktopId: "desk",
    client: { workspaceId: scope.workspaceId, focusOrder: [] },
  });
  const userOpen = vi.fn(async ({ instanceKey }: { instanceKey: string }) => {
    const opened = windowOf(instanceKey);
    act(() => {
      projection.set(state => ({ ...state, windows: { ...state.windows, [opened.id]: opened } }));
    });
    return opened.id;
  });
  const userClose = vi.fn(async (windowId: string, _viewOnly?: boolean) => {
    act(() => {
      projection.set(state => ({
        ...state,
        windows: Object.fromEntries(
          Object.entries(state.windows).filter(([id]) => id !== windowId)
        ),
      }));
    });
    return true;
  });
  const userRetarget = vi.fn().mockResolvedValue(true);
  const userActivateWindow = vi.fn().mockResolvedValue(true);
  const shell = {
    projection,
    coordinator: { userOpen, userClose, userRetarget, userActivateWindow },
  } as unknown as OsShellHandle;
  render(
    <QueryClientProvider client={client}>
      <OsShellContext value={shell}>
        <SessionTerminalActions
          readOnly={false}
          scope={scope}
          sessionId={TERMINAL_FIXTURE_SESSION}
          windowId={CHAT}
          {...props}
        />
        <WindowScopeContext value={CHAT}>{conversation}</WindowScopeContext>
      </OsShellContext>
    </QueryClientProvider>
  );
  return {
    user: userEvent.setup(),
    userOpen,
    userClose,
    userRetarget,
    userActivateWindow,
  };
}

/** The button once the catalog answered with no terminals. Until then a click opens the list. */
async function findEmptyButton() {
  await waitFor(() =>
    expect(screen.getByRole("button", { name: "Terminal" })).not.toHaveAttribute("aria-haspopup")
  );
  return screen.getByRole("button", { name: "Terminal" });
}

async function openList(user: ReturnType<typeof userEvent.setup>, name: RegExp) {
  await user.click(await screen.findByRole("button", { name }));
  return screen.findByRole("dialog", { name: "Session terminals" });
}

/** Takes one action from the menu of a row. */
async function chooseOption(
  user: ReturnType<typeof userEvent.setup>,
  title: string,
  action: string
) {
  await user.click(await screen.findByRole("button", { name: `Options for ${title}` }));
  await user.click(await screen.findByRole("menuitem", { name: action }));
}

beforeEach(() => {
  vi.mocked(closeTerminal).mockResolvedValue(null);
  vi.mocked(signalTerminal).mockResolvedValue(undefined);
  vi.mocked(fetchTerminalActivity).mockResolvedValue(IDLE_ACTIVITY);
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
  vi.clearAllMocks();
  act(() => resetProfileViews());
});

describe("Session Terminal button", () => {
  it.each([
    { place: "the session's worktree", computerId: "local", worktreeId: "wt-one", search: {} },
    {
      place: "the computer that runs the session",
      computerId: "cmp_devbox",
      worktreeId: undefined,
      search: { computer: "cmp_devbox" },
    },
  ])("creates the first terminal in $place and opens it", async variant => {
    const { computerId, worktreeId, search } = variant;
    vi.mocked(createTerminal).mockResolvedValue(idle);
    const { user, userOpen } = renderButton({}, { scope: { ...scope, computerId }, worktreeId });
    await user.click(await findEmptyButton());
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({
          app: "terminal",
          instanceKey: idle.id,
          placement: "split",
          route: {
            pathname: `/terminal/${idle.id}`,
            search: expect.objectContaining(search),
          },
        })
      )
    );
    expect(createTerminal).toHaveBeenCalledExactlyOnceWith(
      scope.workspaceId,
      {
        session_id: TERMINAL_FIXTURE_SESSION,
        ...(worktreeId ? { worktree: worktreeId } : {}),
      },
      profileScope,
      null,
      undefined,
      computerId
    );
  });

  it("shows why the daemon refused a new terminal", async () => {
    const notice = vi.spyOn(toast, "error").mockReturnValue("toast");
    const reason = "The project has 8 open terminals. Close one first.";
    vi.mocked(createTerminal).mockRejectedValue(
      new TerminalApiError(reason, 409, "terminal_limit_reached")
    );
    const { user, userOpen } = renderButton({});
    await user.click(await findEmptyButton());
    await waitFor(() => expect(notice).toHaveBeenCalledWith(reason));
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("toggles its only terminal and leaves the process alone", async () => {
    const { user, userOpen, userClose, userActivateWindow } = renderButton({
      terminals: [running],
    });
    const name = "Terminal, 1 open, vitest is running";
    await user.click(await screen.findByRole("button", { name, pressed: false }));
    expect(userOpen).toHaveBeenCalledWith(expect.objectContaining({ instanceKey: running.id }));

    await user.click(await screen.findByRole("button", { name, pressed: true }));
    await waitFor(() => expect(userActivateWindow).toHaveBeenCalledExactlyOnceWith(CHAT));
    expect(userClose).toHaveBeenCalledExactlyOnceWith(`window:${running.id}`, true);
    expect(closeTerminal).not.toHaveBeenCalled();
    expect(signalTerminal).not.toHaveBeenCalled();

    await user.click(await screen.findByRole("button", { name, pressed: false }));
    expect(userOpen).toHaveBeenCalledTimes(2);
  });

  it("toggles from the chat and from the terminal that it opened", async () => {
    const { userOpen, userClose } = renderButton({ terminals: [running] });
    await screen.findByRole("button", { name: /1 open/ });
    act(() => requestSessionTerminalToggle(CHAT));
    await screen.findByRole("button", { name: /1 open/, pressed: true });
    expect(userOpen).toHaveBeenCalledOnce();

    act(() => requestSessionTerminalToggle("window:another-terminal"));
    expect(userClose).not.toHaveBeenCalled();
    act(() => requestSessionTerminalToggle(`window:${running.id}`));
    await screen.findByRole("button", { name: /1 open/, pressed: false });
    expect(userClose).toHaveBeenCalledExactlyOnceWith(`window:${running.id}`, true);
  });

  it("lists several terminals and shows the chosen one in the window that is on screen", async () => {
    const { user, userOpen, userRetarget, userActivateWindow } = renderButton(
      { terminals: [running, idle] },
      { shown: [running.id] }
    );
    const list = await openList(user, /2 open/);
    await user.click(within(list).getByRole("button", { name: /^Idle/ }));
    await waitFor(() =>
      expect(userActivateWindow).toHaveBeenCalledExactlyOnceWith(`window:${running.id}`)
    );
    expect(userRetarget).toHaveBeenCalledExactlyOnceWith(
      `window:${running.id}`,
      expect.objectContaining({ app: "terminal", instanceKey: idle.id })
    );
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("opens the list of a single terminal from the context menu, without a toggle", async () => {
    const { user, userOpen } = renderButton({ terminals: [running] });
    const button = await screen.findByRole("button", { name: /1 open/ });
    await user.pointer({ keys: "[MouseRight]", target: button });
    expect(await screen.findByRole("button", { name: "New terminal" })).toBeInTheDocument();
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("puts a subagent's question first, under the agent's name", async () => {
    const { user } = renderButton({
      terminals: [running, AGENT_SUDO_TERMINAL],
      requests: [DETECTED_PASSWORD_REQUEST],
    });
    const list = await openList(
      user,
      /^Terminal, 2 open, sudo needs your input, vitest is running$/
    );
    const [first, second] = within(list).getAllByRole("listitem");
    expect(first).toHaveTextContent("Checkout reviewer");
    expect(second).not.toHaveTextContent("Checkout reviewer");
  });

  it("lists the ended terminals under the live ones, last ended first, behind a fold", async () => {
    const restarted = ["10", "14", "12", "11"].map(hour =>
      endedByRestart(
        { at: `2026-08-25T${hour}:00:00Z` },
        { id: `term-${hour}`, title: `job ${hour}` }
      )
    );
    const exited = endedTerminalFixture("term-exited");
    const { user } = renderButton({ terminals: [...restarted, exited, running, idle] });
    // Ended terminals never count as open.
    await openList(user, /^Terminal, 2 open/);
    const live = screen.getByRole("list", { name: "Running terminals" });
    expect(within(live).getAllByRole("listitem")).toHaveLength(2);
    const ended = screen.getByRole("list", { name: "Ended terminals" });
    const titles = () =>
      within(ended)
        .getAllByRole("listitem")
        .map(row => /bun install|job \d+/.exec(row.textContent ?? "")?.[0]);
    expect(titles()).toEqual(["bun install", "job 14", "job 12"]);
    expect(ended).toHaveTextContent("Ended by a restart");

    const more = screen.getByRole("button", { name: "Show 2 more", expanded: false });
    await user.click(more);
    expect(titles()).toEqual(["bun install", "job 14", "job 12", "job 11", "job 10"]);
    await user.click(screen.getByRole("button", { name: "Show fewer", expanded: true }));
    expect(titles()).toHaveLength(3);
  });

  it("shows four ended terminals without a fold", async () => {
    const terminals = ["a", "b", "c", "d"].map(id => endedByRestart({}, { id: `term-${id}` }));
    const { user } = renderButton({ terminals });
    await openList(user, /^Terminal$/);
    const ended = await screen.findByRole("list", { name: "Ended terminals" });
    expect(within(ended).getAllByRole("listitem")).toHaveLength(4);
    expect(screen.queryByRole("button", { name: /^Show/ })).toBeNull();
  });

  it("runs an ended terminal again and opens it", async () => {
    const ended = endedByRestart();
    const next = startedAgain(ended);
    vi.mocked(runTerminalAgain).mockImplementation(async () => {
      vi.mocked(fetchTerminals).mockResolvedValue([next]);
      return next;
    });
    const { user, userOpen } = renderButton({ terminals: [ended] });
    await openList(user, /^Terminal$/);
    await chooseOption(user, ended.title, "Run again");
    await waitFor(() =>
      expect(userOpen).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ instanceKey: ended.id })
      )
    );
    expect(runTerminalAgain).toHaveBeenCalledExactlyOnceWith(
      scope.workspaceId,
      ended.id,
      1,
      profileScope,
      undefined,
      "local"
    );
    expect(await screen.findByRole("button", { name: /1 open/ })).toBeVisible();
  });

  it("says why an ended terminal did not run again", async () => {
    const notice = vi.spyOn(toast, "error").mockReturnValue("toast");
    const reason = "The project has 8 open terminals. Close one first.";
    vi.mocked(runTerminalAgain).mockRejectedValue(
      new TerminalApiError(reason, 409, "terminal_limit_reached")
    );
    const ended = endedByRestart();
    const { user, userOpen } = renderButton({ terminals: [ended] });
    await openList(user, /^Terminal$/);
    await chooseOption(user, ended.title, "Run again");
    await waitFor(() => expect(notice).toHaveBeenCalledWith(reason));
    expect(userOpen).not.toHaveBeenCalled();
  });

  it("removes an ended terminal, and offers no Run again when its command cannot repeat", async () => {
    const ended = endedByRestart({ can_run_again: false });
    vi.mocked(dismissTerminalRecord).mockImplementation(async () => {
      vi.mocked(fetchTerminals).mockResolvedValue([running]);
    });
    const { user, userClose } = renderButton(
      { terminals: [running, ended] },
      { shown: [ended.id] }
    );
    await openList(user, /1 open/);
    await user.click(screen.getByRole("button", { name: `Options for ${ended.title}` }));
    expect(await screen.findByRole("menuitem", { name: "Open output" })).toBeVisible();
    expect(screen.queryByRole("menuitem", { name: "Run again" })).toBeNull();
    await user.click(screen.getByRole("menuitem", { name: "Remove from the list" }));
    await waitFor(() => expect(screen.queryByRole("list", { name: "Ended terminals" })).toBeNull());
    expect(dismissTerminalRecord).toHaveBeenCalledExactlyOnceWith(
      scope.workspaceId,
      ended.id,
      1,
      profileScope,
      undefined,
      "local"
    );
    expect(userClose).toHaveBeenCalledExactlyOnceWith(`window:${ended.id}`, true);
  });

  it("turns the automatic start of a marked command off and on, and offers it to no other", async () => {
    vi.mocked(setTerminalRestartable).mockImplementation(async (_ws, _id, { restartable }) => {
      const next = markedServer({ restartable });
      vi.mocked(fetchTerminals).mockResolvedValue([next, running]);
      return next;
    });
    const { user } = renderButton({ terminals: [markedServer(), running] });
    const list = await openList(user, /2 open/);
    expect(list).toHaveTextContent("Starts again after a restart");
    await user.click(screen.getByRole("button", { name: "Options for bun" }));
    const option = await screen.findByRole("menuitemcheckbox", {
      name: "Start again after a restart",
      checked: true,
    });
    await user.click(option);
    await waitFor(() => expect(list).toHaveTextContent("Ends at the next restart"));
    expect(setTerminalRestartable).toHaveBeenCalledExactlyOnceWith(
      scope.workspaceId,
      markedServer().id,
      { run: 1, restartable: false },
      profileScope,
      undefined,
      "local"
    );
    await user.click(
      screen.getByRole("menuitemcheckbox", { name: "Start again after a restart", checked: false })
    );
    await waitFor(() => expect(list).toHaveTextContent("Starts again after a restart"));
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: "Options for vitest" }));
    expect(await screen.findByRole("menuitem", { name: "Stop" })).toBeVisible();
    expect(screen.queryByRole("menuitemcheckbox")).toBeNull();
  });

  it("shows the present run when the terminal started again first, and sends no second change", async () => {
    const notice = vi.spyOn(toast, "error").mockReturnValue("toast");
    const present = markedServer({ run: 2, title: "bun dev", foreground: undefined });
    vi.mocked(setTerminalRestartable).mockRejectedValue(
      new TerminalApiError("changed", 409, "terminal_run_changed")
    );
    vi.mocked(fetchTerminal).mockResolvedValue(present);
    const { user } = renderButton({ terminals: [markedServer(), running] });
    const list = await openList(user, /2 open/);
    await user.click(screen.getByRole("button", { name: "Options for bun" }));
    await user.click(await screen.findByRole("menuitemcheckbox"));
    await waitFor(() => expect(within(list).getByText("bun dev")).toBeVisible());
    expect(list).toHaveTextContent("Starts again after a restart");
    expect(setTerminalRestartable).toHaveBeenCalledOnce();
    expect(notice).toHaveBeenCalledWith(expect.stringContaining("the setting did not change"));
  });

  it("says why a marked command did not come back, on its row and on the button", async () => {
    const server = serverDidNotStart({ reason: "port_in_use", port: 5173, process: "node" });
    const { user } = renderButton({ terminals: [server, endedByRestart(), running] });
    await openList(user, /1 open, bun dev did not start again, vitest is running/);
    const ended = screen.getByRole("list", { name: "Ended terminals" });
    expect(ended).toHaveTextContent("Did not start again: port 5173 is in use");
    await user.click(screen.getByRole("button", { name: "Options for bun dev" }));
    expect(await screen.findByRole("menuitem", { name: "Run again" })).toBeEnabled();
    // The mark belongs to a command that runs. Run again decides here.
    expect(screen.queryByRole("menuitemcheckbox")).toBeNull();
  });

  it("interrupts the program of a row and keeps its shell", async () => {
    vi.mocked(fetchTerminalActivity).mockResolvedValueOnce(BUSY_ACTIVITY);
    const { user } = renderButton({ terminals: [running, idle] });
    const list = await openList(user, /2 open/);
    await chooseOption(user, "vitest", "Stop");
    expect(await within(list).findByText("Stopping…")).toBeVisible();
    await waitFor(() => expect(within(list).queryByText("Stopping…")).toBeNull());
    expect(signalTerminal).toHaveBeenCalledExactlyOnceWith(
      scope.workspaceId,
      running.id,
      "INT",
      profileScope,
      expect.any(AbortSignal),
      "local"
    );
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it("closes only the shells that the daemon verifies as idle", async () => {
    const busy = idleTerminalFixture("term-busy");
    const late = idleTerminalFixture("term-late");
    vi.mocked(fetchTerminalActivity).mockImplementation(async (_workspace, id) =>
      id === busy.id ? BUSY_ACTIVITY : { ...IDLE_ACTIVITY, revision: `rev-${id}` }
    );
    vi.mocked(closeTerminal).mockImplementation(async (_workspace, id) => {
      if (id === late.id) throw new TerminalApiError("The terminal changed.", 409, "conflict");
      return null;
    });
    const notice = vi.spyOn(toast, "error").mockReturnValue("toast");
    const { user, userClose } = renderButton(
      { terminals: [idle, busy, late] },
      { shown: [idle.id, busy.id, late.id] }
    );
    await openList(user, /3 open/);
    await user.click(screen.getByRole("button", { name: "Close idle" }));
    await waitFor(() =>
      expect(userClose).toHaveBeenCalledExactlyOnceWith(`window:${idle.id}`, true)
    );
    const closed = vi.mocked(closeTerminal).mock.calls.map(([, id, , how]) => [id, how]);
    expect(Object.fromEntries(closed)).toEqual({
      [idle.id]: { ifIdleRevision: `rev-${idle.id}` },
      [late.id]: { ifIdleRevision: `rev-${late.id}` },
    });
    expect(notice).not.toHaveBeenCalled();
  });

  it.each(["a read-only session", "all profiles"])("only reads in the view of %s", async view => {
    if (view === "all profiles") void act(() => setProfileView({ kind: "aggregate" }));
    const { user } = renderButton(
      { terminals: [idle, idleTerminalFixture("term-second")] },
      { readOnly: view === "a read-only session" }
    );
    const list = await openList(user, /2 open/);
    expect(within(list).getAllByRole("listitem")).toHaveLength(2);
    expect(
      screen.queryByRole("button", { name: /^(Options for|New terminal|Close idle)/ })
    ).toBeNull();
  });

  it("shows no button for a read-only session that has no terminals", async () => {
    renderButton({}, { readOnly: true });
    await waitFor(() => expect(screen.queryByRole("button")).toBeNull());
  });

  it("offers a retry when the terminals cannot load", async () => {
    vi.mocked(fetchTerminals).mockRejectedValueOnce(new Error("offline"));
    const { user } = renderButton({ terminals: [running] });
    await user.click(
      await screen.findByRole("button", { name: "Terminal, Terminals could not load" })
    );
    await user.click(await screen.findByRole("button", { name: "Retry" }));
    expect(await screen.findByRole("button", { name: /1 open/ })).toBeVisible();
  });

  it("toggles the terminal that it created on a computer that names no owner", async () => {
    const { owner: _owner, ...unowned } = idle;
    vi.mocked(createTerminal).mockImplementation(async () => {
      vi.mocked(fetchTerminals).mockResolvedValue([unowned]);
      return unowned;
    });
    const { user, userOpen, userClose } = renderButton({});
    await user.click(await findEmptyButton());
    await user.click(await screen.findByRole("button", { name: "Terminal", pressed: true }));
    await user.click(await screen.findByRole("button", { name: "Terminal", pressed: false }));
    await waitFor(() => expect(userOpen).toHaveBeenCalledTimes(2));
    expect(userClose).toHaveBeenCalledOnce();
    expect(createTerminal).toHaveBeenCalledOnce();
  });
});

/** The end of a conversation that has only `messages`. */
function Conversation({
  messages = [],
  readOnly = false,
}: {
  messages?: ThreadMessageLike[];
  readOnly?: boolean;
}) {
  const runtime = useExternalStoreRuntime({
    messages,
    convertMessage: (message: ThreadMessageLike) => message,
    onNew: async () => undefined,
  });
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <SessionEndedTerminals
        computerId="local"
        enabled
        readOnly={readOnly}
        session={{
          ...primarySessionFixture,
          id: TERMINAL_FIXTURE_SESSION,
          workspace_id: scope.workspaceId,
          profile_name: scope.profile,
        }}
      />
    </AssistantRuntimeProvider>
  );
}

describe("Ended terminals in the conversation", () => {
  it("names the command that a restart cut, and runs it again", async () => {
    const ended = endedByRestart();
    const next = startedAgain(ended);
    vi.mocked(runTerminalAgain).mockImplementation(async () => {
      vi.mocked(fetchTerminals).mockResolvedValue([next]);
      return next;
    });
    const { user, userOpen } = renderButton(
      { terminals: [ended, running] },
      { conversation: <Conversation /> }
    );
    const row = await screen.findByRole("region", { name: "go test ./... did not finish" });
    expect(row).toHaveTextContent(/The restart ended it .+ The agent knows at your next message\./);

    await user.click(within(row).getByRole("button", { name: "Open output" }));
    expect(userOpen).toHaveBeenLastCalledWith(expect.objectContaining({ instanceKey: ended.id }));
    await user.click(within(row).getByRole("button", { name: "Run again" }));
    await waitFor(() => expect(row).not.toBeInTheDocument());
    expect(runTerminalAgain).toHaveBeenCalledOnce();
  });

  it("joins several terminals in one row that leads to the list", async () => {
    const terminals = ["a", "b", "c", "d", "e"].map((id, index) =>
      endedByRestart(
        { at: `2026-08-25T13:00:0${index}Z` },
        { id: `term-${id}`, title: `job ${id}` }
      )
    );
    const { user } = renderButton({ terminals }, { conversation: <Conversation /> });
    const row = await screen.findByRole("region", { name: "5 terminals ended" });
    expect(row).toHaveTextContent(/The restart ended them .+: job e, job d, job c, and 2 more\./);
    expect(within(row).queryByRole("button", { name: "Run again" })).toBeNull();
    await user.click(within(row).getByRole("button", { name: "Show terminals" }));
    const list = await screen.findByRole("dialog", { name: "Session terminals" });
    expect(within(list).getByRole("list", { name: "Ended terminals" })).toBeVisible();
  });

  it("gives no time to terminals that separate restarts ended", async () => {
    const terminals = [
      endedByRestart(),
      endedByRestart({ at: "2026-08-24T09:00:00Z" }, { id: "term-before", title: "pnpm build" }),
    ];
    renderButton({ terminals }, { conversation: <Conversation /> });
    const row = await screen.findByRole("region", { name: "2 terminals ended" });
    expect(row).toHaveTextContent("Restarts ended them: go test ./... and pnpm build.");
  });

  it("does not promise the note again after the agent worked", async () => {
    const worked: ThreadMessageLike = {
      role: "assistant",
      content: [
        // The transcript gives each part its time. The type of the library has no field for it.
        { type: "text", text: "I ran it again.", timestamp: "2026-08-25T13:10:00Z" } as {
          type: "text";
          text: string;
        },
      ],
    };
    renderButton(
      { terminals: [endedByRestart({ reason: "daemon_crashed" })] },
      { conversation: <Conversation messages={[worked]} /> }
    );
    const row = await screen.findByRole("region", { name: "go test ./... did not finish" });
    expect(row).toHaveTextContent("It ended with CompozyOS");
    expect(row).not.toHaveTextContent("The agent knows");
  });

  it.each([
    { what: "a command that cannot repeat", ended: { can_run_again: false }, readOnly: false },
    { what: "a conversation that only reads", ended: {}, readOnly: true },
  ])("offers only the output for $what", async ({ ended, readOnly }) => {
    renderButton(
      { terminals: [endedByRestart(ended)] },
      { conversation: <Conversation readOnly={readOnly} /> }
    );
    const row = await screen.findByRole("region", { name: "go test ./... did not finish" });
    expect(
      within(row)
        .getAllByRole("button")
        .map(button => button.textContent)
    ).toEqual(["Open output"]);
  });

  it("leaves out the terminals of subagents and the ones that ended on their own", async () => {
    const shell = endedByRestart({ command: "" }, { id: "term-shell", title: "zsh" });
    const subagent = endedByRestart(
      {},
      {
        id: "term-subagent",
        owner: {
          ...running.owner!,
          session_id: TERMINAL_FIXTURE_SUBAGENT_SESSION,
          home_session_id: TERMINAL_FIXTURE_SESSION,
        },
      }
    );
    renderButton(
      {
        terminals: [
          shell,
          subagent,
          endedTerminalFixture("term-exited"),
          // CompozyOS starts this one again on its own.
          serverDidNotStart({ state: "pending" }),
        ],
      },
      { conversation: <Conversation /> }
    );
    const row = await screen.findByRole("region", { name: "zsh ended" });
    expect(within(row).getByRole("button", { name: "New shell here" })).toBeVisible();
  });
});

describe("stopTerminal", () => {
  const closedWith = () => vi.mocked(closeTerminal).mock.calls.map(([, , , how]) => how);

  it("closes an idle shell with its revision and sends no signal", async () => {
    await stopTerminal(scope, idle);
    expect(signalTerminal).not.toHaveBeenCalled();
    expect(closedWith()).toEqual([{ ifIdleRevision: IDLE_ACTIVITY.revision }]);
  });

  it.each([
    ["a program that ignores the interrupt", () => Promise.resolve(BUSY_ACTIVITY)],
    [
      "a terminal whose programs the daemon cannot verify",
      () =>
        Promise.resolve({
          ...BUSY_ACTIVITY,
          state: "unknown" as const,
          reasons: ["unverified" as const],
        }),
    ],
    [
      "a terminal on a computer without the activity route",
      () => Promise.reject(new TerminalApiError("Not found", 404, "not_found")),
    ],
  ])("closes %s after the grace period", async (_case, activity) => {
    vi.useFakeTimers();
    vi.mocked(fetchTerminalActivity).mockImplementation(activity);
    const stopped = stopTerminal(scope, running);
    await vi.advanceTimersByTimeAsync(TERMINAL_INTERRUPT_GRACE_MS / 2);
    expect(signalTerminal).toHaveBeenCalledOnce();
    expect(closeTerminal).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(TERMINAL_INTERRUPT_GRACE_MS);
    await stopped;
    expect(closedWith()).toEqual(["HUP"]);
  });

  it("keeps a shell without shell integration open when its program ends in time", async () => {
    vi.useFakeTimers();
    vi.mocked(fetchTerminalActivity)
      .mockResolvedValueOnce(BUSY_ACTIVITY)
      .mockResolvedValue({ ...BUSY_ACTIVITY, state: "unknown", reasons: ["unverified"] });
    const stopped = stopTerminal(scope, running);
    await vi.advanceTimersByTimeAsync(TERMINAL_INTERRUPT_GRACE_MS);
    await stopped;
    expect(signalTerminal).toHaveBeenCalledOnce();
    expect(closeTerminal).not.toHaveBeenCalled();
  });

  it("waits for the exit of a command terminal", async () => {
    vi.mocked(fetchTerminalActivity).mockResolvedValue(BUSY_ACTIVITY);
    vi.mocked(waitTerminal).mockRejectedValue(
      new TerminalApiError("The terminal ended.", 410, "terminal_exited")
    );
    await stopTerminal(scope, { ...running, mode: "pipe" });
    expect(signalTerminal).toHaveBeenCalledOnce();
    expect(closeTerminal).not.toHaveBeenCalled();
  });
});
