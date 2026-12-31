import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { use } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { UIProvider } from "@compozy/ui";

import { FilesAddToChatContext, type FileReference } from "@/systems/files";
import { takeSessionComposerArrivals, type SessionPayload } from "@/systems/session";
import type { SessionCreatedListener } from "@/systems/session/lib/session-create-target";
import { sessionRowKeyFor } from "@/systems/session/lib/session-row-ref";
import { primarySessionFixture } from "@/systems/session/mocks/fixtures";

import { filesWindowOpenersStore } from "../../../stores/files-window-openers-store";
import { FilesAddToChatProvider } from "../files-add-to-chat";

// Suite: where Add to chat goes (Files app UX D6).
// Invariant: the text goes to one session — one in the same desktop tab, else the session that
// opened the Files window, else the last used one of the project — and that session shows. With
// none, the operator chooses. Nothing is sent. Owning layer: the Files window's provider.
// Boundaries: the window manager, the session catalog and `fetch` (stubbed).
const harness = vi.hoisted(() => ({
  windows: {} as Record<string, unknown>,
  focusOrder: [] as string[],
  sessions: {} as Record<string, unknown>,
  catalog: {
    sessions: [] as unknown[],
    loading: false,
    placeholder: false,
    failed: false,
    hasMore: false,
    paging: false,
    loadMore: vi.fn(),
    retry: vi.fn(),
  },
  activate: vi.fn(async () => undefined),
  jump: vi.fn(),
  openForAgent: vi.fn(),
  openForWorktree: vi.fn(),
  notifyUser: vi.fn(),
}));

vi.mock("@/lib/user-feedback", () => ({ notifyUser: harness.notifyUser }));
vi.mock("@/systems/session", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session")>()),
  useSessionCatalog: () => harness.catalog,
  useSessionCreateActions: () => ({
    openForAgent: harness.openForAgent,
    openForWorktree: harness.openForWorktree,
  }),
}));
vi.mock("../../../hooks/use-attention-jump", () => ({ useAttentionJump: () => harness.jump }));
vi.mock("../../../hooks/use-os-shell", () => ({
  useOsShell: () => ({
    coordinator: { userActivateWindow: harness.activate },
    manager: {
      getState: () => ({
        windows: harness.windows,
        client: { focusOrder: harness.focusOrder },
        snapshot: { workspaceId: "global" },
      }),
    },
  }),
}));

const FILE: FileReference = { root: { kind: "workspace", workspaceId: "ws_a" }, path: "src/a.ts" };

function session(id: string, extra: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...primarySessionFixture,
    // The daemon always names the type, and only a public one takes a prompt.
    type: "user",
    id,
    name: `Session ${id}`,
    workspace_id: "ws_a",
    working_dir: "/repo",
    lineage: undefined,
    ...extra,
  };
}

function sessionWindow(id: string, tabId: string, workspace = "ws_a") {
  return {
    id: `win-${id}`,
    app: "session",
    tabId,
    route: { pathname: `/agents/general/sessions/${id}`, search: { workspace } },
  };
}

function open(...windows: { id: string }[]) {
  const files = {
    id: "files",
    app: "files",
    tabId: "tab-files",
    route: { pathname: "/files/ws_a", search: {} },
  };
  harness.windows = Object.fromEntries([files, ...windows].map(item => [item.id, item]));
  harness.focusOrder = ["files", ...windows.map(item => item.id)];
}

function AddButton({ reference }: { reference: FileReference }) {
  const add = use(FilesAddToChatContext);
  return (
    <button type="button" onClick={() => add?.(reference)}>
      Add
    </button>
  );
}

function renderWindow(reference: FileReference = FILE) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <UIProvider>
        <FilesAddToChatProvider windowId="files" workspaceId="ws_a" computerId="local">
          <AddButton reference={reference} />
        </FilesAddToChatProvider>
      </UIProvider>
    </QueryClientProvider>
  );
  fireEvent.click(screen.getByRole("button", { name: "Add" }));
}

const arrivals = (id: string) =>
  takeSessionComposerArrivals(sessionRowKeyFor({ id, computerId: "local" })).map(
    ({ text }) => text
  );

