import type { Meta, StoryObj } from "@storybook/react-vite";
import { HttpResponse } from "msw";
import { fn } from "storybook/test";

import { storybookMswParameters } from "@/storybook/msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { StorySurface } from "@/storybook/story-layout";
import { AgentCreateHostProvider } from "@/systems/agent";
import { sessionListViewFixture } from "@/systems/session/mocks/session-list-view-fixtures";
import type { SessionPayload, TranscriptMessage } from "@/systems/session/types";

import { SessionSidebar } from "../session-sidebar";
import { SessionStatusLine } from "../session-status-line";
import { sidebarSession } from "./session-sidebar-fixtures";
import { STABILITY_SESSION } from "./sessions-stability-story-fixtures";
import { StabilityThreadHost } from "./sessions-stability-story-host";
import { stabilityHandlers } from "./sessions-stability-story-routes";

/**
 * What a daemon restart leaves on a session (`_uiux.md` U1, U2). The daemon sends the state, the
 * reason and the permission to continue. The stories change only that answer.
 */
const meta: Meta = {
  title: "systems/session/components/SessionRestart",
  parameters: { layout: "fullscreen" },
  decorators: [
    Story => (
      <AgentCreateHostProvider openDialog={fn()} openForDuplicate={fn()}>
        <StorySurface>
          <Story />
        </StorySurface>
      </AgentCreateHostProvider>
    ),
  ],
};

export default meta;
type Story = StoryObj;
type Restart = NonNullable<SessionPayload["restart"]>;

const TURN = "turn-restart";
const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;

/** Today at 15:02, so the texts name the time and not a day. */
const TODAY = new Date().setHours(15, 2, 0, 0);

function interruptedBy(reason: string, canContinue: boolean): Restart {
  return {
    state: "interrupted",
    reason,
    can_continue: canContinue,
    interruption_id: "int-restart",
    turn_id: TURN,
  };
}

const NOTHING_INTERRUPTED: Restart = { state: "idle", can_continue: false };
const CONTINUING: Restart = {
  state: "continuing",
  can_continue: false,
  interruption_id: "int-restart",
  turn_id: TURN,
};

function afterRestart(
  id: string,
  name: string,
  badge: SessionPayload["badge"],
  restart?: Restart
): SessionPayload {
  return { ...sidebarSession(id, name, "claude", badge), state: "stopped", restart };
}

const openSession = (badge: SessionPayload["badge"], restart: Restart): SessionPayload => ({
  ...afterRestart(STABILITY_SESSION.id, "Coupon applies two times", badge, restart),
  // The mock daemon knows this session, so its other reads succeed.
  workspace_id: STABILITY_SESSION.workspace_id,
});

const LISTED = [
  afterRestart(
    "sess-search",
    "Search index for the docs",
    "needs-attention",
    interruptedBy("interruption_too_old", true)
  ),
  afterRestart(
    "sess-billing",
    "Billing export",
    "needs-attention",
    interruptedBy("directory_missing", false)
  ),
  afterRestart("sess-refund", "Refund in two currencies", "waiting", CONTINUING),
  afterRestart("sess-manual", "Dependency sweep", "stopped"),
  afterRestart("sess-release", "Release notes", "idle", NOTHING_INTERRUPTED),
];

interface TurnInput {
  atMs: number;
  /** The restart events of the turn, in their order. None for a turn that ended. */
  events?: readonly string[];
  /** What the agent wrote after it continued. */
  reply?: string;
}

const INTERRUPTED_EVENT = "session.restart_interrupted";
const SKIPPED = [INTERRUPTED_EVENT, "session.restart_skipped"];

