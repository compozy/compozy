import { Sparkles, TriangleAlert } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import { ConfirmDialog, Marker } from "@compozy/ui";

import { definePrototype, type PrototypeProps } from "@protohq/cli";

import {
  SessionMoveToComputerDialogView,
  type SessionMoveToComputerDialogViewProps,
} from "@/systems/session/components/session-move-to-computer-dialog-view";
import type { SessionStatusMove } from "@/systems/session/components/session-status-line";
import {
  MOVE_BRANCH,
  MOVE_CAPTURE,
  MOVE_MACBOOK,
  MOVE_NOTES_AFTER_TURN,
  MOVE_NOTES_PROJECT_MISSING,
  MOVE_NOTES_WARNINGS,
  MOVE_PROFILES,
  MOVE_STEPS_FAILED,
  MOVE_STEPS_PREPARING,
  MOVE_TARGET_DEVBOX,
  MOVE_TARGETS_ELIGIBLE,
  MOVE_TARGETS_FLEET,
  MOVE_TARGETS_PROJECT_MISSING,
  MOVE_WRITERS,
  MOVE_WRITERS_CHANGED,
} from "@/systems/session/mocks/session-move-fixtures";

import { goToState } from "../always-on-agents-shared/go-to-state";
import {
  handoffSession,
  handoffSidebarLocalOnly,
  SOURCE_TURNS,
  SOURCE_TURNS_SETTLED,
  SOURCE_TURNS_WORKING,
} from "../session-machine-handoff-shared/handoff-fixtures";
import { HandoffPalette } from "../session-machine-handoff-shared/handoff-palette";
import { HandoffTranscript } from "../session-machine-handoff-shared/handoff-transcript";
import { HandoffWindow } from "../session-machine-handoff-shared/handoff-window";

export const meta = definePrototype({
  title: "Continue on another computer",
  spec: "session-machine-handoff",
  surface: "S1 S2 S3 S11",
  route: "/sessions/$id",
  states: [
    { id: "at-rest", label: "Session on the MacBook, dev server running" },
    { id: "menu-move", label: "Session menu · Move ▸ Continue on another computer" },
    { id: "palette", label: "Command palette · Continue on another computer" },
    { id: "dialog-devbox", label: "Dialog · devbox chosen, what moves and what stops" },
    {
      id: "dialog-unavailable",
      label: "Dialog · 11 computers with searchable picker and unavailable list",
    },
    { id: "dialog-project-missing", label: "Dialog · devbox has no copy of the project" },
    { id: "dialog-warnings", label: "Dialog · Ignored files deleted and a new branch name" },
    { id: "dialog-refusal", label: "Dialog · Changes too large to move" },
    { id: "dialog-no-computers", label: "Dialog · No other computer linked" },
    { id: "dialog-pro", label: "Pro · Continue on another computer needs Pro" },
    { id: "pending-after-turn", label: "Pending · Moves to devbox after this turn" },
    { id: "writers-changed", label: "Pending · New processes, confirm again" },
    { id: "progress", label: "Moving · One live step with its elapsed time" },
    { id: "failed", label: "Failed · Prepare on devbox failed, nothing lost" },
  ],
});

type DialogScene = Pick<
  SessionMoveToComputerDialogViewProps,
  | "phase"
  | "targets"
  | "primaryLabel"
  | "sessionRefusal"
  | "notes"
  | "writers"
  | "steps"
  | "defaultPickerOpen"
  | "defaultUnavailableOpen"
> & {
  selected: string | null;
  stepsNote?: ReactNode;
  /** Where the primary action leads. */
  next: string;
  move?: SessionStatusMove["phase"];
  /** Whether the agent is actively mid-turn while this dialog is open. */
  working?: boolean;
  /** Sidebar omits remote computers when none are linked. */
  localOnlySidebar?: boolean;
};

const DEVBOX_ID = MOVE_TARGET_DEVBOX.computerId;

