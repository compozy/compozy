import * as sideMessages from "@compozy/i18n/messages/composer_states";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@compozy/ui";

import { SessionDeleteActions } from "./session-delete-actions";
import { SessionChildrenCheckbox } from "./session-children-checkbox";
import { SessionDeleteDialogSet } from "./session-delete-dialog-set";
import type { SessionBatchResult } from "../lib/session-batch";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import { sessionProcessChoiceCopy } from "../lib/session-process-choice";
import { sessionRunningProcesses } from "../lib/session-processes";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionChildrenChoice } from "../lib/session-tree";
import type { SessionPayload } from "../types";
import type { SessionDeleteSubagentRows } from "../hooks/session-lifecycle-types";

export interface SessionDeleteDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  session?: SessionPayload | null;
  sessions?: readonly SessionPayload[];
  results?: readonly SessionBatchResult[];
  onRetry?: () => void;
  isDeleting: boolean;
  /** Present when the targets have child sessions; absent keeps the dialog unchanged. */
  childSessions?: SessionChildrenChoice;
  /** The prepared target process count is stable for this dialog lifetime. */
  processCount?: number;
  /** The session has side chats (closed ones included): deleting it deletes them too (S5). */
  sideChats?: boolean;
  /** `processes` answers what happens to running processes; absent when none run. */
  onConfirm: (processes?: SessionProcessPolicy) => void;
  /** A mixed selection's subagents, counted and listed with the sessions. */
  subagents?: SessionDeleteSubagentRows;
}

/** Shared confirmation surface for every session deletion entry point. */
export function SessionDeleteDialog({
  open,
  onOpenChange,
  session: singleSession,
  sessions,
  results,
  onRetry,
  isDeleting,
  childSessions,
  processCount,
  sideChats = false,
  onConfirm,
  subagents,
}: SessionDeleteDialogProps) {
  if (sessions && sessions.length + (subagents?.entries.length ?? 0) > 1) {
    return (
      <SessionDeleteDialogSet
        open={open}
        onOpenChange={onOpenChange}
        sessions={sessions}
        results={results}
        onRetry={onRetry}
        isDeleting={isDeleting}
        childSessions={childSessions}
        processCount={processCount}
        onConfirm={onConfirm}
        subagents={subagents}
      />
    );
  }
  const session = sessions?.[0] ?? singleSession;
  if (!session) return null;
  return (
    <SingleSessionDeleteDialog
      open={open}
      onOpenChange={onOpenChange}
      session={session}
      results={results}
      onRetry={onRetry}
      isDeleting={isDeleting}
      childSessions={childSessions}
      processCount={processCount}
      sideChats={sideChats}
      onConfirm={onConfirm}
    />
  );
}

type SingleSessionDeleteDialogProps = Omit<SessionDeleteDialogProps, "session"> & {
  session: SessionPayload;
};

function SingleSessionDeleteDialog({
  open,
  onOpenChange,
  session,
  results,
  onRetry,
  isDeleting,
  childSessions,
  processCount,
  sideChats = false,
  onConfirm,
}: SingleSessionDeleteDialogProps) {
  const locale = useLocale();

  const childrenPending = childSessions?.pending === true;
  const rowKey = sessionRowKeyFor(session);
  const failure = results?.find(result => result.id === rowKey && result.status === "failed");
  const retrying = failure !== undefined && !isDeleting;
  const targetProcessCount = processCount ?? sessionRunningProcesses(session);
  const runningProcessCount = targetProcessCount + (childSessions?.includedProcessCount ?? 0);
  const processChoice =
    runningProcessCount > 0
      ? sessionProcessChoiceCopy("delete", 1, runningProcessCount, locale)
      : null;
  return (
    <Dialog
      open={open}
      disablePointerDismissal={isDeleting ? true : undefined}
      onOpenChange={(nextOpen, details) => {
        // Hold the confirmation through its request: cancel Escape/outside dismissals instead
        // of letting the dialog replay an open/close transition under the operator.
        if (isDeleting && !nextOpen) {
          details.cancel();
          return;
        }
        onOpenChange(nextOpen);
      }}
    >
      <DialogContent
        showCloseButton={!isDeleting}
        className="max-h-[calc(100dvh-2rem)] overflow-y-auto wrap-anywhere sm:max-w-xl"
        data-testid="delete-dialog"
      >
        <DialogHeader>
          <DialogTitle>{m.session_dialogs_delete_session({}, { locale })}</DialogTitle>
          <DialogDescription>
            <SessionDeleteDescription
              session={session}
              processDescription={processChoice?.description}
              sideChats={sideChats}
            />
          </DialogDescription>
        </DialogHeader>
        <SessionDeleteDetails
          childSessions={childSessions}
          childrenPending={childrenPending}
          isDeleting={isDeleting}
          retrying={retrying}
          failureError={failure?.error}
          processChoice={processChoice}
          onOpenChange={onOpenChange}
          onConfirm={onConfirm}
          onRetry={onRetry}
        />
      </DialogContent>
    </Dialog>
  );
}

function SessionDeleteDescription({
  session,
  processDescription,
  sideChats,
}: {
  session: SessionPayload;
  processDescription?: string;
  sideChats: boolean;
}) {
  const locale = useLocale();

  return (
    <>
      {m.session_dialogs_this_permanently_removes({}, { locale })}{" "}
      <strong>{session.name?.trim() || session.id}</strong>
      {m.session_dialogs_including_its_transcript_and_history_and_removes_it({}, { locale })}
      {processDescription ? ` ${processDescription}` : null}
      {sideChats ? ` ${sideMessages.composer_states_side_delete_line({}, { locale })}` : null}
    </>
  );
}

function SessionDeleteDetails({
  childSessions,
  childrenPending,
  isDeleting,
  retrying,
  failureError,
  processChoice,
  onOpenChange,
  onConfirm,
  onRetry,
}: {
  childSessions?: SessionChildrenChoice;
  childrenPending: boolean;
  isDeleting: boolean;
  retrying: boolean;
  failureError?: string;
  processChoice: ReturnType<typeof sessionProcessChoiceCopy> | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: (processes?: SessionProcessPolicy) => void;
  onRetry?: () => void;
}) {
  const locale = useLocale();

  return (
    <>
      {childSessions ? (
        <SessionChildrenCheckbox
          action="delete"
          choice={childSessions}
          disabled={isDeleting || childrenPending}
          showCheckbox={childSessions.count > 0}
        />
      ) : null}
      {retrying ? (
        <p role="alert" className="text-small-body wrap-anywhere text-destructive">
          {m.session_dialogs_couldnt_delete_2({}, { locale })} {failureError}
        </p>
      ) : null}
      <DialogFooter className="flex-wrap gap-2">
        <SessionDeleteActions
          childrenPending={childrenPending}
          askOnRetry={(childSessions?.includedProcessCount ?? 0) > 0}
          isDeleting={isDeleting}
          retrying={retrying}
          processChoice={processChoice}
          deleteLabel={m.session_dialogs_delete_session({}, { locale })}
          deletingLabel={m.session_dialogs_deleting({}, { locale })}
          retryLabel={m.session_dialogs_retry_1({}, { locale })}
          onClose={() => onOpenChange(false)}
          onConfirm={onConfirm}
          onRetry={onRetry}
        />
      </DialogFooter>
    </>
  );
}