function transcript({ atMs, events = [], reply }: TurnInput): TranscriptMessage[] {
  const at = new Date(atMs - 2 * MINUTE).toISOString();
  const interruptedAt = new Date(atMs).toISOString();
  const text = (value: string, turnId: string, timestamp: string) => ({
    type: "text",
    text: value,
    state: "done",
    turnId,
    timestamp,
  });
  const messages = [
    {
      id: "msg-ask",
      role: "user",
      metadata: { turn_id: TURN, message_id: "msg-ask", timestamp: at },
      parts: [{ type: "text", text: "Fix the coupon that applies two times", state: "done" }],
    },
    {
      id: "msg-work",
      role: "assistant",
      parts: [
        text("The checkout applies the coupon in two places. I remove the second one.", TURN, at),
        ...events.map(type => ({
          type: "data-compozy-event",
          turnId: TURN,
          timestamp: interruptedAt,
          data: {
            type,
            turn_id: TURN,
            timestamp: interruptedAt,
            raw: { interrupted_at: interruptedAt },
          },
        })),
      ],
    },
    ...(reply
      ? [
          {
            id: "msg-reply",
            role: "assistant",
            parts: [text(reply, "turn-continued", interruptedAt)],
          },
        ]
      : []),
  ];
  return messages as unknown as TranscriptMessage[];
}

/** One open session after a restart: its status line and its transcript. */
function scene(session: SessionPayload, input: TurnInput): Story {
  return {
    parameters: storybookMswParameters({
      session: [
        ...stabilityHandlers(transcript(input)),
        compozyApiMock.post("/api/sessions/{session_id}/continue-interrupted", () =>
          HttpResponse.json({ session_id: session.id, status: "continuing" }, { status: 202 })
        ),
      ],
    }),
    render: () => (
      <div className="flex max-w-full flex-col gap-3">
        <SessionStatusLine session={session} />
        <StabilityThreadHost height={460} runtimeSession={session} session={session} />
      </div>
    ),
  };
}

/** The turn ended before the restart. The session is idle, not done. */
export const Idle: Story = scene(openSession("idle", NOTHING_INTERRUPTED), { atMs: TODAY });

/** The agent continued without the operator. */
export const Continued: Story = scene(openSession("idle", NOTHING_INTERRUPTED), {
  atMs: TODAY,
  events: [INTERRUPTED_EVENT, "session.restart_resumed"],
  reply: "The second discount is gone. The checkout tests pass.",
});

/** More than a day passed, so the operator decides. */
export const Interrupted: Story = scene(
  openSession("needs-attention", interruptedBy("interruption_too_old", true)),
  { atMs: TODAY - 2 * DAY, events: SKIPPED }
);

/** The continuation is in the queue of the session. */
export const Continuing: Story = scene(openSession("waiting", CONTINUING), {
  atMs: TODAY,
  events: [INTERRUPTED_EVENT],
});

/** The operator stopped CompozyOS during the turn. */
export const StoppedByYou: Story = scene(
  openSession("needs-attention", interruptedBy("operator_stop", true)),
  { atMs: TODAY, events: SKIPPED }
);

/** CompozyOS stopped too many times, so no agent continues alone. */
export const CrashPause: Story = scene(
  openSession("needs-attention", interruptedBy("crash_loop", true)),
  { atMs: TODAY, events: SKIPPED }
);

/** Continue cannot work without the folder, so the notice has no button. */
export const FolderMissing: Story = scene(
  openSession("needs-attention", {
    ...interruptedBy("directory_missing", false),
    missing_path: "/home/operator/dev/billing",
  }),
  { atMs: TODAY, events: SKIPPED }
);

/** A newer daemon sent a reason that this version does not know. */
export const UnknownReason: Story = scene(
  openSession("needs-attention", interruptedBy("reason_of_a_newer_daemon", false)),
  { atMs: TODAY, events: SKIPPED }
);

/** Each state next to the others in the session list. */
export const List: Story = {
  render: () => (
    <div className="h-120 w-66 max-w-full overflow-hidden rounded-lg border border-line bg-canvas">
      <SessionSidebar
        collapsedThreadIds={[]}
        currentSessionId="sess-search"
        disconnected={false}
        onNewSession={fn()}
        onSelectSession={fn()}
        onThreadBranchChange={fn()}
        open
        sessionActions={{
          pendingAction: null,
          pendingSessionIds: [],
          onArchive: fn(),
          onDelete: fn(),
          onRename: fn(),
          onStop: fn(),
          onUnarchive: fn(),
        }}
        sessions={LISTED}
        subagentThreadIds={[]}
        view={sessionListViewFixture({
          ownerOf: () => ({ id: "default", name: "default", archived: false }),
        })}
      />
    </div>
  ),
};
