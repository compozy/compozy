import { useState, type ReactNode } from "react";

import { definePrototype, type PrototypeProps } from "@protohq/cli";

import type { SessionMoveArrivalLine } from "@/systems/session/components/session-move-arrival-notice";
import { SessionMoveReleaseBlock } from "@/systems/session/components/session-move-release-block";
import { SessionMoveToComputerDialogView } from "@/systems/session/components/session-move-to-computer-dialog-view";
import { SessionResumeFailure } from "@/systems/session/components/session-resume-failure";
import type { SessionMoveTargetRow } from "@/systems/session/lib/session-move-view";
import {
  MOVE_BRANCH,
  MOVE_DEVBOX_COMPUTER,
  MOVE_PROFILES,
  MOVE_TARGET_STUDIO,
} from "@/systems/session/mocks/session-move-fixtures";

import { goToState } from "../always-on-agents-shared/go-to-state";
import {
  handoffSessionOnDevbox,
  handoffSidebar,
  SOURCE_TURNS_SETTLED,
} from "../session-machine-handoff-shared/handoff-fixtures";
import {
  HandoffTranscript,
  type HandoffTurn,
} from "../session-machine-handoff-shared/handoff-transcript";
import { HandoffWindow } from "../session-machine-handoff-shared/handoff-window";
import {
  arrivalTurns,
  ARRIVAL_TURNS_DONE,
  ARRIVAL_TURNS_SETUP_FAILED,
  ASK_ATTACHMENTS,
  ATTACHMENT_TURN_ID,
  DERIVED_BRANCH,
  DEVBOX,
  KEPT_WORKTREE_FILES,
  KEPT_WORKTREE_IGNORED,
  MOVE_BACK_CAPTURE,
  MOVE_BACK_NOTES,
  MOVE_BACK_TARGETS,
  MOVE_BACK_TARGETS_DIVERGED,
  TRUNCATED_COUNT,
  TRUNCATED_FIRST,
} from "./arrived-fixtures";
import { ArrivedHead, type EarlierConversationProps } from "./arrived-transcript";

export const meta = definePrototype({
  title: "Session arrived on devbox",
  spec: "session-machine-handoff",
  surface: "S4 S7 S8 S2",
  route: "/sessions/$id",
  states: [
    { id: "arrived", label: "Arrived · the agent checks the changes and runs the suite" },
    { id: "divider-detail", label: "Divider · what came along and what stopped on MacBook" },
    { id: "history-truncated", label: "Long history · 1,284 earlier items not copied" },
    { id: "attachment-not-copied", label: "Earlier conversation · a screenshot not copied" },
    { id: "setup-failed", label: "Setup failed on devbox · the session still works" },
    { id: "derived-branch", label: "Branch continues as fix/checkout-flake-moved-3f9a" },
    { id: "first-turn-failed", label: "First turn failed · Try again" },
    { id: "pr-watch", label: "PR #412 watched again on devbox" },
    {
      id: "sidebar-after-move",
      label: "Sidebar · the session runs under devbox, moved copy archived",
    },
    { id: "move-back", label: "Move back · MacBook is This computer" },
    { id: "move-back-release", label: "Move back · Release and move the kept worktree" },
    { id: "move-back-diverged", label: "Move back · branch differs on MacBook" },
  ],
});

interface Scene {
  turns: readonly HandoffTurn[];
  earlier?: Partial<EarlierConversationProps>;
  lines?: readonly SessionMoveArrivalLine[];
  working?: boolean;
  state?: "running" | "attention" | "done";
  /** Keep the top of the transcript visible when the state highlights earlier history or the divider popover. */
  pinToBottom?: boolean;
}

const PR_LINE: SessionMoveArrivalLine = { kind: "pull-request", label: "PR #412", watched: true };

const SCENES: Record<string, Scene> = {
  arrived: { turns: arrivalTurns(), working: true },
  "divider-detail": { turns: arrivalTurns(), working: true, pinToBottom: false },
  "history-truncated": {
    turns: arrivalTurns(),
    earlier: { firstTurns: TRUNCATED_FIRST, notCopied: TRUNCATED_COUNT, defaultExpanded: true },
    working: true,
    pinToBottom: false,
  },
  "attachment-not-copied": {
    turns: arrivalTurns(),
    earlier: { attachments: { [ATTACHMENT_TURN_ID]: ASK_ATTACHMENTS }, defaultExpanded: true },
    working: true,
    pinToBottom: false,
  },
  "setup-failed": {
    turns: ARRIVAL_TURNS_SETUP_FAILED,
    lines: [
      { kind: "setup-failed", error: "npm ci exited with code 1 (ERESOLVE in @playwright/test)." },
    ],
    working: true,
  },
  "derived-branch": {
    turns: arrivalTurns(DERIVED_BRANCH),
    lines: [{ kind: "derived-branch", branch: MOVE_BRANCH, derived: DERIVED_BRANCH }],
    working: true,
  },
  "first-turn-failed": { turns: [], state: "attention" },
  "pr-watch": {
    turns: arrivalTurns(),
    lines: [PR_LINE, { kind: "monitors-cancelled", names: ["the 30-minute CI timer"] }],
    working: true,
  },
  "sidebar-after-move": { turns: ARRIVAL_TURNS_DONE, lines: [PR_LINE], state: "done" },
};

