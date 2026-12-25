import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import { destroyTerminalInstances, type TerminalEngine } from "@compozy/ui";

import { buildTerminalQuote } from "../../lib/terminal-quote";
import { terminalReplayFailedCopy } from "../../lib/terminal-copy";
import { DEV_SERVER_TERMINAL, MAKE_GATE_TERMINAL } from "../../mocks/terminal-fixtures";
import { SESSION_TERMINAL_MAX_ROWS, sessionTerminalRows } from "../../lib/session-terminal-rows";
import { SessionTerminalBlock } from "../session-terminal-block";
import { TerminalExpiredState } from "../terminal-empty-states";
import type { TerminalPaneSelectionActions } from "../terminal-pane";
import { TerminalPipeLogPane } from "../terminal-pipe-log-pane";
import { TerminalQuoteBlock, TerminalSelectionActions } from "../terminal-quote-block";
import {
  silentSocketFactory,
  stubEngineLoader,
  stubTerminalTicketFetch,
} from "./terminal-window-harness";

import {
  createFakeSocketFactory,
  attachedFrame,
  serverOutputFrame,
  serverControlFrame,
} from "../../lib/__tests__/terminal-stream-harness";
import { TERMINAL_SERVER_OP } from "../../lib/terminal-wire";

function stubThrowingEngineLoader(error: Error) {
  return async (): Promise<TerminalEngine> => {
    const engine = await stubEngineLoader();
    return {
      ...engine,
      createTerminal: options => {
        const terminal = engine.createTerminal(options);
        return Object.assign(terminal, {
          write: () => {
            throw error;
          },
        });
      },
    };
  };
}

afterEach(() => destroyTerminalInstances(() => true));

/**
 * Canonical suite for what a selection can become (part of UT-117).
 *
 * Invariant: a selection always leads somewhere. With a conversation open it
 * offers to send; without one it offers to pick or start a conversation, and
 * copying the same sourced block either way. The bytes of the block itself are
 * asserted where the serializer lives.
 */

const QUOTE = buildTerminalQuote({
  terminalId: DEV_SERVER_TERMINAL.id,
  fromLine: 214,
  lines: ["12:41:04 [vite] Internal server error"],
});

describe("TerminalSelectionActions", () => {
  it("Should offer sending to the conversation that is already open", async () => {
    const onSendToConversation = vi.fn();
    const onCopy = vi.fn();
    render(
      <TerminalSelectionActions
        hasActiveSession
        onChooseSession={vi.fn()}
        onCopy={onCopy}
        onSendToConversation={onSendToConversation}
        onStartSession={vi.fn()}
      />
    );

    expect(screen.getByRole("group", { name: "Selection actions" })).toBeInTheDocument();
    expect(screen.queryByRole("menu")).toBeNull();
    expect(screen.queryByRole("menuitem")).toBeNull();

    await userEvent.click(screen.getByRole("button", { name: "Send to conversation" }));
    expect(onSendToConversation).toHaveBeenCalledOnce();

    await userEvent.click(screen.getByRole("button", { name: "Copy" }));
    expect(onCopy).toHaveBeenCalledOnce();
  });

  it("Should offer a way in when no conversation is open", async () => {
    const onChooseSession = vi.fn();
    const onStartSession = vi.fn();
    const onCopy = vi.fn();
    render(
      <TerminalSelectionActions
        hasActiveSession={false}
        onChooseSession={onChooseSession}
        onCopy={onCopy}
        onSendToConversation={vi.fn()}
        onStartSession={onStartSession}
      />
    );

    // Never a dead end: the gesture says what is missing and offers both ways
    // to fix it, with copying as the fallback that always works.
    expect(screen.getByTestId("terminal-selection-actions-no-session")).toBeInTheDocument();
    expect(
      screen.getByRole("group", { name: "Selection actions — no active session" })
    ).toBeInTheDocument();
    expect(screen.queryByRole("menu")).toBeNull();
    expect(screen.queryByRole("menuitem")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Choose a session…" }));
    expect(onChooseSession).toHaveBeenCalledOnce();

    await userEvent.click(screen.getByRole("button", { name: "Start a session with this quote" }));
    expect(onStartSession).toHaveBeenCalledOnce();

    await userEvent.click(screen.getByRole("button", { name: "Copy as quoted block" }));
    expect(onCopy).toHaveBeenCalledOnce();
  });

  it("Should copy the sourced block when the quote is supplied", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    const onCopy = vi.fn();
    render(
      <TerminalSelectionActions
        hasActiveSession={false}
        quote={QUOTE}
        onChooseSession={vi.fn()}
        onCopy={onCopy}
        onSendToConversation={vi.fn()}
        onStartSession={vi.fn()}
      />
    );

    await userEvent.click(screen.getByRole("button", { name: "Copy as quoted block" }));
    expect(writeText).toHaveBeenCalledWith(QUOTE.text);
    expect(onCopy).not.toHaveBeenCalled();
  });
});