const DIALOGS: Record<string, DialogScene> = {
  "dialog-devbox": {
    phase: "choose",
    targets: MOVE_TARGETS_FLEET,
    selected: DEVBOX_ID,
    notes: MOVE_NOTES_AFTER_TURN,
    writers: MOVE_WRITERS,
    primaryLabel: "Move to devbox",
    next: "pending-after-turn",
    working: true,
  },
  "dialog-unavailable": {
    phase: "choose",
    targets: MOVE_TARGETS_FLEET,
    selected: DEVBOX_ID,
    notes: MOVE_NOTES_AFTER_TURN,
    writers: MOVE_WRITERS,
    primaryLabel: "Move to devbox",
    next: "pending-after-turn",
    defaultPickerOpen: true,
    defaultUnavailableOpen: true,
    working: true,
  },
  "dialog-project-missing": {
    phase: "choose",
    targets: MOVE_TARGETS_PROJECT_MISSING,
    selected: DEVBOX_ID,
    notes: MOVE_NOTES_PROJECT_MISSING,
    writers: MOVE_WRITERS,
    primaryLabel: "Add project and move",
    next: "pending-after-turn",
    working: true,
  },
  "dialog-warnings": {
    phase: "choose",
    targets: MOVE_TARGETS_ELIGIBLE,
    selected: DEVBOX_ID,
    notes: MOVE_NOTES_WARNINGS,
    writers: MOVE_WRITERS,
    primaryLabel: "Move to devbox",
    next: "pending-after-turn",
    working: true,
  },
  "dialog-refusal": {
    phase: "choose",
    targets: MOVE_TARGETS_ELIGIBLE,
    selected: null,
    sessionRefusal: {
      message: "The changes are 612 MB. The limit is 500 MB.",
      hint: "Commit and push the large files, or raise the limit for moves.",
      actionLabel: "Raise the limit",
      onAction: () => undefined,
    },
    primaryLabel: "Move",
    next: "at-rest",
  },
  "dialog-no-computers": {
    phase: "choose",
    targets: [],
    selected: null,
    primaryLabel: "Move",
    next: "at-rest",
    localOnlySidebar: true,
  },
  "writers-changed": {
    phase: "writers-changed",
    targets: MOVE_TARGETS_ELIGIBLE,
    selected: DEVBOX_ID,
    writers: MOVE_WRITERS_CHANGED,
    primaryLabel: "Stop and move",
    next: "progress",
    move: "review",
  },
  progress: {
    phase: "progress",
    targets: MOVE_TARGETS_ELIGIBLE,
    selected: DEVBOX_ID,
    steps: MOVE_STEPS_PREPARING,
    stepsNote: "Stopped: dev server. It starts again on devbox when you run it there.",
    primaryLabel: "Move to devbox",
    next: "at-rest",
    move: "moving",
  },
  failed: {
    phase: "failed",
    targets: MOVE_TARGETS_ELIGIBLE,
    selected: DEVBOX_ID,
    steps: MOVE_STEPS_FAILED,
    stepsNote:
      "The session stays on MacBook with all its changes. Stopped: dev server. It was not restarted.",
    primaryLabel: "Try again",
    next: "progress",
  },
};

/** The dialog for one scene, with live selection, profile and message. */
function MoveDialog({ scene }: { scene: DialogScene }) {
  const [selection, setSelectedId] = useState<string>();
  const selectedId = selection ?? scene.selected;
  const [profile, setProfile] = useState<string>(MOVE_PROFILES[0]?.id ?? "");
  const [message, setMessage] = useState("");
  const [open, setOpen] = useState(true);
  const choosing = scene.phase === "choose";
  return (
    <SessionMoveToComputerDialogView
      capture={MOVE_CAPTURE}
      defaultPickerOpen={scene.defaultPickerOpen}
      defaultUnavailableOpen={scene.defaultUnavailableOpen}
      message={message}
      notes={scene.notes}
      onCancelMove={() => goToState("at-rest")}
      onMessageChange={setMessage}
      onOpenChange={next => {
        setOpen(next);
        if (!next && choosing) goToState("at-rest");
      }}
      onOpenComputers={() => undefined}
      onSelect={setSelectedId}
      onSubmit={() => goToState(scene.next)}
      open={open}
      phase={scene.phase}
      primaryLabel={
        choosing && selectedId && selectedId !== DEVBOX_ID
          ? `Move to ${scene.targets.find(row => row.computerId === selectedId)?.name ?? ""}`
          : scene.primaryLabel
      }
      profile={{ value: profile, options: MOVE_PROFILES, onChange: setProfile }}
      selectedId={selectedId}
      sessionRefusal={scene.sessionRefusal}
      source={MOVE_MACBOOK}
      steps={scene.steps}
      stepsNote={scene.stepsNote}
      targets={scene.targets}
      writers={scene.writers}
    />
  );
}