type MoveBackPhase = "move-back" | "move-back-release" | "move-back-diverged";

const MOVE_BACK: Record<
  MoveBackPhase,
  {
    targets: readonly SessionMoveTargetRow[];
    selected: string | null;
    primary: string;
    openPicker?: boolean;
  }
> = {
  "move-back": { targets: MOVE_BACK_TARGETS, selected: "local", primary: "Move to MacBook" },
  "move-back-release": {
    targets: MOVE_BACK_TARGETS,
    selected: "local",
    primary: "Release and move",
  },
  "move-back-diverged": {
    targets: MOVE_BACK_TARGETS_DIVERGED,
    selected: MOVE_TARGET_STUDIO.computerId,
    primary: "Move to studio",
    openPicker: true,
  },
};

function MoveBackDialog({ phase }: { phase: MoveBackPhase }) {
  const scene = MOVE_BACK[phase];
  const [selectedId, setSelectedId] = useState(scene.selected);
  const [profile, setProfile] = useState<string>(MOVE_PROFILES[0]?.id ?? "");
  const [message, setMessage] = useState("");
  const [open, setOpen] = useState(true);
  const selected = scene.targets.find(row => row.computerId === selectedId) ?? null;
  const release = phase === "move-back-release" && selectedId === "local";
  return (
    <SessionMoveToComputerDialogView
      capture={MOVE_BACK_CAPTURE}
      defaultPickerOpen={scene.openPicker}
      defaultUnavailableOpen={scene.openPicker}
      message={message}
      notes={MOVE_BACK_NOTES}
      onMessageChange={setMessage}
      onOpenChange={next => {
        setOpen(next);
        if (!next) goToState("arrived");
      }}
      onSelect={setSelectedId}
      onSubmit={() => goToState("arrived")}
      open={open}
      phase="choose"
      primaryLabel={
        release ? "Release and move" : selected ? `Move to ${selected.name}` : scene.primary
      }
      profile={{ value: profile, options: MOVE_PROFILES, onChange: setProfile }}
      releaseBlock={
        release ? (
          <SessionMoveReleaseBlock
            branch={MOVE_BRANCH}
            files={KEPT_WORKTREE_FILES}
            ignoredCount={KEPT_WORKTREE_IGNORED}
            targetName="MacBook"
          />
        ) : null
      }
      selectedId={selectedId}
      source={DEVBOX}
      targets={scene.targets}
    />
  );
}

function FirstTurnFailure() {
  const [retrying, setRetrying] = useState(false);
  return (
    <SessionResumeFailure
      isRetrying={retrying}
      message="The session moved, but the agent could not start its first turn: claude-agent-acp exited with code 1. The conversation and the changes are here. Try again, or send a message."
      missingProvider={null}
      onDismiss={() => goToState("arrived")}
      onRetry={() => {
        setRetrying(true);
        goToState("arrived");
      }}
      sessionId="sess-checkout-flake-devbox"
      title="Couldn't start the agent on devbox"
    />
  );
}

export default function SessionArrivedPrototype({ state }: PrototypeProps) {
  const moveBack = state in MOVE_BACK ? (state as MoveBackPhase) : null;
  const scene = (moveBack ? SCENES["sidebar-after-move"] : SCENES[state]) ?? SCENES.arrived!;
  const failed = state === "first-turn-failed";
  const baseActive = handoffSessionOnDevbox(scene.state ?? "running");
  const active = failed ? { ...baseActive, needsYouPhrase: "Couldn't start" } : baseActive;

  let overlay: ReactNode = null;
  if (moveBack) overlay = <MoveBackDialog key={state} phase={moveBack} />;

  return (
    <HandoffWindow
      active={active}
      activeComputer={MOVE_DEVBOX_COMPUTER}
      composer={{ processControl: undefined }}
      hostName="MacBook"
      key={state}
      overlay={overlay}
      rowMenu={{ open: false, onMoveToComputer: () => goToState("move-back") }}
      sessions={handoffSidebar(active)}
      transcript={
        <HandoffTranscript
          head={
            <ArrivedHead
              detailOpen={state === "divider-detail"}
              earlier={{ turns: SOURCE_TURNS_SETTLED, ...scene.earlier }}
              lines={scene.lines}
              notice={failed ? <FirstTurnFailure /> : null}
            />
          }
          pinToBottom={scene.pinToBottom ?? true}
          turns={scene.turns}
          workingLabel={scene.working ? "Claude on devbox" : null}
        />
      }
    />
  );
}
