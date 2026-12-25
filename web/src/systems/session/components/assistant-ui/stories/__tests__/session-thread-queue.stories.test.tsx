import { composeStories, setProjectAnnotations } from "@storybook/react-vite";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider, UIProvider, toast } from "@compozy/ui";

import {
  flattenStorybookHandlerGroups,
  storybookSystemHandlerGroups,
  type StorybookHandlerOverrides,
} from "@/storybook/msw";

import { compozyApiMock } from "@/storybook/openapi-msw";
import { clearSessionInputs } from "@/systems/session/adapters/session-input-api";
import { sessionKeys } from "@/systems/session/lib/query-keys";
import { composeQuotedPrompt } from "@/systems/session/lib/session-terminal-quote-prompt";
import { buildTerminalQuote } from "@/systems/terminal/parts";
import { createDeferred } from "@/test/event-recorder";
import { SessionQueueStrip } from "../../../session-queue-strip";
import {
  QUEUE_STORY_ENTRIES,
  QUEUE_STORY_MIXED_ENTRIES,
  queueStoryHandlers,
  queueStorySession,
} from "../session-thread-story-queue";
import * as stories from "../session-thread-queue.stories";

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

// Suite: queue story scenes (task_10 visual readiness for task_03 VC-01..06).
// Invariant: every queue story reaches the contract state it names through the production
// wiring (`useSessionPageControls` → `SessionThread` → `SessionQueueStrip` + composer) against
// the scene's MSW queue — the composer is live (never "Session is not active"), the busy
// controls and the runtime footer are present, and each `play` completes with its assertions.
// Owning layer: session thread stories (portable stories in jsdom). Canonical suite: this file.
// Boundary IN: scene handlers (msw/node). Boundary OUT: rendered strip/composer state.
setProjectAnnotations([
  {
    decorators: [
      Story => (
        <UIProvider>
          <TooltipProvider delay={0}>
            <Story />
          </TooltipProvider>
        </UIProvider>
      ),
    ],
  },
]);

const composed = composeStories(stories);
// Node MSW owns unhandled requests here, including diagnostics with the actual request URL.
const server = setupServer(
  ...flattenStorybookHandlerGroups({ ...storybookSystemHandlerGroups, guard: [] })
);

function storyHandlers(story: { parameters: Record<string, unknown> }) {
  const msw = story.parameters.msw as { handlers?: StorybookHandlerOverrides } | undefined;
  return Object.values(msw?.handlers ?? {}).flat();
}

async function mountStory(Story: (typeof composed)[keyof typeof composed]) {
  server.use(...storyHandlers(Story));
  // The meta loaders run as in Storybook: the session's persisted draft is discarded.
  await Story.load();
  const client = new QueryClient({
    defaultOptions: { mutations: { retry: false }, queries: { retry: false } },
  });
  const view = render(
    <QueryClientProvider client={client}>
      <Story />
    </QueryClientProvider>
  );
  // The composer is live: the session is public, active and mid-turn.
  await waitFor(() =>
    expect(within(view.container).getByLabelText("Session prompt")).not.toHaveAttribute("inert")
  );
  expect(within(view.container).queryByText("Session is not active")).not.toBeInTheDocument();
  await Story.play?.({ canvasElement: view.container });
  return client;
}

// jsdom ships no `ClipboardEvent`; the plays paste the draft (Lexical reads the
// event's `clipboardData`), so the harness gives it the DOM shape browsers have.
class ClipboardEventShim extends Event {
  readonly clipboardData: DataTransfer | null;
  constructor(type: string, init: ClipboardEventInit = {}) {
    super(type, init);
    this.clipboardData = init.clipboardData ?? null;
  }
}