function ProDialog() {
  return (
    <ConfirmDialog
      cancelLabel="Not now"
      confirmIcon={Sparkles}
      confirmLabel="Upgrade"
      contentProps={{ initialFocus: undefined }}
      description="Continue on another computer is part of Compozy Pro."
      icon={Sparkles}
      iconTone="brand"
      note="Move a session with its conversation and its code to any computer you link, then pick it up there."
      noteTone="neutral"
      onConfirm={() => undefined}
      onOpenChange={open => {
        if (!open) goToState("at-rest");
      }}
      open
      title="Continue on another computer"
      tone="brand"
    />
  );
}

const openDialog = () => goToState("dialog-devbox");

const FAILED_MARKER = (
  <Marker icon={<TriangleAlert />} tone="destructive">
    <b>Move to devbox failed:</b> {MOVE_BRANCH} changed on devbox during the move. Stopped: dev
    server. It was not restarted.
  </Marker>
);

function sourceSessionFor(state: string, isWorking: boolean) {
  if (state === "writers-changed") {
    return { ...handoffSession("attention"), needsYouPhrase: "Move needs review" };
  }
  if (state === "progress") return handoffSession("idle");
  return handoffSession(isWorking ? "running" : "done");
}

function overlayFor(state: string, scene: DialogScene | undefined): ReactNode {
  if (scene) return <MoveDialog key={state} scene={scene} />;
  if (state === "palette") return <HandoffPalette onMoveToComputer={openDialog} />;
  if (state === "dialog-pro") return <ProDialog />;
  return null;
}

function moveComposer(pending: boolean, phase: SessionStatusMove["phase"] | undefined) {
  if (pending) return { placeholder: "Sending a message cancels the move to devbox" };
  if (phase === "moving") return { placeholder: "Moving to devbox…", disabled: true };
  return undefined;
}

export default function MoveFromSessionPrototype({ state }: PrototypeProps) {
  const pending = state === "pending-after-turn";
  const scene = DIALOGS[state];
  const movePhase: SessionStatusMove["phase"] | undefined = pending ? "after-turn" : scene?.move;
  const isWorking = pending || Boolean(scene?.working);
  const isSettledMoveState =
    state === "writers-changed" || state === "progress" || state === "failed";
  const localOnlySidebar = state === "dialog-pro" || Boolean(scene?.localOnlySidebar);

  const active = sourceSessionFor(state, isWorking);

  const turns = isWorking
    ? SOURCE_TURNS_WORKING
    : isSettledMoveState
      ? SOURCE_TURNS_SETTLED
      : SOURCE_TURNS;

  const overlay = overlayFor(state, scene);

  return (
    <HandoffWindow
      active={active}
      composer={moveComposer(pending, movePhase)}
      key={state}
      move={
        movePhase
          ? {
              phase: movePhase,
              targetName: "devbox",
              onAction: () => goToState(movePhase === "review" ? "writers-changed" : "at-rest"),
            }
          : null
      }
      overlay={overlay}
      rowMenu={{ open: state === "menu-move", onMoveToComputer: openDialog }}
      sessions={localOnlySidebar ? handoffSidebarLocalOnly(active) : undefined}
      transcript={
        <HandoffTranscript
          tail={state === "failed" ? FAILED_MARKER : null}
          turns={turns}
          workingLabel={isWorking ? "Claude on MacBook" : null}
        />
      }
    />
  );
}
