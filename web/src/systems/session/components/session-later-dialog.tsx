import { markdownLineToPlainText } from "@compozy/client-core/transcript";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { useRef, useState, type FormEvent } from "react";
import { Bookmark } from "@compozy/ui/icons";

import {
  Button,
  DateTimePicker,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
  MarkdownEditor,
  Spinner,
} from "@compozy/ui";

import type { SessionLaterConfirmation } from "../hooks/use-session-later-actions";
import type { MoveSessionToLaterRequest } from "../adapters/session-later-api";
import { laterReasonError, laterReturnAtFromDate, laterReturnPresets } from "../lib/session-later";
import { useSessionTitleOf } from "../hooks/use-session-display-title";

export type SessionLaterDialogProps = SessionLaterConfirmation;

function laterDialogTitle(count: number, locale: Locale): string {
  return count === 1
    ? m.session_dialogs_move_to_later({}, { locale })
    : m.session_dialogs_move_count_sessions_to_later({ count }, { locale });
}

/** Parking stops the tree, so the dialog says so before the operator confirms. */
function laterDialogDescription(
  count: number,
  title: string | null,
  locale: Locale,
  returnDate: Date | null
): string {
  const date = returnDate?.toLocaleString(locale, { dateStyle: "medium", timeStyle: "short" });
  if (count === 1) {
    // Titles can carry Markdown from the agent; the quote reads it as plain text.
    const plain = title ? markdownLineToPlainText(title) : "";
    const subject = plain ? `“${plain}”` : m.session_dialogs_this_session({}, { locale });
    if (date) return m.session_dialogs_later_scheduled({ subject, date }, { locale });
    return m.session_dialogs_subject_stops_with_everything_it_runs_and_stays(
      { subject },
      { locale }
    );
  }
  if (date) return m.session_dialogs_later_scheduled_bulk({ date }, { locale });
  return m.session_dialogs_these_sessions_stop_with_everything_they_run_and({}, { locale });
}

function SessionLaterForm({
  count,
  title,
  isMoving,
  onCancel,
  onConfirm,
}: {
  count: number;
  /** The one session's title; absent for a bulk move. */
  title: string | null;
  isMoving: boolean;
  onCancel: () => void;
  onConfirm: (request: MoveSessionToLaterRequest) => void;
}) {
  const locale = useLocale();

  const [reason, setReason] = useState("");
  const [returnDate, setReturnDate] = useState<Date | null>(null);
  const [submitted, setSubmitted] = useState(false);
  // The earliest pick and the suggestions are fixed when the dialog opens.
  const [{ min, presets }] = useState(() => ({
    min: new Date(),
    presets: laterReturnPresets(locale),
  }));
  const formRef = useRef<HTMLFormElement>(null);
  const reasonError = laterReasonError(reason, locale);
  const returnAt = laterReturnAtFromDate(returnDate, undefined, locale);
  // The return date is checked on submit: a picked time can pass while the dialog is open.
  const returnError = submitted ? returnAt.error : null;

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    setSubmitted(true);
    // Read the clock now, not at the last render: the picked time may have passed.
    const checked = laterReturnAtFromDate(returnDate, undefined, locale);
    if (isMoving || reasonError || checked.error) return;
    const trimmed = reason.trim();
    onConfirm({
      ...(trimmed ? { reason: trimmed } : {}),
      ...(checked.returnAt ? { return_at: checked.returnAt } : {}),
    });
  };

  return (
    <form className="flex flex-col gap-4" noValidate onSubmit={submit} ref={formRef}>
      <DialogHeader>
        <DialogTitle>{laterDialogTitle(count, locale)}</DialogTitle>
        <DialogDescription>
          {laterDialogDescription(count, title, locale, returnDate)}
        </DialogDescription>
      </DialogHeader>
      <Field data-invalid={Boolean(reasonError)}>
        <FieldLabel id="session-later-reason-label">
          {m.session_dialogs_reason({}, { locale })}
        </FieldLabel>
        <MarkdownEditor
          aria-describedby={reasonError ? "session-later-reason-error" : undefined}
          aria-invalid={Boolean(reasonError)}
          aria-labelledby="session-later-reason-label"
          autoFocus
          data-testid="session-later-reason"
          disabled={isMoving}
          id="session-later-reason"
          onSubmit={() => formRef.current?.requestSubmit()}
          onValueChange={setReason}
          placeholder={m.session_dialogs_optional_why_it_waits_what_to_pick_up({}, { locale })}
          value={reason}
        />
        {reasonError ? (
          <FieldError id="session-later-reason-error">{reasonError}</FieldError>
        ) : null}
      </Field>
      <Field data-invalid={Boolean(returnError)}>
        <FieldLabel id="session-later-return-label">
          {m.session_dialogs_remind_me_on({}, { locale })}
        </FieldLabel>
        <DateTimePicker
          aria-describedby="session-later-return-hint"
          aria-invalid={Boolean(returnError)}
          aria-labelledby="session-later-return-label"
          data-testid="session-later-return"
          disabled={isMoving}
          id="session-later-return"
          min={min}
          onValueChange={setReturnDate}
          placeholder={m.session_dialogs_pick_a_date({}, { locale })}
          presets={presets}
          value={returnDate}
        />
        {returnError ? (
          <FieldError data-testid="session-later-return-error" id="session-later-return-hint">
            {returnError}
          </FieldError>
        ) : (
          <FieldDescription id="session-later-return-hint">
            {m.session_dialogs_optional_on_this_date_it_comes_back_to({}, { locale })}
          </FieldDescription>
        )}
      </Field>
      <DialogFooter className="gap-2">
        <Button
          data-testid="session-later-cancel"
          disabled={isMoving}
          onClick={onCancel}
          type="button"
          variant="ghost"
        >
          {m.session_dialogs_cancel({}, { locale })}
        </Button>
        <Button
          data-testid="session-later-confirm"
          disabled={isMoving || Boolean(reasonError)}
          type="submit"
        >
          {isMoving ? (
            <>
              <Spinner className="size-3" />
              {m.session_dialogs_moving_to_later({}, { locale })}
            </>
          ) : (
            <>
              <Bookmark className="size-3" />
              {m.session_dialogs_move_to_later({}, { locale })}
            </>
          )}
        </Button>
      </DialogFooter>
    </form>
  );
}

/**
 * Move to Later for one session or a selection: an optional Markdown reason and
 * an optional return date. Parking stops the session tree first, so the dialog
 * stays open with a pending confirm until the daemon answers.
 */
export function SessionLaterDialog({
  open,
  onOpenChange,
  sessions,
  isMoving,
  onConfirm,
}: SessionLaterDialogProps) {
  const only = sessions.length === 1 ? sessions[0] : undefined;
  const titleOf = useSessionTitleOf();
  return (
    <Dialog
      disablePointerDismissal
      open={open}
      onOpenChange={nextOpen => {
        if (isMoving && !nextOpen) return;
        onOpenChange(nextOpen);
      }}
    >
      <DialogContent
        className="sm:max-w-lg"
        data-testid="session-later-dialog"
        showCloseButton={!isMoving}
      >
        <SessionLaterForm
          count={sessions.length}
          isMoving={isMoving}
          key={open ? "open" : "closed"}
          onCancel={() => onOpenChange(false)}
          onConfirm={onConfirm}
          title={only ? titleOf(only) : null}
        />
      </DialogContent>
    </Dialog>
  );
}
