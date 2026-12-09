import type { ComputerId } from "@/lib/computer-scope";

import { useSessionMoveDialog } from "../hooks/use-session-move-dialog";
import type { SessionMoveAccessReason } from "../lib/session-move-preflight-view";
import type { SessionPayload } from "../types";
import { SessionMoveReleaseBlock } from "./session-move-release-block";
import { SessionMoveToComputerDialogView } from "./session-move-to-computer-dialog-view";

export interface SessionMoveToComputerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  source: SessionPayload;
  sourceComputer: ComputerId;
  onAccess: (reason: SessionMoveAccessReason) => void;
  onMoved: (moved: { computerId: ComputerId; sessionId: string }) => void;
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
  onAccess,
  onMoved,
  onOpenComputers,
}: SessionMoveToComputerDialogProps) {
  const dialog = useSessionMoveDialog({
    source,
    sourceComputer,
    onClose: () => onOpenChange(false),
    onAccess,
    onMoved,
  });
  const { model, phase, progress } = dialog;
  const hold = model.releaseHold;
  const profile = model.defaultProfile;
  const primaryLabel =
    phase === "writers-changed"
      ? "Stop and move"
      : phase === "failed"
        ? "Try again"
        : phase === "progress"
          ? `Move to ${dialog.targetName}`
          : model.primaryLabel;
  const onSubmit =
    phase === "writers-changed"
      ? dialog.confirmWriters
      : phase === "failed"
        ? dialog.retry
        : dialog.submit;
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
      onSubmit={onSubmit}
      open={open}
      pending={dialog.pending}
      phase={phase}
      primaryLabel={primaryLabel}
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
      sessionRefusal={dialog.accessReason ? null : refusal}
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
