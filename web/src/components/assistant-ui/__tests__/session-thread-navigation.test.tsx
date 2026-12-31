import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, onTestFinished, vi } from "vitest";

import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { createDeferred } from "@/test/event-recorder";
import { SessionChatRuntimeProvider } from "@/systems/session/components/session-chat-runtime-provider";
import {
  sessionWindowDrawerLogic,
  type SessionWindowDrawerStore,
} from "@/systems/session/contexts/session-window-drawer-store";
import { subagentRevealStore } from "@/systems/session";
import {
  requestSessionFind,
  sessionFindRequestStore,
} from "@/systems/session/lib/session-find-request";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import type { SessionTranscriptData } from "@/systems/session/lib/session-transcript-query";
import { primarySessionFixture } from "@/systems/session/mocks";
import type { SessionMessage, SessionTranscriptSearchResponse } from "@/systems/session/types";
import { runtimeIdentityFixture } from "@/systems/status/mocks/fixtures";

import { SessionThread } from "../session-thread";
import { FIND_ACTIVE_HIGHLIGHT } from "../hooks/use-session-find-highlights";
import { installFindHighlightRegistry } from "./fixtures/find-highlight-registry";
import * as landing from "../hooks/thread-scroll-landing";

const renderedFolds = vi.hoisted(() => [] as string[]);

// A real fold row that reports each render.
vi.mock("../session-turn-fold-row", async importOriginal => {
  const actual = await importOriginal<typeof import("../session-turn-fold-row")>();
  return {
    ...actual,
    SessionTurnFoldRowView: (props: React.ComponentProps<typeof actual.SessionTurnFoldRowView>) => {
      renderedFolds.push(props.row.id);
      return <actual.SessionTurnFoldRowView {...props} />;
    },
  };
});

vi.mock("sonner", () => ({
  toast: { error: vi.fn(), success: vi.fn(), warning: vi.fn() },
}));

vi.mock("@tanstack/react-router", async importOriginal => {
  const actual = await importOriginal<typeof import("@tanstack/react-router")>();
  return {
    ...actual,
    Link: ({ to, children, ...props }: Record<string, unknown>) => (
      <a href={typeof to === "string" ? to : "#"} {...(props as Record<string, unknown>)}>
        {children as React.ReactNode}
      </a>
    ),
  };
});

// Suite: session thread navigation host (task_08 — S8 find, S9 trail jumps, US-028).
// Invariant: ⌘F opens find only for the focused session window and Esc returns focus to the
// composer; a jump to a match in unloaded history pulls older pages through the transcript
// query's own continuation and then lands the row with the reader owning the viewport; a hit
// the daemon located behind a settled fold (`part_index`/`field`) opens that fold ("opened for
// a match") and the collapsed body holding the field, each hold released by the reader's own
// click; a match without a source opens the turn only and claims no part; the closed fold names
// its located matches; a session opened from a search shows its message with the words found, one
// time, in a window that was closed or open, and the shortcut finds the text as typed again; a file
// or a command of a search has no words, so the session shows its place without Find; the full-history reads refetch when durable history settles, never per
// token delta. A wide pane shows the message trail and reads its outline; an always-on main's
// thread (`messageTrail={false}`, #1303) mounts neither. The transcript column keeps its width when
// the outline answers, so the text does not wrap again under the reader.
// A token of the live turn renders no settled turn, with Find closed or open.
// Owning layer: assistant-ui viewport host + session navigation hooks. Canonical suite: this file.
// Boundary IN: transcript pages / search route (mocked fetch). Boundary OUT: DOM rows + scroll store.
const WORKSPACE_ID = primarySessionFixture.workspace_id!;
const SESSION_ID = primarySessionFixture.id;
const SESSION_PATH = `/api/workspaces/${WORKSPACE_ID}/sessions/${SESSION_ID}`;

type Page = SessionTranscriptData["pages"][number];
type Entry = Page["entries"][number];

function entry(sequence: number, message: SessionMessage): Entry {
  return { message, sequence, start_sequence: sequence };
}

function userMessage(id: string, text: string, turnId: string): SessionMessage {
  return {
    id,
    parts: [
      { state: "done", text, timestamp: "2026-09-06T12:00:00Z", turn_id: turnId, type: "text" },
    ] as unknown as SessionMessage["parts"],
    role: "user",
  } as SessionMessage;
}

function receivedAgentMessage(
  id: string,
  text: string,
  turnId: string,
  peerId = "sess-peer",
  peerTitle = "Peer"
): SessionMessage {
  return {
    id,
    metadata: {
      message_id: id,
      origin: {
        agent_name: "claude",
        hop: 1,
        kind: "session",
        session_id: peerId,
        title_at_send: peerTitle,
        workspace_id: WORKSPACE_ID,
      },
      timestamp: "2026-09-06T12:00:02Z",
      turn_id: turnId,
    },
    parts: [
      { state: "done", text, timestamp: "2026-09-06T12:00:02Z", turn_id: turnId, type: "text" },
    ] as unknown as SessionMessage["parts"],
    role: "user",
  } as unknown as SessionMessage;
}

function workedMessage(id: string, turnId: string): SessionMessage {
  return {
    id,
    parts: [
      {
        input: { command: "go test ./internal/lifecycle -run Lifecycle" },
        output: { raw: { content: "ok" }, title: "Bash", type: "tool_result" },
        state: "output-available",
        timestamp: "2026-09-06T12:00:03Z",
        toolCallId: `${id}-bash`,
        turn_id: turnId,
        type: "tool-Bash",
      },
      {
        input: { file_path: "notes/ação-café.md", query: "ação λ café" },
        output: { raw: { content: "# café\n" }, title: "Read", type: "tool_result" },
        state: "output-available",
        timestamp: "2026-09-06T12:00:05Z",
        toolCallId: `${id}-read`,
        turn_id: turnId,
        type: "tool-Read",
      },
      {
        state: "done",
        text: "Done — the suite is green.",
        timestamp: "2026-09-06T12:00:08Z",
        turn_id: turnId,
        type: "text",
      },
    ] as unknown as SessionMessage["parts"],
    role: "assistant",
  } as SessionMessage;
}

const OLDER_PAGE: Page = {
  cursor: 4,
  entries: [
    entry(1, userMessage("msg-1", "Start with the store package.", "turn-1")),
    entry(2, userMessage("msg-2", "Refactor the lifecycle tests first.", "turn-2")),
    entry(3, workedMessage("msg-3", "turn-2")),
    entry(4, userMessage("msg-4", "Thanks.", "turn-4")),
  ],
  epoch: 1,
  generation: 1,
  has_older: false,
  limit: 200,
  max_sequence: 4,
};

const HEAD_PAGE: Page = {
  cursor: 103,
  entries: [
    entry(100, userMessage("msg-100", "Now the same in the store package.", "turn-100")),
    entry(102, workedMessage("msg-102", "turn-102")),
    entry(103, userMessage("msg-103", "Ship it.", "turn-103")),
  ],
  epoch: 1,
  generation: 1,
  has_older: true,
  limit: 200,
  max_sequence: 103,
  next_before_sequence: 100,
};

const LIFECYCLE_MATCHES: SessionTranscriptSearchResponse = {
  matches: [
    {
      field: "text",
      part_index: 0,
      role: "user",
      sequence: 2,
      snippet: "Refactor the lifecycle tests first.",
      turn_id: "turn-2",
    },
    {
      field: "input",
      part_index: 0,
      role: "assistant",
      sequence: 102,
      snippet: "go test ./internal/lifecycle -run Lifecycle",
      turn_id: "turn-102",
    },
  ],
  truncated: false,
};

/** The Unicode hit the daemon located in a specialized Read tool's raw input (BUG-20260906-find-specialized-tool-field). */
const CAFE_MATCHES: SessionTranscriptSearchResponse = {
  matches: [
    {
      field: "input",
      part_index: 1,
      role: "assistant",
      sequence: 102,
      snippet: "ação λ café",
      turn_id: "turn-102",
    },
  ],
  truncated: false,
};

