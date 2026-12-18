import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  HelpTip,
} from "@compozy/ui";
import { AlertTriangle, Bot, CircleStop, FilePenLine, History, Trash2 } from "@compozy/ui/icons";

import type { SessionSideItem } from "../../adapters/session-side-api";
import { SIDE_CHAT_COPY, sideChatTitle } from "../../lib/session-side";
import { sideChatStoppable } from "../../lib/session-side-signal";

function DeleteEffect({
  icon: Icon,
  label,
  effect,
  hint,
}: {
  icon: typeof Bot;
  label: string;
  effect: string;
  hint?: string;
}) {
  return (
    <div className="flex min-h-10 items-center justify-between gap-3">
      <dt className="flex min-w-0 items-center gap-2.5 text-fg-2">
        <Icon aria-hidden="true" className="size-4 shrink-0 text-subtle" />
        {label}
        {hint ? <HelpTip label={hint}>{hint}</HelpTip> : null}
      </dt>
      <dd className="text-right text-fg tabular-nums">{effect}</dd>
    </div>
  );
}

/**
 * The family changed since the list was read (`409 session_side_family_changed`): one short note
 * with what grew, and the operator confirms again against the refreshed count.
 */
function DeleteConflictNote({ added, count }: { added: number; count: number }) {
  return (
    <p
      className="flex items-start gap-2 pb-1 pl-2 text-small-body text-pretty text-warning"
      data-testid="side-chat-delete-conflict-note"
      role="status"
    >
      <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
      {added > 0
        ? `${added} new ${added === 1 ? "subagent" : "subagents"} started. Confirm to delete all ${count}.`
        : SIDE_CHAT_COPY.deleteChanged}
    </p>
  );
}

export interface SessionSideDeleteDialogProps {
  /** The side chat to delete, as the operator reviews it; null closes the dialog. */
  side: SessionSideItem | null;
  /** The subagent count the operator saw before a family change; null before any conflict. */
  confirmedSubagentCount: number | null;
  hasDraft: boolean;
  deleting: boolean;
  /** The reviewed row can be confirmed; false while it rereads after a family change. */
  previewReady?: boolean;
  /** A delete deleted nothing but left files unrestored: no retry until the files are checked. */
  restoreFailed?: boolean;
  onOpenChange: (open: boolean) => void;
  onConfirm: (side: SessionSideItem) => void;
}

/**
 * Delete a side chat (`_uiux.md` S4, approved proto): four plain rows of what goes — the running
 * turn, subagents (with predecessors and archived ones), an unsent draft, and the history — then
 * Cancel and Delete. After a family change it names what grew and asks to confirm again.
 */
export function SessionSideDeleteDialog({
  side,
  confirmedSubagentCount,
  hasDraft,
  deleting,
  previewReady = true,
  restoreFailed = false,
  onOpenChange,
  onConfirm,
}: SessionSideDeleteDialogProps) {
  if (!side) return null;
  const count = side.owned_subagent_count;
  const conflict = confirmedSubagentCount !== null;
  return (
    <Dialog onOpenChange={onOpenChange} open>
      <DialogContent className="gap-3 p-5 sm:max-w-md" data-testid="side-chat-delete-dialog">
        <DialogHeader className="gap-1">
          <DialogTitle className="wrap-anywhere">Delete “{sideChatTitle(side)}”?</DialogTitle>
          <DialogDescription className="flex items-center gap-1">
            {SIDE_CHAT_COPY.deleteUndo}
            <HelpTip label={SIDE_CHAT_COPY.deleteUndoHint}>{SIDE_CHAT_COPY.deleteUndoHint}</HelpTip>
          </DialogDescription>
        </DialogHeader>
        <dl className="divide-y divide-line-soft text-small-body">
          {sideChatStoppable(side) ? (
            <DeleteEffect effect="Stops now" icon={CircleStop} label="Active turn" />
          ) : null}
          {count > 0 ? (
            <DeleteEffect
              effect={`${count} deleted`}
              hint={SIDE_CHAT_COPY.deleteSubagentHint}
              icon={Bot}
              label={count === 1 ? "Subagent" : "Subagents"}
            />
          ) : null}
          {hasDraft ? (
            <DeleteEffect effect="Discarded" icon={FilePenLine} label="Unsent draft" />
          ) : null}
          <DeleteEffect effect="Removed permanently" icon={History} label="History" />
        </dl>
        {conflict ? (
          <DeleteConflictNote added={count - confirmedSubagentCount} count={count} />
        ) : null}
        {restoreFailed ? (
          <p
            className="flex items-start gap-2 pb-1 pl-2 text-small-body text-pretty text-destructive"
            data-testid="side-chat-delete-restore-failed"
            role="alert"
          >
            <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
            {SIDE_CHAT_COPY.deleteRestoreFailed}
          </p>
        ) : null}
        <DialogFooter className="-mx-5 -mb-5 px-5 py-4">
          <Button onClick={() => onOpenChange(false)} type="button" variant="ghost">
            Cancel
          </Button>
          <Button
            data-testid="side-chat-delete-confirm"
            disabled={deleting || !previewReady || restoreFailed}
            onClick={() => onConfirm(side)}
            type="button"
            variant="destructive"
          >
            <Trash2 aria-hidden="true" data-icon="inline-start" />
            {conflict ? SIDE_CHAT_COPY.deleteConfirmAgain : SIDE_CHAT_COPY.deleteConfirm}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
