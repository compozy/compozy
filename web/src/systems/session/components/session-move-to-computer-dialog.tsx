import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import type { ComputerId } from "@/lib/computer-scope";

import {
  useSessionMoveDialog,
  type SessionMoveDialogState,
} from "../hooks/use-session-move-dialog";
import type { SessionPayload } from "../types";
import { SessionMoveAccessDialog } from "./session-move-access-dialog";
import { SessionMoveChildren } from "@/systems/session/components/session-move-children";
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
    preflightEnabled: open,
    source,
    sourceComputer,
    onClose: () => onOpenChange(false),
    openInThisWindow,
  });
  if (dialog.accessReason) {
    return (
      <SessionMoveAccessDialog
        onLinked={() => void dialog.refreshPreflight()}
        onOpenChange={onOpenChange}
        open={open}
        reason={dialog.accessReason}
        refreshing={dialog.isPreflightFetching}
      />
    );
  }
  return (
    <MoveDialogContent
      dialog={dialog}
      source={source}
      sourceComputer={sourceComputer}
      open={open && !dialog.progress?.moved}
      onOpenChange={onOpenChange}
      onOpenComputers={onOpenComputers}
    />
  );
}

function moveDialogSubmit(dialog: SessionMoveDialogState, locale: Locale = getLocale()) {
  switch (dialog.phase) {
    case "writers-changed":
      return {
        label: m.session_moves_stop_and_move({}, { locale }),
        submit: dialog.confirmWriters,
      };
    case "failed":
      return { label: m.session_moves_try_again({}, { locale }), submit: dialog.retry };
    case "progress":
      return {
        label: m.session_moves_move_to_name({ name: dialog.targetName }, { locale }),
        submit: dialog.submit,
      };
    default:
      return { label: dialog.model.primaryLabel, submit: dialog.submit };
  }
}

function MoveDialogContent({
  dialog,
  source,
  sourceComputer,
  open,
  onOpenChange,
  onOpenComputers,
}: Pick<
  SessionMoveToComputerDialogProps,
  "open" | "onOpenChange" | "onOpenComputers" | "source" | "sourceComputer"
> & {
  dialog: SessionMoveDialogState;
}) {
  const locale = useLocale();

  const { model, phase, progress } = dialog;
  const hold = model.releaseHold;
  const { label, submit } = moveDialogSubmit(dialog, locale);
  const refusal = dialog.preflightError
    ? { message: dialog.preflightError }
    : dialog.sessionRefusal;
  return (
    <SessionMoveToComputerDialogView
      capture={dialog.capture}
      committed={progress?.committed ?? false}
      error={dialog.error}
      canSubmit={phase !== "choose" || dialog.model.canSubmit}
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
      profile={dialog.profile}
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
      refusalDetails={
        dialog.sessionRefusal?.code === "move_live_descendants" ? (
          <SessionMoveChildren
            key={dialog.preflightUpdatedAt}
            source={source}
            computerId={sourceComputer}
            refresh={dialog.refreshPreflight}
          />
        ) : null
      }
      onRetryPreflight={dialog.retryPreflight ?? (() => void dialog.refreshPreflight())}
      refreshing={dialog.isPreflightFetching}
      source={dialog.source}
      steps={progress?.steps}
      stepsNote={
        progress?.note ??
        (progress?.committed
          ? m.session_moves_waiting_for_target_name_to_start_the_session(
              { target_name: dialog.targetName },
              { locale }
            )
          : null)
      }
      targetLoading={dialog.targetLoading}
      targets={dialog.targets}
      writers={dialog.writers}
      writersNotice={dialog.writersNotice}
    />
  );
}
