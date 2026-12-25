// Suite: the session window's side chat host (`_uiux.md` S1–S6, `_tests.md` web cases).
// Invariant: the window's side chat host opens, switches, hides, renames, stops, promotes, closes,
// reopens and deletes side chats through one drawer store shared with the subagent drawer;
// `/side` and `/btw` submissions open a side chat through `POST …/sides` with one idempotency key
// per question; drafts are independent and survive hide and switching; the head toggle reads the
// side list truthfully; a viewer follows side chats but changes none.
// Owning layer: `use-session-window-side-chat` + `session-side-drawer` (the window composition).
// Boundary OUT: the side chat, lifecycle, archive, attachment and session-detail adapters; the
// daemon catalogs behind `fetch`; the side thread and the draft composer's presentation (the
// session thread suite owns both); the subagent transcript.
// Canonical suite: this file (no other suite owns the side chat host).
import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { UIProvider } from "@compozy/ui";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import {
  type SessionPayload,
  type SessionSideItem,
  type SubagentNavigation,
  sessionWindowDrawerKind,
  sessionWindowDrawerLogic,
} from "@/systems/session";
import { SessionApiError } from "@/systems/session/adapters/session-api-errors";
import { SessionSideDeletePartialError } from "@/systems/session/adapters/session-side-api";
import type { SessionSideDraftComposerProps } from "@/systems/session/components/side-chat/session-side-draft-composer";
import { subagentFixture } from "@/systems/session/components/subagents/stories/subagent-story-fixtures";
import {
  sideChatAnsweringFixture,
  sideChatArchivedFixture,
  sideChatClarifyFixture,
  sideChatIdleFixture,
  sideChatItemFixture,
  sideChatListFixture,
  sideChatMainSessionFixture,
  sideChatPermissionFixture,
} from "@/systems/session/mocks/side-chat-fixtures";

interface ToastOptions {
  action?: { label: string; onClick: () => void };
}

const mocks = vi.hoisted(() => ({
  openSessionSide: vi.fn(),
  fetchSessionSides: vi.fn(),
  deleteSessionSide: vi.fn(),
  promoteSessionSide: vi.fn(),
  archiveSession: vi.fn(),
  unarchiveSession: vi.fn(),
  renameSession: vi.fn(),
  stopSession: vi.fn(),
  uploadSessionAttachment: vi.fn(),
  fetchSession: vi.fn(),
  fetchSessionSubagents: vi.fn(),
  cancelSubagent: vi.fn(),
  openSession: vi.fn(),
  toastError: vi.fn(),
  toastSuccess: vi.fn<(message: string, options?: ToastOptions) => void>(),
}));

vi.mock("@/systems/session/adapters/session-side-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-side-api")>()),
  openSessionSide: mocks.openSessionSide,
  fetchSessionSides: mocks.fetchSessionSides,
  deleteSessionSide: mocks.deleteSessionSide,
  promoteSessionSide: mocks.promoteSessionSide,
}));
vi.mock("@/systems/session/adapters/session-archive-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-archive-api")>()),
  archiveSession: mocks.archiveSession,
  unarchiveSession: mocks.unarchiveSession,
}));
vi.mock("@/systems/session/adapters/session-lifecycle-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-lifecycle-api")>()),
  renameSession: mocks.renameSession,
  stopSession: mocks.stopSession,
}));
vi.mock("@/systems/session/adapters/session-attachment-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-attachment-api")>()),
  uploadSessionAttachment: mocks.uploadSessionAttachment,
}));
vi.mock("@/systems/session/adapters/subagent-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/subagent-api")>()),
  fetchSessionSubagents: mocks.fetchSessionSubagents,
  cancelSubagent: mocks.cancelSubagent,
}));
vi.mock("@/systems/session/adapters/session-api", async importOriginal => ({
  ...(await importOriginal<typeof import("@/systems/session/adapters/session-api")>()),
  fetchSession: mocks.fetchSession,
}));
// The side thread is the session thread suite's; here it names the session it binds and whether
// it may send to the main session.
vi.mock("../session-side-thread", () => ({
  SessionSideThread: ({
    side,
    readOnly,
    onSendToMain,
  }: {
    side: SessionPayload;
    readOnly: boolean;
    onSendToMain: ((text: string) => void) | null;
  }) => (
    <div
      data-read-only={String(readOnly)}
      data-send-to-main={onSendToMain ? "on" : "off"}
      data-session={side.id}
      data-testid="side-thread-stub"
    />
  ),
}));
// The draft composer's presentation is the session thread suite's; this stand-in drives its model.
vi.mock("@/systems/session/components/side-chat/session-side-draft-composer", () => ({
  SessionSideDraftComposer: ({ draft, model, disabled }: SessionSideDraftComposerProps) => (
    <div data-testid="side-chat-new-panel">
      <textarea
        aria-label="Side chat question"
        autoFocus
        data-testid="side-chat-question-input"
        disabled={disabled}
        onChange={event => model.onTextChange(event.target.value)}
        readOnly={model.opening}
        value={draft.text}
      />
      <button
        data-testid="side-chat-question-send"
        disabled={disabled || !model.canSend}
        onClick={model.send}
        type="button"
      >
        Send
      </button>
      <button
        data-testid="side-chat-agent-pick"
        onClick={() => model.onAgentChange("gemini-auditor")}
        type="button"
      >
        Gemini auditor
      </button>
      <input
        aria-label="Attach files"
        data-testid="side-chat-attach"
        onChange={event => model.onAttach(Array.from(event.target.files ?? []))}
        type="file"
      />
      <output data-testid="side-chat-attachments">
        {draft.attachments.map(item => `${item.name}:${item.state}`).join(",")}
      </output>
    </div>
  ),
}));
vi.mock("../session-subagent-transcript", async importOriginal => ({
  ...(await importOriginal<typeof import("../session-subagent-transcript")>()),
  SubagentContent: ({ decisions = false }: { decisions?: boolean }) => (
    <div data-decisions={String(decisions)} data-testid="subagent-content-stub" />
  ),
}));
vi.mock("sonner", () => ({ toast: { error: mocks.toastError, success: mocks.toastSuccess } }));

import { SessionSideDrawer } from "../session-side-drawer";
import {
  type SessionWindowSideChat,
  useSessionWindowSideChat,
} from "../use-session-window-side-chat";

const WORKSPACE_ID = "ws-side";
const MAIN_ID = sideChatMainSessionFixture.id;
const PROFILE = sideChatMainSessionFixture.profile_name;
/** The window's side chat host as of its latest render; each render refreshes it in place. */
const chat = {} as SessionWindowSideChat;
/** What the daemon lists: open side chats, closed ones, or a custom read of the open list. */
const server: {
  sides: SessionSideItem[];
  closed: SessionSideItem[];
  list: (() => Promise<{ sides: SessionSideItem[] }>) | null;
} = { sides: [], closed: [], list: null };

function MainPane({ value }: { value: SessionWindowSideChat }) {
  Object.assign(chat, value);
  return (
    <>
      <div data-session-transcript="">
        <p data-testid="main-transcript-line">The build failed on step three.</p>
      </div>
      <textarea
        aria-label="Session prompt"
        data-focus-target="session-composer"
        data-testid="composer-input"
      />
    </>
  );
}

function Window({ session, readOnly }: { session: SessionPayload; readOnly: boolean }) {
  const value = useSessionWindowSideChat({ windowId: "w-1", session, workspaceId: WORKSPACE_ID });
  return (
    <SessionSideDrawer
      chat={value}
      openSession={mocks.openSession as SubagentNavigation["openSession"]}
      readOnly={readOnly}
      session={session}
      workspaceId={WORKSPACE_ID}
    >
      <MainPane value={value} />
    </SessionSideDrawer>
  );
}

function renderWindow({
  session = sideChatMainSessionFixture,
  sides,
  closed,
  list,
  readOnly = false,
}: {
  session?: SessionPayload;
  sides?: SessionSideItem[];
  closed?: SessionSideItem[];
  /** Answers each `GET …/sides` of open side chats instead of `server.sides`. */
  list?: () => Promise<{ sides: SessionSideItem[] }>;
  readOnly?: boolean;
} = {}) {
  if (sides) server.sides = sides;
  if (closed) server.closed = closed;
  if (list) server.list = list;
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const view = render(
    <QueryClientProvider client={queryClient}>
      <UIProvider>
        <Window readOnly={readOnly} session={session} />
      </UIProvider>
    </QueryClientProvider>
  );
  return { ...view, queryClient };
}

function sidePayload(id: string, overrides: Partial<SessionPayload> = {}): SessionPayload {
  return {
    ...sideChatMainSessionFixture,
    id,
    name: "Side chat",
    lineage: { kind: "side", parent_session_id: MAIN_ID },
    ...overrides,
  } as SessionPayload;
}

function deriveResult(id: string) {
  return { session: sidePayload(id), derived: { kind: "side", child_session_id: id } };
}

/** The daemon lists a side chat once it opens, so the next list read includes it. */
function listsAfterOpen(id: string) {
  server.sides = [{ ...sideChatIdleFixture, id }];
}

async function sidesLoaded() {
  await waitFor(() => expect(mocks.fetchSessionSides).toHaveBeenCalled());
  await act(async () => {
    await Promise.resolve();
  });
}

function drafts() {
  return chat.store.getSnapshot().context.side.drafts;
}

function refusal(message: string, code: string, status = 409) {
  return new SessionApiError(message, status, MAIN_ID, { code });
}

/** Shows the side chat panel on the side chat the toggle restores, and waits for its thread. */
async function showSide(id: string) {
  act(() => chat.control?.onToggle());
  await waitFor(() =>
    expect(screen.getByTestId("side-thread-stub")).toHaveAttribute("data-session", id)
  );
}

async function pickAction(user: ReturnType<typeof userEvent.setup>, testId: string) {
  await user.click(screen.getByTestId("side-chat-actions"));
  await user.click(await screen.findByTestId(testId));
}

/** What `GET …/sides` answers: the open list, or open and closed side chats for `archived`. */
async function answerSides(
  _workspace: string,
  _session: string,
  options: { archived?: boolean } = {}
): Promise<{ sides: SessionSideItem[] }> {
  if (options.archived) return { sides: [...server.sides, ...server.closed] };
  return server.list ? server.list() : { sides: server.sides };
}

