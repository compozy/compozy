import * as m from "@compozy/i18n/messages/session_subagents";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Spinner,
  StateGlyph,
} from "@compozy/ui";
import { Trash2 } from "@compozy/ui/icons";

import type {
  SubagentDeleteDialogModel,
  SubagentDeleteRow,
} from "../../hooks/use-session-subagent-actions";

/** A selection's confirmation lists this many rows, then "and {N} more". */
const VISIBLE_ROWS = 5;

export type SubagentDeleteDialogProps = SubagentDeleteDialogModel;

/**
 * Confirmation for permanently removing a delegated subagent and its child
 * session, or a selection of them with one receipt per row. While the request
 * runs, Escape and outside clicks cannot dismiss the dialog: the outcome (the
 * rows leaving the rail, or why they stayed) must be seen.
 */
export function SubagentDeleteDialog({
  open,
  subagent,
  rows,
  isDeleting,
  failure,
  onOpenChange,
  onConfirm,
}: SubagentDeleteDialogProps) {
  const locale = useLocale();

  if (!subagent) return null;
  const count = rows?.length ?? 1;
  const label =
    count > 1
      ? m.session_subagents_delete_count_subagents({ count }, { locale })
      : m.session_subagents_delete_subagent({}, { locale });
  return (
    <Dialog
      open={open}
      disablePointerDismissal={isDeleting}
      onOpenChange={(nextOpen, details) => {
        if (!nextOpen && isDeleting) {
          details.cancel();
          return;
        }
        onOpenChange(nextOpen);
      }}
    >
      <DialogContent
        showCloseButton={!isDeleting}
        className="flex max-h-[calc(100dvh-2rem)] flex-col overflow-y-auto wrap-anywhere sm:max-w-md"
        data-testid="subagent-delete-dialog"
      >
        <DialogHeader className="shrink-0">
          <DialogTitle>{label}</DialogTitle>
          <DialogDescription>
            {rows ? (
              <>
                {m.session_subagents_this_permanently_removes({}, { locale })}{" "}
                <strong>
                  {count} {m.session_subagents_subagents_2({}, { locale })}
                </strong>{" "}
                {m.session_subagents_and_their_session_transcripts_and_history_they_cannot(
                  {},
                  { locale }
                )}
              </>
            ) : (
              <>
                {m.session_subagents_this_permanently_removes({}, { locale })}{" "}
                <strong>{subagent.title}</strong>{" "}
                {m.session_subagents_and_its_session_transcript_and_history_the_subagent(
                  {},
                  { locale }
                )}
              </>
            )}
          </DialogDescription>
        </DialogHeader>
        {rows ? <SubagentDeleteRows rows={rows} /> : null}
        {failure ? (
          <p role="alert" className="shrink-0 text-small-body text-destructive">
            {m.session_subagents_couldnt_delete({}, { locale })} {failure}
          </p>
        ) : null}
        <DialogFooter className="shrink-0 flex-wrap gap-2">
          <Button
            type="button"
            variant="ghost"
            disabled={isDeleting}
            onClick={() => onOpenChange(false)}
            data-testid="subagent-delete-dialog-cancel"
          >
            {m.session_subagents_cancel({}, { locale })}
          </Button>
          <Button
            type="button"
            variant="destructive"
            disabled={isDeleting}
            onClick={onConfirm}
            data-testid="subagent-delete-dialog-confirm"
          >
            {isDeleting ? (
              <>
                <Spinner className="size-3 motion-reduce:animate-none" />
                {m.session_subagents_deleting({}, { locale })}
              </>
            ) : (
              <>
                <Trash2 className="size-3" />
                {label}
              </>
            )}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** The selection's rows with each one's receipt: deleted, deleting, or why it failed. */
function SubagentDeleteRows({ rows }: { rows: readonly SubagentDeleteRow[] }) {
  const locale = useLocale();

  // A failed row past the preview stays listed with its error until Retry or dismissal.
  const shown = [
    ...rows.slice(0, VISIBLE_ROWS),
    ...rows.slice(VISIBLE_ROWS).filter(row => row.result?.status === "failed"),
  ];
  const hidden = rows.length - shown.length;
  // Many failed rows scroll here, so the footer's Retry stays in view.
  return (
    <div
      role="region"
      aria-label={m.session_subagents_subagents_to_delete({}, { locale })}
      tabIndex={0}
      className="min-h-0 overflow-y-auto rounded-lg focus-visible:shadow-focus-inset focus-visible:outline-none"
    >
      <ul
        className="overflow-hidden rounded-lg bg-sunken py-1"
        data-testid="subagent-delete-dialog-rows"
      >
        {shown.map(({ key, subagent, result }) => (
          <li
            key={key}
            className="grid grid-cols-[minmax(0,1fr)_14px] items-center gap-x-2.5 px-3 py-1.5 text-small-body"
          >
            <span className="min-w-0 wrap-anywhere">{subagent.title}</span>
            <span className="grid size-3.5 place-items-center">
              {result?.status === "done" ? (
                <StateGlyph
                  label={m.session_subagents_deleted({}, { locale })}
                  size="sm"
                  state="done"
                />
              ) : result?.status === "running" ? (
                <StateGlyph
                  label={m.session_subagents_deleting({}, { locale })}
                  size="sm"
                  state="running"
                />
              ) : result?.status === "failed" ? (
                <StateGlyph
                  label={m.session_subagents_failed({}, { locale })}
                  size="sm"
                  state="failed"
                />
              ) : null}
            </span>
            {result?.status === "failed" ? (
              <span className="col-span-2 text-micro wrap-anywhere text-destructive">
                {m.session_subagents_couldnt_delete({}, { locale })} {result.error}
              </span>
            ) : null}
          </li>
        ))}
        {hidden > 0 ? (
          <li className="px-3 py-1.5 text-micro text-subtle">
            {m.session_subagents_and({}, { locale })} {hidden}{" "}
            {m.session_subagents_more({}, { locale })}
          </li>
        ) : null}
      </ul>
    </div>
  );
}
