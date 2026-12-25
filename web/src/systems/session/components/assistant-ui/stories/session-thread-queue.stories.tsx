import type { Meta, StoryObj } from "@storybook/react-vite";
import { expect, fireEvent, fn, userEvent, waitFor, within } from "storybook/test";

import { Toaster } from "@compozy/ui";

import { SessionThread } from "@/components/assistant-ui/session-thread";
import { useSessionPageControls } from "@/hooks/routes/use-session-page-controls";
import { storybookMswParameters } from "@/storybook/msw";
import { SessionChatRuntimeProvider } from "@/systems/session/components/session-chat-runtime-provider";
import { SessionPromptRuntimeSelector } from "@/systems/session/components/session-prompt-runtime-selector";
import { SessionPromptRuntimeProvider } from "@/systems/session/contexts/session-prompt-runtime-context";
import type { SubagentNavigation } from "@/systems/session/contexts/session-subagents-context-value";
import { resetSessionPromptRecovery } from "@/systems/session/lib/session-prompt-recovery";
import { canPromptSession } from "@/systems/session/lib/session-running";
import { primarySessionFixture } from "@/systems/session/mocks";
import { sessionStore } from "@/systems/session/stores/session-store";

import {
  QUEUE_STORY_CAP,
  QUEUE_STORY_ENTRIES,
  QUEUE_STORY_FULL_ENTRIES,
  QUEUE_STORY_MIXED_ENTRIES,
  QUEUE_STORY_OTHER_ACTOR_ENTRIES,
  QUEUE_STORY_SESSION_MESSAGE_ENTRIES,
  queueStoryClearedTranscript,
  queueStoryHandlers,
  type QueueStorySceneOptions,
  queueStorySession,
  sessionOrigin,
} from "./session-thread-story-queue";

const storyWorkspaceId = primarySessionFixture.workspace_id ?? "ws_alpha";

/**
 * The production wiring, as the session window composes it: the page-controls
 * hook owns the queue read model, the busy-send gate, the unconfirmed sends and
 * every mutation; the thread renders what it says. Nothing here is a stand-in.
 */
function QueueStoryHost({ navigation }: { navigation?: SubagentNavigation }) {
  const controls = useSessionPageControls(queueStorySession.id, queueStorySession, {
    workspaceId: storyWorkspaceId,
  });
  return (
    <SessionThread
      subagentNavigation={navigation}
      sessionId={queueStorySession.id}
      workspaceId={storyWorkspaceId}
      agentName={queueStorySession.agent_name}
      sessionState={queueStorySession.state}
      statusSession={queueStorySession}
      canPrompt={controls.canPrompt}
      onCancelPrompt={controls.handleCancelPrompt}
      onQueuePrompt={controls.handleQueuePrompt}
      onSteerPrompt={controls.handleSteerPrompt}
      isBusyInputPending={controls.isBusyInputPending}
      isSessionRunning={controls.isSessionRunning}
      stopPhase={controls.stopPhase}
      allowBusyInput={controls.allowBusyInput}
      busyInputDefaultMode={controls.busyInputDefaultMode}
      queuedPrompts={controls.queuedPrompts}
      onRemoveQueuedPrompt={controls.handleRemoveQueuedPrompt}
      onReplaceQueuedPrompt={controls.handleReplaceQueuedPrompt}
      onSteerQueuedPrompt={controls.handleSteerQueuedPrompt}
      onClearQueue={controls.handleClearQueue}
      queueCap={controls.queueCap}
      unconfirmedSends={controls.unconfirmedSends}
      onRetryUnconfirmedSend={controls.handleRetryUnconfirmedSend}
      onDiscardUnconfirmedSend={controls.handleDiscardUnconfirmedSend}
      runtimeControl={<SessionPromptRuntimeSelector canPrompt={controls.canPrompt} />}
    />
  );
}

function scene(options: QueueStorySceneOptions) {
  return storybookMswParameters({ session: queueStoryHandlers(options) });
}

/**
 * Puts a draft into the Lexical composer as one paste (one editor update, no
 * per-keystroke races), retried until the draft reads back: the editor's
 * plugins register a beat after mount, and an edit that lands early is dropped.
 */
