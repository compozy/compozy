import { useState, type ReactNode } from "react";

import { definePrototype, type PrototypeProps } from "@protohq/cli";

import { SessionMoveDivider } from "@/systems/session/components/session-move-divider";
import {
  SessionMoveRequestCardView,
  type SessionMoveRequestCardViewProps,
  type SessionMoveRequestStatus,
} from "@/systems/session/components/session-move-request-card-view";
import { SessionMoveToComputerDialogView } from "@/systems/session/components/session-move-to-computer-dialog-view";
import { SessionMovedBanner } from "@/systems/session/components/session-moved-banner";
import type { SessionStatusMove } from "@/systems/session/components/session-status-line";
import type { SessionMoveTargetRow } from "@/systems/session/lib/session-move-view";
import {
  MOVE_CAPTURE,
  MOVE_DEVBOX_COMPUTER,
  MOVE_MACBOOK,
  MOVE_NOTES_AFTER_TURN,
  MOVE_PROFILES,
  MOVE_SESSION_TITLE,
  MOVE_TARGET_DEVBOX,
  MOVE_TARGETS_ELIGIBLE,
  MOVE_WRITERS,
  MOVE_WRITERS_CHANGED,
} from "@/systems/session/mocks/session-move-fixtures";

import { goToState } from "../always-on-agents-shared/go-to-state";
import {
  handoffSession,
  HandoffTranscript,
  HandoffWindow,
  type HandoffTurn,
} from "../session-machine-handoff-shared";
import {
  CONTINUATION_PROMPT,
  PROPOSAL_REASON,
  PROPOSAL_REASON_ANY,
  PROPOSAL_TARGETS_ANY,
  PROPOSE_TURN_ID,
  TURNS_DISMISSED_BY_MESSAGE,
  TURNS_PROPOSED,
  TURNS_PROPOSED_ANY,
  TURNS_PROPOSING,
  TURNS_SUPERSEDED,
  TURNS_WATCHER,
} from "./proposal-scenes";

export const meta = definePrototype({
  title: "Agent proposes a move",
  spec: "session-machine-handoff",
  surface: "S6 S2 S3 S5",
  route: "/sessions/$id",
  states: [
    { id: "proposed", label: "Proposal · devbox chosen by the agent, with its reason" },
    { id: "proposed-no-computer", label: "Proposal · No computer named, you pick one" },
    { id: "confirm-dialog", label: "Dialog · Opened from the card, the agent's prompt as message" },
    { id: "pending-after-turn", label: "Confirmed · Moves to devbox after this turn" },
    { id: "writers-changed", label: "Confirmed · A new process started, the card asks again" },
    { id: "dismissed-by-message", label: "Receipt · Dismissed because you sent a message" },
    { id: "dismissed", label: "Receipt · Dismissed by you" },
    { id: "superseded", label: "Superseded · Old receipt, the newer proposal docked" },
    { id: "moving", label: "Moving · The card turns into one progress line" },
    { id: "moved", label: "Moved · Receipt, divider and the moved banner" },
    { id: "refused", label: "Refused · Pro ended, the reason in the card" },
    { id: "expired", label: "Receipt · The proposal expired" },
  ],
});

const DEVBOX_ID = MOVE_TARGET_DEVBOX.computerId;

type CardScene = Pick<
  SessionMoveRequestCardViewProps,
  "status" | "reason" | "error" | "errorAction" | "writers" | "progressLabel"
> & {
  targets?: readonly SessionMoveTargetRow[];
  selected: string | null;
};

/** One state of the screen: the docked card, the receipt in the transcript, and the window. */
interface Scene {
  turns: readonly HandoffTurn[];
  /** The live card above the composer. */
  card?: CardScene;
  /** The settled receipt, right after the agent's proposal turn. */
  receipt?: SessionMoveRequestStatus;
  working?: boolean;
  move?: SessionStatusMove["phase"];
}

