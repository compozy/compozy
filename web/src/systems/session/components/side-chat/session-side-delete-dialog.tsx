import * as sideMessages from "@compozy/i18n/messages/composer_states";
import * as m from "@compozy/i18n/messages/session_side";
import { useLocale } from "@compozy/i18n/react";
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
import { sideChatTitle } from "../../lib/session-side";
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
  const locale = useLocale();

  return (
    <p
      className="flex items-start gap-2 pb-1 pl-2 text-small-body text-pretty text-warning"
      data-testid="side-chat-delete-conflict-note"
      role="status"
    >
      <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0" />
      {added > 0
        ? m.session_side_confirm_new_subagents(
            {
              added,
              subagents:
                added === 1
                  ? m.session_side_subagent_2({}, { locale })
                  : m.session_side_subagents_2({}, { locale }),
              count,
            },
            { locale }
          )
        : sideMessages.composer_states_side_delete_changed({}, { locale })}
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
  const locale = useLocale();

  if (!side) return null;
  const count = side.owned_subagent_count;
  const conflict = confirmedSubagentCount !== null;
  return (
    <Dialog onOpenChange={onOpenChange} open>
      <DialogContent className="gap-3 p-5 sm:max-w-md" data-testid="side-chat-delete-dialog">
        <DialogHeader className="gap-1">
          <DialogTitle className="wrap-anywhere">
            {m.session_side_delete({}, { locale })}
            {sideChatTitle(side, locale)}”?
          </DialogTitle>
          <DialogDescription className="flex items-center gap-1">
            {sideMessages.composer_states_side_delete_undo({}, { locale })}
            <HelpTip label={sideMessages.composer_states_side_delete_undo_hint({}, { locale })}>
              {sideMessages.composer_states_side_delete_undo_hint({}, { locale })}
            </HelpTip>
          </DialogDescription>
        </DialogHeader>
        <dl className="divide-y divide-line-soft text-small-body">
          {sideChatStoppable(side) ? (
            <DeleteEffect
              effect={m.session_side_stops_now({}, { locale })}
              icon={CircleStop}
              label={m.session_side_active_turn({}, { locale })}
            />
          ) : null}
          {count > 0 ? (
            <DeleteEffect
              effect={m.session_side_count_deleted({ count }, { locale })}
              hint={sideMessages.composer_states_side_delete_subagent_hint({}, { locale })}
              icon={Bot}
              label={
                count === 1
                  ? m.session_side_subagent({}, { locale })
                  : m.session_side_subagents({}, { locale })
              }
            />
          ) : null}
          {hasDraft ? (
            <DeleteEffect
              effect={m.session_side_discarded({}, { locale })}
              icon={FilePenLine}
              label={m.session_side_unsent_draft({}, { locale })}
            />
          ) : null}
          <DeleteEffect
            effect={m.session_side_removed_permanently({}, { locale })}
            icon={History}
            label={m.session_side_history({}, { locale })}
          />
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
            {sideMessages.composer_states_side_delete_restore_failed({}, { locale })}
          </p>
        ) : null}
        <DialogFooter className="-mx-5 -mb-5 px-5 py-4">
          <Button onClick={() => onOpenChange(false)} type="button" variant="ghost">
            {m.session_side_cancel({}, { locale })}
          </Button>
          <Button
            data-testid="side-chat-delete-confirm"
            disabled={deleting || !previewReady || restoreFailed}
            onClick={() => onConfirm(side)}
            type="button"
            variant="destructive"
          >
            <Trash2 aria-hidden="true" data-icon="inline-start" />
            {conflict
              ? sideMessages.composer_states_side_delete_confirm_again({}, { locale })
              : sideMessages.composer_states_side_delete_confirm({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