describe("SessionTerminalBlock", () => {
  it("Should not let two blocks for the same terminal share one screen", async () => {
    const { container } = render(
      <>
        <SessionTerminalBlock
          blockId="tool-call-1"
          engineLoader={stubEngineLoader}
          preview="first"
          terminalId={DEV_SERVER_TERMINAL.id}
          title="dev server"
        />
        <SessionTerminalBlock
          blockId="tool-call-2"
          engineLoader={stubEngineLoader}
          preview="second"
          terminalId={DEV_SERVER_TERMINAL.id}
          title="dev server"
        />
      </>
    );

    // The same command scrolled past twice is two screens. One emulator between
    // them would move its host node from the first to the second and mix their
    // bytes into one.
    await waitFor(() =>
      expect(container.querySelectorAll("[data-slot='terminal-view']")).toHaveLength(2)
    );
    const grids = container.querySelectorAll("[data-slot='terminal-view']");
    expect(grids[0].firstElementChild).not.toBe(grids[1].firstElementChild);
  });

  it("Should size a recorded screen to its output instead of the emulator default", async () => {
    // Invariant: a short recorded output takes as many rows as it printed (up
    // to the inline cap) — never the emulator's default 24 with the rest empty.
    const resizes: [number, number][] = [];
    const sizingEngineLoader = async (): Promise<TerminalEngine> => {
      const engine = await stubEngineLoader();
      return {
        ...engine,
        createTerminal: options =>
          Object.assign(engine.createTerminal(options), {
            resize: (cols: number, rows: number) => {
              resizes.push([cols, rows]);
            },
          }),
      };
    };
    const longOutput = Array.from({ length: 40 }, (_, line) => `line ${line}`).join("\r\n");
    render(
      <>
        <SessionTerminalBlock
          blockId="tool-call-short"
          engineLoader={sizingEngineLoader}
          exit={{ at: "2026-08-25T12:47:00Z", cause: "exited", code: 0 }}
          preview={"\u001b[32mok\u001b[0m\r\nPASS\r\n"}
          terminalId={MAKE_GATE_TERMINAL.id}
          title="make gate"
        />
        <SessionTerminalBlock
          blockId="tool-call-long"
          engineLoader={sizingEngineLoader}
          preview={longOutput}
          terminalId={DEV_SERVER_TERMINAL.id}
          title="dev server"
        />
      </>
    );

    await waitFor(() => expect(resizes).toHaveLength(2));
    expect(resizes).toEqual(
      expect.arrayContaining([
        [96, 2],
        [96, SESSION_TERMINAL_MAX_ROWS],
      ])
    );
  });

  it("Should keep the screen it streamed when the run ends instead of repainting the record", async () => {
    // Invariant: once a block streamed a live terminal, the recorded preview is
    // older than what is on screen; the exit must not wipe the final screen.
    const restoreFetch = stubTerminalTicketFetch();
    const writes: string[] = [];
    const resizes: number[] = [];
    const recordingEngineLoader = async (): Promise<TerminalEngine> => {
      const engine = await stubEngineLoader();
      return {
        ...engine,
        createTerminal: options =>
          Object.assign(engine.createTerminal(options), {
            write: (data: unknown, callback?: () => void) => {
              writes.push(String(data));
              callback?.();
            },
            resize: (_cols: number, rows: number) => {
              resizes.push(rows);
            },
          }),
      };
    };
    const sockets = createFakeSocketFactory();
    const props = {
      blockId: "tool-call-live",
      engineLoader: recordingEngineLoader,
      preview: "stale recorded preview",
      scope: { workspaceId: "ws-atlas", profile: "work" },
      socketFactory: sockets.factory,
      terminalId: DEV_SERVER_TERMINAL.id,
      title: "dev server",
    };
    const { rerender } = render(<SessionTerminalBlock {...props} />);
    await waitFor(() => expect(resizes).toContain(SESSION_TERMINAL_MAX_ROWS));

    await waitFor(() => expect(sockets.sockets).toHaveLength(1));
    await act(async () => {
      sockets.last().open();
      sockets.last().deliver(attachedFrame());
      sockets.last().deliver(serverOutputFrame("1", "live output"));
    });
    await waitFor(() => expect(writes.length).toBeGreaterThan(0));
    await act(async () => {
      sockets
        .last()
        .deliver(serverControlFrame(TERMINAL_SERVER_OP.resized, { cols: 96, rows: 24 }));
    });
    expect(resizes.at(-1)).toBe(SESSION_TERMINAL_MAX_ROWS);

    rerender(
      <SessionTerminalBlock
        {...props}
        exit={{ at: "2026-08-25T12:52:00Z", cause: "exited", code: 0 }}
      />
    );
    await act(async () => {
      await new Promise(resolve => setTimeout(resolve, 50));
    });

    expect(writes).not.toContain("stale recorded preview");
    expect(resizes.at(-1)).toBe(SESSION_TERMINAL_MAX_ROWS);
    restoreFetch();
  });

  it("Should replay the record when attachment ends before painting any bytes", async () => {
    const restoreFetch = stubTerminalTicketFetch();
    const writes: unknown[] = [];
    const engineLoader = async (): Promise<TerminalEngine> => {
      const engine = await stubEngineLoader();
      return {
        ...engine,
        createTerminal: options =>
          Object.assign(engine.createTerminal(options), {
            write: (data: unknown, callback?: () => void) => {
              writes.push(data);
              callback?.();
            },
          }),
      };
    };
    const props = {
      blockId: "unpainted",
      terminalId: "term",
      title: "command",
      preview: "recorded output",
      scope: { workspaceId: "ws", profile: "default" },
      socketFactory: silentSocketFactory,
      engineLoader,
    };
    const { rerender } = render(<SessionTerminalBlock {...props} />);
    await waitFor(() =>
      expect(screen.getByRole("log", { name: "command — watching" })).toBeInTheDocument()
    );
    rerender(
      <SessionTerminalBlock
        {...props}
        exit={{ at: "2026-10-22T12:00:00Z", cause: "exited", code: 0 }}
      />
    );
    await waitFor(() => expect(writes).toContain("recorded output"));
    restoreFetch();
  });

  it.each([
    ["界".repeat(60), 2],
    ["a".repeat(79) + "\tb", 2],
    ["\u001b]8;;https://example.com/" + "x".repeat(100) + "\u0007link\u001b]8;;\u0007", 1],
    ["e\u0301".repeat(80), 1],
  ])("Should size terminal cells and controls correctly", (output, rows) => {
    expect(sessionTerminalRows(output, 80)).toBe(rows);
  });

  it("Should say a terminal was cleaned up without inventing how long it waited", () => {
    const { rerender } = render(<TerminalExpiredState />);

    // `[terminal].detached_ttl` is configurable and this surface cannot read
    // it, so it says what happened and leaves the number out.
    expect(screen.getByTestId("terminal-expired")).not.toHaveTextContent(/\d+\s*(hours|h)\b/);

    rerender(<TerminalExpiredState idleFor="6 hours" />);
    expect(screen.getByTestId("terminal-expired")).toHaveTextContent(
      "reclaimed after 6 hours without viewers"
    );
    expect(screen.getByTestId("terminal-expired")).not.toHaveTextContent("Nobody was watching");
  });

  it("Should show a write failure on the block and not reject the replay", async () => {
    const unhandled: unknown[] = [];
    const onUnhandled = (event: PromiseRejectionEvent) => {
      unhandled.push(event.reason);
    };
    window.addEventListener("unhandledrejection", onUnhandled);
    render(
      <SessionTerminalBlock
        blockId="tool-call-write-error"
        engineLoader={stubThrowingEngineLoader(new Error("emulator parse failed"))}
        preview="ready"
        terminalId={DEV_SERVER_TERMINAL.id}
        title="dev server"
      />
    );

    expect(await screen.findByRole("status")).toHaveTextContent(terminalReplayFailedCopy());
    expect(unhandled).toEqual([]);
    window.removeEventListener("unhandledrejection", onUnhandled);
  });
});