async function typeIntoComposer(canvas: ReturnType<typeof within>, text: string) {
  const input = await canvas.findByLabelText("Session prompt");
  await waitFor(async () => {
    await userEvent.click(input);
    await userEvent.clear(input);
    await userEvent.paste(text);
    await expect(input).toHaveTextContent(text);
  });
}

/**
 * Queues the draft the way the operator does while a turn runs: this session's follow-up
 * default is steer, so the modifier with Enter queues it (US-003.AC-3).
 */
async function queueFromComposer() {
  await userEvent.keyboard("{Control>}{Enter}{/Control}");
}

/**
 * Queue strip (S2, task_03 VC-01..06) inside the artboard's 860×560 session
 * window body: real `SessionQueueStrip` + composer over an MSW queue that
 * answers every verb. Each story is one contract state, reached either on load
 * or through the interaction its `play` performs.
 */
const meta: Meta<typeof QueueStoryHost> = {
  title: "systems/session/components/assistant-ui/SessionThread/Queue",
  component: QueueStoryHost,
  parameters: {
    layout: "centered",
    docs: {
      description: {
        component:
          "The strip fuses onto the composer top: a header with the count and the only Clear all, one 32px row per entry (mono position, owner attribution for another actor, one-line preview, Steer / edit / remove), a dispatching head row (“Sending…”, verbs absent), the client-local unconfirmed row with Retry, the full header at cap (the screen-reader ⌘⏎ queue hint absent), and the inline clear confirmation. Every button runs the production handler against the story's MSW queue.",
      },
    },
  },
  // Drafts and unconfirmed sends persist per session across stories in one browser;
  // each scene starts with the composer the way its contract shows it: empty.
  loaders: [
    () => {
      resetSessionPromptRecovery();
      sessionStore.trigger.composerDraftDiscarded({ sessionId: queueStorySession.id });
      return {};
    },
  ],
  decorators: [
    // The session window's own provider stack (`session-window-view.tsx`): the
    // prompt-runtime provider for the composer footer, then the chat runtime.
    (Story, { parameters }) => (
      <SessionPromptRuntimeProvider
        canPrompt={canPromptSession(queueStorySession)}
        session={queueStorySession}
      >
        <SessionChatRuntimeProvider sessionId={queueStorySession.id} workspaceId={storyWorkspaceId}>
          <div
            className="flex h-[560px] w-[860px] max-w-[calc(100vw-2rem)] flex-col overflow-hidden rounded-lg border border-line bg-canvas shadow-elevated"
            style={{ width: parameters.queueWidth }}
            data-testid="queue-story-window"
          >
            <Story />
          </div>
        </SessionChatRuntimeProvider>
      </SessionPromptRuntimeProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj<typeof meta>;

/** VC-01 — three of the operator's own follow-ups, ordered as they will run; every verb live. */
export const Populated: Story = {
  parameters: scene({ entries: QUEUE_STORY_ENTRIES }),
};

/** VC-01 (§07) — Edit on a parked own row turns the row into the in-row editor; Save replaces atomically. */
export const EditingOwnRow: Story = {
  parameters: scene({ entries: QUEUE_STORY_ENTRIES }),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const [edit] = await canvas.findAllByTestId("composer-queued-edit");
    await userEvent.click(edit!);
    await expect(await canvas.findByTestId("composer-queued-editor")).toBeVisible();
  },
};

/** Change the queued text and save. A competing clear leaves the edit available through Copy edit. */
export const ClearedWhileEditing: Story = {
  parameters: scene({ entries: QUEUE_STORY_ENTRIES.slice(0, 1), replace: "entry_terminal" }),
  render: () => (
    <>
      <QueueStoryHost />
      <Toaster position="top-right" offset={{ top: "3rem", right: "0.75rem" }} />
    </>
  ),
};

/** VC-02 — agent-owned entries carry actor names and omit mutation controls. */
export const OtherActor: Story = {
  parameters: scene({ entries: QUEUE_STORY_OTHER_ACTOR_ENTRIES }),
};

/**
 * Agent collaboration VC-05 — a mixed queue: the operator's row keeps every
 * verb; a message another session sent shows its sender ("From {title}", or "a
 * deleted session") and offers Steer and Remove, never Edit; another actor's row keeps none.
 */
export const SessionMessages: Story = {
  parameters: scene({ entries: QUEUE_STORY_SESSION_MESSAGE_ENTRIES }),
};

const longSender = {
  ...primarySessionFixture,
  id: "sess-9d037589c4e241de",
  agent_name: "claude",
  name: "Review billing retry limits for scheduled jobs and failed invoice deliveries",
};
const openSender = fn();

/** A short recorded title resolves to a longer, navigable name in a narrow session. */
export const LongSender: Story = {
  tags: ["play-fn"],
  parameters: {
    queueWidth: 390,
    ...scene({
      peer: longSender,
      entries: [
        {
          id: "inp_billing",
          origin: sessionOrigin(longSender.id, "Review billing"),
          text: "Does each retry count against the job budget?",
        },
      ],
    }),
  },
  render: () => <QueueStoryHost navigation={{ openSession: openSender }} />,
  play: async ({ canvasElement }) => {
    openSender.mockClear();
    const canvas = within(canvasElement);
    const link = await canvas.findByRole("button", { name: `Open ${longSender.name}` });
    const title = within(link).getByText(longSender.name);
    const sender = canvas.getByTestId("composer-queued-sender");
    await expect(title.clientWidth).toBeGreaterThan(0);
    await expect(title.scrollWidth).toBeGreaterThan(title.clientWidth);
    await expect(link.getBoundingClientRect().right).toBeLessThanOrEqual(
      sender.getBoundingClientRect().right
    );
    await userEvent.click(link);
    await expect(openSender).toHaveBeenCalledWith(
      { sessionId: longSender.id, agentName: longSender.agent_name, workspaceId: storyWorkspaceId },
      { newWindow: false }
    );
    await userEvent.keyboard("{Enter}");
    await expect(openSender).toHaveBeenCalledTimes(2);
  },
};

export const MixedBusy: Story = {
  parameters: scene({ entries: QUEUE_STORY_MIXED_ENTRIES }),
};

/** A daily budget pause holds both rows. The app entry alone fills the operator cap. */
export const HeldApp: Story = {
  parameters: scene({
    cap: 1,
    entries: [
      {
        id: "inp_app",
        text: "Prepare the weekly billing report.",
        held: true,
        held_reason: "daily_budget",
      },
      {
        id: "inp_notice",
        text: "[swarm sw_billing] Updates for the lead",
        origin: { kind: "extension", provenance: "extension:swarm" },
        held: true,
        held_reason: "daily_budget",
      },
    ],
  }),
};

/** The provider refuses work until its reset time. Only the wake of the daemon waits for it. */
export const ProviderLimit: Story = {
  parameters: scene({
    entries: [
      { id: "inp_human", text: "Which tests still fail?" },
      {
        id: "inp_wake",
        text: "The build monitor reported a failure.",
        owner_kind: "synthetic",
        synthetic_kind: "monitor",
        held: true,
        held_reason: "provider_limit",
        held_until: "2026-11-03T09:00:00",
      },
    ],
  }),
};

/**
 * VC-03 — the head entry starts sending while it is being edited: the daemon
 * refuses the Save with `entry_dispatching`, the row reads “Sending…” with its
 * verbs gone, and the edited text lands in the composer as a fresh draft.
 */
export const DispatchingEditRefused: Story = {
  parameters: scene({ entries: QUEUE_STORY_ENTRIES, replace: "entry_dispatching" }),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const [edit] = await canvas.findAllByTestId("composer-queued-edit");
    await userEvent.click(edit!);
    const editor = await canvas.findByTestId("composer-queued-editor");
    // One change event with the whole edited text: the controlled field takes
    // it in a single update, and a capture never sees a half-typed edit. A
    // change event does not depend on the document holding focus, which a
    // CDP-driven headless page without focus emulation never does — keyboard
    // and clipboard simulation would land on `body` there and the row would
    // save its original text.
    const edited = "Ship it with tests — and run the e2e lane too";
    await fireEvent.change(editor, { target: { value: edited } });
    await waitFor(() => {
      if ((editor as HTMLTextAreaElement).value !== edited) {
        throw new Error("The queued-message editor did not take the edited text");
      }
    });
    await userEvent.click(canvas.getByTestId("composer-queued-edit-save"));
    await waitFor(async () => {
      await expect(canvas.getByTestId("composer-feedback-note")).toHaveTextContent(
        "already sending"
      );
    });
    await expect(await canvas.findByText("Sending…")).toBeVisible();
    await expect(await canvas.findByLabelText("Session prompt")).toHaveTextContent(
      "and run the e2e lane too"
    );
  },
};

/**
 * VC-04 — a queue send whose acknowledgment is lost: the browser keeps the
 * identity as the one client-local row (“Not confirmed”, no position) with
 * Retry — the single accent on the screen.
 */
export const Unconfirmed: Story = {
  parameters: scene({ entries: QUEUE_STORY_ENTRIES.slice(0, 1), prompt: "acknowledgment_lost" }),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await typeIntoComposer(canvas, "Also run the migration equivalence suite");
    await queueFromComposer();
    await expect(await canvas.findByTestId("composer-queued-retry")).toBeVisible();
  },
};