beforeEach(() => {
  vi.clearAllMocks();
  server.sides = [];
  server.closed = [];
  server.list = null;
  // Wide enough for the inline, non-modal panel beside the main pane.
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: query.includes("min-width"),
    media: query,
    onchange: null,
    addListener: () => {},
    removeListener: () => {},
    addEventListener: () => {},
    removeEventListener: () => {},
    dispatchEvent: () => false,
  }));
  // Agent, runtime, command and subagent catalogs are out of scope: the daemon is unavailable.
  vi.stubGlobal(
    "fetch",
    vi.fn(
      async () =>
        new Response(JSON.stringify({ error: "unavailable" }), {
          status: 503,
          headers: { "Content-Type": "application/json" },
        })
    )
  );
  mocks.fetchSessionSides.mockImplementation(answerSides);
  mocks.fetchSession.mockImplementation(async (_workspace: string, id: string) => sidePayload(id));
  // The side chat's subagent roster can't be read unless a test answers it.
  mocks.fetchSessionSubagents.mockRejectedValue(new Error("unavailable"));
  mocks.cancelSubagent.mockResolvedValue({});
  mocks.archiveSession.mockImplementation(async (_workspace: string, id: string) =>
    sidePayload(id)
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("Side chat opening", () => {
  it("Should translate the toggle and preserve the open draft when the language changes", async () => {
    const previous = getLocalePreference();
    try {
      setLocalePreference("en");
      renderWindow();
      await sidesLoaded();
      act(() => chat.control?.onToggle());
      const draft = await screen.findByTestId("side-chat-question-input");
      fireEvent.change(draft, { target: { value: "Keep this question" } });
      expect(chat.control?.name).toBe("Side chats");

      act(() => setLocalePreference("pt-BR"));

      expect(chat.control?.name).toBe("Conversas laterais");
      expect(screen.getByTestId("side-chat-question-input")).toBe(draft);
      expect(draft).toHaveValue("Keep this question");
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  it("UT-050: Should open an empty, focused draft for the bare `/side` or `/btw` chip and write nothing", async () => {
    renderWindow();
    await sidesLoaded();

    let handled = false;
    act(() => {
      handled = chat.onCommandAction("/side");
    });

    expect(handled).toBe(true);
    expect(await screen.findByTestId("side-chat-new-panel")).toBeVisible();
    await waitFor(() => expect(screen.getByTestId("side-chat-question-input")).toHaveFocus());
    act(() => {
      handled = chat.onCommandAction("/btw");
    });
    expect(handled).toBe(true);
    // An empty draft is reused: a second chip never piles up blank drafts.
    expect(drafts()).toHaveLength(1);
    expect(mocks.openSessionSide).not.toHaveBeenCalled();
    expect(chat.onCommandAction("/worktree")).toBe(false);
  });

  it("Should ask about a main transcript selection from a toolbar kept on screen near its edge, also after a resize", async () => {
    const user = userEvent.setup();
    // jsdom lays out nothing: the viewport, the toolbar and the selection get their sizes here.
    let viewportWidth = 1000;
    const viewport = vi.spyOn(Element.prototype, "clientWidth", "get").mockImplementation(function (
      this: Element
    ) {
      return this === document.documentElement ? viewportWidth : 0;
    });
    const width = vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockReturnValue(160);
    const rects = Range.prototype.getClientRects;
    // A DOMRectList answers `item()`, which the selection reader calls; a bare array does not.
    const line = { top: 300, left: 980, bottom: 316 } as DOMRect;
    Range.prototype.getClientRects = () =>
      ({ length: 1, item: (index: number) => (index === 0 ? line : null) }) as DOMRectList;
    try {
      renderWindow();
      await sidesLoaded();

      act(() => {
        document.getSelection()?.selectAllChildren(screen.getByTestId("main-transcript-line"));
        document.dispatchEvent(new Event("selectionchange"));
      });

      const toolbar = await screen.findByTestId("main-selection-ask-toolbar");
      // Outside the desk's containment: its fixed offsets are viewport coordinates.
      expect(toolbar.parentElement).toBe(document.body);
      await waitFor(() => expect(toolbar.style.left).toBe(`${1000 - 160 - 8}px`));
      expect(toolbar.style.top).toBe("260px");

      // A narrower window moves the trailing edge: the toolbar re-measures on resize.
      viewportWidth = 700;
      act(() => {
        window.dispatchEvent(new Event("resize"));
      });
      await waitFor(() => expect(toolbar.style.left).toBe(`${700 - 160 - 8}px`));

      await user.click(screen.getByTestId("ask-in-side-chat-button"));
      expect(await screen.findByTestId("side-chat-new-panel")).toBeVisible();
      expect(drafts()).toEqual([
        expect.objectContaining({ text: "> The build failed on step three.\n\n" }),
      ]);
    } finally {
      Range.prototype.getClientRects = rects;
      viewport.mockRestore();
      width.mockRestore();
    }
  });

  it("UT-087: Should open `/side <question>` through POST …/sides and show that side chat", async () => {
    mocks.openSessionSide.mockResolvedValue(deriveResult("sess-side-new"));
    renderWindow();
    await sidesLoaded();
    listsAfterOpen("sess-side-new");

    let result: unknown;
    await act(async () => {
      result = await chat.submitInterceptor.submit({
        text: "/side why does the refactor touch config?",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(result).toBe(true);
    expect(mocks.openSessionSide).toHaveBeenCalledExactlyOnceWith(
      WORKSPACE_ID,
      MAIN_ID,
      {
        message: "why does the refactor touch config?",
        idempotency_key: expect.stringMatching(/^web-side-/),
      },
      undefined,
      "local"
    );
    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      "sess-side-new"
    );
  });

  it("Should show a side chat just opened even when the list that names it fails to refresh", async () => {
    mocks.openSessionSide.mockResolvedValue(deriveResult("sess-side-unlisted"));
    renderWindow();
    await sidesLoaded();
    server.list = () => Promise.reject(new Error("offline"));

    await act(async () => {
      await chat.submitInterceptor.submit({
        text: "/side what changed?",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      "sess-side-unlisted"
    );
  });

  it("Should send the main composer's saved files with `/btw <question>` and consume only them", async () => {
    mocks.openSessionSide.mockResolvedValue(deriveResult("sess-side-files"));
    renderWindow();
    await sidesLoaded();
    listsAfterOpen("sess-side-files");

    let result: unknown;
    await act(async () => {
      result = await chat.submitInterceptor.submit({
        text: "/btw what does this log say?",
        attachmentCount: 1,
        attachments: [
          { localId: "l-1", serverId: "att-1", name: "run.log", mimeType: "text/plain", bytes: 12 },
        ],
        attachmentBlocker: null,
      });
    });

    expect(result).toEqual({ consumeAttachments: true });
    expect(mocks.openSessionSide.mock.calls[0]?.[2]).toEqual({
      message: "what does this log say?",
      attachments: ["att-1"],
      idempotency_key: expect.stringMatching(/^web-side-/),
    });
    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      "sess-side-files"
    );
  });

  // A bare `/side` or `/btw` with files sends the files alone (docs `side-chats.mdx`, ET step 4).
  it.each(["/side", "/btw"])(
    "Should send the main composer's files alone for a bare `%s` and consume them once opened",
    async command => {
      mocks.openSessionSide.mockResolvedValue(deriveResult("sess-side-files-only"));
      renderWindow();
      await sidesLoaded();
      listsAfterOpen("sess-side-files-only");

      let result: unknown;
      await act(async () => {
        result = await chat.submitInterceptor.submit({
          text: command,
          attachmentCount: 1,
          attachments: [
            {
              localId: "l-1",
              serverId: "att-1",
              name: "run.log",
              mimeType: "text/plain",
              bytes: 12,
            },
          ],
          attachmentBlocker: null,
        });
      });

      expect(result).toEqual({ consumeAttachments: true });
      expect(mocks.openSessionSide).toHaveBeenCalledOnce();
      expect(mocks.openSessionSide.mock.calls[0]?.[2]).toEqual({
        attachments: ["att-1"],
        idempotency_key: expect.stringMatching(/^web-side-/),
      });
      expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
        "data-session",
        "sess-side-files-only"
      );
    }
  );

  // The composer keeps its files until the side chat exists: Retry, not a second Enter, sends them.
  it("Should hold a bare `/btw` with files through a failed open and consume them once Retry opens it", async () => {
    mocks.openSessionSide
      .mockRejectedValueOnce(new Error("network down"))
      .mockResolvedValueOnce(deriveResult("sess-side-files-retried"));
    renderWindow();
    await sidesLoaded();
    let settled = false;
    let submission: Promise<unknown> = Promise.resolve();
    act(() => {
      submission = Promise.resolve(
        chat.submitInterceptor.submit({
          text: "/btw",
          attachmentCount: 1,
          attachments: [
            {
              localId: "l-1",
              serverId: "att-1",
              name: "run.log",
              mimeType: "text/plain",
              bytes: 12,
            },
          ],
          attachmentBlocker: null,
        })
      ).finally(() => {
        settled = true;
      });
    });

    expect(await screen.findByTestId("side-chat-failed")).toBeVisible();
    expect(settled).toBe(false);
    listsAfterOpen("sess-side-files-retried");
    fireEvent.click(screen.getByTestId("side-chat-retry"));

    await expect(submission).resolves.toEqual({ consumeAttachments: true });
    expect(mocks.openSessionSide).toHaveBeenCalledTimes(2);
    const [first, second] = mocks.openSessionSide.mock.calls;
    expect(first?.[2]).toEqual({
      attachments: ["att-1"],
      idempotency_key: expect.stringMatching(/^web-side-/),
    });
    expect(second?.[2]).toEqual(first?.[2]);
  });

  it("Should keep a `/side` question in the composer while one of its files can't travel", async () => {
    renderWindow();
    await sidesLoaded();

    let result: unknown;
    await act(async () => {
      result = await chat.submitInterceptor.submit({
        text: "/side look at this",
        attachmentCount: 1,
        attachments: [],
        attachmentBlocker: "Wait for run.log to finish uploading.",
      });
    });

    expect(result).toBe(false);
    expect(mocks.openSessionSide).not.toHaveBeenCalled();
    expect(mocks.toastError).toHaveBeenCalledWith(
      "Wait for run.log to finish uploading.",
      expect.anything()
    );
  });

  it("UT-051: Should show a failed open with Retry, and retry with the original key once", async () => {
    mocks.openSessionSide
      .mockRejectedValueOnce(new Error("network down"))
      .mockResolvedValueOnce(deriveResult("sess-side-retried"));
    renderWindow();
    await sidesLoaded();
    listsAfterOpen("sess-side-retried");

    let submission: Promise<unknown> = Promise.resolve();
    act(() => {
      submission = Promise.resolve(
        chat.submitInterceptor.submit({
          text: "/side what now?",
          attachmentCount: 0,
          attachments: [],
          attachmentBlocker: null,
        })
      );
    });
    expect(await screen.findByTestId("side-chat-failed")).toHaveTextContent(
      "Couldn't open the side chat."
    );
    expect(screen.getByTestId("side-chat-question")).toHaveTextContent("what now?");

    fireEvent.click(screen.getByTestId("side-chat-retry"));

    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      "sess-side-retried"
    );
    // The composer lets go of the question only once its side chat exists.
    await expect(submission).resolves.toBe(true);
    const [first, second] = mocks.openSessionSide.mock.calls;
    expect(second?.[2]).toEqual(first?.[2]);
    expect(mocks.openSessionSide).toHaveBeenCalledTimes(2);
  });

  // The request may still open its side chat: the draft stays until it settles, and its
  // success consumes what the composer sent.
  it("Should offer no discard while a `/btw` with files is on its way, then consume it once opened", async () => {
    let respond: (result: unknown) => void = () => {};
    mocks.openSessionSide.mockReturnValueOnce(
      new Promise(resolve => {
        respond = resolve;
      })
    );
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    let submission: Promise<unknown> = Promise.resolve();
    act(() => {
      submission = Promise.resolve(
        chat.submitInterceptor.submit({
          text: "/btw check this",
          attachmentCount: 1,
          attachments: [
            {
              localId: "l-1",
              serverId: "att-1",
              name: "run.log",
              mimeType: "text/plain",
              bytes: 12,
            },
          ],
          attachmentBlocker: null,
        })
      );
    });
    expect(await screen.findByTestId("side-chat-opening")).toBeVisible();
    expect(screen.queryByTestId("side-chat-discard-draft")).not.toBeInTheDocument();
    const [sending] = drafts();
    act(() => chat.opener.discard(sending!.id, [sideChatIdleFixture.id]));
    expect(drafts()).toHaveLength(1);
    listsAfterOpen("sess-side-late");

    await act(async () => {
      respond(deriveResult("sess-side-late"));
    });

    await expect(submission).resolves.toEqual({ consumeAttachments: true });
    expect(mocks.openSessionSide).toHaveBeenCalledOnce();
    expect(drafts()).toHaveLength(0);
  });

  it("Should give a failed `/side` back to the composer when its draft is discarded", async () => {
    mocks.openSessionSide.mockRejectedValueOnce(new Error("network down"));
    renderWindow();
    await sidesLoaded();
    let submission: Promise<unknown> = Promise.resolve();
    act(() => {
      submission = Promise.resolve(
        chat.submitInterceptor.submit({
          text: "/side what now?",
          attachmentCount: 0,
          attachments: [],
          attachmentBlocker: null,
        })
      );
    });
    expect(await screen.findByTestId("side-chat-failed")).toBeVisible();

    fireEvent.click(screen.getByTestId("side-chat-discard-draft"));

    await expect(submission).resolves.toBe(false);
    expect(drafts()).toHaveLength(0);
    expect(mocks.openSessionSide).toHaveBeenCalledOnce();
  });

  // A lost response may have committed: Retry sends the frozen request, never the edited draft.
  it("Should retry a failed draft's frozen request after the draft was edited", async () => {
    mocks.openSessionSide
      .mockRejectedValueOnce(new Error("network down"))
      .mockResolvedValueOnce(deriveResult("sess-side-retried"));
    renderWindow();
    await sidesLoaded();
    act(() => chat.control?.onToggle());
    fireEvent.change(await screen.findByTestId("side-chat-question-input"), {
      target: { value: "first wording" },
    });
    fireEvent.click(screen.getByTestId("side-chat-question-send"));
    expect(await screen.findByTestId("side-chat-failed")).toBeVisible();
    mocks.uploadSessionAttachment.mockResolvedValue({ id: "att-later" });
    fireEvent.change(screen.getByTestId("side-chat-question-input"), {
      target: { value: "edited wording" },
    });
    const file = new File(["log"], "later.log", { type: "text/plain" });
    fireEvent.change(screen.getByTestId("side-chat-attach"), { target: { files: [file] } });
    await waitFor(() =>
      expect(screen.getByTestId("side-chat-attachments")).toHaveTextContent("later.log:ready")
    );
    listsAfterOpen("sess-side-retried");

    fireEvent.click(screen.getByTestId("side-chat-retry"));

    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      "sess-side-retried"
    );
    const [first, second] = mocks.openSessionSide.mock.calls;
    expect(first?.[2]).toEqual({
      message: "first wording",
      idempotency_key: expect.stringMatching(/^web-side-/),
    });
    expect(second?.[2]).toEqual(first?.[2]);
    // What the operator wrote after the failure stays in its own draft, ready to send.
    expect(drafts()).toEqual([
      expect.objectContaining({
        text: "edited wording",
        opening: null,
        attachments: [expect.objectContaining({ name: "later.log", serverId: "att-later" })],
      }),
    ]);
  });

  it("Should send an edited draft after a failure as a new request with a new key", async () => {
    mocks.openSessionSide
      .mockRejectedValueOnce(new Error("network down"))
      .mockResolvedValueOnce(deriveResult("sess-side-edited"));
    renderWindow();
    await sidesLoaded();
    act(() => chat.control?.onToggle());
    fireEvent.change(await screen.findByTestId("side-chat-question-input"), {
      target: { value: "first wording" },
    });
    fireEvent.click(screen.getByTestId("side-chat-question-send"));
    expect(await screen.findByTestId("side-chat-failed")).toBeVisible();
    fireEvent.change(screen.getByTestId("side-chat-question-input"), {
      target: { value: "edited wording" },
    });
    listsAfterOpen("sess-side-edited");

    fireEvent.click(screen.getByTestId("side-chat-question-send"));

    await waitFor(() => expect(mocks.openSessionSide).toHaveBeenCalledTimes(2));
    const [first, second] = mocks.openSessionSide.mock.calls;
    expect(second?.[2]).toEqual({
      message: "edited wording",
      idempotency_key: expect.stringMatching(/^web-side-/),
    });
    expect(second?.[2].idempotency_key).not.toBe(first?.[2].idempotency_key);
  });

  it("UT-052: Should show only the question while the side chat starts, then bind the side session", async () => {
    let settle!: (value: unknown) => void;
    mocks.openSessionSide.mockReturnValue(new Promise(resolve => (settle = resolve)));
    renderWindow();
    await sidesLoaded();
    listsAfterOpen("sess-side-fresh");

    act(() => {
      void chat.submitInterceptor.submit({
        text: "/side what now?",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });
    expect(await screen.findByTestId("side-chat-opening")).toHaveTextContent("what now?");
    expect(screen.getByTestId("side-chat-question-input")).toHaveAttribute("readonly");
    expect(screen.queryByTestId("side-thread-stub")).not.toBeInTheDocument();

    await act(async () => settle(deriveResult("sess-side-fresh")));

    const thread = await screen.findByTestId("side-thread-stub");
    expect(thread).toHaveAttribute("data-session", "sess-side-fresh");
    expect(drafts()).toHaveLength(0);
  });

  it("Should hide the panel and toast the daemon's reason when an open from main is refused", async () => {
    mocks.openSessionSide.mockRejectedValue(
      refusal("Send a message first, then open a side chat.", "session_side_source_empty")
    );
    renderWindow();
    await sidesLoaded();

    let result: unknown;
    await act(async () => {
      result = await chat.submitInterceptor.submit({
        text: "/side early?",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(result).toBe(false);
    expect(mocks.toastError).toHaveBeenCalledWith(
      "Send a message first, then open a side chat.",
      expect.anything()
    );
    expect(screen.queryByTestId("side-chat-opening")).not.toBeInTheDocument();
    expect(drafts()).toHaveLength(0);
    expect(chat.control?.open).toBe(false);
  });

  it("Should keep a side chat chosen meanwhile on screen when a `/side` refusal lands late", async () => {
    let refuse: (error: unknown) => void = () => {};
    mocks.openSessionSide.mockReturnValue(
      new Promise((_resolve, reject) => {
        refuse = reject;
      })
    );
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    let submission: Promise<unknown> = Promise.resolve();
    let result: unknown;
    act(() => {
      submission = Promise.resolve(
        chat.submitInterceptor.submit({
          text: "/side early?",
          attachmentCount: 0,
          attachments: [],
          attachmentBlocker: null,
        })
      );
    });
    expect(await screen.findByTestId("side-chat-opening")).toBeVisible();
    act(() => chat.show({ kind: "side", id: sideChatIdleFixture.id }));

    await act(async () => {
      refuse(refusal("Send a message first, then open a side chat.", "session_side_source_empty"));
      result = await submission;
    });

    expect(result).toBe(false);

    expect(drafts()).toHaveLength(0);
    expect(chat.control?.open).toBe(true);
    expect(screen.getByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      sideChatIdleFixture.id
    );
  });

  // B-010: a question typed in the panel stays in the panel, editable, when the daemon refuses it.
  // Focus after the refusal is the real composer's (session thread suite): this stub autofocuses.
  it("Should keep a question refused in the panel in its draft and editable", async () => {
    mocks.openSessionSide.mockRejectedValue(
      refusal("Send a message first, then open a side chat.", "session_side_source_empty")
    );
    renderWindow();
    await sidesLoaded();
    act(() => chat.control?.onToggle());
    const question = await screen.findByTestId("side-chat-question-input");
    fireEvent.change(question, { target: { value: "is this too early?" } });

    fireEvent.click(screen.getByTestId("side-chat-question-send"));

    await waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith(
        "Send a message first, then open a side chat.",
        expect.anything()
      )
    );
    await waitFor(() => expect(question).not.toHaveAttribute("readonly"));
    expect(question).toHaveValue("is this too early?");
    expect(chat.control?.open).toBe(true);
  });

  // B-015: a typed `/side` follows the same host eligibility as the toggle (`side_ingress.go`).
  it("Should refuse a typed `/side` in a session an agent spawned and keep its text", async () => {
    renderWindow({
      session: {
        ...sideChatMainSessionFixture,
        lineage: { kind: "spawn", parent_session_id: "sess-parent" },
      } as SessionPayload,
    });
    expect(chat.control).toBeUndefined();

    let result: unknown;
    await act(async () => {
      result = await chat.submitInterceptor.submit({
        text: "/side",
        attachmentCount: 0,
        attachments: [],
        attachmentBlocker: null,
      });
    });

    expect(result).toBe(false);
    expect(mocks.toastError).toHaveBeenCalledWith(
      "Side chats are available on your own sessions.",
      expect.anything()
    );
    expect(screen.queryByTestId("side-chat-new-panel")).not.toBeInTheDocument();
    expect(mocks.openSessionSide).not.toHaveBeenCalled();
  });
});

describe("Side chat drafts", () => {
  it("Should open a draft with its chosen agent and its staged files", async () => {
    mocks.uploadSessionAttachment.mockResolvedValue({ id: "att-9" });
    mocks.openSessionSide.mockResolvedValue(deriveResult("sess-side-agent"));
    renderWindow();
    await sidesLoaded();
    act(() => chat.control?.onToggle());
    fireEvent.change(await screen.findByTestId("side-chat-question-input"), {
      target: { value: "audit this diff" },
    });
    fireEvent.click(screen.getByTestId("side-chat-agent-pick"));
    const file = new File(["diff"], "change.diff", { type: "text/x-diff" });
    fireEvent.change(screen.getByTestId("side-chat-attach"), { target: { files: [file] } });
    await waitFor(() =>
      expect(screen.getByTestId("side-chat-attachments")).toHaveTextContent("change.diff:ready")
    );
    expect(mocks.uploadSessionAttachment).toHaveBeenCalledWith(
      WORKSPACE_ID,
      MAIN_ID,
      file,
      undefined,
      sideChatMainSessionFixture.computerId
    );
    listsAfterOpen("sess-side-agent");

    fireEvent.click(screen.getByTestId("side-chat-question-send"));

    await waitFor(() => expect(mocks.openSessionSide).toHaveBeenCalledOnce());
    expect(mocks.openSessionSide.mock.calls[0]?.[2]).toEqual({
      message: "audit this diff",
      attachments: ["att-9"],
      agent_name: "gemini-auditor",
      idempotency_key: expect.stringMatching(/^web-side-/),
    });
    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      "sess-side-agent"
    );
  });

  it("Should block Send while a file failed, and never bring back a file removed while it saved", async () => {
    let finishUpload: (saved: { id: string }) => void = () => {};
    mocks.uploadSessionAttachment.mockRejectedValueOnce(new Error("too large")).mockReturnValueOnce(
      new Promise(resolve => {
        finishUpload = resolve;
      })
    );
    renderWindow();
    await sidesLoaded();
    act(() => chat.control?.onToggle());
    fireEvent.change(await screen.findByTestId("side-chat-question-input"), {
      target: { value: "audit this" },
    });
    const attach = screen.getByTestId("side-chat-attach");
    fireEvent.change(attach, { target: { files: [new File(["x"], "big.bin")] } });
    await waitFor(() =>
      expect(screen.getByTestId("side-chat-attachments")).toHaveTextContent("big.bin:error")
    );
    expect(screen.getByTestId("side-chat-question-send")).toBeDisabled();
    const failed = drafts()[0]!.attachments[0]!;
    act(() =>
      chat.store.trigger.sideDraftAttachmentsReleased({
        draftId: drafts()[0]!.id,
        localIds: [failed.localId],
      })
    );
    expect(screen.getByTestId("side-chat-question-send")).toBeEnabled();

    fireEvent.change(attach, { target: { files: [new File(["y"], "late.log")] } });
    await waitFor(() =>
      expect(screen.getByTestId("side-chat-attachments")).toHaveTextContent("late.log:uploading")
    );
    const pending = drafts()[0]!.attachments[0]!;
    act(() =>
      chat.store.trigger.sideDraftAttachmentsReleased({
        draftId: drafts()[0]!.id,
        localIds: [pending.localId],
      })
    );
    await act(async () => {
      finishUpload({ id: "att-late" });
      await Promise.resolve();
    });

    expect(drafts()[0]!.attachments).toEqual([]);
    expect(screen.getByTestId("side-chat-attachments").textContent).toBe("");
  });

  it("Should keep a draft whose agent was chosen instead of reusing it as empty", async () => {
    renderWindow();
    await sidesLoaded();
    act(() => chat.openNewDraft());
    fireEvent.click(await screen.findByTestId("side-chat-agent-pick"));

    act(() => chat.openNewDraft());

    expect(drafts()).toHaveLength(2);
    expect(drafts()[0]).toMatchObject({ agentName: "gemini-auditor" });
    expect(drafts()[1]).toMatchObject({ agentName: null });
  });

  it("Should reuse an empty draft, keep drafts with content independent, and discard one", async () => {
    renderWindow();
    await sidesLoaded();
    act(() => chat.openNewDraft());
    act(() => chat.openNewDraft());
    expect(drafts()).toHaveLength(1);
    // A lone empty draft has nothing to discard.
    expect(screen.queryByTestId("side-chat-discard-draft")).not.toBeInTheDocument();
    fireEvent.change(await screen.findByTestId("side-chat-question-input"), {
      target: { value: "first question" },
    });

    act(() => chat.openNewDraft());

    expect(drafts()).toHaveLength(2);
    expect(screen.getByTestId("side-chat-question-input")).toHaveValue("");
    const [first] = drafts();
    act(() => chat.show({ kind: "draft", draftId: first!.id }));
    expect(screen.getByTestId("side-chat-question-input")).toHaveValue("first question");

    fireEvent.click(screen.getByTestId("side-chat-discard-draft"));

    expect(drafts()).toHaveLength(1);
    expect(screen.getByTestId("side-chat-question-input")).toHaveValue("");
  });

  it("UT-060: Should keep a draft across hide and reopen", async () => {
    renderWindow();
    await sidesLoaded();
    act(() => chat.control?.onToggle());
    fireEvent.change(await screen.findByTestId("side-chat-question-input"), {
      target: { value: "half a question" },
    });

    fireEvent.click(screen.getByTestId("side-chat-hide"));
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-new-panel")).not.toBeInTheDocument()
    );
    act(() => chat.control?.onToggle());

    expect(await screen.findByTestId("side-chat-question-input")).toHaveValue("half a question");
  });

  // N-010: drafts live beside the view, so switching to a side chat and back keeps them.
  it("UT-060: Should keep a draft across switching to a side chat and back", async () => {
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    act(() => chat.openNewDraft());
    fireEvent.change(await screen.findByTestId("side-chat-question-input"), {
      target: { value: "half a question" },
    });
    const [draft] = drafts();

    act(() => chat.show({ kind: "side", id: sideChatIdleFixture.id }));
    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      sideChatIdleFixture.id
    );
    act(() => chat.show({ kind: "draft", draftId: draft!.id }));

    expect(await screen.findByTestId("side-chat-question-input")).toHaveValue("half a question");
  });
});

describe("Side chat head toggle", () => {
  it("UT-053: Should open a new draft with none, and the most recent side chat with some", async () => {
    const empty = renderWindow();
    await sidesLoaded();
    expect(chat.control?.name).toBe("Side chats");
    act(() => chat.control?.onToggle());
    expect(await screen.findByTestId("side-chat-new-panel")).toBeVisible();
    empty.unmount();

    renderWindow({ sides: sideChatListFixture });
    await waitFor(() => expect(chat.control?.count).toBe(sideChatListFixture.length));
    await showSide(sideChatListFixture[0]!.id);
    expect(chat.control?.open).toBe(true);
  });

  it("UT-056: Should show the attention dot for a pending permission or answer, and clear it", async () => {
    const { queryClient } = renderWindow({ sides: [sideChatPermissionFixture] });
    await waitFor(() => expect(chat.control?.attention).toBe(true));

    server.sides = [sideChatClarifyFixture];
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    expect(chat.control?.attention).toBe(true);

    server.sides = [sideChatIdleFixture];
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() => expect(chat.control?.attention).toBe(false));
  });

  it("Should count running side chats and a reply that lands off screen as unread until shown", async () => {
    const idle = { ...sideChatIdleFixture, last_reply_revision: 1 };
    const { queryClient } = renderWindow({ sides: [sideChatAnsweringFixture, idle] });
    await waitFor(() => expect(chat.control?.count).toBe(2));
    expect(chat.control?.runningCount).toBe(1);
    // Replies already there when the window opened count as seen.
    expect(chat.control?.unreadCount).toBe(0);

    server.sides = [sideChatAnsweringFixture, { ...idle, last_reply_revision: 2 }];
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() => expect(chat.control?.unreadCount).toBe(1));

    act(() => chat.show({ kind: "side", id: idle.id }));

    await waitFor(() => expect(chat.control?.unreadCount).toBe(0));
  });

  it("Should mark a reply unread when its side chat appears after an empty first list", async () => {
    const { queryClient } = renderWindow();
    await sidesLoaded();
    expect(chat.control?.count).toBe(0);

    // A side chat opened in another window answered while this one never showed it.
    server.sides = [{ ...sideChatIdleFixture, last_reply_revision: 2 }];
    await act(async () => {
      await queryClient.invalidateQueries();
    });

    await waitFor(() => expect(chat.control?.count).toBe(1));
    expect(chat.control?.unreadCount).toBe(1);
  });

  // A cleared conversation restarts its event sequence: a reply below the seen revision is new.
  it("Should mark a reply unread after its side chat's conversation was cleared", async () => {
    const idle = { ...sideChatIdleFixture, last_reply_revision: 1000 };
    const { queryClient } = renderWindow({ sides: [idle] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    expect(chat.control?.unreadCount).toBe(0);
    const reread = async (revision: number) => {
      server.sides = [{ ...idle, last_reply_revision: revision }];
      await act(async () => {
        await queryClient.invalidateQueries();
      });
    };

    // Cleared, with no reply yet: nothing to read.
    await reread(0);
    expect(chat.control?.unreadCount).toBe(0);
    await reread(3);
    await waitFor(() => expect(chat.control?.unreadCount).toBe(1));

    act(() => chat.show({ kind: "side", id: idle.id }));
    await waitFor(() => expect(chat.control?.unreadCount).toBe(0));
    act(() => chat.control?.onToggle());
    await reread(5);

    await waitFor(() => expect(chat.control?.unreadCount).toBe(1));
  });

  it("Should offer no toggle on a session that can't hold side chats", async () => {
    renderWindow({ session: { ...sideChatMainSessionFixture, type: "spawned" } });
    expect(chat.control).toBeUndefined();
    expect(mocks.fetchSessionSides).not.toHaveBeenCalled();
  });

  // B-009: an empty placeholder list never picks a new draft over existing side chats.
  it("Should wait for the first side list, then open its newest side chat", async () => {
    let listed!: (value: { sides: SessionSideItem[] }) => void;
    renderWindow({ list: () => new Promise(resolve => (listed = resolve)) });
    await waitFor(() => expect(mocks.fetchSessionSides).toHaveBeenCalled());

    act(() => chat.control?.onToggle());
    expect(screen.queryByTestId("side-chat-new-panel")).not.toBeInTheDocument();

    await act(async () => listed({ sides: sideChatListFixture }));

    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      sideChatListFixture[0]!.id
    );
    expect(screen.queryByTestId("side-chat-new-panel")).not.toBeInTheDocument();
  });

  it("Should offer Retry when the first side list fails, then open from the list it reads", async () => {
    let reads = 0;
    renderWindow({
      list: async () => {
        reads += 1;
        if (reads === 1) throw new Error("daemon unavailable");
        return { sides: [sideChatIdleFixture] };
      },
    });
    await waitFor(() => expect(mocks.fetchSessionSides).toHaveBeenCalled());

    act(() => chat.control?.onToggle());
    expect(await screen.findByText("Couldn't load side chats.")).toBeVisible();
    expect(screen.queryByTestId("side-chat-new-panel")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "Retry" }));

    expect(await screen.findByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      sideChatIdleFixture.id
    );
  });

  // B-008 (US-008.EC-1): a side chat closed or deleted in another window leaves this one too.
  it("Should move off a side chat closed elsewhere, and hide when none is left", async () => {
    const { queryClient } = renderWindow({
      sides: [sideChatAnsweringFixture, sideChatIdleFixture],
    });
    await waitFor(() => expect(chat.control?.count).toBe(2));
    await showSide(sideChatAnsweringFixture.id);

    server.sides = [sideChatIdleFixture];
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() =>
      expect(screen.getByTestId("side-thread-stub")).toHaveAttribute(
        "data-session",
        sideChatIdleFixture.id
      )
    );

    server.sides = [];
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() => expect(screen.queryByTestId("side-thread-stub")).not.toBeInTheDocument());
    expect(chat.control?.open).toBe(false);
  });

  // N-002: the panel is non-modal, so Escape hides it only while focus is inside it.
  it("Should hide the panel on Escape only while focus is inside it", async () => {
    renderWindow();
    await sidesLoaded();
    act(() => chat.control?.onToggle());
    const question = await screen.findByTestId("side-chat-question-input");

    const main = screen.getByTestId("composer-input");
    act(() => main.focus());
    fireEvent.keyDown(main, { key: "Escape" });
    expect(screen.getByTestId("side-chat-new-panel")).toBeVisible();

    act(() => question.focus());
    fireEvent.keyDown(question, { key: "Escape" });
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-new-panel")).not.toBeInTheDocument()
    );
  });
});

describe("Side chat actions", () => {
  it("Should rename a side chat inline from its menu, refusing a blank title", async () => {
    const user = userEvent.setup();
    mocks.renameSession.mockResolvedValue(sidePayload(sideChatIdleFixture.id));
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await user.click(screen.getByTestId("side-chat-actions"));
    // Stop is offered only while the side chat answers.
    expect(screen.queryByTestId("side-chat-stop")).not.toBeInTheDocument();
    await user.click(await screen.findByTestId("side-chat-rename"));
    const input = await screen.findByRole("textbox", { name: "Rename side chat" });

    fireEvent.change(input, { target: { value: "   " } });
    fireEvent.keyDown(input, { key: "Enter" });
    expect(await screen.findByText("Use 1 to 64 characters.")).toBeInTheDocument();
    expect(mocks.renameSession).not.toHaveBeenCalled();

    fireEvent.change(input, { target: { value: "Config loader question" } });
    fireEvent.keyDown(input, { key: "Enter" });

    await waitFor(() =>
      expect(mocks.renameSession).toHaveBeenCalledExactlyOnceWith(
        WORKSPACE_ID,
        sideChatIdleFixture.id,
        PROFILE,
        { name: "Config loader question" },
        undefined,
        "local"
      )
    );
    expect(screen.queryByTestId("side-chat-inline-rename")).not.toBeInTheDocument();
  });

  it("Should cancel a rename on Escape without hiding the panel", async () => {
    const user = userEvent.setup();
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await pickAction(user, "side-chat-rename");
    const input = await screen.findByRole("textbox", { name: "Rename side chat" });

    fireEvent.keyDown(input, { key: "Escape" });

    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-inline-rename")).not.toBeInTheDocument()
    );
    expect(screen.getByTestId("side-chat-switcher")).toBeVisible();
    expect(screen.getByTestId("side-thread-stub")).toBeVisible();
    expect(mocks.renameSession).not.toHaveBeenCalled();
  });

  it("Should stop an answering side chat from its menu", async () => {
    const user = userEvent.setup();
    mocks.stopSession.mockResolvedValue(sidePayload(sideChatAnsweringFixture.id));
    renderWindow({ sides: [sideChatAnsweringFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatAnsweringFixture.id);

    await pickAction(user, "side-chat-stop");

    await waitFor(() =>
      expect(mocks.stopSession).toHaveBeenCalledExactlyOnceWith(
        WORKSPACE_ID,
        sideChatAnsweringFixture.id,
        PROFILE,
        {},
        "local"
      )
    );
  });

  it("Should promote a side chat, leave it, and offer to open the new session", async () => {
    const user = userEvent.setup();
    const promoted = sidePayload(sideChatIdleFixture.id, { lineage: undefined });
    mocks.promoteSessionSide.mockImplementation(async () => {
      server.sides = [];
      return { session: promoted };
    });
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    await pickAction(user, "side-chat-promote");

    await waitFor(() => expect(mocks.toastSuccess).toHaveBeenCalledOnce());
    expect(mocks.promoteSessionSide).toHaveBeenCalledWith(
      WORKSPACE_ID,
      sideChatIdleFixture.id,
      { profile: PROFILE },
      undefined,
      "local"
    );
    const [message, options] = mocks.toastSuccess.mock.calls[0]!;
    expect(message).toBe("Promoted to session");
    expect(options?.action?.label).toBe("Open session");
    await waitFor(() => expect(chat.control?.open).toBe(false));

    act(() => options?.action?.onClick());

    expect(mocks.openSession).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({
        sessionId: promoted.id,
        agentName: promoted.agent_name,
        workspaceId: WORKSPACE_ID,
      }),
      { newWindow: false }
    );
  });

  it("Should re-confirm a delete whose family grew, then delete with the new revision", async () => {
    const user = userEvent.setup();
    const side = sideChatItemFixture({
      id: "sess-del",
      name: "Delete me",
      owned_subagent_count: 1,
    });
    mocks.deleteSessionSide
      .mockImplementationOnce(async () => {
        server.sides = [
          { ...side, owned_subagent_count: 3, delete_family_revision: "family-grown" },
        ];
        throw refusal("The side chat changed.", "session_side_family_changed");
      })
      .mockImplementationOnce(async () => {
        server.sides = [];
        return {};
      });
    renderWindow({ sides: [side] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(side.id);
    await pickAction(user, "side-chat-delete");
    const dialog = await screen.findByTestId("side-chat-delete-dialog");
    const confirm = within(dialog).getByTestId("side-chat-delete-confirm");
    expect(confirm).toHaveTextContent("Delete side chat");

    await user.click(confirm);

    expect(await within(dialog).findByTestId("side-chat-delete-conflict-note")).toHaveTextContent(
      "2 new subagents started. Confirm to delete all 3."
    );
    expect(confirm).toHaveTextContent("Confirm delete");
    await user.click(confirm);

    await waitFor(() => expect(mocks.deleteSessionSide).toHaveBeenCalledTimes(2));
    expect(mocks.deleteSessionSide.mock.calls.map(call => call[3])).toEqual([
      { expectedFamilyRevision: `family-${side.id}`, profile: PROFILE },
      { expectedFamilyRevision: "family-grown", profile: PROFILE },
    ]);
    expect(mocks.deleteSessionSide).toHaveBeenLastCalledWith(
      WORKSPACE_ID,
      MAIN_ID,
      side.id,
      { expectedFamilyRevision: "family-grown", profile: PROFILE },
      undefined,
      "local"
    );
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-delete-dialog")).not.toBeInTheDocument()
    );
    await waitFor(() => expect(chat.control?.open).toBe(false));
  });

  it("Should close the delete confirmation for a side chat that is no longer a side chat", async () => {
    const user = userEvent.setup();
    mocks.deleteSessionSide.mockRejectedValue(
      refusal("This session is not a side chat.", "session_not_side")
    );
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await pickAction(user, "side-chat-delete");

    await user.click(await screen.findByTestId("side-chat-delete-confirm"));

    await waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith(
        "This side chat was already promoted or is not a side chat.",
        expect.anything()
      )
    );
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-delete-dialog")).not.toBeInTheDocument()
    );
  });

  // The dialog authorizes what the operator reviewed: a list refresh never swaps the revision.
  it("Should delete the revision the operator reviewed, even after the list refreshed", async () => {
    const user = userEvent.setup();
    const side = sideChatItemFixture({
      id: "sess-frozen",
      name: "Frozen",
      owned_subagent_count: 1,
    });
    mocks.deleteSessionSide.mockRejectedValueOnce(
      refusal("The side chat changed.", "session_side_family_changed")
    );
    const { queryClient } = renderWindow({ sides: [side] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(side.id);
    await pickAction(user, "side-chat-delete");
    const dialog = await screen.findByTestId("side-chat-delete-dialog");
    server.sides = [{ ...side, owned_subagent_count: 2, delete_family_revision: "family-grown" }];
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    expect(within(dialog).getByText("1 deleted")).toBeVisible();

    await user.click(within(dialog).getByTestId("side-chat-delete-confirm"));

    await waitFor(() => expect(mocks.deleteSessionSide).toHaveBeenCalledOnce());
    expect(mocks.deleteSessionSide.mock.calls[0]?.[3]).toEqual({
      expectedFamilyRevision: "family-sess-frozen",
      profile: PROFILE,
    });
    expect(await within(dialog).findByTestId("side-chat-delete-conflict-note")).toHaveTextContent(
      "1 new subagent started. Confirm to delete all 2."
    );
    expect(within(dialog).getByTestId("side-chat-delete-confirm")).toBeEnabled();
  });

  // The Closed popover closes before Delete, so no mounted query rereads the closed list.
  it("Should reread a closed side chat's preview after a family change, then delete it", async () => {
    const user = userEvent.setup();
    const closed = { ...sideChatArchivedFixture, owned_subagent_count: 1 };
    mocks.deleteSessionSide
      .mockImplementationOnce(async () => {
        server.closed = [
          { ...closed, owned_subagent_count: 2, delete_family_revision: "family-closed-grown" },
        ];
        throw refusal("The side chat changed.", "session_side_family_changed");
      })
      .mockImplementationOnce(async () => {
        server.closed = [];
        return {};
      });
    renderWindow({ sides: [sideChatIdleFixture], closed: [closed] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await user.click(screen.getByTestId("side-chat-closed-trigger"));
    const row = await screen.findByTestId(`side-chat-closed-row-${closed.id}`);
    await user.click(within(row).getByRole("button", { name: /^Delete/ }));
    const dialog = await screen.findByTestId("side-chat-delete-dialog");

    await user.click(within(dialog).getByTestId("side-chat-delete-confirm"));

    expect(await within(dialog).findByTestId("side-chat-delete-conflict-note")).toHaveTextContent(
      "1 new subagent started. Confirm to delete all 2."
    );
    await user.click(within(dialog).getByTestId("side-chat-delete-confirm"));
    await waitFor(() => expect(mocks.deleteSessionSide).toHaveBeenCalledTimes(2));
    expect(mocks.deleteSessionSide.mock.calls.map(call => call[3])).toEqual([
      { expectedFamilyRevision: `family-${closed.id}`, profile: PROFILE },
      { expectedFamilyRevision: "family-closed-grown", profile: PROFILE },
    ]);
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-delete-dialog")).not.toBeInTheDocument()
    );
  });

  // A read of the closed list that started before the refusal holds the old revision: the preview
  // comes from a read that starts after it.
  it("Should reread the preview after a family change even while an older read is on its way", async () => {
    const user = userEvent.setup();
    const closed = { ...sideChatArchivedFixture, owned_subagent_count: 1 };
    let holdNextClosedRead = false;
    let releaseOlderRead: () => void = () => {};
    mocks.fetchSessionSides.mockImplementation(
      async (workspace: string, session: string, options: { archived?: boolean } = {}) => {
        if (!options.archived || !holdNextClosedRead)
          return answerSides(workspace, session, options);
        holdNextClosedRead = false;
        const older = { sides: [...server.sides, ...server.closed] };
        return new Promise(resolve => {
          releaseOlderRead = () => resolve(older);
        });
      }
    );
    mocks.deleteSessionSide
      .mockImplementationOnce(async () => {
        server.closed = [
          { ...closed, owned_subagent_count: 2, delete_family_revision: "family-closed-grown" },
        ];
        releaseOlderRead();
        throw refusal("The side chat changed.", "session_side_family_changed");
      })
      .mockImplementationOnce(async () => {
        server.closed = [];
        return {};
      });
    const { queryClient } = renderWindow({ sides: [sideChatIdleFixture], closed: [closed] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await user.click(screen.getByTestId("side-chat-closed-trigger"));
    const row = await screen.findByTestId(`side-chat-closed-row-${closed.id}`);
    const closedReads = mocks.fetchSessionSides.mock.calls.filter(call => call[2]?.archived).length;
    holdNextClosedRead = true;
    void queryClient.invalidateQueries();
    await waitFor(() =>
      expect(
        mocks.fetchSessionSides.mock.calls.filter(call => call[2]?.archived).length
      ).toBeGreaterThan(closedReads)
    );
    await user.click(within(row).getByRole("button", { name: /^Delete/ }));
    const dialog = await screen.findByTestId("side-chat-delete-dialog");

    await user.click(within(dialog).getByTestId("side-chat-delete-confirm"));

    expect(await within(dialog).findByTestId("side-chat-delete-conflict-note")).toHaveTextContent(
      "1 new subagent started. Confirm to delete all 2."
    );
    await user.click(within(dialog).getByTestId("side-chat-delete-confirm"));
    await waitFor(() => expect(mocks.deleteSessionSide).toHaveBeenCalledTimes(2));
    expect(mocks.deleteSessionSide.mock.calls.map(call => call[3])).toEqual([
      { expectedFamilyRevision: `family-${closed.id}`, profile: PROFILE },
      { expectedFamilyRevision: "family-closed-grown", profile: PROFILE },
    ]);
  });

  // A canceled dialog's late reread never changes a dialog opened again for the same side chat.
  it("Should keep a reopened delete confirmation confirmable when a canceled one settles late", async () => {
    const user = userEvent.setup();
    const side = sideChatItemFixture({ id: "sess-again", name: "Again", owned_subagent_count: 1 });
    let failPreview: () => void = () => {};
    let holdNextClosedRead = false;
    mocks.fetchSessionSides.mockImplementation(
      async (workspace: string, session: string, options: { archived?: boolean } = {}) => {
        if (!options.archived || !holdNextClosedRead)
          return answerSides(workspace, session, options);
        holdNextClosedRead = false;
        return new Promise((_resolve, reject) => {
          failPreview = () => reject(new Error("offline"));
        });
      }
    );
    mocks.deleteSessionSide.mockImplementationOnce(async () => {
      holdNextClosedRead = true;
      throw refusal("The side chat changed.", "session_side_family_changed");
    });
    renderWindow({ sides: [side] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(side.id);
    await pickAction(user, "side-chat-delete");
    const first = await screen.findByTestId("side-chat-delete-dialog");
    await user.click(within(first).getByTestId("side-chat-delete-confirm"));
    await waitFor(() => expect(holdNextClosedRead).toBe(false));
    await user.click(within(first).getByRole("button", { name: "Cancel" }));
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-delete-dialog")).not.toBeInTheDocument()
    );

    await pickAction(user, "side-chat-delete");
    const reopened = await screen.findByTestId("side-chat-delete-dialog");
    await act(async () => {
      failPreview();
    });

    expect(within(reopened).getByTestId("side-chat-delete-confirm")).toBeEnabled();
    expect(
      within(reopened).queryByTestId("side-chat-delete-conflict-note")
    ).not.toBeInTheDocument();
  });

  it("Should dismiss a committed delete whose cleanup failed and report the failure", async () => {
    const user = userEvent.setup();
    mocks.deleteSessionSide.mockRejectedValueOnce(
      new SessionSideDeletePartialError(
        "cleanup of sess-sub-2 failed",
        sideChatIdleFixture.id,
        "post_commit_cleanup",
        [sideChatIdleFixture.id],
        "sess-sub-2"
      )
    );
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await pickAction(user, "side-chat-delete");

    await user.click(await screen.findByTestId("side-chat-delete-confirm"));

    await waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith(
        "The side chat was deleted, but some cleanup failed.",
        expect.objectContaining({ description: "cleanup of sess-sub-2 failed" })
      )
    );
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-delete-dialog")).not.toBeInTheDocument()
    );
  });

  it("Should keep the delete confirmation open to retry a rolled-back delete", async () => {
    const user = userEvent.setup();
    mocks.deleteSessionSide
      .mockRejectedValueOnce(
        new SessionSideDeletePartialError(
          "The side chat deletion failed.",
          sideChatIdleFixture.id,
          "rolled_back",
          [],
          sideChatIdleFixture.id
        )
      )
      .mockImplementationOnce(async () => {
        server.sides = [];
        return {};
      });
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await pickAction(user, "side-chat-delete");
    const confirm = await screen.findByTestId("side-chat-delete-confirm");

    await user.click(confirm);

    await waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith(
        "The side chat deletion failed.",
        expect.anything()
      )
    );
    await waitFor(() => expect(confirm).toBeEnabled());
    await user.click(confirm);
    await waitFor(() => expect(mocks.deleteSessionSide).toHaveBeenCalledTimes(2));
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-delete-dialog")).not.toBeInTheDocument()
    );
  });

  // `rollback_failed`: nothing was deleted, but some files were not restored. The dialog says so
  // and offers no ordinary retry until the operator checks the files and opens it again.
  it("Should keep a delete whose file restore failed open with its note and no retry", async () => {
    const user = userEvent.setup();
    mocks.deleteSessionSide.mockRejectedValueOnce(
      new SessionSideDeletePartialError(
        "restore of sess-side failed",
        sideChatIdleFixture.id,
        "rollback_failed",
        [],
        sideChatIdleFixture.id
      )
    );
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await pickAction(user, "side-chat-delete");
    const confirm = await screen.findByTestId("side-chat-delete-confirm");

    await user.click(confirm);

    expect(await screen.findByTestId("side-chat-delete-restore-failed")).toHaveTextContent(
      "Some files could not be restored. The side chat was not deleted. Check the files before you try again."
    );
    expect(confirm).toBeDisabled();
    expect(mocks.toastError).not.toHaveBeenCalled();
    expect(mocks.deleteSessionSide).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      sideChatIdleFixture.id
    );
  });

  // A side chat opened elsewhere while the delete ran is where the panel goes next.
  it("Should move to a side chat listed while a delete ran instead of hiding", async () => {
    const user = userEvent.setup();
    const later = sideChatItemFixture({ id: "sess-later", name: "Opened elsewhere" });
    let finishDelete: () => void = () => {};
    mocks.deleteSessionSide.mockReturnValueOnce(
      new Promise(resolve => {
        finishDelete = () => {
          server.sides = [later];
          resolve({});
        };
      })
    );
    const { queryClient } = renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    await pickAction(user, "side-chat-delete");
    await user.click(await screen.findByTestId("side-chat-delete-confirm"));
    await waitFor(() => expect(mocks.deleteSessionSide).toHaveBeenCalledOnce());
    server.sides = [sideChatIdleFixture, later];
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() => expect(chat.control?.count).toBe(2));

    await act(async () => {
      finishDelete();
    });

    await waitFor(() =>
      expect(screen.getByTestId("side-thread-stub")).toHaveAttribute("data-session", later.id)
    );
    expect(chat.control?.open).toBe(true);
  });

  it("Should list closed side chats and reopen one into the panel", async () => {
    const user = userEvent.setup();
    mocks.unarchiveSession.mockImplementation(async () => {
      server.sides = [{ ...sideChatArchivedFixture, archived_at: null }, sideChatIdleFixture];
      server.closed = [];
      return sidePayload(sideChatArchivedFixture.id);
    });
    renderWindow({ sides: [sideChatIdleFixture], closed: [sideChatArchivedFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    await user.click(screen.getByTestId("side-chat-closed-trigger"));
    const row = await screen.findByTestId(`side-chat-closed-row-${sideChatArchivedFixture.id}`);
    await user.click(within(row).getByRole("button", { name: "Reopen" }));

    await waitFor(() =>
      expect(mocks.unarchiveSession).toHaveBeenCalledWith(
        WORKSPACE_ID,
        sideChatArchivedFixture.id,
        PROFILE,
        undefined,
        "local"
      )
    );
    await waitFor(() =>
      expect(screen.getByTestId("side-thread-stub")).toHaveAttribute(
        "data-session",
        sideChatArchivedFixture.id
      )
    );
  });

  it("Should show a failed closed list with Retry instead of an empty one, then reread it", async () => {
    const user = userEvent.setup();
    let failClosedRead = true;
    mocks.fetchSessionSides.mockImplementation(
      async (workspace: string, session: string, options: { archived?: boolean } = {}) => {
        if (options.archived && failClosedRead) throw new Error("unavailable");
        return answerSides(workspace, session, options);
      }
    );
    renderWindow({ sides: [sideChatIdleFixture], closed: [sideChatArchivedFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    await user.click(screen.getByTestId("side-chat-closed-trigger"));
    const popover = await screen.findByTestId("side-chat-closed-popover");
    expect(await within(popover).findByRole("alert")).toHaveTextContent(
      "Couldn't load side chats."
    );
    expect(within(popover).queryByText("No closed side chats yet.")).not.toBeInTheDocument();

    failClosedRead = false;
    await user.click(within(popover).getByRole("button", { name: "Retry" }));
    expect(
      await within(popover).findByTestId(`side-chat-closed-row-${sideChatArchivedFixture.id}`)
    ).toBeInTheDocument();
  });

  it("Should let a viewer follow side chats without any action, draft or Send to main", async () => {
    const viewer = renderWindow({ sides: [sideChatIdleFixture], readOnly: true });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    const thread = screen.getByTestId("side-thread-stub");
    expect(thread).toHaveAttribute("data-read-only", "true");
    expect(thread).toHaveAttribute("data-send-to-main", "off");
    expect(screen.queryByTestId("side-chat-actions")).not.toBeInTheDocument();
    expect(screen.queryByTestId("side-chat-new")).not.toBeInTheDocument();
    viewer.unmount();

    renderWindow({ sides: [], readOnly: true });
    await sidesLoaded();
    act(() => chat.control?.onToggle());

    const empty = await screen.findByTestId("side-chat-empty");
    expect(empty).toHaveTextContent("No open side chats");
    expect(within(empty).queryByRole("button")).not.toBeInTheDocument();
    expect(screen.queryByTestId("side-chat-new-panel")).not.toBeInTheDocument();
  });

  it("Should offer Send to main from a side chat while the main session takes prompts", async () => {
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    const thread = screen.getByTestId("side-thread-stub");
    expect(thread).toHaveAttribute("data-read-only", "false");
    expect(thread).toHaveAttribute("data-send-to-main", "on");
  });
});

describe("Side chat subagent drill-in", () => {
  it("Should show a delegated subagent with its decisions, open it full, and go back", async () => {
    const user = userEvent.setup();
    const subagent = subagentFixture({ id: "sub-delegated", child_session_id: "sess-child-1" });
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    act(() => chat.store.trigger.sideDrillInOpened({ sideId: sideChatIdleFixture.id, subagent }));

    const body = await screen.findByTestId("side-subagent-drill-in");
    expect(body).toHaveAttribute("data-origin", "delegated");
    expect(screen.getByTestId("subagent-content-stub")).toHaveAttribute("data-decisions", "true");
    expect(screen.getByTestId("side-subagent-stop")).toBeVisible();
    expect(screen.queryByTestId("side-subagent-native-badge")).not.toBeInTheDocument();

    await user.click(screen.getByTestId("side-subagent-open"));
    expect(mocks.openSession).toHaveBeenCalledExactlyOnceWith(
      expect.objectContaining({ sessionId: "sess-child-1", workspaceId: WORKSPACE_ID }),
      { newWindow: false }
    );

    await user.click(screen.getByTestId("side-subagent-back"));
    await waitFor(() =>
      expect(screen.queryByTestId("side-subagent-drill-in")).not.toBeInTheDocument()
    );
    expect(screen.getByTestId("side-thread-stub")).toHaveAttribute(
      "data-session",
      sideChatIdleFixture.id
    );
  });

  it("Should show a provider-native subagent read-only, with no control", async () => {
    const subagent = subagentFixture({
      id: "sub-native",
      origin: "provider_native",
      child_session_id: null,
    });
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    act(() => chat.store.trigger.sideDrillInOpened({ sideId: sideChatIdleFixture.id, subagent }));

    expect(await screen.findByTestId("side-subagent-drill-in")).toHaveAttribute(
      "data-origin",
      "provider_native"
    );
    expect(screen.getByTestId("subagent-content-stub")).toHaveAttribute("data-decisions", "false");
    expect(screen.getByTestId("side-subagent-native-badge")).toBeVisible();
    expect(screen.queryByTestId("side-subagent-stop")).not.toBeInTheDocument();
    expect(screen.queryByTestId("side-subagent-open")).not.toBeInTheDocument();
  });

  // A confirmed absence holds through a reread that fails: only a roster that lists the
  // subagent again brings its controls back.
  it("Should offer no control for a subagent the side chat's roster no longer lists", async () => {
    mocks.fetchSessionSubagents.mockResolvedValue({ subagents: [], next_cursor: null });
    const subagent = subagentFixture({ id: "sub-gone", child_session_id: "sess-child-gone" });
    const { queryClient } = renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    act(() => chat.store.trigger.sideDrillInOpened({ sideId: sideChatIdleFixture.id, subagent }));

    expect(await screen.findByTestId("side-subagent-drill-in")).toBeVisible();
    await waitFor(() => expect(mocks.fetchSessionSubagents).toHaveBeenCalled());
    await waitFor(() => expect(screen.queryByTestId("side-subagent-stop")).not.toBeInTheDocument());
    expect(screen.queryByTestId("side-subagent-open")).not.toBeInTheDocument();
    expect(screen.getByTestId("subagent-content-stub")).toHaveAttribute("data-decisions", "false");

    const reads = mocks.fetchSessionSubagents.mock.calls.length;
    mocks.fetchSessionSubagents.mockRejectedValue(new Error("unavailable"));
    await act(() => queryClient.invalidateQueries());
    await waitFor(() =>
      expect(mocks.fetchSessionSubagents.mock.calls.length).toBeGreaterThan(reads)
    );
    await act(async () => {});
    expect(screen.queryByTestId("side-subagent-stop")).not.toBeInTheDocument();
    expect(screen.queryByTestId("side-subagent-open")).not.toBeInTheDocument();
    expect(screen.getByTestId("subagent-content-stub")).toHaveAttribute("data-decisions", "false");
  });

  it("Should keep Stop pending while a subagent stop runs, and report its failure", async () => {
    const user = userEvent.setup();
    let failStop: () => void = () => {};
    mocks.cancelSubagent.mockReturnValueOnce(
      new Promise((_resolve, reject) => {
        failStop = () => reject(new Error("offline"));
      })
    );
    const subagent = subagentFixture({ id: "sub-delegated", child_session_id: "sess-child-1" });
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    act(() => chat.store.trigger.sideDrillInOpened({ sideId: sideChatIdleFixture.id, subagent }));
    const stop = await screen.findByTestId("side-subagent-stop");

    await user.click(stop);

    await waitFor(() => expect(mocks.cancelSubagent).toHaveBeenCalledOnce());
    expect(stop).toBeDisabled();
    await act(async () => {
      failStop();
    });
    await waitFor(() =>
      expect(mocks.toastError).toHaveBeenCalledWith("Could not stop subagent", expect.anything())
    );
    await waitFor(() => expect(screen.getByTestId("side-subagent-stop")).toBeEnabled());
  });

  it("Should keep a side chat reply unread while a reopened panel shows its drill-in", async () => {
    const user = userEvent.setup();
    const side = { ...sideChatIdleFixture, last_reply_revision: 1 };
    const subagent = subagentFixture({ id: "sub-delegated", child_session_id: "sess-child-1" });
    const { queryClient } = renderWindow({ sides: [side] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(side.id);
    act(() => chat.store.trigger.sideDrillInOpened({ sideId: side.id, subagent }));
    act(() => chat.control?.onToggle());
    server.sides = [{ ...side, last_reply_revision: 2 }];
    await act(async () => {
      await queryClient.invalidateQueries();
    });
    await waitFor(() => expect(chat.control?.unreadCount).toBe(1));

    act(() => chat.control?.onToggle());

    expect(await screen.findByTestId("side-subagent-drill-in")).toBeVisible();
    expect(chat.control?.unreadCount).toBe(1);
    await user.click(screen.getByTestId("side-subagent-back"));
    await waitFor(() => expect(chat.control?.unreadCount).toBe(0));
  });

  it("Should close the drill-in on Escape first, then hide the panel", async () => {
    const subagent = subagentFixture({ id: "sub-delegated", child_session_id: "sess-child-1" });
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);
    act(() => chat.store.trigger.sideDrillInOpened({ sideId: sideChatIdleFixture.id, subagent }));
    const back = await screen.findByTestId("side-subagent-back");

    act(() => back.focus());
    fireEvent.keyDown(back, { key: "Escape" });

    await waitFor(() =>
      expect(screen.queryByTestId("side-subagent-drill-in")).not.toBeInTheDocument()
    );
    expect(chat.control?.open).toBe(true);
    const switcher = screen.getByTestId("side-chat-switcher");
    act(() => switcher.focus());
    fireEvent.keyDown(switcher, { key: "Escape" });
    await waitFor(() => expect(chat.control?.open).toBe(false));
  });
});

describe("Side chat drawer store", () => {
  it("UT-055: Should show one drawer at a time: the side panel and a subagent replace each other", () => {
    const store = sessionWindowDrawerLogic.createStore();
    const subagent = subagentFixture({ id: "sub-1" });

    store.trigger.sideDraftOpened({ draftId: "draft-1" });
    store.trigger.sideDraftEdited({ draftId: "draft-1", text: "kept" });
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("side");

    store.trigger.opened({ subagent, workspaceId: WORKSPACE_ID, trigger: null });
    expect(sessionWindowDrawerKind(store.getSnapshot().context)).toBe("subagent");

    store.trigger.sideShown({});
    const context = store.getSnapshot().context;
    expect(sessionWindowDrawerKind(context)).toBe("side");
    expect(context.selected).toBeNull();
    expect(context.side.view).toEqual({ kind: "draft", draftId: "draft-1" });
    expect(context.side.drafts).toEqual([expect.objectContaining({ id: "draft-1", text: "kept" })]);
  });

  // N-005: a refusal that lands after a subagent or a hide restores the draft but leaves the
  // panel hidden, so the window never shows both drawers.
  it.each([
    ["a subagent opened", "subagent"],
    ["the panel hidden", "none"],
  ] as const)(
    "Should restore the draft on a delayed refusal without reopening the panel after %s",
    (_label, kind) => {
      const store = sessionWindowDrawerLogic.createStore();
      store.trigger.sideDraftOpened({ draftId: "draft-1" });
      store.trigger.sideDraftEdited({ draftId: "draft-1", text: "a question" });
      store.trigger.sideDraftRequested({
        draftId: "draft-1",
        opening: {
          key: "k-1",
          message: "a question",
          request: { idempotency_key: "k-1", message: "a question" },
          error: null,
          edited: false,
        },
      });

      if (kind === "subagent") {
        store.trigger.opened({
          subagent: subagentFixture(),
          workspaceId: WORKSPACE_ID,
          trigger: null,
        });
      } else store.trigger.sideHidden();
      store.trigger.sideDraftFailed({ key: "k-1", error: null });

      const context = store.getSnapshot().context;
      expect(sessionWindowDrawerKind(context)).toBe(kind);
      expect(context.side).toMatchObject({
        open: false,
        view: { kind: "draft", draftId: "draft-1" },
        drafts: [{ id: "draft-1", text: "a question", opening: null }],
      });
    }
  );

  // The first empty list settles a pending panel to a new draft. It keeps the visibility the
  // operator chose while the list loaded, so the window never shows both drawers.
  it.each([
    ["kept open", "side", true],
    ["hidden", "none", false],
    ["replaced by a subagent", "subagent", false],
  ] as const)(
    "Should settle a pending panel %s to a new draft without changing its visibility",
    (label, kind, open) => {
      const store = sessionWindowDrawerLogic.createStore();
      store.trigger.sideShown({ view: { kind: "pending" } });
      if (label === "hidden") store.trigger.sideHidden();
      if (label === "replaced by a subagent") {
        store.trigger.opened({
          subagent: subagentFixture(),
          workspaceId: WORKSPACE_ID,
          trigger: null,
        });
      }

      store.trigger.sidesListed({ ids: [], revisions: {}, draftId: "draft-1" });

      const context = store.getSnapshot().context;
      expect(sessionWindowDrawerKind(context)).toBe(kind);
      expect(context.side).toMatchObject({ open, view: { kind: "draft", draftId: "draft-1" } });
    }
  );

  // The Close and Delete confirmations are drawer store state: the dialogs bind to it, and a
  // settled delete updates the confirmation and the panel in one transition.
  describe("confirmations", () => {
    const reviewed = sideChatItemFixture({ id: "sess-a", name: "A", owned_subagent_count: 1 });
    const other = sideChatItemFixture({ id: "sess-b", name: "B" });

    function confirmingStore() {
      const store = sessionWindowDrawerLogic.createStore();
      store.trigger.sideShown({ view: { kind: "side", id: reviewed.id } });
      store.trigger.sideDeleteConfirmed({ token: "t-1", side: reviewed });
      store.trigger.sideDeleteStarted({ token: "t-1" });
      return store;
    }
    const side = (store: ReturnType<typeof confirmingStore>) => store.getSnapshot().context.side;

    it("Should freeze the reviewed row and block Confirm while the delete runs", () => {
      const store = confirmingStore();

      expect(side(store).deleteConfirm).toEqual({
        token: "t-1",
        side: reviewed,
        confirmedSubagentCount: null,
        ready: false,
        restoreFailed: false,
      });
    });

    it.each([
      ["the reread row", { ...reviewed, owned_subagent_count: 2 }, true],
      ["the reviewed row when the reread failed", null, false],
    ] as const)("Should ask again on a family change against %s", (_label, reread, ready) => {
      const store = confirmingStore();
      store.trigger.sideDeleteSettled({
        token: "t-1",
        side: reviewed,
        outcome: { kind: "changed", side: reread },
        openIds: [reviewed.id, other.id],
      });

      expect(side(store).deleteConfirm).toEqual({
        token: "t-1",
        side: reread ?? reviewed,
        confirmedSubagentCount: 1,
        ready,
        restoreFailed: false,
      });
      expect(side(store).view).toEqual({ kind: "side", id: reviewed.id });
    });

    it("Should allow the same row again after a rolled-back delete", () => {
      const store = confirmingStore();
      store.trigger.sideDeleteSettled({
        token: "t-1",
        side: reviewed,
        outcome: { kind: "failed" },
        openIds: [reviewed.id],
      });

      expect(side(store).deleteConfirm).toMatchObject({ side: reviewed, ready: true });
    });

    it("Should keep the confirmation open and unconfirmable after a failed file restore", () => {
      const store = confirmingStore();
      store.trigger.sideDeleteSettled({
        token: "t-1",
        side: reviewed,
        outcome: { kind: "restore-failed" },
        openIds: [reviewed.id],
      });

      expect(side(store).deleteConfirm).toMatchObject({ ready: false, restoreFailed: true });
    });

    it.each(["deleted", "cleanup-failed"] as const)(
      "Should dismiss the confirmation and leave the side chat once the delete is %s",
      kind => {
        const store = confirmingStore();
        store.trigger.sideDeleteSettled({
          token: "t-1",
          side: reviewed,
          outcome: { kind },
          openIds: [reviewed.id, other.id],
        });

        expect(side(store).deleteConfirm).toBeNull();
        expect(side(store).view).toEqual({ kind: "side", id: other.id });
      }
    );

    it("Should leave a dialog opened again untouched by a delete of a canceled one", () => {
      const store = confirmingStore();
      store.trigger.sideDeleteDismissed();
      store.trigger.sideDeleteConfirmed({ token: "t-2", side: reviewed });
      store.trigger.sideDeleteSettled({
        token: "t-1",
        side: reviewed,
        outcome: { kind: "restore-failed" },
        openIds: [reviewed.id],
      });
      store.trigger.sideDeleteStarted({ token: "t-1" });

      expect(side(store).deleteConfirm).toEqual({
        token: "t-2",
        side: reviewed,
        confirmedSubagentCount: null,
        ready: true,
        restoreFailed: false,
      });
    });

    it("Should dismiss the Close confirmation, or end it when the side chat closes", () => {
      const store = sessionWindowDrawerLogic.createStore();
      store.trigger.sideShown({ view: { kind: "side", id: reviewed.id } });

      store.trigger.sideCloseConfirmed({ id: reviewed.id });
      expect(side(store).closingId).toBe(reviewed.id);
      store.trigger.sideCloseConfirmed({ id: null });
      expect(side(store).closingId).toBeNull();

      store.trigger.sideCloseConfirmed({ id: reviewed.id });
      store.trigger.sideClosed({ id: reviewed.id, openIds: [reviewed.id, other.id] });
      expect(side(store)).toMatchObject({
        closingId: null,
        view: { kind: "side", id: other.id },
      });
    });
  });
});

describe("Side chat close", () => {
  it("UT-061: Should confirm before closing an answering side chat, then archive it with stop", async () => {
    const user = userEvent.setup();
    renderWindow({ sides: [sideChatAnsweringFixture, sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(2));
    await showSide(sideChatAnsweringFixture.id);

    await pickAction(user, "side-chat-close");
    expect(await screen.findByTestId("side-chat-close-dialog")).toHaveTextContent(
      "Stop this side chat and close it?"
    );
    expect(mocks.archiveSession).not.toHaveBeenCalled();
    await user.click(screen.getByTestId("side-chat-close-confirm"));

    await waitFor(() =>
      expect(mocks.archiveSession).toHaveBeenCalledWith(
        WORKSPACE_ID,
        sideChatAnsweringFixture.id,
        PROFILE,
        undefined,
        true,
        undefined,
        "local"
      )
    );
    // The panel moves on to the next most recent side chat.
    await waitFor(() =>
      expect(screen.getByTestId("side-thread-stub")).toHaveAttribute(
        "data-session",
        sideChatIdleFixture.id
      )
    );
  });

  // B-017: the confirmation stays bound to the side chat it opened for.
  it("Should dismiss the close confirmation when its side chat closes elsewhere, archiving nothing", async () => {
    const user = userEvent.setup();
    const { queryClient } = renderWindow({
      sides: [sideChatAnsweringFixture, sideChatIdleFixture],
    });
    await waitFor(() => expect(chat.control?.count).toBe(2));
    await showSide(sideChatAnsweringFixture.id);
    await pickAction(user, "side-chat-close");
    expect(await screen.findByTestId("side-chat-close-dialog")).toBeVisible();

    server.sides = [sideChatIdleFixture];
    await act(async () => {
      await queryClient.invalidateQueries();
    });

    await waitFor(() =>
      expect(screen.getByTestId("side-thread-stub")).toHaveAttribute(
        "data-session",
        sideChatIdleFixture.id
      )
    );
    await waitFor(() =>
      expect(screen.queryByTestId("side-chat-close-dialog")).not.toBeInTheDocument()
    );
    expect(mocks.archiveSession).not.toHaveBeenCalled();
  });

  it("Should confirm before closing a side chat whose subagents still work", async () => {
    const user = userEvent.setup();
    const delegating = {
      ...sideChatIdleFixture,
      subagent_summary: { total: 1, live: 1, failed: 0, attention: 0, most_urgent: "sub-1" },
    };
    renderWindow({ sides: [delegating] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(delegating.id);

    await pickAction(user, "side-chat-close");

    expect(await screen.findByTestId("side-chat-close-dialog")).toBeVisible();
    expect(mocks.archiveSession).not.toHaveBeenCalled();
  });

  it("Should close an idle side chat without asking", async () => {
    const user = userEvent.setup();
    renderWindow({ sides: [sideChatIdleFixture] });
    await waitFor(() => expect(chat.control?.count).toBe(1));
    await showSide(sideChatIdleFixture.id);

    await pickAction(user, "side-chat-close");

    await waitFor(() => expect(mocks.archiveSession).toHaveBeenCalledOnce());
    expect(screen.queryByTestId("side-chat-close-dialog")).not.toBeInTheDocument();
  });
});