describe("SessionThread queue stories", () => {
  beforeAll(() => server.listen({ onUnhandledFrame: "error" }));
  // Stubs are dropped after every case (`unstubAllGlobals`), so both go in per case.
  beforeEach(() => {
    vi.stubGlobal("scrollTo", vi.fn());
    vi.stubGlobal("ClipboardEvent", ClipboardEventShim);
  });
  afterEach(() => {
    cleanup();
    server.resetHandlers();
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });
  afterAll(() => server.close());

  it("Should render the populated strip with live verbs and the Stop control (VC-01)", async () => {
    await mountStory(composed.Populated);
    expect(await screen.findAllByTestId("composer-queued-prompt-row")).toHaveLength(3);
    expect(screen.getByTestId("composer-queue-count")).toHaveTextContent("3");
    expect(screen.getByTestId("composer-queue-clear")).toBeInTheDocument();
    expect(screen.getAllByTestId("composer-queued-edit")).toHaveLength(3);
    const actions = within(screen.getByRole("group", { name: "Actions for queued message 2" }));
    expect(actions.getByRole("button", { name: "Steer" })).toBeEnabled();
    expect(actions.getByRole("button", { name: "Edit queued message" })).toBeEnabled();
    expect(actions.getByRole("button", { name: "Remove from queue" })).toBeEnabled();
    expect(screen.getByTestId("composer-stop-button")).toBeInTheDocument();
  });

  it("Should open the in-row editor on a parked own row (VC-01 §07)", async () => {
    await mountStory(composed.EditingOwnRow);
    expect(screen.getByTestId("composer-queued-editor")).toHaveValue("Ship it with tests");
  });

  it("Should keep the edit open when Escape only cancels a composition", async () => {
    await mountStory(composed.EditingOwnRow);
    const editor = screen.getByTestId("composer-queued-editor");
    fireEvent.change(editor, { target: { value: "報告" } });
    fireEvent.keyDown(editor, { key: "Escape", isComposing: true });
    expect(editor).toBeInTheDocument();
    expect(editor).toHaveValue("報告");
    fireEvent.keyDown(editor, { key: "Escape" });
    await waitFor(() => expect(editor).not.toBeInTheDocument());
  });

  it("Should preserve the unsaved annotation through a budget hold and allow saving after resume", async () => {
    const user = userEvent.setup();
    const onSaveEdit = vi.fn().mockResolvedValue("replaced");
    const quote = buildTerminalQuote({
      terminalId: "term-4f21c9a03b7e",
      fromLine: 1,
      lines: ["FAIL"],
    });
    const entry = {
      id: "app-entry",
      owner: null,
      position: 1,
      text: composeQuotedPrompt("Review this", quote),
    };
    const strip = (held: boolean) => (
      <UIProvider>
        <SessionQueueStrip
          prompts={[held ? { ...entry, held, heldReason: "daily_budget" } : entry]}
          onSaveEdit={onSaveEdit}
          onRemove={vi.fn()}
          onSteer={vi.fn()}
        />
      </UIProvider>
    );
    const view = render(strip(false));
    await user.click(screen.getByTestId("composer-queued-edit"));
    const editor = screen.getByRole("textbox", { name: "Queued message" });
    expect(editor).toHaveValue("Review this");
    await user.type(editor, " failure");

    view.rerender(strip(true));
    expect(screen.getByTestId("composer-queued-held")).toBeVisible();
    expect(editor).toHaveValue("Review this failure");
    expect(editor).toHaveAttribute("readonly");
    expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
    await user.keyboard("{Control>}{Enter}{/Control}");
    expect(onSaveEdit).not.toHaveBeenCalled();

    view.rerender(strip(false));
    expect(editor).not.toHaveAttribute("readonly");
    expect(editor).toHaveValue("Review this failure");
    await user.click(screen.getByRole("button", { name: "Save" }));
    expect(onSaveEdit).toHaveBeenCalledExactlyOnceWith(entry, "Review this failure");
  });

  it("Should name the reset time on a wake that waits for the provider", async () => {
    await mountStory(composed.ProviderLimit);
    const rows = await screen.findAllByTestId("composer-queued-prompt-row");
    expect(within(rows[0]!).queryByTestId("composer-queued-held")).not.toBeInTheDocument();
    expect(within(rows[1]!).getByTestId("composer-queued-held")).toHaveTextContent(
      "Waits for the provider until Nov 3, 09:00"
    );
  });

  it("Should attribute another actor's rows and drop their verbs (VC-02)", async () => {
    await mountStory(composed.OtherActor);
    const rows = await screen.findAllByTestId("composer-queued-prompt-row");
    expect(rows).toHaveLength(3);
    expect(within(rows[0]!).getByTestId("composer-queued-edit")).toBeInTheDocument();
    expect(within(rows[1]!).queryByTestId("composer-queued-edit")).not.toBeInTheDocument();
    expect(within(rows[1]!).getByTestId("composer-queued-owner")).toHaveTextContent("Reviewer");
    expect(within(rows[2]!).queryByTestId("composer-queued-steer")).not.toBeInTheDocument();
  });

  it("Should name a session message's sender and offer Steer and Remove, never Edit (VC-05, #760)", async () => {
    await mountStory(composed.SessionMessages);
    const rows = await screen.findAllByTestId("composer-queued-prompt-row");
    expect(rows).toHaveLength(4);
    expect(within(rows[0]!).getByTestId("composer-queued-edit")).toBeInTheDocument();
    const sent = rows[1]!;
    expect(sent).toHaveAttribute("data-origin", "session");
    await waitFor(() =>
      expect(within(sent).getByTestId("composer-queued-sender")).toHaveTextContent(
        /From\s*Refactor billing$/
      )
    );
    expect(within(sent).queryByTestId("composer-queued-edit")).not.toBeInTheDocument();
    expect(
      within(sent).getByRole("button", { name: "Steer message from Refactor billing" })
    ).toBeInTheDocument();
    expect(
      within(sent).getByRole("button", { name: "Remove message from Refactor billing" })
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(within(rows[2]!).getByTestId("composer-queued-sender")).toHaveTextContent(
        /From\s*a deleted session$/
      )
    );
    expect(within(rows[3]!).queryByTestId("composer-queued-remove")).not.toBeInTheDocument();
  });

  it("Should revoke a clear confirmation if a different row takes the same position", () => {
    const onClear = vi.fn().mockResolvedValue(undefined);
    const strip = (id: string) => (
      <UIProvider>
        <SessionQueueStrip
          prompts={[{ id, text: "Same text", owner: null, position: 1 }]}
          onClear={onClear}
          onRemove={vi.fn()}
          onSteer={vi.fn()}
        />
      </UIProvider>
    );
    const view = render(strip("entry-a"));
    fireEvent.click(screen.getByTestId("composer-queue-clear"));
    const confirm = screen.getByTestId("composer-queue-clear-confirm-button");
    view.rerender(strip("entry-b"));
    expect(confirm).not.toBeInTheDocument();
    expect(screen.getByTestId("composer-queue-clear")).toBeEnabled();
    view.rerender(strip("entry-a"));
    expect(screen.queryByTestId("composer-queue-clear-confirm")).toBeNull();
    expect(onClear).not.toHaveBeenCalled();
  });

  it("Should refresh a rejected clear and ask for review without retrying the new queue", async () => {
    const warning = vi.spyOn(toast, "warning").mockReturnValue("toast");
    await mountStory(composed.MixedBusy);
    fireEvent.click(await screen.findByTestId("composer-queue-clear"));
    const attempts: (string | null)[] = [];
    server.use(
      compozyApiMock.delete(
        "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue",
        ({ request }) => {
          attempts.push(new URL(request.url).searchParams.get("expected_queued_ids"));
          return HttpResponse.json(
            { code: "queue_changed", error: "Queue changed" },
            { status: 409 }
          );
        }
      ),
      ...queueStoryHandlers({
        entries: QUEUE_STORY_MIXED_ENTRIES.map(entry =>
          entry.id === "inp_operator" ? { id: "new", text: "Check the rollout window" } : entry
        ),
      })
    );
    fireEvent.click(screen.getByTestId("composer-queue-clear-confirm-button"));
    await waitFor(() => expect(screen.getByText("Check the rollout window")).toBeVisible());
    await waitFor(() => expect(screen.getByTestId("composer-queue-clear")).toBeEnabled());
    expect(screen.queryByTestId("composer-queue-clear-confirm")).toBeNull();
    expect(screen.getByTestId("composer-queue-count")).toHaveTextContent("4");
    expect(attempts).toEqual([
      JSON.stringify(["inp_operator", "inp_peer", "inp_wake", "inp_monitor"]),
    ]);
    expect(warning).toHaveBeenCalledWith("The queue changed. Review it before clearing again.");
  });

  it("Should clear only waiting rows and keep the dispatching entry visible", async () => {
    await mountStory(composed.MixedBusy);
    const rows = await screen.findAllByTestId("composer-queued-prompt-row");
    expect(
      rows.map(row => within(row).getByTestId("composer-queued-position").textContent)
    ).toEqual(["#1", "#2", "#3", "#4", "#5"]);
    expect(within(rows[0]!).getByText("Sending…")).toBeVisible();
    expect(within(rows[0]!).queryByRole("button")).toBeNull();
    expect(screen.getAllByTestId("composer-queued-edit")).toHaveLength(1);
    expect(within(rows[1]!).getByTestId("composer-queued-edit")).toBeEnabled();
    expect(within(rows[3]!).getByTestId("composer-queued-owner")).toHaveTextContent("Swarm");
    expect(within(rows[3]!).queryByRole("button")).toBeNull();
    expect(within(rows[4]!).getByTestId("composer-queued-source")).toHaveTextContent("Monitor");
    expect(within(rows[4]!).getByText("3 monitors fired")).toBeVisible();
    expect(within(rows[4]!).getByTestId("composer-queued-held")).toBeVisible();
    expect(screen.getByTestId("composer-queue-count")).toHaveTextContent("4");
    fireEvent.click(screen.getByTestId("composer-queue-clear"));
    expect(screen.getByTestId("composer-queue-clear-confirm")).toHaveTextContent(
      "4 queued items from every source"
    );
    fireEvent.click(screen.getByTestId("composer-queue-clear-confirm-button"));
    await waitFor(() =>
      expect(screen.getAllByTestId("composer-queued-prompt-row")).toHaveLength(1)
    );
    expect(screen.getByTestId("composer-queue-header")).toHaveTextContent("1 sending");
    expect(screen.getByTestId("composer-queued-state")).toHaveTextContent("Sending…");
    expect(screen.queryByTestId("composer-queue-clear")).toBeNull();
  });

  it("Should recover an edit after another client clears its row before Save answers", async () => {
    const client = await mountStory(composed.EditingOwnRow);
    const user = userEvent.setup();
    const draft = screen.getByLabelText("Session prompt");
    await waitFor(async () => {
      await user.click(draft);
      await user.clear(draft);
      await user.paste("Keep this draft");
      expect(draft).toHaveTextContent("Keep this draft");
    });
    const write = vi.spyOn(navigator.clipboard, "writeText").mockResolvedValue(undefined);
    const notice = vi.spyOn(toast, "error");
    const dismiss = vi.spyOn(toast, "dismiss");
    const release = createDeferred<void>();
    let attempts = 0;
    server.use(
      compozyApiMock.put(
        "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue/{queue_entry_id}",
        async () => {
          attempts++;
          await release.promise;
          return HttpResponse.json(
            { code: "entry_terminal", error: "Queue entry canceled" },
            { status: 409 }
          );
        }
      ),
      ...queueStoryHandlers({ entries: QUEUE_STORY_ENTRIES })
    );
    const edit = "Include the migration guide";
    fireEvent.change(screen.getByTestId("composer-queued-editor"), { target: { value: edit } });
    fireEvent.click(screen.getByTestId("composer-queued-edit-save"));
    try {
      await waitFor(() => expect(attempts).toBe(1));
      const workspace = queueStorySession.workspace_id ?? "ws_alpha";
      const session = queueStorySession.id;
      const cleared = await clearSessionInputs(
        workspace,
        session,
        QUEUE_STORY_ENTRIES.map(entry => entry.id)
      );
      expect(cleared.cleared_count).toBe(QUEUE_STORY_ENTRIES.length);
      await act(async () => {
        await client.invalidateQueries({
          queryKey: sessionKeys.inputQueue(workspace, session),
          exact: true,
        });
      });
      await waitFor(() => expect(screen.queryByTestId("composer-queued-prompts")).toBeNull());
      expect(notice).not.toHaveBeenCalled();
    } finally {
      release.resolve();
    }
    await waitFor(() =>
      expect(notice).toHaveBeenCalledExactlyOnceWith(
        "This message is no longer in the queue.",
        expect.objectContaining({ action: expect.objectContaining({ label: "Copy edit" }) })
      )
    );
    expect(attempts).toBe(1);
    expect(write).not.toHaveBeenCalled();
    notice.mock.calls[0]?.[1]?.action?.onClick();
    await waitFor(() => expect(write).toHaveBeenCalledExactlyOnceWith(edit));
    expect(screen.getByLabelText("Session prompt").textContent).toBe("Keep this draft");
    const noticeId = notice.mock.results[0]?.value;
    expect(toast.activeIds()).toContain(noticeId);
    cleanup();
    expect(dismiss).toHaveBeenCalledWith(noticeId);
    expect(toast.activeIds()).not.toContain(noticeId);
  });

  it("Should refuse the edit of a dispatching head entry and hand the text to the composer (VC-03)", async () => {
    await mountStory(composed.DispatchingEditRefused);
    expect(screen.getByTestId("composer-feedback-note")).toHaveAttribute(
      "data-code",
      "entry_dispatching"
    );
    const rows = screen.getAllByTestId("composer-queued-prompt-row");
    expect(within(rows[0]!).getByTestId("composer-queued-state")).toHaveTextContent("Sending…");
    expect(within(rows[0]!).queryByTestId("composer-queued-edit")).not.toBeInTheDocument();
  });

  it("Should keep a lost queue send as the unconfirmed row with Retry (VC-04)", async () => {
    await mountStory(composed.Unconfirmed);
    expect(screen.getByTestId("composer-queued-state")).toHaveTextContent("Not confirmed");
    expect(screen.getByTestId("composer-queued-discard")).toBeInTheDocument();
    expect(screen.getAllByTestId("composer-queued-prompt-row")).toHaveLength(2);
  });

  it("Should resolve the unconfirmed row when Retry replays the same identity (VC-04)", async () => {
    await mountStory(composed.UnconfirmedRetryReplayed);
    expect(screen.queryByTestId("composer-queued-retry")).not.toBeInTheDocument();
    expect(screen.getByTestId("composer-feedback-note")).toHaveTextContent(
      "nothing was sent twice"
    );
  });

  it("Should free the operator cap when removing a held app entry and keep the held notice protected", async () => {
    await mountStory(composed.HeldApp);
    const rows = await screen.findAllByTestId("composer-queued-prompt-row");
    expect(rows).toHaveLength(2);
    const app = within(rows[0]!);
    expect(app.getByTestId("composer-queued-held")).toBeVisible();
    expect(app.queryByTestId("composer-queued-source")).toBeNull();
    expect(app.queryByTestId("composer-queued-owner")).toBeNull();
    expect(app.queryByTestId("composer-queued-edit")).toBeNull();
    expect(app.queryByTestId("composer-queued-steer")).toBeNull();
    expect(screen.getByTestId("composer-queue-full")).toBeVisible();
    expect(screen.getByTestId("composer-enter-hint")).not.toHaveAttribute("data-modifier");
    const notice = within(rows[1]!);
    expect(notice.getByTestId("composer-queued-owner")).toHaveTextContent("Swarm");
    expect(notice.getByTestId("composer-queued-held")).toBeVisible();
    expect(notice.queryByRole("button")).toBeNull();

    fireEvent.click(app.getByRole("button", { name: "Remove from queue" }));
    await waitFor(() =>
      expect(screen.getAllByTestId("composer-queued-prompt-row")).toHaveLength(1)
    );
    expect(screen.getByTestId("composer-queued-owner")).toHaveTextContent("Swarm");
    expect(screen.queryByTestId("composer-queue-full")).toBeNull();
    expect(screen.getByTestId("composer-enter-hint")).toHaveAttribute("data-modifier", "queue");
  });

  it("Should read full at cap and drop the queue affordance (VC-05)", async () => {
    await mountStory(composed.Full);
    expect(await screen.findByTestId("composer-queue-full")).toBeInTheDocument();
    expect(screen.getByTestId("composer-queue-count")).toHaveTextContent("10");
    expect(screen.getByTestId("composer-enter-hint")).toHaveAttribute("data-enter", "steer");
    expect(screen.getByTestId("composer-enter-hint")).not.toHaveTextContent("queue");
  });

  it("Should retain a refused queue draft when a concurrent enqueue fills capacity", async () => {
    await mountStory(composed.FullRefusedDraft);
    expect(screen.getByTestId("composer-feedback-note")).toHaveTextContent("10 of 10");
    expect(screen.getByLabelText("Session prompt")).toHaveTextContent(
      "Also verify the final migration before shipping"
    );
  });

  it("Should ask inline before clearing, clear on confirm, and show the trace (VC-06)", async () => {
    await mountStory(composed.ClearConfirm);
    expect(screen.getByTestId("composer-queue-clear-confirm")).toHaveTextContent("3");
    cleanup();
    server.resetHandlers();

    await mountStory(composed.Cleared);
    expect(screen.queryByTestId("composer-queued-prompts")).not.toBeInTheDocument();
    cleanup();
    server.resetHandlers();

    await mountStory(composed.ClearedTrace);
    // Three same-kind markers cluster into one line carrying the count.
    const trace = await screen.findByTestId("transcript-marker-summary");
    expect(trace).toHaveTextContent("You cleared the queue");
    expect(screen.getByTestId("transcript-marker-notice")).toHaveTextContent("3");
    expect(screen.queryByTestId("composer-queued-prompts")).not.toBeInTheDocument();
  });
});
