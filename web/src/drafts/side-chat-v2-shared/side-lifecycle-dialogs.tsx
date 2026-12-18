import { AlertTriangle, Trash2 } from "@compozy/ui/icons";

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

import type { SideChatV2Item } from "./types";
import type { SideChatDeleteConflict } from "./use-side-chat-workspace";

export interface SideChatDeleteDialogProps {
  side: SideChatV2Item | null;
  unsentDraft: string;
  conflict: SideChatDeleteConflict | null;
  onOpenChange: (open: boolean) => void;
  onConfirm: (sideId: string) => void;
  onSimulateNotSide?: () => void;
}

/**
 * Permanent side-family delete confirmation dialog (`_uiux.md` S4, `US-003.AC-5`).
 * Names the side chat and lists exact losses computed from the full ownership set
 * (`owned_subagent_count`, running turn, unsent draft, history) and handles
 * `409 session_side_family_changed` preview refresh + `409 session_not_side`.
 */
export function SideChatDeleteDialog({
  side,
  unsentDraft,
  conflict,
  onOpenChange,
  onConfirm,
  onSimulateNotSide,
}: SideChatDeleteDialogProps) {
  if (!side) return null;

  const isRunning = side.prompting || (side.subagent_summary?.live ?? 0) > 0;
  const subagentCount = conflict?.updatedSubagentCount ?? side.owned_subagent_count;
  const hasDraft = unsentDraft.trim().length > 0;

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="max-w-md" data-testid="side-chat-delete-dialog">
        <DialogHeader>
          <DialogTitle>Delete “{side.name}”?</DialogTitle>
          <DialogDescription>
            This permanently removes the side chat through the side-only delete endpoint. The main
            session stays untouched.
          </DialogDescription>
        </DialogHeader>

        {conflict?.kind === "family_changed" ? (
          <div
            role="status"
            data-testid="side-chat-delete-conflict-note"
            className="flex items-start gap-2.5 border-l-2 border-warning bg-warning-tint/40 py-2.5 pr-3 pl-3 text-small-body text-fg"
          >
            <AlertTriangle aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-warning" />
            <div className="flex min-w-0 flex-col gap-1">
              <p className="font-medium text-fg-strong">Summary updated</p>
              <p className="text-fg-2">{conflict.message}</p>
            </div>
          </div>
        ) : null}

        <div className="flex flex-col gap-2 rounded-md border border-line bg-canvas-soft px-3.5 py-3 text-small-body">
          <p className="font-medium text-fg-strong">What will be lost</p>
          <ul className="flex list-disc flex-col gap-1.5 pl-4 text-fg-2">
            {isRunning ? <li>Stops the running turn and active subagents</li> : null}
            {subagentCount > 0 ? (
              <li>
                Permanently deletes{" "}
                <span className="font-medium text-fg tabular-nums">
                  {subagentCount} {subagentCount === 1 ? "subagent" : "subagents"}
                </span>{" "}
                (including archived and predecessor subagents)
              </li>
            ) : null}
            {hasDraft ? <li>Discards unsent draft in this tab</li> : null}
            <li>Permanently deletes this side chat&apos;s conversation history</li>
          </ul>
          <p className="pt-1 font-mono text-micro text-subtle">
            Revision:{" "}
            {conflict?.kind === "family_changed"
              ? "rev_a9f1c2e1 (refreshed)"
              : side.delete_family_revision}
          </p>
        </div>

        <DialogFooter className="flex-wrap gap-2">
          {conflict?.kind === "family_changed" && onSimulateNotSide ? (
            <Button
              className="mr-auto"
              onClick={onSimulateNotSide}
              size="sm"
              type="button"
              variant="quiet"
            >
              Simulate 409 promoted
            </Button>
          ) : null}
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
            {conflict?.kind === "family_changed" ? "Confirm updated delete" : "Delete side chat"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function SideChatLifecycleDialogs({
  closeConfirmSide,
  deleteSide,
  deleteUnsentDraft,
  deleteConflict,
  onCloseConfirmOpenChange,
  onConfirmClose,
  onDeleteOpenChange,
  onConfirmDelete,
  onSimulateNotSide,
}: {
  closeConfirmSide: SideChatV2Item | null;
  deleteSide: SideChatV2Item | null;
  deleteUnsentDraft: string;
  deleteConflict: SideChatDeleteConflict | null;
  onCloseConfirmOpenChange: (open: boolean) => void;
  onConfirmClose: (sideId: string) => void;
  onDeleteOpenChange: (open: boolean) => void;
  onConfirmDelete: (sideId: string) => void;
  onSimulateNotSide: () => void;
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
        onSimulateNotSide={onSimulateNotSide}
        side={deleteSide}
        unsentDraft={deleteUnsentDraft}
      />
    </>
  );
}
