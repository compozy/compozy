/**
 * Scene data for screen 04: the agent proposes to continue on devbox with
 * `compozy__session_computer_move_propose`. The operator asked for the full e2e suite; the agent
 * proposes the move, writes its notes, and ends its turn.
 */
import {
  MOVE_TARGET_DEVBOX,
  MOVE_TARGET_OFFLINE,
  MOVE_TARGET_STUDIO,
} from "@/systems/session/mocks/session-move-fixtures";
import type { SessionMoveTargetRow } from "@/systems/session/lib/session-move-view";

import { SOURCE_TURNS } from "../session-machine-handoff-shared/handoff-fixtures";
import {
  type HandoffTool,
  type HandoffTurn,
} from "../session-machine-handoff-shared/handoff-transcript";

export const PROPOSE_TURN_ID = "propose";

/** The agent's reason, in its own words (`reason`). */
export const PROPOSAL_REASON = "The full e2e suite takes 20 minutes here. devbox has 32 cores.";

/** The reason of a proposal that names no computer. */
export const PROPOSAL_REASON_ANY =
  "The full e2e suite takes 20 minutes on this laptop. A computer with more cores runs it faster.";

/** What the agent does first on the target (`continuation_prompt`). */
export const CONTINUATION_PROMPT = "Run the full e2e suite and report failures.";

/** The computers the card lists when the agent named none: two can take it, one is offline. */
export const PROPOSAL_TARGETS_ANY: readonly SessionMoveTargetRow[] = [
  MOVE_TARGET_DEVBOX,
  MOVE_TARGET_STUDIO,
  MOVE_TARGET_OFFLINE,
];

const SUITE_ASK: HandoffTurn = {
  id: "suite",
  role: "user",
  text: "Run the full e2e suite and tell me what fails.",
};

const PROPOSED_DEVBOX: HandoffTool = {
  id: "propose-devbox",
  kind: "move",
  verb: "Proposed a move to",
  object: "devbox",
  status: "success",
};

const PROPOSED_ANY: HandoffTool = {
  id: "propose-any",
  kind: "move",
  verb: "Proposed a move to",
  object: "another computer",
  status: "success",
};

const NOTES_WRITTEN: HandoffTool = {
  id: "notes",
  kind: "edit",
  verb: "Edited",
  object: "NOTES.md",
  status: "success",
  additions: 14,
  deletions: 0,
};

const NOTES_WRITING: HandoffTool = { ...NOTES_WRITTEN, verb: "Editing", status: "running" };

const WATCHER_STARTED: HandoffTool = {
  id: "watcher",
  kind: "run",
  verb: "Started",
  object: "npm test -- --watch",
  status: "success",
};

const WHY =
  "The full suite takes about 20 minutes on this laptop. devbox has 32 cores and runs it in about 4, so I suggested continuing there.";

function proposeTurn(tools: readonly HandoffTool[], text: string): HandoffTurn {
  return { id: PROPOSE_TURN_ID, role: "agent", worked: "Worked for 2.1s", tools, text };
}

/** The proposal is docked and the agent still writes its notes. */
export const TURNS_PROPOSING: readonly HandoffTurn[] = [
  ...SOURCE_TURNS,
  SUITE_ASK,
  proposeTurn(
    [PROPOSED_DEVBOX, NOTES_WRITING],
    `${WHY} I am writing my notes on the coupon race to NOTES.md first, so they move with the session.`
  ),
];

/** The agent ended its turn after the proposal. */
export const TURNS_PROPOSED: readonly HandoffTurn[] = [
  ...SOURCE_TURNS,
  SUITE_ASK,
  proposeTurn(
    [PROPOSED_DEVBOX, NOTES_WRITTEN],
    `${WHY} My notes on the coupon race are in NOTES.md, so they move with the session.`
  ),
];

/** The proposal names no computer. */
export const TURNS_PROPOSED_ANY: readonly HandoffTurn[] = [
  ...SOURCE_TURNS,
  SUITE_ASK,
  proposeTurn(
    [PROPOSED_ANY, NOTES_WRITTEN],
    "The full suite takes about 20 minutes on this laptop. Pick a computer with more cores and I run it there. My notes on the coupon race are in NOTES.md, so they move with the session."
  ),
];

/** Two proposals in one turn: the second names devbox and replaces the first. */
export const TURNS_SUPERSEDED: readonly HandoffTurn[] = [
  ...SOURCE_TURNS,
  SUITE_ASK,
  proposeTurn(
    [PROPOSED_ANY, NOTES_WRITTEN, PROPOSED_DEVBOX],
    "I first suggested any computer. devbox already has the project and 32 cores, so I suggested devbox instead."
  ),
];

/** After the confirm, the agent started a test watcher: a new process the move must stop (Q21). */
export const TURNS_WATCHER: readonly HandoffTurn[] = [
  ...SOURCE_TURNS,
  SUITE_ASK,
  proposeTurn(
    [PROPOSED_DEVBOX, NOTES_WRITTEN, WATCHER_STARTED],
    `${WHY} I started the unit test watcher to keep an eye on the coupon fix.`
  ),
];

/** The operator typed instead of confirming: the card is dismissed and the agent works here. */
export const TURNS_DISMISSED_BY_MESSAGE: readonly HandoffTurn[] = [
  ...TURNS_PROPOSED,
  {
    id: "here",
    role: "user",
    text: "Run only the checkout spec here for now. I run the full suite tonight.",
  },
  {
    id: "here-run",
    role: "agent",
    tools: [
      {
        id: "checkout",
        kind: "run",
        verb: "Running",
        object: "npx playwright test e2e/checkout.spec.ts",
        status: "running",
      },
    ],
    text: "Running the checkout spec on this laptop. It takes about a minute.",
  },
];
