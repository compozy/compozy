import * as m from "@compozy/i18n/messages/transcript";
import { useLocale } from "@compozy/i18n/react";
import { RotateCcw, Trash2 } from "@compozy/ui/icons";

import { Button, Spinner } from "@compozy/ui";

import type { SessionProcessPolicy } from "../adapters/session-processes-api";
import type { SessionProcessChoiceCopy } from "../lib/session-process-choice";

export interface SessionDeleteActionsProps {
  isDeleting: boolean;
  /** The child tree is unresolved, so confirm and process answers wait for its count. */
  childrenPending?: boolean;
  /** Included children add processes the earlier answer never covered, so a retry asks again. */
  askOnRetry?: boolean;
  /** A failed attempt is on screen: Close and Retry replace Cancel and Delete. */
  retrying: boolean;
  /** Present while the targets have processes running; adds Keep processes running. */
  processChoice: SessionProcessChoiceCopy | null;
  deleteLabel: string;
  deletingLabel: string;
  retryLabel: string;
  onClose: () => void;
  onConfirm: (processes?: SessionProcessPolicy) => void;
  onRetry?: () => void;
}

/**
 * The delete dialogs' buttons: Cancel, Keep processes running while processes
 * run, and the destructive Delete (or Retry after a failure, which repeats the
 * answer already given).
 */
export function SessionDeleteActions({
  isDeleting,
  childrenPending = false,
  askOnRetry = false,
  retrying,
  processChoice,
  deleteLabel,
  deletingLabel,
  retryLabel,
  onClose,
  onConfirm,
  onRetry,
}: SessionDeleteActionsProps) {
  const locale = useLocale();

  const choice = retrying && !askOnRetry ? null : processChoice;
  const showRetry = retrying && choice === null;
  let confirmContent = (
    <>
      <Trash2 className="size-3" />
      {choice ? choice.confirmLabel : deleteLabel}
    </>
  );
  if (isDeleting) {
    confirmContent = (
      <>
        <Spinner className="size-3 motion-reduce:animate-none" />
        {deletingLabel}
      </>
    );
  } else if (showRetry) {
    confirmContent = (
      <>
        <RotateCcw className="size-3" />
        {retryLabel}
      </>
    );
  }
  return (
    <>
      <Button
        type="button"
        variant="ghost"
        onClick={onClose}
        disabled={isDeleting}
        data-testid="delete-dialog-cancel"
      >
        {retrying ? m.transcript_close({}, { locale }) : m.transcript_cancel({}, { locale })}
      </Button>
      {choice ? (
        <Button
          type="button"
          variant="outline"
          onClick={() => onConfirm("keep")}
          disabled={isDeleting || childrenPending}
          data-testid="delete-dialog-keep-processes"
        >
          {choice.keepLabel}
        </Button>
      ) : null}
      <Button
        type="button"
        variant="destructive"
        onClick={showRetry ? onRetry : () => onConfirm(choice ? "terminate" : undefined)}
        disabled={isDeleting || childrenPending}
        data-testid={showRetry ? "delete-dialog-retry" : "delete-dialog-confirm"}
      >
        {confirmContent}
      </Button>
    </>
  );
}
