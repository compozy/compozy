import { definePrototype, type PrototypeProps } from "@protohq/cli";
import type { ReactNode } from "react";

import { Button } from "@compozy/ui";

import type { RemoteSessionRowEntry } from "@/systems/computers/mocks/remote-computers-fixtures-sessions";

import { AgentTurn } from "../always-on-agents-shared/transcript";
import { RemoteSessionsWindow } from "../remote-computers-shared-sessions/remote-sessions-window";
import {
  BILLING,
  COUPON,
  INTERRUPTED_SESSIONS,
  REFUND,
  RELEASE,
  SEARCH,
  SESSIONS,
  sessionsWith,
} from "../restart-continuity-shared/fixtures";
import {
  ContinueButton,
  EarlierQuestionDock,
  RepeatedPermissionDock,
  RestartLine,
  RestartTurnNotice,
} from "../restart-continuity-shared/session-notices";
import {
  BILLING_TURNS,
  COUPON_CUT,
  COUPON_RESUMED,
  REFUND_RESUMED,
  REFUND_TURNS,
  RELEASE_TURNS,
  SEARCH_TURNS,
} from "../restart-continuity-shared/turns";
import {
  HandoffTranscript,
  type HandoffTurn,
} from "../session-machine-handoff-shared/handoff-transcript";
import { goToDraft, goToState } from "../swarm-shared/go-to-state";

export const meta = definePrototype({
  title: "Session after a restart",
  spec: "2027-01-01-restart-continuity",
  surface: "U1, U2, U5",
  route: "/",
  states: [
    { id: "idle", label: "It was idle, and it still is" },
    { id: "continued", label: "The agent continued on its own" },
    { id: "interrupted", label: "More than a day ago: Continue" },
    { id: "continuing", label: "After Continue" },
    { id: "stopped-by-you", label: "You stopped CompozyOS" },
    { id: "crash-pause", label: "Three crashes in a row" },
    { id: "folder-missing", label: "The folder is missing" },
    { id: "unknown-reason", label: "A reason this version does not know" },
    { id: "question", label: "A question from before the restart" },
    { id: "question-answered", label: "After the answer" },
    { id: "question-expired", label: "The question expired" },
    { id: "permission", label: "A permission request starts over" },
    { id: "terminal-ended", label: "The test run ended, the chat is idle" },
  ],
});

interface Scene {
  session: RemoteSessionRowEntry;
  turns: readonly HandoffTurn[];
  tail?: ReactNode;
  working?: boolean;
  dock?: ReactNode;
  /** The three interrupted sessions are in the list too. */
  interruptedList?: boolean;
}

const toContinuing = () => goToState("continuing");
const interruptedCoupon: RemoteSessionRowEntry = {
  ...COUPON,
  state: "attention",
  needsYouPhrase: "Interrupted",
};
const refundWorking: RemoteSessionRowEntry = {
  ...REFUND,
  state: "running",
  needsYouPhrase: undefined,
  updatedLabel: "now",
};

