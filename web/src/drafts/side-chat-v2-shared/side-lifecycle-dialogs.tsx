import { AlertTriangle, Bot, CircleStop, FilePenLine, History, Trash2 } from "@compozy/ui/icons";

import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@compozy/ui";

import { SessionSideCloseDialog } from "@/systems/session/components/side-chat/session-side-close-dialog";

import { HelpHint } from "./help-hint";
import type { SideChatV2Item } from "./types";
import type { SideChatDeleteConflict } from "./hooks/use-side-chat-workspace";

export interface SideChatDeleteDialogProps {
  side: SideChatV2Item | null;
  hasDraft: boolean;
  conflict: SideChatDeleteConflict | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: (sideId: string) => void;
}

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
        {hint ? <HelpHint content={hint} /> : null}
      </dt>
      <dd className="text-right text-fg tabular-nums">{effect}</dd>
    </div>
  );
}

function DeleteSummary({
  isRunning,
  count,
  hasDraft,
}: {
  isRunning: boolean;
  count: number;
  hasDraft: boolean;
}) {
  return (
    <dl className="divide-y divide-line-soft text-small-body">
      {isRunning ? <DeleteEffect icon={CircleStop} label="Active turn" effect="Stops now" /> : null}
      {count > 0 ? (
        <DeleteEffect
          icon={Bot}
          label={count === 1 ? "Subagent" : "Subagents"}
          effect={`${count} deleted`}
          hint="This includes archived subagents and those from earlier agents in this side chat. Active subagents stop first."
        />
      ) : null}
      {hasDraft ? (
        <DeleteEffect icon={FilePenLine} label="Unsent draft" effect="Discarded" />
      ) : null}
      <DeleteEffect icon={History} label="History" effect="Removed permanently" />
    </dl>
  );
}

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
        : "This side chat changed. Check the details and confirm again."}
    </p>
  );
}

export function SideChatDeleteDialog({
  side,
  hasDraft,
  conflict,
  onOpenChange,
  onConfirm,
}: SideChatDeleteDialogProps) {
  if (!side) return null;
  const isRunning = side.prompting || (side.subagent_summary?.live ?? 0) > 0;
  const count = conflict?.updatedSubagentCount ?? side.owned_subagent_count;
  const added = count - side.owned_subagent_count;

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="gap-3 p-5 sm:max-w-md" data-testid="side-chat-delete-dialog">
        <DialogHeader className="gap-1">
          <DialogTitle className="wrap-anywhere">Delete “{side.name}”?</DialogTitle>
          <DialogDescription className="flex items-center gap-1">
            You can’t undo this action.
            <HelpHint content="Your main session and other side chats stay unchanged." />
          </DialogDescription>
        </DialogHeader>
        <DeleteSummary isRunning={isRunning} count={count} hasDraft={hasDraft} />
        {conflict ? <DeleteConflictNote added={added} count={count} /> : null}
        <DialogFooter className="-mx-5 -mb-5 px-5 py-4">
          <Button onClick={() => onOpenChange(false)} type="button" variant="ghost">
            Cancel
          </Button>
          <Button
            data-testid="side-chat-delete-confirm"
            onClick={() => onConfirm(side.id)}
            type="button"
            variant="destructive"
          >
            <Trash2 aria-hidden="true" data-icon="inline-start" />
            {conflict ? "Confirm delete" : "Delete side chat"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function SideChatLifecycleDialogs({
  closeConfirmSide,
  deleteSide,
  hasUnsentDraft,
  deleteConflict,
  onCloseConfirmOpenChange,
  onConfirmClose,
  onDeleteOpenChange,
  onConfirmDelete,
}: {
  closeConfirmSide: SideChatV2Item | null;
  deleteSide: SideChatV2Item | null;
  hasUnsentDraft: boolean;
  deleteConflict: SideChatDeleteConflict | null;
  onCloseConfirmOpenChange: (open: boolean) => void;
  onConfirmClose: (sideId: string) => void;
  onDeleteOpenChange: (open: boolean) => void;
  onConfirmDelete: (sideId: string) => void;
}) {
  return (
    <>
      <SessionSideCloseDialog
        closing={false}
        onConfirm={() => {
          if (closeConfirmSide) onConfirmClose(closeConfirmSide.id);
        }}
        onOpenChange={onCloseConfirmOpenChange}
        open={closeConfirmSide !== null}
      />
      <SideChatDeleteDialog
        conflict={deleteConflict}
        onConfirm={onConfirmDelete}
        onOpenChange={onDeleteOpenChange}
        side={deleteSide}
        hasDraft={hasUnsentDraft}
      />
    </>
  );
}