const SCENES: Record<string, Scene> = {
  proposed: {
    turns: TURNS_PROPOSING,
    working: true,
    card: { status: "proposed", reason: PROPOSAL_REASON, selected: DEVBOX_ID },
  },
  "proposed-no-computer": {
    turns: TURNS_PROPOSED_ANY,
    card: {
      status: "proposed",
      reason: PROPOSAL_REASON_ANY,
      targets: PROPOSAL_TARGETS_ANY,
      selected: null,
    },
  },
  "confirm-dialog": {
    turns: TURNS_PROPOSING,
    working: true,
    card: { status: "proposed", reason: PROPOSAL_REASON, selected: DEVBOX_ID },
  },
  "pending-after-turn": {
    turns: TURNS_PROPOSING,
    working: true,
    move: "after-turn",
    card: { status: "pending-after-turn", reason: PROPOSAL_REASON, selected: DEVBOX_ID },
  },
  "writers-changed": {
    turns: TURNS_WATCHER,
    move: "review",
    card: {
      status: "writers-changed",
      reason: PROPOSAL_REASON,
      selected: DEVBOX_ID,
      writers: MOVE_WRITERS_CHANGED,
    },
  },
  "dismissed-by-message": {
    turns: TURNS_DISMISSED_BY_MESSAGE,
    working: true,
    receipt: "dismissed-by-message",
  },
  dismissed: { turns: TURNS_PROPOSED, receipt: "dismissed" },
  superseded: {
    turns: TURNS_SUPERSEDED,
    receipt: "superseded",
    card: { status: "proposed", reason: PROPOSAL_REASON, selected: DEVBOX_ID },
  },
  moving: {
    turns: TURNS_PROPOSED,
    move: "moving",
    card: {
      status: "moving",
      reason: PROPOSAL_REASON,
      selected: DEVBOX_ID,
      progressLabel: "Copying 2.6 of 4.2 MB · 0:06",
    },
  },
  moved: { turns: TURNS_PROPOSED, receipt: "moved" },
  refused: {
    turns: TURNS_PROPOSED,
    card: {
      status: "refused",
      reason: PROPOSAL_REASON,
      selected: DEVBOX_ID,
      error: "Continue on another computer is part of Compozy Pro.",
      errorAction: { label: "Upgrade", onAction: () => undefined },
    },
  },
  expired: { turns: TURNS_PROPOSED, receipt: "expired" },
};

const ignore = () => undefined;
const openOnDevbox = () => goToState("moved");

/** The docked card. Choosing a computer is live; "More options…" opens the dialog in place. */
function ProposalCard({
  scene,
  onOpenDialog,
}: {
  scene: CardScene;
  onOpenDialog: (selectedId: string | null) => void;
}) {
  const [selectedId, setSelectedId] = useState(scene.selected);
  const status = scene.status;
  return (
    <SessionMoveRequestCardView
      agentName="Claude"
      capture={status === "proposed" || status === "refused" ? MOVE_CAPTURE : null}
      continuationPrompt={CONTINUATION_PROMPT}
      error={scene.error}
      errorAction={scene.errorAction}
      onCancelPending={() => goToState("dismissed")}
      onConfirm={() => {
        if (status === "writers-changed") goToState("moving");
        else goToState("confirm-dialog");
      }}
      onDismiss={() => goToState("dismissed")}
      onOpenDialog={status === "proposed" ? () => onOpenDialog(selectedId) : undefined}
      onSelect={setSelectedId}
      progressLabel={scene.progressLabel}
      reason={scene.reason}
      selectedId={selectedId}
      sourceName={MOVE_MACBOOK.name}
      status={status}
      targets={scene.targets ?? MOVE_TARGETS_ELIGIBLE}
      writers={scene.writers}
    />
  );
}