const SCENES: Record<string, Scene> = {
  idle: { session: RELEASE, turns: RELEASE_TURNS },
  continued: {
    session: COUPON,
    turns: COUPON_CUT,
    working: true,
    tail: (
      <>
        <RestartLine>CompozyOS restarted at 15:02. The agent continued.</RestartLine>
        <AgentTurn>{COUPON_RESUMED}</AgentTurn>
      </>
    ),
  },
  interrupted: {
    session: SEARCH,
    turns: SEARCH_TURNS,
    interruptedList: true,
    tail: (
      <RestartTurnNotice
        actions={<ContinueButton onClick={toContinuing} />}
        reason="This was more than 24 hours ago, so the agent did not continue on its own."
        title="Interrupted by a restart on Saturday at 18:21"
      />
    ),
  },
  continuing: {
    session: { ...SEARCH, state: "running", needsYouPhrase: undefined, updatedLabel: "now" },
    turns: SEARCH_TURNS,
    interruptedList: true,
    working: true,
    tail: <RestartLine>Interrupted by a restart on Saturday. You continued it.</RestartLine>,
  },
  "stopped-by-you": {
    session: interruptedCoupon,
    turns: COUPON_CUT,
    tail: (
      <RestartTurnNotice
        actions={<ContinueButton onClick={() => goToState("continued")} />}
        reason="Nothing continues on its own after you stop CompozyOS."
        title="You stopped CompozyOS during this turn"
      />
    ),
  },
  "crash-pause": {
    session: interruptedCoupon,
    turns: COUPON_CUT,
    tail: (
      <RestartTurnNotice
        actions={<ContinueButton onClick={() => goToState("continued")} />}
        reason="CompozyOS stopped unexpectedly 3 times in 5 minutes, so agents wait for you."
        title="Interrupted at 15:02"
      />
    ),
  },
  "folder-missing": {
    session: BILLING,
    turns: BILLING_TURNS,
    interruptedList: true,
    tail: (
      <RestartTurnNotice
        reason="The project folder ~/dev/billing is missing. Put it back, and you can continue here."
        title="Interrupted by a restart at 15:02"
      />
    ),
  },
  "unknown-reason": {
    session: interruptedCoupon,
    turns: COUPON_CUT,
    tail: (
      <RestartTurnNotice
        reason="The agent could not continue. Send a message to go on from here."
        title="Interrupted by a restart at 15:02"
      />
    ),
  },
  question: {
    session: REFUND,
    turns: REFUND_TURNS,
    tail: (
      <RestartLine>CompozyOS restarted at 15:02. The question still waits for you.</RestartLine>
    ),
    dock: <EarlierQuestionDock onAnswer={() => goToState("question-answered")} />,
  },
  "question-answered": {
    session: refundWorking,
    turns: [...REFUND_TURNS, { id: "answer", role: "user", text: "BRL, like the order" }],
    working: true,
    tail: <AgentTurn>{REFUND_RESUMED}</AgentTurn>,
  },
  "question-expired": {
    session: { ...REFUND, needsYouPhrase: "Interrupted" },
    turns: REFUND_TURNS,
    tail: (
      <RestartTurnNotice
        actions={<ContinueButton onClick={() => goToState("question-answered")} />}
        reason="“Which currency does the refund use?” had a time limit. Continue, and the agent decides or asks again."
        title="A question expired while CompozyOS was closed"
      />
    ),
  },
  permission: {
    session: { ...REFUND, needsYouPhrase: "Needs permission" },
    turns: REFUND_TURNS.slice(0, 1),
    tail: (
      <>
        <RestartLine>
          The restart at 15:02 canceled a permission request: <b>pnpm db:migrate</b>
        </RestartLine>
        <AgentTurn>
          The migration did not run before the restart. I still need it, so I ask again.
        </AgentTurn>
      </>
    ),
    dock: <RepeatedPermissionDock onDecide={() => goToState("question-answered")} />,
  },
  "terminal-ended": {
    session: { ...COUPON, state: "idle", updatedLabel: "6m" },
    turns: COUPON_CUT,
    tail: (
      <RestartTurnNotice
        actions={
          <>
            <Button
              onClick={() => goToDraft("restart-continuity-03-ended-terminal", "saved")}
              size="sm"
              type="button"
              variant="ghost"
            >
              Open output
            </Button>
            <Button
              onClick={() => goToDraft("restart-continuity-03-ended-terminal", "starting")}
              size="sm"
              type="button"
              variant="neutral"
            >
              Run again
            </Button>
          </>
        }
        kind="terminal"
        reason="The restart ended it at 15:02. The agent knows at your next message."
        title="go test ./... did not finish"
      />
    ),
  },
};

export default function SessionAfterRestartDraft({ state }: PrototypeProps) {
  const scene = SCENES[state] ?? SCENES.idle!;
  return (
    <RemoteSessionsWindow
      activeComputer={null}
      activeSession={scene.session}
      composer={{ placeholder: "Message Claude", above: scene.dock }}
      initialGroupBy="none"
      key={state}
      sessions={sessionsWith(
        [scene.session],
        scene.interruptedList ? INTERRUPTED_SESSIONS : SESSIONS
      )}
      transcript={[]}
      transcriptSlot={
        <HandoffTranscript
          tail={scene.tail}
          turns={scene.turns}
          workingLabel={scene.working ? "Claude" : null}
        />
      }
    />
  );
}