/** The same hits as an older daemon reports them: the entry only, no part or field. */
const LEGACY_MATCHES: SessionTranscriptSearchResponse = {
  matches: LIFECYCLE_MATCHES.matches.map(
    ({ field: _field, part_index: _index, ...match }) => match
  ),
  truncated: false,
};

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    headers: { "Content-Type": "application/json" },
    status,
  });
}

interface FetchLog {
  olderPageRequests: number;
  outlineRequests?: number;
  outlinePaths?: Set<string>;
  searchModes?: (string | null)[];
  searchRequests: string[];
}

const TRAIL_OUTLINE = {
  entries: [1, 2, 3].map(index => ({
    at: `2026-09-06T14:0${index}:00Z`,
    preview: `Ask ${index}`,
    reply_preview: `Reply ${index}`,
    sequence: index * 10,
    turn_id: `turn-${index}`,
  })),
};

function createFetchMock(
  log: FetchLog,
  search: () => SessionTranscriptSearchResponse,
  olderPage = OLDER_PAGE
) {
  return vi.fn(async (input: RequestInfo | URL) => {
    const url = new URL(
      typeof input === "string" ? input : input instanceof URL ? input : input.url,
      "http://localhost"
    );
    const pathname = url.pathname.replace(/^\/c\/cmp_remote\//, "/");
    if (pathname === "/api/status/identity") return jsonResponse(runtimeIdentityFixture);
    if (pathname === "/api/sessions") return jsonResponse({ sessions: [primarySessionFixture] });
    if (pathname === SESSION_PATH) return jsonResponse({ session: primarySessionFixture });
    if (pathname === `${SESSION_PATH}/transcript`) {
      const before = url.searchParams.get("before_sequence");
      if (before === "100") {
        log.olderPageRequests += 1;
        return jsonResponse(olderPage);
      }
      return jsonResponse(HEAD_PAGE);
    }
    if (pathname === `${SESSION_PATH}/transcript/search`) {
      log.searchRequests.push(url.searchParams.get("q") ?? "");
      log.searchModes?.push(url.searchParams.get("match"));
      return jsonResponse(search());
    }
    if (pathname === `${SESSION_PATH}/transcript/outline`) {
      if (log.outlineRequests === undefined) return jsonResponse({ entries: [] });
      log.outlineRequests += 1;
      log.outlinePaths?.add(url.pathname);
      return jsonResponse(TRAIL_OUTLINE);
    }
    if (pathname === `${SESSION_PATH}/clarifications`) return jsonResponse({ clarifications: [] });
    if (pathname === `${SESSION_PATH}/interactions`) return jsonResponse({ interactions: [] });
    if (pathname === `${SESSION_PATH}/prompt/queue`) return jsonResponse({ inputs: [] });
    throw new Error(`Unhandled fetch in navigation test: ${pathname}`);
  });
}

function renderNavigationThread({
  agentMessages,
  computerId = "local",
  isSessionRunning = false,
  frame,
  page = HEAD_PAGE,
  messageTrail,
}: {
  agentMessages?: SessionWindowDrawerStore | null;
  computerId?: string;
  isSessionRunning?: boolean;
  frame?: { focused: boolean };
  page?: Page;
  messageTrail?: boolean;
} = {}) {
  const queryClient = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  });
  queryClient.setQueryData<SessionTranscriptData>(
    sessionKeys.forComputer(computerId).transcript(WORKSPACE_ID, SESSION_ID),
    {
      pageParams: [undefined],
      pages: [page],
    }
  );
  const thread = (running: boolean) => (
    <ComputerScopeContext value={computerId}>
      <QueryClientProvider client={queryClient}>
        <SessionChatRuntimeProvider
          liveTailEnabled={false}
          sessionId={SESSION_ID}
          workspaceId={WORKSPACE_ID}
        >
          <SessionThread
            agentMessages={agentMessages}
            agentName={primarySessionFixture.agent_name}
            canPrompt
            isSessionRunning={running}
            messageTrail={messageTrail}
            onCancelPrompt={() => {}}
            sessionId={SESSION_ID}
            statusSession={primarySessionFixture}
          />
        </SessionChatRuntimeProvider>
      </QueryClientProvider>
    </ComputerScopeContext>
  );
  const wrap = (running: boolean) =>
    frame ? (
      <section data-slot="os-window-surface" data-focused={frame.focused ? "" : undefined}>
        {thread(running)}
      </section>
    ) : (
      thread(running)
    );
  const view = render(wrap(isSessionRunning));
  return {
    ...view,
    queryClient,
    setRunning: (running: boolean) => view.rerender(wrap(running)),
  };
}

function pressFindShortcut() {
  fireEvent.keyDown(document.body, { ctrlKey: true, key: "f" });
}

/** One token of the live turn, as the live tail writes it: the newest entry is replaced. */
async function streamToken(queryClient: QueryClient, text: string) {
  await act(async () => {
    queryClient.setQueryData<SessionTranscriptData>(
      sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
      data => {
        if (!data) return data;
        const head = data.pages[0]!;
        const last = head.entries[head.entries.length - 1]!;
        return {
          ...data,
          pages: [
            {
              ...head,
              entries: [
                ...head.entries.slice(0, -1),
                { ...last, message: userMessage("msg-103", text, "turn-103") },
              ],
            },
            ...data.pages.slice(1),
          ],
        };
      }
    );
  });
  await screen.findByText(text);
}