/** The screen 01 dialog, prefilled from the card: its computer and the agent's prompt. */
function ProposalDialog({
  selected,
  targets,
  onClose,
}: {
  selected: string | null;
  targets: readonly SessionMoveTargetRow[];
  onClose: () => void;
}) {
  const [selectedId, setSelectedId] = useState(selected);
  const [profile, setProfile] = useState<string>(MOVE_PROFILES[0]);
  const [message, setMessage] = useState(CONTINUATION_PROMPT);
  const target = targets.find(row => row.computerId === selectedId) ?? null;
  return (
    <SessionMoveToComputerDialogView
      capture={MOVE_CAPTURE}
      message={message}
      notes={MOVE_NOTES_AFTER_TURN}
      onMessageChange={setMessage}
      onOpenChange={next => {
        if (!next) onClose();
      }}
      onSelect={setSelectedId}
      onSubmit={() => goToState("pending-after-turn")}
      open
      phase="choose"
      primaryLabel={target ? `Move to ${target.name}` : "Move"}
      profile={{ value: profile, options: MOVE_PROFILES, onChange: setProfile }}
      selectedId={selectedId}
      source={MOVE_MACBOOK}
      targets={targets}
      title={MOVE_SESSION_TITLE}
      writers={MOVE_WRITERS}
    />
  );
}

function receiptRow(status: SessionMoveRequestStatus): ReactNode {
  return (
    <SessionMoveRequestCardView
      agentName="Claude"
      continuationPrompt={CONTINUATION_PROMPT}
      movedTo="devbox"
      onConfirm={ignore}
      onDismiss={ignore}
      onOpenMoved={status === "moved" ? openOnDevbox : undefined}
      onSelect={ignore}
      reason={PROPOSAL_REASON}
      selectedId={DEVBOX_ID}
      sourceName={MOVE_MACBOOK.name}
      status={status}
      targets={MOVE_TARGETS_ELIGIBLE}
    />
  );
}

const MOVED_BANNER = (
  <SessionMovedBanner
    onFork={ignore}
    onOpen={openOnDevbox}
    sourceName={MOVE_MACBOOK.name}
    target={{
      name: MOVE_DEVBOX_COMPUTER.name,
      platform: MOVE_DEVBOX_COMPUTER.platform,
      iconKind: MOVE_DEVBOX_COMPUTER.iconKind,
      status: "connected",
    }}
  />
);

const DIVIDER = <SessionMoveDivider from={MOVE_MACBOOK} onOpen={ignore} to={MOVE_TARGET_DEVBOX} />;

function composerFor(state: string, card: ReactNode) {
  if (state === "moved") return { replace: MOVED_BANNER };
  if (state === "moving") {
    return { above: card, placeholder: "Moving to devbox…", disabled: true, processControl: null };
  }
  if (state === "pending-after-turn") {
    return { above: card, placeholder: "Sending a message cancels the move to devbox" };
  }
  return { above: card };
}

export default function AgentProposalPrototype({ state }: PrototypeProps) {
  const scene = SCENES[state] ?? SCENES.proposed!;
  const [dialog, setDialog] = useState<{ selected: string | null } | null>(
    state === "confirm-dialog" ? { selected: DEVBOX_ID } : null
  );
  const targets = scene.card?.targets ?? MOVE_TARGETS_ELIGIBLE;
  const card = scene.card ? (
    <ProposalCard onOpenDialog={selected => setDialog({ selected })} scene={scene.card} />
  ) : null;

  return (
    <HandoffWindow
      active={handoffSession(scene.working ? "running" : "done")}
      composer={composerFor(state, card)}
      key={state}
      move={
        scene.move
          ? {
              phase: scene.move,
              targetName: "devbox",
              onAction: () => goToState(scene.move === "review" ? "writers-changed" : "dismissed"),
            }
          : null
      }
      overlay={
        dialog ? (
          <ProposalDialog
            onClose={() => {
              setDialog(null);
              if (state === "confirm-dialog") goToState("proposed");
            }}
            selected={dialog.selected}
            targets={targets}
          />
        ) : null
      }
      transcript={
        <HandoffTranscript
          rowsAfter={scene.receipt ? { [PROPOSE_TURN_ID]: receiptRow(scene.receipt) } : undefined}
          tail={state === "moved" ? DIVIDER : null}
          turns={scene.turns}
          workingLabel={scene.working ? "Claude on MacBook" : null}
        />
      }
    />
  );
}
