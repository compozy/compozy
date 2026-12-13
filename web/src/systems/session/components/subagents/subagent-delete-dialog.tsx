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
  if (!subagent) return null;
  const count = rows?.length ?? 1;
  const label = count > 1 ? `Delete ${count} subagents` : "Delete subagent";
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
        className="flex max-h-[calc(100dvh-2rem)] max-w-md flex-col overflow-y-auto wrap-anywhere"
        data-testid="subagent-delete-dialog"
      >
        <DialogHeader className="shrink-0">
          <DialogTitle>{label}</DialogTitle>
          <DialogDescription>
            {rows ? (
              <>
                This permanently removes <strong>{count} subagents</strong> and their session
                transcripts and history. They cannot be recovered.
              </>
            ) : (
              <>
                This permanently removes <strong>{subagent.title}</strong> and its session
                transcript and history. The subagent cannot be recovered.
              </>
            )}
          </DialogDescription>
        </DialogHeader>
        {rows ? <SubagentDeleteRows rows={rows} /> : null}
        {failure ? (
          <p role="alert" className="shrink-0 text-small-body text-destructive">
            Couldn't delete: {failure}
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
            Cancel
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
                Deleting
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
      aria-label="Subagents to delete"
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
            className="grid grid-cols-[minmax(0,1fr)_14px] items-center gap-x-2.5 px-3 py-1.5 text-form"
          >
            <span className="min-w-0 wrap-anywhere">{subagent.title}</span>
            <span className="grid size-3.5 place-items-center">
              {result?.status === "done" ? (
                <StateGlyph label="Deleted" size="sm" state="done" />
              ) : result?.status === "running" ? (
                <StateGlyph label="Deleting" size="sm" state="running" />
              ) : result?.status === "failed" ? (
                <StateGlyph label="Failed" size="sm" state="failed" />
              ) : null}
            </span>
            {result?.status === "failed" ? (
              <span className="col-span-2 text-micro wrap-anywhere text-destructive">
                Couldn't delete: {result.error}
              </span>
            ) : null}
          </li>
        ))}
        {hidden > 0 ? (
          <li className="px-3 py-1.5 text-micro text-subtle">and {hidden} more</li>
        ) : null}
      </ul>
    </div>
  );
}
