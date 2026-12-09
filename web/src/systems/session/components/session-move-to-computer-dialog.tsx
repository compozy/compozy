import type { ComputerId } from "@/lib/computer-scope";

import { useSessionMoveAccess } from "../hooks/use-session-move-access";
import {
  useSessionMoveDialog,
  type SessionMoveDialogState,
} from "../hooks/use-session-move-dialog";
import type { SessionPayload } from "../types";
import { SessionMoveAccessDialogView } from "./session-move-access-dialog-view";
import { SessionMoveReleaseBlock } from "./session-move-release-block";
import { SessionMoveToComputerDialogView } from "./session-move-to-computer-dialog-view";

export interface SessionMoveToComputerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  source: SessionPayload;
  sourceComputer: ComputerId;
  openInThisWindow?: (session: SessionPayload) => void;
  onOpenComputers: () => void;
}

const NO_PROFILE_CHANGE = () => undefined;

/**
 * "Continue on another computer" (`_uiux.md` S2, S3), driven by the controller's preflight. It
 * stays open while the move runs, and closes when the window retargets to the new copy.
 */
export function SessionMoveToComputerDialog({
  open,
  onOpenChange,
  source,
  sourceComputer,
  openInThisWindow,
  onOpenComputers,
}: SessionMoveToComputerDialogProps) {
  const dialog = useSessionMoveDialog({
    source,
    sourceComputer,
    onClose: () => onOpenChange(false),
    openInThisWindow,
  });
  const access = useSessionMoveAccess();
  if (dialog.accessReason) {
    return (
      <SessionMoveAccessDialogView
        onAction={() => {
          onOpenChange(false);
          if (dialog.accessReason === "upgrade") access.upgrade();
          else access.openComputers();
        }}
        onOpenChange={onOpenChange}
        open={open}
        pending={false}
        reason={dialog.accessReason}
      />
    );
  }
  return (
    <MoveDialogContent
      dialog={dialog}
      open={open && !dialog.progress?.moved}
      onOpenChange={onOpenChange}
      onOpenComputers={onOpenComputers}
    />
  );
}

function moveDialogSubmit(dialog: SessionMoveDialogState) {
  switch (dialog.phase) {
    case "writers-changed":
      return { label: "Stop and move", submit: dialog.confirmWriters };
    case "failed":
      return { label: "Try again", submit: dialog.retry };
    case "progress":
      return { label: `Move to ${dialog.targetName}`, submit: dialog.submit };
    default:
      return { label: dialog.model.primaryLabel, submit: dialog.submit };
  }
}

function MoveDialogContent({
  dialog,
  open,
  onOpenChange,
  onOpenComputers,
}: Pick<SessionMoveToComputerDialogProps, "open" | "onOpenChange" | "onOpenComputers"> & {
  dialog: SessionMoveDialogState;
}) {
  const { model, phase, progress } = dialog;
  const hold = model.releaseHold;
  const profile = model.defaultProfile;
  const { label, submit } = moveDialogSubmit(dialog);
  const refusal =
    dialog.sessionRefusal ?? (dialog.preflightError ? { message: dialog.preflightError } : null);
  return (
    <SessionMoveToComputerDialogView
      capture={dialog.capture}
      committed={progress?.committed ?? false}
      error={dialog.error}
      loading={dialog.loading}
      message={dialog.message}
      notes={model.notes}
      onCancelMove={dialog.cancelMove}
      onMessageChange={dialog.setMessage}
      onOpenChange={onOpenChange}
      onOpenComputers={onOpenComputers}
      onSelect={dialog.select}
      onSubmit={submit}
      open={open}
      pending={dialog.pending}
      phase={phase}
      primaryLabel={label}
      profile={profile ? { value: profile, options: [profile], onChange: NO_PROFILE_CHANGE } : null}
      releaseBlock={
        hold && model.target ? (
          <SessionMoveReleaseBlock
            branch={hold.branch}
            files={hold.files}
            ignoredCount={hold.ignoredCount}
            stale={dialog.releaseStale}
            targetName={model.target.name}
          />
        ) : null
      }
      selectedId={dialog.selectedId}
      sessionRefusal={refusal}
      source={dialog.source}
      steps={progress?.steps}
      stepsNote={
        progress?.note ??
        (progress?.committed ? `Waiting for ${dialog.targetName} to start the session.` : null)
      }
      targets={dialog.targets}
      writers={dialog.writers}
      writersNotice={dialog.writersNotice}
    />
  );
}