describe("FilesAddToChatProvider", () => {
  beforeEach(() => {
    harness.sessions = {};
    harness.catalog = {
      ...harness.catalog,
      sessions: [],
      loading: false,
      failed: false,
      hasMore: false,
    };
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const { pathname } = new URL(input instanceof Request ? input.url : String(input));
        const id = /\/sessions\/([^/]+)$/.exec(pathname)?.[1];
        if (id) {
          return harness.sessions[id]
            ? Response.json({ session: harness.sessions[id] })
            : Response.json(
                { error: "Session not found", code: "session_not_found" },
                { status: 404 }
              );
        }
        if (pathname === "/api/workspaces/ws_a") {
          return Response.json({ workspace: { id: "ws_a", name: "Project", root_dir: "/repo" } });
        }
        return Response.json({ error: "not found" }, { status: 404 });
      })
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.clearAllMocks();
    for (const id of ["beside", "opener", "recent", "older"]) arrivals(id);
    filesWindowOpenersStore.trigger.openedBySession({ windowId: "none", sessionId: "", live: [] });
  });

  function openedBy(sessionId: string) {
    filesWindowOpenersStore.trigger.openedBySession({
      windowId: "files",
      sessionId,
      live: ["files"],
    });
  }

  it("Should prefer the session in the same tab, show it and name it", async () => {
    open(sessionWindow("recent", "tab-1"), sessionWindow("beside", "tab-files"));
    openedBy("opener");
    for (const id of ["beside", "opener", "recent"]) harness.sessions[id] = session(id);
    renderWindow();
    await waitFor(() => expect(harness.activate).toHaveBeenCalledExactlyOnceWith("win-beside"));
    expect(arrivals("beside")).toEqual(["@src/a.ts"]);
    expect(arrivals("opener")).toEqual([]);
    expect(harness.notifyUser).toHaveBeenCalledExactlyOnceWith({
      message: "Added to Session beside",
      tone: "success",
    });
  });

  it.each([
    [{ path: "~/a.ts" }, "@~/a.ts"],
    [{ path: "~/a.ts", external: true }, "~/a.ts"],
  ])("Should name %o in the composer as %s", async (reference, text) => {
    open(sessionWindow("beside", "tab-files"));
    harness.sessions.beside = session("beside");
    renderWindow({ ...FILE, ...reference });
    await waitFor(() => expect(harness.activate).toHaveBeenCalledOnce());
    expect(arrivals("beside")).toEqual([text]);
  });

  it("Should go back to the session that opened the window, and open its window when closed", async () => {
    open(sessionWindow("recent", "tab-1"));
    openedBy("opener");
    for (const id of ["opener", "recent"]) harness.sessions[id] = session(id);
    renderWindow({ ...FILE, lines: { start: 2, end: 2, text: "two" } });
    await waitFor(() =>
      expect(harness.jump).toHaveBeenCalledExactlyOnceWith(
        expect.objectContaining({ sessionId: "opener", workspaceId: "ws_a", placement: "split" })
      )
    );
    expect(arrivals("opener")).toEqual(["src/a.ts:2\n```ts\ntwo\n```"]);
    expect(harness.activate).not.toHaveBeenCalled();
  });

  it("Should take the last used session of the project that still takes a prompt", async () => {
    open(
      sessionWindow("elsewhere", "tab-1", "ws_b"),
      sessionWindow("recent", "tab-2"),
      sessionWindow("older", "tab-3")
    );
    harness.sessions = {
      elsewhere: session("elsewhere", { workspace_id: "ws_b" }),
      recent: session("recent", { archived_at: "2026-11-07T00:00:00Z" }),
      older: session("older"),
    };
    renderWindow();
    await waitFor(() => expect(harness.activate).toHaveBeenCalledExactlyOnceWith("win-older"));
    expect(arrivals("older")).toEqual(["@src/a.ts"]);
  });

  it("Should ask for a session when none is at hand, and offer only those of the file's root", async () => {
    open();
    harness.catalog.sessions = [
      session("older"),
      session("in-worktree", { worktree_id: "wt_1" }),
      session("archived", { archived_at: "2026-11-07T00:00:00Z" }),
    ];
    harness.catalog.hasMore = true;
    harness.sessions.older = session("older");
    renderWindow();
    const row = await screen.findByTestId("files-chat-session-older");
    expect(screen.queryByTestId("files-chat-session-in-worktree")).toBeNull();
    expect(screen.queryByTestId("files-chat-session-archived")).toBeNull();
    // One row is enough: the rest of the project's sessions stay unread.
    expect(harness.catalog.loadMore).not.toHaveBeenCalled();
    fireEvent.click(row);
    await waitFor(() =>
      expect(harness.jump).toHaveBeenCalledWith(expect.objectContaining({ sessionId: "older" }))
    );
    expect(arrivals("older")).toEqual(["@src/a.ts"]);
    await waitFor(() => expect(screen.queryByTestId("files-chat-sessions")).toBeNull());
  });

  it("Should distinguish a search without a match from a project without sessions", async () => {
    open();
    harness.catalog.sessions = [session("older")];
    renderWindow();
    await screen.findByTestId("files-chat-session-older");
    fireEvent.change(screen.getByPlaceholderText("Search sessions"), {
      target: { value: "missing-zzzzz" },
    });
    expect(await screen.findByText("No matching sessions")).toBeInTheDocument();
    expect(screen.queryByText("No sessions here")).toBeNull();
    expect(screen.getByTestId("files-chat-new-session")).toBeInTheDocument();
  });

  it("Should read the next page while the list has only sessions of worktrees", async () => {
    open();
    harness.catalog.hasMore = true;
    harness.catalog.sessions = [session("in-worktree", { worktree_id: "wt_1" })];
    renderWindow();
    await waitFor(() => expect(harness.catalog.loadMore).toHaveBeenCalled());
    expect(screen.getByTestId("files-chat-new-session")).toBeInTheDocument();
    expect(screen.queryByText("No sessions here")).toBeNull();
  });

  it("Should write the path of a file that a mention cannot name", async () => {
    open(sessionWindow("beside", "tab-files"));
    harness.sessions.beside = session("beside");
    renderWindow({ ...FILE, path: 'src/my "a".ts' });
    await waitFor(() => expect(harness.activate).toHaveBeenCalledOnce());
    expect(arrivals("beside")).toEqual(['/repo/src/my "a".ts']);
  });

  it("Should write the path when the session cannot be read, since it may be in a worktree", async () => {
    open();
    renderWindow();
    fireEvent.click(await screen.findByTestId("files-chat-new-session"));
    const [, options] = harness.openForAgent.mock.calls[0] as [
      string,
      { onCreated: SessionCreatedListener },
    ];
    options.onCreated(session("recent"), "local");
    await waitFor(() => expect(harness.notifyUser).toHaveBeenCalledOnce());
    expect(arrivals("recent")).toEqual(["/repo/src/a.ts"]);
  });

  it("Should fill the composer of a new session without a prompt to send", async () => {
    open();
    harness.sessions.recent = session("recent");
    renderWindow();
    fireEvent.click(await screen.findByTestId("files-chat-new-session"));
    expect(harness.openForAgent).toHaveBeenCalledExactlyOnceWith(
      "",
      expect.objectContaining({ workspaceId: "ws_a", computerId: "local", fixedComputer: true })
    );
    const [, options] = harness.openForAgent.mock.calls[0] as [
      string,
      { onCreated: SessionCreatedListener },
    ];
    expect(options).not.toHaveProperty("pendingPrompt");
    options.onCreated(session("recent"), "local");
    await waitFor(() => expect(harness.notifyUser).toHaveBeenCalledOnce());
    expect(arrivals("recent")).toEqual(["@src/a.ts"]);
    // The create dialog opens the window of its own session.
    expect(harness.jump).not.toHaveBeenCalled();
  });

  it("Should start a new session in the worktree of the file", async () => {
    open();
    renderWindow({ ...FILE, root: { kind: "workspace", workspaceId: "ws_a", worktreeId: "wt_1" } });
    fireEvent.click(await screen.findByTestId("files-chat-new-session"));
    expect(harness.openForWorktree).toHaveBeenCalledExactlyOnceWith(
      "ws_a",
      "wt_1",
      "local",
      expect.any(Function)
    );
  });

  it("Should offer Try again and a new session when the sessions do not load", async () => {
    open();
    harness.catalog.failed = true;
    renderWindow();
    fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
    expect(harness.catalog.retry).toHaveBeenCalledOnce();
    expect(screen.getByTestId("files-chat-new-session")).toBeInTheDocument();
  });
});
