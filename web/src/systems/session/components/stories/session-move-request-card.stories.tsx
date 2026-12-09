import type { Meta, StoryObj } from "@storybook/react-vite";
import { fn } from "storybook/test";

import {
  MOVE_CAPTURE,
  MOVE_MACBOOK,
  MOVE_NOTES_WARNINGS,
  MOVE_PROFILES,
  MOVE_TARGET_DEVBOX_DEFAULT,
  MOVE_TARGET_DEVBOX_RELEASE,
  MOVE_TARGET_OFFLINE,
  MOVE_TARGET_STUDIO,
  MOVE_WRITERS,
  MOVE_WRITERS_CHANGED,
} from "../../mocks/session-move-fixtures";
import { SessionMoveRequestCardView } from "../session-move-request-card-view";

const DEVBOX_ID = MOVE_TARGET_DEVBOX_DEFAULT.computerId;

const meta: Meta<typeof SessionMoveRequestCardView> = {
  title: "systems/session/components/SessionMoveRequestCardView",
  component: SessionMoveRequestCardView,
  parameters: {
    docs: {
      description: {
        component:
          "The agent's move proposal (`_uiux.md` S6, ADR-007 §1): docked above the composer while it is open, a receipt row in the transcript once it settles.",
      },
    },
  },
  decorators: [
    Story => (
      <div className="flex max-w-3xl flex-col p-8 text-fg">
        <Story />
      </div>
    ),
  ],
  args: {
    status: "proposed",
    agentName: "Claude",
    reason: "The full e2e suite takes 20 minutes here. devbox has 32 cores.",
    continuationPrompt: "Run the full e2e suite and report failures.",
    targets: [MOVE_TARGET_DEVBOX_DEFAULT, MOVE_TARGET_STUDIO, MOVE_TARGET_OFFLINE],
    selectedId: DEVBOX_ID,
    sourceName: "MacBook",
    source: MOVE_MACBOOK,
    capture: MOVE_CAPTURE,
    onSelect: fn(),
    onConfirm: fn(),
    onDismiss: fn(),
    onBack: fn(),
    onCancelPending: fn(),
    onOpenMoved: fn(),
  },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Pending: the agent named devbox, so it is preselected. */
export const Proposed: Story = {};

/** The agent named no computer. */
export const ProposedAnyComputer: Story = { args: { selectedId: null } };

/** Confirming: the dialog's checks inline — profile, notes and what stops. */
export const Confirming: Story = {
  args: {
    status: "confirming",
    writers: MOVE_WRITERS,
    notes: MOVE_NOTES_WARNINGS,
    profile: { value: "prof_work", options: MOVE_PROFILES, onChange: fn() },
  },
};

/** Confirming over a kept worktree: the dialog's release block and "Release and move". */
export const ConfirmingReleaseHold: Story = {
  args: {
    status: "confirming",
    targets: [MOVE_TARGET_DEVBOX_RELEASE, MOVE_TARGET_STUDIO],
    selectedId: MOVE_TARGET_DEVBOX_RELEASE.computerId,
    releaseHold: MOVE_TARGET_DEVBOX_RELEASE.releaseHold,
    confirmLabel: "Release and move",
  },
};

/** Confirmed, waiting for the running turn. */
export const ConfirmedWaitingForTurn: Story = { args: { status: "pending-after-turn" } };

/** Q21: new processes started after the confirm. */
export const WritersChanged: Story = {
  args: { status: "writers-changed", writers: MOVE_WRITERS_CHANGED },
};

/** The confirm found yet another list. */
export const WritersChangedAgain: Story = {
  args: {
    status: "writers-changed",
    writers: MOVE_WRITERS_CHANGED,
    writersNotice: "changed-again",
  },
};

/** Confirmed and moving: one progress line. */
export const Moving: Story = {
  args: { status: "moving", progressLabel: "Copying 2.6 of 4.2 MB" },
};

/** Refused: Pro is required. */
export const RefusedNeedsPro: Story = {
  args: {
    status: "refused",
    error: "Continue on another computer is part of Compozy Pro.",
    errorAction: { label: "Upgrade", onAction: fn() },
  },
};

/** Refused by the daemon with a reason. */
export const Refused: Story = {
  args: { status: "refused", error: "Finish or stop its subagents first." },
};

/** Receipt: the session moved. */
export const ReceiptMoved: Story = { args: { status: "moved", movedTo: "devbox" } };

/** Receipt: the move failed. */
export const ReceiptFailed: Story = {
  args: {
    status: "failed",
    movedTo: "devbox",
    error: "fix/checkout-flake changed on devbox during the move. Try again.",
  },
};

/** Receipt: the operator dismissed it. */
export const ReceiptDismissed: Story = { args: { status: "dismissed" } };

/** Receipt: dismissed because the operator sent a message. */
export const ReceiptDismissedByMessage: Story = { args: { status: "dismissed-by-message" } };

/** Receipt: a newer request replaced this one. */
export const ReceiptSuperseded: Story = { args: { status: "superseded" } };

/** Receipt: the request expired. */
export const ReceiptExpired: Story = { args: { status: "expired" } };

/** Receipt: confirmed after it closed elsewhere. */
export const ReceiptClosedLate: Story = { args: { status: "closed", error: "dismissed" } };