/**
 * VC-04 (resolved) — Retry replays the same message_id · idempotency_key; the
 * daemon had recorded it, so the row resolves and the composer note reads the
 * replayed outcome: nothing was sent twice.
 */
export const UnconfirmedRetryReplayed: Story = {
  parameters: scene({ entries: QUEUE_STORY_ENTRIES.slice(0, 1), prompt: "lost_then_replayed" }),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await typeIntoComposer(canvas, "Also run the migration equivalence suite");
    await queueFromComposer();
    await userEvent.click(await canvas.findByTestId("composer-queued-retry"));
    await waitFor(async () => {
      await expect(canvas.getByTestId("composer-feedback-note")).toHaveAttribute(
        "data-detail",
        "replayed"
      );
    });
  },
};

/** VC-05 — ten of ten: the header reads full, the strip scrolls inside its four-row cap, the queue hint is absent. */
export const Full: Story = {
  parameters: scene({ cap: QUEUE_STORY_CAP, entries: QUEUE_STORY_FULL_ENTRIES }),
};

/** A concurrent enqueue fills the last slot before this send; the refused draft stays intact. */
export const FullRefusedDraft: Story = {
  parameters: scene({
    cap: QUEUE_STORY_CAP,
    entries: QUEUE_STORY_FULL_ENTRIES.slice(0, -1),
    prompt: "queue_full",
  }),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    const draft = "Also verify the final migration before shipping";
    await typeIntoComposer(canvas, draft);
    await queueFromComposer();
    await waitFor(() =>
      expect(canvas.getByTestId("composer-feedback-note")).toHaveTextContent("queue is full")
    );
    await expect(canvas.getByLabelText("Session prompt")).toHaveTextContent(draft);
    // A full queue still steers: Enter keeps the session's steer default.
    await expect(canvas.getByTestId("composer-enter-hint")).toHaveAttribute("data-enter", "steer");
  },
};

/** VC-06 — Clear all swaps the header for the inline question: destructive Clear all, quiet Keep, Esc keeps. */
export const ClearConfirm: Story = {
  parameters: scene({ entries: QUEUE_STORY_OTHER_ACTOR_ENTRIES }),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByTestId("composer-queue-clear"));
    await expect(await canvas.findByTestId("composer-queue-clear-confirm")).toBeVisible();
  },
};

/** VC-06 (runs) — confirming clears the daemon queue; the strip is gone. */
export const Cleared: Story = {
  parameters: scene({ entries: QUEUE_STORY_ENTRIES }),
  play: async ({ canvasElement }) => {
    const canvas = within(canvasElement);
    await userEvent.click(await canvas.findByTestId("composer-queue-clear"));
    await userEvent.click(await canvas.findByTestId("composer-queue-clear-confirm-button"));
    await waitFor(async () => {
      await expect(canvas.queryByTestId("composer-queued-prompts")).not.toBeInTheDocument();
    });
  },
};

/** VC-06 (trace) — after the clear, the conversation carries one marker per removed entry. */
export const ClearedTrace: Story = {
  parameters: scene({ entries: [], transcript: queueStoryClearedTranscript }),
};