describe("TerminalQuoteBlock", () => {
  it("Should let the excerpt be taken back out", async () => {
    const onRemove = vi.fn();
    render(<TerminalQuoteBlock onRemove={onRemove} quote={QUOTE} />);

    const block = screen.getByTestId("terminal-quote-block");
    expect(block).toHaveTextContent(DEV_SERVER_TERMINAL.id);
    expect(block).toHaveTextContent("214");

    await userEvent.click(screen.getByRole("button", { name: /remove/i }));

    expect(onRemove).toHaveBeenCalledOnce();
  });

  /**
   * Invariant (#1680): a selection of any size fits in the composer. A large
   * quote mounts collapsed to its source and line count, the chevron toggles
   * the excerpt, and Remove works in both states.
   */
  it("Should mount a large quote collapsed and toggle the excerpt", async () => {
    const lines = Array.from({ length: 500 }, (_, index) => `line ${index + 1}`);
    const onRemove = vi.fn();
    render(
      <TerminalQuoteBlock
        onRemove={onRemove}
        quote={buildTerminalQuote({ terminalId: DEV_SERVER_TERMINAL.id, fromLine: 1, lines })}
      />
    );

    const block = screen.getByTestId("terminal-quote-block");
    expect(block).toHaveTextContent(`${DEV_SERVER_TERMINAL.id} · lines 1–500 · 500 lines`);
    expect(screen.queryByTestId("terminal-quote-lines")).toBeNull();

    const expand = screen.getByRole("button", { name: "Expand quote" });
    expect(expand).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(expand);

    const collapse = screen.getByRole("button", { name: "Collapse quote" });
    expect(collapse).toHaveAttribute("aria-expanded", "true");
    const excerpt = screen.getByTestId("terminal-quote-lines");
    expect(excerpt.children).toHaveLength(500);
    expect(screen.queryByTestId("terminal-quote-line-count")).toBeNull();

    await userEvent.click(collapse);
    expect(screen.queryByTestId("terminal-quote-lines")).toBeNull();
    await userEvent.click(screen.getByRole("button", { name: "Remove quote" }));
    expect(onRemove).toHaveBeenCalledOnce();
  });

  it("Should label an edited error preview without screen line numbers in both locales", () => {
    const previous = getLocalePreference();
    const quote = buildTerminalQuote({
      terminalId: "term-test",
      source: "error_preview",
      lines: ["Exit code 1", "edited detail"],
    });
    try {
      render(<TerminalQuoteBlock onRemove={vi.fn()} quote={quote} />);
      const block = screen.getByTestId("terminal-quote-block");
      expect(block).toHaveTextContent("term-test · Error preview");
      expect(block).not.toHaveTextContent(/lines 1–2|line numbers/i);
      expect(screen.getByRole("region", { name: "Error preview" }).textContent).toBe(
        "Exit code 1\nedited detail"
      );
      act(() => setLocalePreference("pt-BR"));
      expect(block).toHaveTextContent("term-test · Prévia do erro");
      expect(screen.getByRole("region", { name: "Prévia do erro" })).toBeInTheDocument();
    } finally {
      act(() => setLocalePreference(previous));
    }
  });

  it("Should mount a short quote expanded", () => {
    render(<TerminalQuoteBlock onRemove={vi.fn()} quote={QUOTE} />);

    expect(screen.getByRole("button", { name: "Collapse quote" })).toHaveAttribute(
      "aria-expanded",
      "true"
    );
    expect(screen.getByTestId("terminal-quote-lines")).toHaveTextContent(QUOTE.lines[0]);
  });
});