describe("SessionThread navigation host", () => {
  let log: FetchLog;
  let searchResponse: SessionTranscriptSearchResponse;

  beforeEach(() => {
    log = { olderPageRequests: 0, searchRequests: [] };
    searchResponse = LIFECYCLE_MATCHES;
    renderedFolds.length = 0;
    vi.stubGlobal(
      "fetch",
      createFetchMock(log, () => searchResponse)
    );
  });

  afterEach(() => {
    const request = subagentRevealStore.getSnapshot().context.request;
    if (request) subagentRevealStore.trigger.settled({ key: request.key });
    const find = sessionFindRequestStore.getSnapshot().context.request;
    if (find) sessionFindRequestStore.trigger.settled({ key: find.key });
    vi.unstubAllGlobals();
  });

  // Invariant: navigation to unloaded native work opens its enclosing fold and nested
  // disclosure, respects manual closure, and can reveal it again. Owner: viewport host.
  it("Should page to native work and reopen its disclosures on repeated navigation", async () => {
    const message = {
      id: "native-turn-2",
      role: "assistant",
      parts: [
        {
          type: "data-compozy-subagent",
          data: {
            turn_id: "native-turn",
            subagent_id: "native-review",
            tool_call_id: "native-tool",
            origin: "provider_native",
          },
        },
        {
          type: "text",
          text: "Native review details",
          state: "done",
          parentToolCallId: "native-tool",
        },
        { type: "text", text: "Review complete", state: "done" },
      ],
    } as unknown as SessionMessage;
    vi.stubGlobal(
      "fetch",
      createFetchMock(log, () => searchResponse, {
        ...OLDER_PAGE,
        entries: [entry(2, message)],
      })
    );
    renderNavigationThread();
    await screen.findByText("Ship it.");
    const reveal = () =>
      act(() =>
        subagentRevealStore.trigger.requested({
          workspaceId: WORKSPACE_ID,
          sessionId: SESSION_ID,
          subagentId: "native-review",
        })
      );
    reveal();
    await waitFor(() => expect(screen.getByText("Native review details")).toBeVisible());
    await waitFor(() => expect(subagentRevealStore.getSnapshot().context.request).toBeNull());
    expect(log.olderPageRequests).toBe(1);
    const card = document.querySelector('[data-subagent-id="native-review"]')!;
    const disclosure = within(card as HTMLElement).getByRole("button");
    fireEvent.click(disclosure);
    expect(screen.getByText("Native review details")).not.toBeVisible();
    reveal();
    await waitFor(() => expect(screen.getByText("Native review details")).toBeVisible());
    await waitFor(() => expect(subagentRevealStore.getSnapshot().context.request).toBeNull());
    expect(log.olderPageRequests).toBe(1);
  });

  it("Should open find for the focused window only and return focus to the composer on Esc", async () => {
    const user = userEvent.setup();
    const { unmount } = renderNavigationThread({ frame: { focused: false } });
    await screen.findByText("Ship it.");
    pressFindShortcut();
    expect(screen.queryByTestId("session-find-bar")).not.toBeInTheDocument();
    unmount();

    renderNavigationThread({ frame: { focused: true } });
    await screen.findByText("Ship it.");
    pressFindShortcut();
    const input = await screen.findByTestId("session-find-input");
    expect(input).toHaveFocus();
    expect(screen.getByTestId("session-find-bar")).toHaveAttribute("data-state", "empty");

    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("session-find-bar")).not.toBeInTheDocument();
    expect(screen.getByTestId("composer-input")).toContainElement(
      document.activeElement as HTMLElement
    );
  });

  it("Should load older history for an unloaded match, land it with the reader owning the viewport, and open the fold behind a work hit", async () => {
    const user = userEvent.setup();
    renderNavigationThread();
    await screen.findByText("Ship it.");
    expect(screen.queryByText("Refactor the lifecycle tests first.")).not.toBeInTheDocument();

    pressFindShortcut();
    await user.type(await screen.findByTestId("session-find-input"), "lifecycle");
    const rows = await screen.findAllByTestId("session-find-match");
    expect(rows).toHaveLength(2);
    // The work hit sits behind the settled fold: the list says so, and so does the fold.
    expect(rows[1]).toHaveAttribute("data-folded", "true");
    const fold = screen.getByRole("button", { name: /Worked for/ });
    expect(fold).toHaveAttribute("aria-expanded", "false");
    expect(screen.getByTestId("turn-fold-note")).toHaveTextContent("1 match inside");

    // Enter → the first match is in unloaded history: the continuation pulls the page, then lands.
    await user.keyboard("{Enter}");
    await waitFor(() => expect(log.olderPageRequests).toBe(1));
    expect(await screen.findByText("Refactor the lifecycle tests first.")).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId("session-find-bar")).toHaveAttribute("data-state", "matches")
    );
    expect(screen.getByTestId("session-find-count")).toHaveTextContent("1 of 2");
    // The reader owns the viewport once the landing scroll runs: the pill offers the way back.
    await waitFor(() =>
      expect(screen.getByTestId("scroll-to-bottom-pill")).toHaveAttribute("data-visible", "true")
    );
    expect(screen.queryByTestId("session-find-jump-error")).not.toBeInTheDocument();

    // Enter → the work hit the daemon located in the tool's input: its fold opens for
    // the match and the tool row's body opens so the matched field is on screen.
    await user.keyboard("{Enter}");
    await waitFor(() => expect(fold).toHaveAttribute("aria-expanded", "true"));
    expect(screen.getByTestId("turn-fold-note")).toHaveTextContent("opened for a match");
    // The settled work group opens for the match and the matched tool's body with it.
    const toolRow = within(fold.parentElement!)
      .getAllByTestId("tool-call-row")
      .find(row => row.dataset.partIndex === "0")!;
    const toolTrigger = toolRow.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]')!;
    expect(toolTrigger).toHaveAttribute("aria-expanded", "true");
    expect(within(toolRow).getByTestId("tool-matched-field")).toHaveAttribute(
      "data-field",
      "input"
    );
    expect(screen.getByTestId("session-find-count")).toHaveTextContent("2 of 2");
    expect(log.olderPageRequests).toBe(1);

    // The reader closes the tool body: only that hold drops; the fold stays open for the match.
    await user.click(toolTrigger);
    await waitFor(() => expect(toolTrigger).toHaveAttribute("aria-expanded", "false"));
    expect(fold).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByTestId("turn-fold-note")).toHaveTextContent("opened for a match");

    // Closing the fold by hand is one click, which releases the jump's hold; the
    // closed fold goes back to naming what find found inside it.
    await user.click(fold);
    await waitFor(() => expect(fold).toHaveAttribute("aria-expanded", "false"));
    expect(screen.getByTestId("turn-fold-note")).toHaveTextContent("1 match inside");
  });

  it("Should open at the message of a search one time, and move an open window to another one", async () => {
    log.searchModes = [];
    act(() =>
      requestSessionFind({ sessionId: SESSION_ID }, { sequence: 2, text: "tests lifecycle" })
    );
    renderNavigationThread();
    expect(await screen.findByText("Refactor the lifecycle tests first.")).toBeInTheDocument();
    expect(log.olderPageRequests).toBe(1);
    expect(log.searchModes).toEqual(["words"]);
    expect(screen.getByTestId("session-find-input")).toHaveValue("tests lifecycle");
    await waitFor(() =>
      expect(screen.getByTestId("session-find-count")).toHaveTextContent("1 of 2")
    );
    expect(sessionFindRequestStore.getSnapshot().context.request).toBeNull();

    act(() => requestSessionFind({ sessionId: SESSION_ID }, { sequence: 102, text: "lifecycle" }));
    await waitFor(() => expect(screen.getByTestId("session-find-input")).toHaveValue("lifecycle"));
    await waitFor(() =>
      expect(screen.getByTestId("session-find-count")).toHaveTextContent("2 of 2")
    );

    // The shortcut keeps the text and finds it as typed.
    pressFindShortcut();
    await waitFor(() => expect(log.searchModes?.at(-1)).toBeNull());
    expect(screen.getByTestId("session-find-input")).toHaveValue("lifecycle");
    expect(log.searchRequests.at(-1)).toBe("lifecycle");
  });

  it("Should open a memory source at its original turn outside the loaded page", async () => {
    const fetchMock = createFetchMock(log, () => searchResponse);
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost");
      if (url.pathname === `${SESSION_PATH}/transcript/outline`) {
        return jsonResponse({ entries: [{ ...TRAIL_OUTLINE.entries[1], sequence: 2 }] });
      }
      return fetchMock(input);
    });
    act(() =>
      requestSessionFind({ sessionId: SESSION_ID }, { sequence: null, turnId: "turn-2", text: "" })
    );
    renderNavigationThread({ messageTrail: false });
    expect(await screen.findByText("Refactor the lifecycle tests first.")).toBeInTheDocument();
    expect(log.olderPageRequests).toBe(1);
    expect(sessionFindRequestStore.getSnapshot().context.request).toBeNull();
    expect(screen.queryByTestId("session-find-input")).not.toBeInTheDocument();
  });

  it("Should open at the last use of a file without Find", async () => {
    act(() => requestSessionFind({ sessionId: SESSION_ID }, { sequence: 2, text: "" }));
    renderNavigationThread();
    expect(await screen.findByText("Refactor the lifecycle tests first.")).toBeInTheDocument();
    expect(log.olderPageRequests).toBe(1);
    expect(sessionFindRequestStore.getSnapshot().context.request).toBeNull();
    expect(screen.queryByTestId("session-find-input")).not.toBeInTheDocument();
  });

  it("Should scroll and mark only the last selected result when tool reads finish out of order", async () => {
    const user = userEvent.setup();
    const highlights = installFindHighlightRegistry();
    const land = vi.spyOn(landing, "landMessageRow");
    onTestFinished(() => {
      land.mockRestore();
    });
    const deferred = createDeferred<Response>();
    const selected = createDeferred<Response>();
    const fallback = createFetchMock(log, () => searchResponse);
    const requested: string[] = [];
    const details = (sequence: number) =>
      jsonResponse({
        entry_id: "msg-" + sequence,
        epoch: 1,
        generation: 1,
        updated_sequence: sequence === 102 ? 105 : sequence,
        part_updated_sequence: sequence,
        part: {
          type: "tool-Read",
          toolCallId: "call-" + sequence,
          state: "output-available",
          input: { file_path: "report.md" },
          output: { type: "tool_result", raw: { content: "ledger hit " + sequence } },
        },
      });
    vi.stubGlobal("fetch", async (input: RequestInfo | URL) => {
      const url = new URL(input instanceof Request ? input.url : String(input), "http://localhost");
      if (!url.pathname.startsWith(SESSION_PATH + "/transcript/tools/")) return fallback(input);
      requested.push(url.pathname);
      return url.pathname.endsWith("call-101") ? deferred.promise : selected.promise;
    });
    const sequences = [101, 102];
    searchResponse = {
      matches: sequences.map(sequence => ({
        field: "output",
        part_index: 0,
        role: "assistant" as const,
        sequence,
        snippet: "ledger hit " + sequence,
        turn_id: "turn-" + sequence,
      })),
      truncated: false,
    };
    const entries = sequences.map(sequence => {
      const message = workedMessage("msg-" + sequence, "turn-" + sequence);
      const parts = [
        {
          ...message.parts[1],
          toolCallId: "call-" + sequence,
          output: undefined,
          details: {
            omitted: true,
            updated_sequence: sequence,
            bytes: 6144,
            outcome: "content",
            expandable: true,
          },
        },
        message.parts[2],
      ] as unknown as SessionMessage["parts"];
      return entry(sequence, { ...message, parts });
    });
    const page = {
      ...HEAD_PAGE,
      entries: [HEAD_PAGE.entries[0]!, ...entries, HEAD_PAGE.entries[2]!],
    };
    const { queryClient } = renderNavigationThread({ page });
    const updateTurn = async (sequence: number) => {
      const text = "Report progress " + sequence;
      const next = page.entries.map(entry => {
        if (entry.start_sequence !== 102) return entry;
        const parts = [
          entry.message.parts[0]!,
          { ...entry.message.parts[1]!, text },
        ] as SessionMessage["parts"];
        return { ...entry, sequence, message: { ...entry.message, parts } };
      });
      await act(async () => {
        queryClient.setQueryData<SessionTranscriptData>(
          sessionKeys.transcript(WORKSPACE_ID, SESSION_ID),
          {
            pageParams: [undefined],
            pages: [{ ...page, entries: next, cursor: sequence, max_sequence: sequence }],
          }
        );
      });
      await screen.findByText(text);
    };
    await screen.findByText("Ship it.");
    pressFindShortcut();
    await user.type(await screen.findByTestId("session-find-input"), "ledger");
    await screen.findAllByTestId("session-find-match");
    await user.keyboard("{Enter}");
    await waitFor(() => expect(requested).toHaveLength(1));
    expect(screen.getByTestId("session-find-count")).toHaveTextContent("1 of 2");
    expect(land).not.toHaveBeenCalled();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(requested).toHaveLength(2));
    await updateTurn(104);
    expect(land).not.toHaveBeenCalled();
    selected.resolve(details(102));
    const field = await screen.findByTestId("tool-matched-field");
    expect(field).toHaveTextContent("ledger hit 102");
    await waitFor(() => expect(land).toHaveBeenCalledTimes(1));
    await updateTurn(106);
    expect(screen.getByTestId("tool-matched-field")).toBe(field);
    await act(async () => {
      deferred.resolve(details(101));
      await deferred.promise;
    });
    await waitFor(() =>
      expect(
        queryClient.isFetching({
          queryKey: [...sessionKeys.detail(WORKSPACE_ID, SESSION_ID), "tool-detail"],
        })
      ).toBe(0)
    );
    expect(requested).toEqual(
      sequences.map(sequence => SESSION_PATH + "/transcript/tools/call-" + sequence)
    );
    expect(land.mock.calls[0]![0].messageId).toBe("msg-102");
    expect(land).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("session-find-count")).toHaveTextContent("2 of 2");
    expect(screen.getByTestId("tool-matched-field")).toHaveTextContent("ledger hit 102");
    await waitFor(() => {
      const active = highlights.get(FIND_ACTIVE_HIGHLIGHT)?.ranges;
      expect(active).toHaveLength(1);
      expect(active?.[0]?.toString()).toBe("ledger");
      expect(
        active?.[0]?.startContainer.parentElement?.closest("[data-message-id]")
      ).toHaveAttribute("data-message-id", "msg-102");
    });
    expect(screen.queryByText(/ledger hit 101/u, { selector: "pre" })).toBeNull();
  });

  it("Should reveal reasoning and tool details inside the same mixed work disclosure", async () => {
    const user = userEvent.setup();
    const message = workedMessage("msg-102", "turn-102");
    message.parts = [
      message.parts[0],
      {
        type: "reasoning",
        state: "done",
        text: "Inspect **café** before continuing.",
        turn_id: "turn-102",
      },
      message.parts[1],
    ] as unknown as SessionMessage["parts"];
    const page = { ...HEAD_PAGE, has_older: false, entries: [entry(102, message)] };
    searchResponse = {
      matches: [
        {
          field: "text",
          part_index: 1,
          role: "assistant",
          sequence: 102,
          snippet: "Inspect café",
          turn_id: "turn-102",
        },
      ],
      truncated: false,
    };
    renderNavigationThread({ page });
    const toggle = await screen.findByRole("button", {
      name: "Ran 1 command · Read ação-café.md · 1 thought",
    });
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    pressFindShortcut();
    await user.type(await screen.findByTestId("session-find-input"), "café");
    await screen.findAllByTestId("session-find-match");
    await user.keyboard("{Enter}");
    await waitFor(() => expect(toggle).toHaveAttribute("aria-expanded", "true"));
    const reasoning = await screen.findByTestId("thinking-content");
    expect(reasoning.querySelector("strong")).toHaveTextContent("café");
    const entries = screen.getByTestId("work-summary-entries");
    expect(
      [...entries.querySelectorAll("[data-part-index]")].map(node =>
        node.getAttribute("data-part-index")
      )
    ).toEqual(["0", "1", "2"]);
    // Search returns one matching field per message. A new query locates the input.
    searchResponse = { ...CAFE_MATCHES, matches: [{ ...CAFE_MATCHES.matches[0]!, part_index: 2 }] };
    await user.clear(screen.getByTestId("session-find-input"));
    await user.type(screen.getByTestId("session-find-input"), "ação");
    await waitFor(() => expect(log.searchRequests).toContain("ação"));
    await user.keyboard("{Enter}");
    expect(await screen.findByTestId("tool-matched-field")).toHaveTextContent("ação λ café");
    await user.click(toggle);
    await waitFor(() => expect(toggle).toHaveAttribute("aria-expanded", "false"));
    expect(screen.queryByTestId("thinking-content")).not.toBeInTheDocument();
    expect(screen.queryByTestId("tool-matched-field")).not.toBeInTheDocument();
  });

  it("Should reveal the matched raw input of a specialized Read tool on the jump (BUG-20260906-find-specialized-tool-field)", async () => {
    const user = userEvent.setup();
    searchResponse = CAFE_MATCHES;
    renderNavigationThread();
    await screen.findByText("Ship it.");
    pressFindShortcut();
    await user.type(await screen.findByTestId("session-find-input"), "café");
    await screen.findAllByTestId("session-find-match");
    const fold = screen.getByRole("button", { name: /Worked for/ });
    expect(screen.getByTestId("turn-fold-note")).toHaveTextContent("1 match inside");

    await user.keyboard("{Enter}");
    await waitFor(() => expect(fold).toHaveAttribute("aria-expanded", "true"));
    const readRow = within(fold.parentElement!)
      .getAllByTestId("tool-call-row")
      .find(row => row.dataset.partIndex === "1")!;
    const trigger = readRow.querySelector<HTMLElement>('[data-slot="tool-call-row-trigger"]')!;
    await waitFor(() => expect(trigger).toHaveAttribute("aria-expanded", "true"));
    // The specialized Read display stays; the matched raw input renders in full beside it.
    expect(within(readRow).getByTestId("read-content")).toHaveTextContent("notes/ação-café.md");
    const matched = within(readRow).getByTestId("tool-matched-field");
    expect(matched).toHaveAttribute("data-field", "input");
    expect(matched).toHaveTextContent("ação λ café");
    // The other tool in the fold is untouched by the reveal.
    const bashRow = within(fold.parentElement!)
      .getAllByTestId("tool-call-row")
      .find(row => row.dataset.partIndex === "0")!;
    expect(within(bashRow).queryByTestId("tool-matched-field")).not.toBeInTheDocument();
    await waitFor(() =>
      expect(screen.getByTestId("session-find-bar")).toHaveAttribute("data-state", "matches")
    );
    expect(screen.queryByTestId("session-find-jump-error")).not.toBeInTheDocument();
    expect(screen.getByTestId("session-find-input")).toHaveFocus();
  });

  it("Should open only the turn for a match without a source and never claim a part or a fold", async () => {
    const user = userEvent.setup();
    searchResponse = LEGACY_MATCHES;
    renderNavigationThread();
    await screen.findByText("Ship it.");
    pressFindShortcut();
    await user.type(await screen.findByTestId("session-find-input"), "lifecycle");
    const rows = await screen.findAllByTestId("session-find-match");
    // Nothing located: no "folded" tag on the list row, no count on the fold.
    expect(rows[1]).not.toHaveAttribute("data-folded");
    expect(screen.queryByTestId("turn-fold-note")).not.toBeInTheDocument();
    const fold = screen.getByRole("button", { name: /Worked for/ });

    await user.click(rows[1]!);
    await waitFor(() => expect(fold).toHaveAttribute("aria-expanded", "true"));
    expect(screen.getByTestId("turn-fold-note")).toHaveTextContent("opened for a match");
    await waitFor(() =>
      expect(screen.getByTestId("session-find-bar")).toHaveAttribute("data-state", "matches")
    );
    expect(screen.queryByTestId("session-find-jump-error")).not.toBeInTheDocument();
    // The turn opened conservatively; both tool bodies stay collapsed and no
    // field is claimed when the result has no source location.
    const toolRows = within(fold.parentElement!).getAllByTestId("tool-call-row");
    expect(toolRows).toHaveLength(2);
    for (const row of toolRows) {
      expect(row.querySelector('[data-slot="tool-call-row-trigger"]')).toHaveAttribute(
        "aria-expanded",
        "false"
      );
    }
    expect(screen.queryByTestId("tool-matched-field")).not.toBeInTheDocument();
    expect(log.olderPageRequests).toBe(0);
  });

  it("Should refetch the full-history search when the turn settles, not on token deltas", async () => {
    const user = userEvent.setup();
    const { queryClient, setRunning } = renderNavigationThread({ isSessionRunning: true });
    await screen.findByText("Ship it.");
    pressFindShortcut();
    await user.type(await screen.findByTestId("session-find-input"), "lifecycle");
    await screen.findAllByTestId("session-find-match");
    expect(log.searchRequests).toEqual(["lifecycle"]);

    // A token delta rewrites the streaming edge in the cache: same entries, no reread.
    await streamToken(queryClient, "Ship it. Now.");
    expect(log.searchRequests).toEqual(["lifecycle"]);

    // The turn settles: durable history changed, the reads refresh once.
    setRunning(false);
    await waitFor(() => expect(log.searchRequests).toEqual(["lifecycle", "lifecycle"]));
    expect(screen.getByTestId("session-find-input")).toHaveFocus();
  });

  // Invariant: a token of the live turn renders the row that it changed. A settled turn above it
  // stays asleep, also while Find names the matches behind its fold.
  it.each([{ find: "closed" }, { find: "open" }])(
    "Should not render a settled turn for a token of the live turn with Find $find",
    async ({ find }) => {
      const { queryClient } = renderNavigationThread({ isSessionRunning: true });
      await screen.findByTestId("turn-fold-row");
      if (find === "open") {
        pressFindShortcut();
        await userEvent.setup().type(await screen.findByTestId("session-find-input"), "lifecycle");
        expect(await screen.findByTestId("turn-fold-note")).toHaveTextContent("1 match inside");
      }
      // The first token lets the work of the opening settle.
      await streamToken(queryClient, "Ship it. No");
      expect(renderedFolds).not.toEqual([]);
      renderedFolds.length = 0;

      await streamToken(queryClient, "Ship it. Now.");
      expect(renderedFolds).toEqual([]);
    }
  );

  /** A pane wide enough for the trail. */
  function stubPaneWidth() {
    const width = vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1200);
    const height = vi.spyOn(HTMLElement.prototype, "clientHeight", "get").mockReturnValue(800);
    onTestFinished(() => {
      width.mockRestore();
      height.mockRestore();
    });
  }

  /** A pane wide enough for the trail, that reports its size as soon as it is observed. */
  function stubWidePane() {
    stubPaneWidth();
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(private readonly callback: ResizeObserverCallback) {}
        observe() {
          this.callback([], this as unknown as ResizeObserver);
        }
        unobserve() {}
        disconnect() {}
      }
    );
  }

  // Invariant: the outline answers after the rows paint, and its answer does not change the width
  // of the column that the reader already reads.
  it.each([
    { case: "two loaded prompts and a trail", entries: HEAD_PAGE.entries, trail: true },
    { case: "one prompt and no trail", entries: HEAD_PAGE.entries.slice(0, 2), trail: false },
  ])("Should keep the transcript column when the outline answers: $case", async testCase => {
    if (testCase.trail) log.outlineRequests = 0;
    const answer = createFetchMock(log, () => searchResponse);
    const outline = createDeferred<void>();
    const outlineAsked = vi.fn();
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = typeof input === "string" || input instanceof URL ? String(input) : input.url;
        if (url.includes("/transcript/outline")) {
          outlineAsked();
          await outline.promise;
        }
        return answer(input);
      })
    );
    stubWidePane();
    const { queryClient } = renderNavigationThread({
      page: { ...HEAD_PAGE, entries: testCase.entries, has_older: false },
    });
    await screen.findByText("Now the same in the store package.");
    await waitFor(() => expect(outlineAsked).toHaveBeenCalled());
    const column = within(screen.getByTestId("chat-view")).getByTestId("thread-content-rail");
    const asPainted = column.className;

    await act(async () => outline.resolve());
    await waitFor(() =>
      expect(
        queryClient.getQueryData(
          sessionKeys.forComputer("local").transcriptOutline(WORKSPACE_ID, SESSION_ID)
        )
      ).toBeDefined()
    );
    if (testCase.trail) {
      expect(await screen.findByTestId("session-message-trail")).toBeInTheDocument();
    } else {
      expect(screen.queryByTestId("session-message-trail")).toBeNull();
    }
    expect(column.className).toBe(asPainted);
  });

  // Invariant: a transcript from the cache paints with its first frame, so the width of the pane
  // is known before an observer reports it. No observer reports in this test.
  it("Should open the trail from the first width of the pane", async () => {
    log.outlineRequests = 0;
    stubPaneWidth();
    renderNavigationThread();

    expect(await screen.findByTestId("session-message-trail")).toBeInTheDocument();
  });

  // Invariant (#1303): the trail and its outline read follow `messageTrail`; on by default.
  // Owner: viewport host.
  it.each([
    { messageTrail: undefined, shown: true, computerId: "local" },
    { messageTrail: undefined, shown: true, computerId: "cmp_remote" },
    { messageTrail: false, shown: false, computerId: "local" },
  ])(
    "Should mount the message trail on $computerId when messageTrail is $messageTrail",
    async ({ messageTrail, shown, computerId }) => {
      log.outlinePaths = new Set();
      log.outlineRequests = 0;
      stubWidePane();
      const { queryClient } = renderNavigationThread({ messageTrail, computerId });
      await screen.findByText("Ship it.");
      if (shown) {
        expect(await screen.findByTestId("session-message-trail")).toBeInTheDocument();
        expect(log.outlineRequests).toBeGreaterThan(0);
        const prefix = computerId === "local" ? "" : `/c/${computerId}`;
        expect(log.outlinePaths).toEqual(new Set([`${prefix}${SESSION_PATH}/transcript/outline`]));

        const key = sessionKeys.forComputer(computerId).transcriptOutline(WORKSPACE_ID, SESSION_ID);
        const pending = createDeferred<void>();
        const deletion = queryClient.getMutationCache().build(queryClient, {
          mutationKey: sessionKeys.deletions(),
          mutationFn: (_target: { id: string; computerId: string }) => pending.promise,
        });
        let completion!: Promise<unknown>;
        await act(async () => {
          completion = deletion.execute({ id: SESSION_ID, computerId }).catch(() => undefined);
        });
        await waitFor(() =>
          expect(queryClient.getQueryCache().find({ queryKey: key })?.isActive()).toBe(false)
        );
        const before = log.outlineRequests;
        await act(async () => {
          await queryClient.invalidateQueries({ queryKey: key });
        });
        expect(log.outlineRequests).toBe(before);
        await act(async () => {
          pending.reject(new Error("Deletion refused"));
          await completion;
        });
        await waitFor(() => expect(log.outlineRequests).toBeGreaterThan(before));
      } else {
        expect(screen.queryByTestId("session-message-trail")).toBeNull();
        expect(log.outlineRequests).toBe(0);
      }
    }
  );

  // Invariant (US-011): a find or global search hit inside a hidden agent message opens the
  // messages drawer on that item with ring and needles, loading older pages first when needed,
  // while keeping focus in the find bar. A hit in visible text stays in the transcript and leaves
  // any open drawer alone.
  it("UT-030: Should open the messages drawer for find and global search hits in hidden agent messages while keeping visible hits in the transcript", async () => {
    const user = userEvent.setup();
    const land = vi.spyOn(landing, "landMessageRow");
    onTestFinished(() => {
      land.mockRestore();
    });

    const agentHeadPage: Page = {
      cursor: 102,
      entries: [
        entry(100, userMessage("msg-100", "Now the same in the store package.", "turn-100")),
        entry(
          101,
          receivedAgentMessage(
            "msg-101",
            "Check the hidden handshake note.",
            "turn-101",
            "sess-peer",
            "Peer"
          )
        ),
        entry(102, userMessage("msg-102", "Keep the handshake visible too.", "turn-102")),
      ],
      epoch: 1,
      generation: 1,
      has_older: true,
      limit: 200,
      max_sequence: 102,
      next_before_sequence: 100,
    };
    const agentOlderPage: Page = {
      cursor: 2,
      entries: [
        entry(1, userMessage("msg-1", "Start the session.", "turn-1")),
        entry(
          2,
          receivedAgentMessage(
            "msg-2",
            "Archive the older relay.",
            "turn-2",
            "sess-peer-old",
            "Archive peer"
          )
        ),
      ],
      epoch: 1,
      generation: 1,
      has_older: false,
      limit: 200,
      max_sequence: 2,
    };

    const baseFetch = createFetchMock(log, () => searchResponse, agentOlderPage);
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof URL ? input : input.url,
          "http://localhost"
        );
        if (
          url.pathname === `${SESSION_PATH}/transcript` &&
          url.searchParams.get("before_sequence") === null
        ) {
          return jsonResponse(agentHeadPage);
        }
        if (
          url.pathname.startsWith(`/api/workspaces/${WORKSPACE_ID}/sessions/`) &&
          url.pathname !== SESSION_PATH &&
          !url.pathname.startsWith(`${SESSION_PATH}/`)
        ) {
          const peerId = url.pathname.split("/").at(-1) ?? "sess-peer";
          return jsonResponse({
            session: { ...primarySessionFixture, id: peerId, name: "Peer" },
          });
        }
        return baseFetch(input);
      })
    );

    const drawerStore = sessionWindowDrawerLogic.createStore();
    searchResponse = {
      matches: [
        {
          field: "text",
          part_index: 0,
          role: "user",
          sequence: 100,
          snippet: "Now the same in the store package.",
          turn_id: "turn-100",
        },
      ],
      truncated: false,
    };
    const { unmount } = renderNavigationThread({
      agentMessages: drawerStore,
      page: agentHeadPage,
    });
    await screen.findByText("Keep the handshake visible too.");

    // Visible text hit does not open the drawer.
    pressFindShortcut();
    const input = await screen.findByTestId("session-find-input");
    await user.type(input, "store");
    await screen.findAllByTestId("session-find-match");
    await user.keyboard("{Enter}");
    await waitFor(() =>
      expect(land).toHaveBeenCalledWith(expect.objectContaining({ messageId: "msg-100" }))
    );
    expect(drawerStore.getSnapshot().context.messages.target).toBeNull();
    expect(input).toHaveFocus();

    // Hidden agent message hit opens the drawer with ring and needles, and keeps focus in Find.
    searchResponse = {
      matches: [
        {
          field: "text",
          part_index: 0,
          role: "user",
          sequence: 101,
          snippet: "Check the hidden handshake note.",
          turn_id: "turn-101",
        },
        {
          field: "text",
          part_index: 0,
          role: "user",
          sequence: 102,
          snippet: "Keep the handshake visible too.",
          turn_id: "turn-102",
        },
      ],
      truncated: false,
    };
    await user.clear(input);
    await user.type(input, "handshake");
    await waitFor(() => expect(screen.getAllByTestId("session-find-match")).toHaveLength(2));
    await user.keyboard("{Enter}");
    await waitFor(() =>
      expect(drawerStore.getSnapshot().context.messages.target).toEqual({
        itemKey: expect.any(String),
        needles: ["handshake"],
        ring: true,
        seq: expect.any(Number),
      })
    );
    const firstJumpState = drawerStore.getSnapshot().context.messages;
    const loadedItemKey = firstJumpState.target!.itemKey;
    const firstJumpSeq = firstJumpState.target!.seq;
    const firstReturnFocus = firstJumpState.returnFocus;
    expect(loadedItemKey.length).toBeGreaterThan(0);
    expect(firstJumpState.visibleKey).toBe(loadedItemKey);
    expect(input).toHaveFocus();
    expect(screen.queryByTestId("session-find-jump-error")).not.toBeInTheDocument();

    // AM-11: Scroll the open drawer to another item B, then edit Find live. Highlight updates
    // must keep the reader's visible item, opener, and jump sequence without scrolling back to A.
    const scrolledItemKey = 'in:["","","sess-peer","msg-scrolled-b"]';
    act(() => drawerStore.trigger.messagesViewed({ itemKey: scrolledItemKey }));
    expect(drawerStore.getSnapshot().context.messages.visibleKey).toBe(scrolledItemKey);

    await user.clear(input);
    await user.type(input, "hidden");
    await waitFor(() =>
      expect(drawerStore.getSnapshot().context.messages.target).toEqual({
        itemKey: loadedItemKey,
        needles: ["hidden"],
        ring: true,
        seq: firstJumpSeq,
      })
    );
    expect(drawerStore.getSnapshot().context.messages.visibleKey).toBe(scrolledItemKey);
    expect(drawerStore.getSnapshot().context.messages.returnFocus).toBe(firstReturnFocus);

    await user.clear(input);
    await user.type(input, "handshake");
    await waitFor(() =>
      expect(drawerStore.getSnapshot().context.messages.target).toEqual({
        itemKey: loadedItemKey,
        needles: ["handshake"],
        ring: true,
        seq: firstJumpSeq,
      })
    );
    expect(drawerStore.getSnapshot().context.messages.visibleKey).toBe(scrolledItemKey);

    // An intentional repeated jump to the same item increments `seq` and moves `visibleKey` back.
    await user.keyboard("{Enter}");
    await waitFor(() => {
      const state = drawerStore.getSnapshot().context.messages;
      expect(state.target).toEqual({
        itemKey: loadedItemKey,
        needles: ["handshake"],
        ring: true,
        seq: expect.any(Number),
      });
      expect(state.target!.seq).toBeGreaterThan(firstJumpSeq);
      expect(state.visibleKey).toBe(loadedItemKey);
    });
    const repeatedJumpState = drawerStore.getSnapshot().context.messages;
    const repeatedJumpSeq = repeatedJumpState.target!.seq;
    const repeatedReturnFocus = repeatedJumpState.returnFocus;

    // Scroll to B again, then step to the next result in visible text: clears highlights without
    // changing `seq`, `visibleKey`, or `returnFocus` (AM-11).
    act(() => drawerStore.trigger.messagesViewed({ itemKey: scrolledItemKey }));
    land.mockClear();
    await user.keyboard("{Enter}");
    await waitFor(() =>
      expect(land).toHaveBeenCalledWith(expect.objectContaining({ messageId: "msg-102" }))
    );
    expect(drawerStore.getSnapshot().context.messages.target).toEqual({
      itemKey: loadedItemKey,
      needles: undefined,
      ring: true,
      seq: repeatedJumpSeq,
    });
    expect(drawerStore.getSnapshot().context.messages.visibleKey).toBe(scrolledItemKey);
    expect(drawerStore.getSnapshot().context.messages.returnFocus).toBe(repeatedReturnFocus);

    // Unloaded hidden agent message loads older history first, then opens the drawer.
    searchResponse = {
      matches: [
        {
          field: "text",
          part_index: 0,
          role: "user",
          origin: { kind: "session", session_id: "sess-peer-old", title_at_send: "Archive peer" },
          sequence: 2,
          snippet: "Archive the older relay.",
          turn_id: "turn-2",
        },
      ],
      truncated: false,
    };
    await user.clear(input);
    await user.type(input, "relay");
    await waitFor(() =>
      expect(screen.getByTestId("session-find-match")).toHaveTextContent("Archive the older relay.")
    );
    expect(log.olderPageRequests).toBe(0);
    const preview = within(screen.getByTestId("session-find-match"));
    expect(preview.getByText("Archive peer")).toBeInTheDocument();
    expect(preview.queryByText("You")).not.toBeInTheDocument();
    await user.keyboard("{Enter}");
    await waitFor(() => expect(log.olderPageRequests).toBe(1));
    await waitFor(() =>
      expect(drawerStore.getSnapshot().context.messages.target).toEqual({
        itemKey: expect.any(String),
        needles: ["relay"],
        ring: true,
        seq: expect.any(Number),
      })
    );
    const unloadedJumpState = drawerStore.getSnapshot().context.messages;
    const unloadedItemKey = unloadedJumpState.target!.itemKey;
    const unloadedJumpSeq = unloadedJumpState.target!.seq;
    const unloadedReturnFocus = unloadedJumpState.returnFocus;
    expect(unloadedItemKey).not.toBe(loadedItemKey);
    expect(unloadedJumpSeq).toBeGreaterThan(repeatedJumpSeq);
    expect(input).toHaveFocus();

    // AM-11: Scroll drawer to B, then close Find with Escape. Keeps the drawer open at B, keeps
    // `seq` and opener unchanged, and clears only the Find highlights.
    act(() => drawerStore.trigger.messagesViewed({ itemKey: scrolledItemKey }));
    await user.keyboard("{Escape}");
    expect(screen.queryByTestId("session-find-bar")).not.toBeInTheDocument();
    expect(drawerStore.getSnapshot().context.messages.target).toEqual({
      itemKey: unloadedItemKey,
      needles: undefined,
      ring: true,
      seq: unloadedJumpSeq,
    });
    expect(drawerStore.getSnapshot().context.messages.visibleKey).toBe(scrolledItemKey);
    expect(drawerStore.getSnapshot().context.messages.returnFocus).toBe(unloadedReturnFocus);
    unmount();

    // Global search jumps through the same path and opens the drawer on the unloaded agent message.
    log.olderPageRequests = 0;
    const globalDrawerStore = sessionWindowDrawerLogic.createStore();
    act(() => requestSessionFind({ sessionId: SESSION_ID }, { sequence: 2, text: "older relay" }));
    renderNavigationThread({
      agentMessages: globalDrawerStore,
      page: agentHeadPage,
    });
    await waitFor(() => expect(log.olderPageRequests).toBe(1));
    await waitFor(() =>
      expect(globalDrawerStore.getSnapshot().context.messages.target).toEqual({
        itemKey: expect.any(String),
        needles: ["older", "relay"],
        ring: true,
        seq: expect.any(Number),
      })
    );
    expect(sessionFindRequestStore.getSnapshot().context.request).toBeNull();
  });

  // Invariant (AM-10 / AM-26): When Find lands on the second mark inside a single tall assistant
  // message, scrollToMessage receives a locator that delegates to the shared `locateMarkAnchor`
  // helper in `thread-scroll-landing.ts` so both Find and drawer navigation use one locator.
  it("AM-10: Should locate the specific agent message mark inside a tall assistant message when Find lands on the second mark", async () => {
    const user = userEvent.setup();
    const land = vi.spyOn(landing, "landMessageRow");
    const locateAnchor = vi.spyOn(landing, "locateMarkAnchor");
    onTestFinished(() => {
      land.mockRestore();
      locateAnchor.mockRestore();
    });

    const tallAssistant = {
      id: "msg-tall",
      metadata: { turn_id: "turn-tall" },
      parts: [
        {
          input: { message: "First mark note", session_id: "sess-peer-a" },
          output: { raw: { message_id: "sent-1", status: "sent" }, type: "tool_result" },
          state: "output-available",
          timestamp: "2026-09-06T12:00:01Z",
          toolCallId: "send-1",
          turn_id: "turn-tall",
          type: "tool-compozy__session_prompt",
        },
        {
          data: {
            message_id: "sent-1",
            mode: "queue",
            state: "sent",
            target_session_id: "sess-peer-a",
            target_workspace_id: WORKSPACE_ID,
            tool_call_id: "send-1",
          },
          id: "part-sent-1",
          timestamp: "2026-09-06T12:00:01Z",
          turn_id: "turn-tall",
          type: "data-compozy-session-message",
        },
        {
          state: "done",
          text: "Separating prose between the two marks.",
          timestamp: "2026-09-06T12:00:02Z",
          turn_id: "turn-tall",
          type: "text",
        },
        {
          input: { message: "Second mark payload deep below", session_id: "sess-peer-b" },
          output: { raw: { message_id: "sent-2", status: "sent" }, type: "tool_result" },
          state: "output-available",
          timestamp: "2026-09-06T12:00:03Z",
          toolCallId: "send-2",
          turn_id: "turn-tall",
          type: "tool-compozy__session_prompt",
        },
        {
          data: {
            message_id: "sent-2",
            mode: "queue",
            state: "sent",
            target_session_id: "sess-peer-b",
            target_workspace_id: WORKSPACE_ID,
            tool_call_id: "send-2",
          },
          id: "part-sent-2",
          timestamp: "2026-09-06T12:00:03Z",
          turn_id: "turn-tall",
          type: "data-compozy-session-message",
        },
      ] as unknown as SessionMessage["parts"],
      role: "assistant",
    } as SessionMessage;

    const tallPage: Page = {
      cursor: 101,
      entries: [
        entry(100, userMessage("msg-100", "Start tall turn.", "turn-tall")),
        entry(101, tallAssistant),
      ],
      epoch: 1,
      generation: 1,
      has_older: false,
      limit: 200,
      max_sequence: 101,
    };

    const baseFetch = createFetchMock(log, () => searchResponse, OLDER_PAGE);
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof URL ? input : input.url,
          "http://localhost"
        );
        if (
          url.pathname === `${SESSION_PATH}/transcript` &&
          url.searchParams.get("before_sequence") === null
        ) {
          return jsonResponse(tallPage);
        }
        if (
          url.pathname.startsWith(`/api/workspaces/${WORKSPACE_ID}/sessions/`) &&
          url.pathname !== SESSION_PATH &&
          !url.pathname.startsWith(`${SESSION_PATH}/`)
        ) {
          const peerId = url.pathname.split("/").at(-1) ?? "sess-peer";
          return jsonResponse({
            session: { ...primarySessionFixture, id: peerId, name: peerId },
          });
        }
        return baseFetch(input);
      })
    );

    searchResponse = {
      matches: [
        {
          field: "input",
          part_index: 3,
          role: "assistant",
          sequence: 101,
          snippet: "Second mark payload deep below",
          turn_id: "turn-tall",
        },
      ],
      truncated: false,
    };

    const drawerStore = sessionWindowDrawerLogic.createStore();
    renderNavigationThread({ agentMessages: drawerStore, page: tallPage });
    await screen.findByText("Separating prose between the two marks.");

    const marks = screen.getAllByTestId("agent-message-mark");
    expect(marks).toHaveLength(2);
    const secondAnchor = JSON.stringify(["msg-tall", "session-message:send-2"]);
    expect(marks[1]).toHaveAttribute("data-anchor", secondAnchor);

    pressFindShortcut();
    const input = await screen.findByTestId("session-find-input");
    await user.type(input, "payload");
    await screen.findAllByTestId("session-find-match");
    await user.keyboard("{Enter}");

    await waitFor(() =>
      expect(land).toHaveBeenCalledWith(expect.objectContaining({ messageId: "msg-tall" }))
    );
    const call = land.mock.calls.find(args => args[0].messageId === "msg-tall")?.[0];
    expect(call?.locate).toBeTypeOf("function");

    const row = document.querySelector<HTMLElement>('[data-message-id="msg-tall"]')!;
    const range = call!.locate!(row);
    expect(locateAnchor).toHaveBeenCalledWith(row, secondAnchor);
    expect(range).not.toBeNull();
    expect(range!.commonAncestorContainer).toBe(marks[1]);
  });

  it("V6: Should show the writing agent's name instead of You in Find results for both locales while keeping operator prompts as You", async () => {
    const user = userEvent.setup();
    const previousLocale = getLocalePreference();
    onTestFinished(() => {
      act(() => {
        setLocalePreference(previousLocale);
      });
    });

    const queueAgentMessage = {
      id: "msg-102",
      metadata: {
        message_id: "msg-102",
        origin: {
          agent_name: "ledger-queue",
          hop: 1,
          kind: "session",
          session_id: "sess-queue",
          workspace_id: WORKSPACE_ID,
        },
        timestamp: "2026-09-06T12:00:03Z",
        turn_id: "turn-102",
      },
      parts: [
        {
          state: "done",
          text: "Queue the amberledger cutoff audit.",
          timestamp: "2026-09-06T12:00:03Z",
          turn_id: "turn-102",
          type: "text",
        },
      ] as unknown as SessionMessage["parts"],
      role: "user",
    } as SessionMessage;

    const page: Page = {
      cursor: 102,
      entries: [
        entry(
          100,
          userMessage("msg-100", "Check amberledger cutoff for the operator.", "turn-100")
        ),
        entry(
          101,
          receivedAgentMessage(
            "msg-101",
            "Include the amberledger cutoff window before Friday night.",
            "turn-101",
            "sess-invoice",
            "Invoice worker"
          )
        ),
        entry(102, queueAgentMessage),
      ],
      epoch: 1,
      generation: 1,
      has_older: false,
      limit: 200,
      max_sequence: 102,
    };

    const baseFetch = createFetchMock(log, () => searchResponse, OLDER_PAGE);
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL) => {
        const url = new URL(
          typeof input === "string" ? input : input instanceof URL ? input : input.url,
          "http://localhost"
        );
        if (
          url.pathname === `${SESSION_PATH}/transcript` &&
          url.searchParams.get("before_sequence") === null
        ) {
          return jsonResponse(page);
        }
        // Matches real daemon `IsOperatorOutlineMessage`: agent-origin messages are absent from outline.
        if (url.pathname === `${SESSION_PATH}/transcript/outline`) {
          return jsonResponse({
            entries: [
              {
                at: "2026-09-06T12:00:00Z",
                preview: "Check amberledger cutoff for the operator.",
                reply_preview: "",
                sequence: 100,
                turn_id: "turn-100",
              },
            ],
          });
        }
        if (url.pathname === `/api/workspaces/${WORKSPACE_ID}/sessions/sess-invoice`) {
          return jsonResponse({
            session: { ...primarySessionFixture, id: "sess-invoice", name: "Invoice worker" },
          });
        }
        if (url.pathname === `/api/workspaces/${WORKSPACE_ID}/sessions/sess-queue`) {
          return jsonResponse({
            session: { ...primarySessionFixture, id: "sess-queue", name: "sess-queue" },
          });
        }
        return baseFetch(input);
      })
    );

    searchResponse = {
      matches: [
        {
          field: "text",
          part_index: 0,
          role: "user",
          sequence: 100,
          snippet: "Check amberledger cutoff for the operator.",
          turn_id: "turn-100",
        },
        {
          field: "text",
          part_index: 0,
          role: "user",
          sequence: 101,
          snippet: "Include the amberledger cutoff window before Friday night.",
          turn_id: "turn-101",
        },
        {
          field: "text",
          part_index: 0,
          role: "user",
          sequence: 102,
          snippet: "Queue the amberledger cutoff audit.",
          turn_id: "turn-102",
        },
      ],
      truncated: false,
    };

    const drawerStore = sessionWindowDrawerLogic.createStore();
    renderNavigationThread({ agentMessages: drawerStore, page });
    await screen.findByText("Check amberledger cutoff for the operator.");

    pressFindShortcut();
    const input = await screen.findByTestId("session-find-input");
    await user.type(input, "amberledger");
    await waitFor(() => expect(screen.getAllByTestId("session-find-match")).toHaveLength(3));

    const enRows = screen.getAllByTestId("session-find-match");
    expect(within(enRows[0]!).getByText("You")).toBeInTheDocument();
    expect(within(enRows[1]!).getByText("Invoice worker")).toBeInTheDocument();
    expect(within(enRows[1]!).queryByText("You")).not.toBeInTheDocument();
    expect(within(enRows[2]!).getByText("Ledger Queue")).toBeInTheDocument();
    expect(within(enRows[2]!).queryByText("You")).not.toBeInTheDocument();

    act(() => {
      setLocalePreference("pt-BR");
    });

    await waitFor(() =>
      expect(
        within(screen.getAllByTestId("session-find-match")[0]!).getByText("Você")
      ).toBeInTheDocument()
    );
    const ptRows = screen.getAllByTestId("session-find-match");
    expect(within(ptRows[1]!).getByText("Invoice worker")).toBeInTheDocument();
    expect(within(ptRows[1]!).queryByText("Você")).not.toBeInTheDocument();
    expect(within(ptRows[2]!).getByText("Ledger Queue")).toBeInTheDocument();
    expect(within(ptRows[2]!).queryByText("Você")).not.toBeInTheDocument();
  });
});