/**
 * Invariant: pipe-log quote actions follow this pane's Selection API — mouse,
 * keyboard, and touch all land on `selectionchange` — and clear when the
 * selection collapses or leaves the pane. Line numbers keep `firstLineNumber`.
 * Owner: `TerminalPipeLogPane`.
 * Canonical suite: this file (what a selection can become).
 */
describe("TerminalPipeLogPane selection", () => {
  const LINE_TEXT = "ok   internal/store  4.021s";

  function selectionActions(
    overrides: Partial<TerminalPaneSelectionActions> = {}
  ): TerminalPaneSelectionActions {
    return {
      hasActiveSession: true,
      onChooseSession: vi.fn(),
      onCopy: vi.fn(),
      onSendToConversation: vi.fn(),
      onStartSession: vi.fn(),
      ...overrides,
    };
  }

  function renderPane(
    actions = selectionActions(),
    terminal = MAKE_GATE_TERMINAL,
    firstLineNumber = 412
  ) {
    render(
      <TerminalPipeLogPane
        firstLineNumber={firstLineNumber}
        lines={[LINE_TEXT, "web:test: 227 passed"]}
        selectionActions={actions}
        terminal={terminal}
      />
    );
    return actions;
  }

  function mockSelection(partial: {
    anchorNode: Node | null;
    focusNode?: Node | null;
    collapsed?: boolean;
    text?: string;
  }) {
    vi.spyOn(window, "getSelection").mockReturnValue({
      isCollapsed: partial.collapsed ?? false,
      anchorNode: partial.anchorNode,
      focusNode: partial.focusNode ?? partial.anchorNode,
      toString: () => partial.text ?? LINE_TEXT,
    } as Selection);
    act(() => {
      document.dispatchEvent(new Event("selectionchange"));
    });
  }

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("Should offer send and copy from a pane selection without a mouseup", async () => {
    const actions = renderPane();
    const line = document.querySelector("[data-line='412']");
    expect(line).not.toBeNull();
    mockSelection({ anchorNode: line });

    expect(await screen.findByRole("group", { name: "Selection actions" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Send to conversation" }));
    expect(actions.onSendToConversation).toHaveBeenCalledWith({
      startLine: 412,
      endLine: 412,
      text: LINE_TEXT,
    });

    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText },
    });
    await userEvent.click(screen.getByRole("button", { name: "Copy" }));
    expect(writeText).toHaveBeenCalledOnce();
    expect(actions.onCopy).not.toHaveBeenCalled();
  });

  it("Should offer choose and start when no conversation is open", async () => {
    const actions = renderPane(selectionActions({ hasActiveSession: false }));
    const line = document.querySelector("[data-line='412']");
    mockSelection({ anchorNode: line });

    await userEvent.click(await screen.findByRole("button", { name: "Choose a session…" }));
    expect(actions.onChooseSession).toHaveBeenCalledWith({
      startLine: 412,
      endLine: 412,
      text: LINE_TEXT,
    });
    await userEvent.click(screen.getByRole("button", { name: "Start a session with this quote" }));
    expect(actions.onStartSession).toHaveBeenCalledWith({
      startLine: 412,
      endLine: 412,
      text: LINE_TEXT,
    });
  });

  it("Should clear actions when the selection collapses or leaves the pane", async () => {
    renderPane();
    const line = document.querySelector("[data-line='412']");
    mockSelection({ anchorNode: line });
    expect(await screen.findByRole("group", { name: "Selection actions" })).toBeInTheDocument();

    mockSelection({ anchorNode: line, collapsed: true });
    await waitFor(() => {
      expect(screen.queryByRole("group", { name: "Selection actions" })).toBeNull();
    });

    mockSelection({ anchorNode: line });
    expect(await screen.findByRole("group", { name: "Selection actions" })).toBeInTheDocument();

    mockSelection({ anchorNode: document.body, focusNode: document.body, text: "outside" });
    await waitFor(() => {
      expect(screen.queryByRole("group", { name: "Selection actions" })).toBeNull();
    });
  });

  it("Should not leak actions to another pipe pane", async () => {
    const first = selectionActions();
    const second = selectionActions();
    render(
      <>
        <TerminalPipeLogPane
          firstLineNumber={412}
          lines={[LINE_TEXT]}
          selectionActions={first}
          terminal={MAKE_GATE_TERMINAL}
        />
        <TerminalPipeLogPane
          firstLineNumber={10}
          lines={["other pane"]}
          selectionActions={second}
          terminal={DEV_SERVER_TERMINAL}
        />
      </>
    );
    const line = document.querySelector(
      `[data-testid="terminal-pipe-pane-${MAKE_GATE_TERMINAL.id}"] [data-line='412']`
    );
    mockSelection({ anchorNode: line });

    expect(await screen.findByRole("group", { name: "Selection actions" })).toBeInTheDocument();
    expect(screen.getAllByRole("group", { name: "Selection actions" })).toHaveLength(1);
    expect(
      screen.getByTestId(`terminal-pipe-pane-${DEV_SERVER_TERMINAL.id}`)
    ).not.toHaveTextContent("Send to conversation");
  });

  it("Should remove the selectionchange listener on unmount", () => {
    const add = vi.spyOn(document, "addEventListener");
    const remove = vi.spyOn(document, "removeEventListener");
    const { unmount } = render(
      <TerminalPipeLogPane
        firstLineNumber={412}
        lines={[LINE_TEXT]}
        selectionActions={selectionActions()}
        terminal={MAKE_GATE_TERMINAL}
      />
    );
    const listener = add.mock.calls.find(call => call[0] === "selectionchange")?.[1];
    expect(listener).toEqual(expect.any(Function));
    unmount();
    expect(remove).toHaveBeenCalledWith("selectionchange", listener);
  });
});
