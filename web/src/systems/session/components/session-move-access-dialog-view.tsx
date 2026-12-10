import { Link2, Sparkles } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { ConfirmDialog } from "@compozy/ui";

/** Why the move cannot open its dialog yet (`sessionMoveEntry`). */
export type SessionMoveAccessReason = "upgrade" | "link";

export interface SessionMoveAccessDialogViewProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  reason: SessionMoveAccessReason;
  /** Opens the upgrade checkout, or the existing "Link this computer" flow. */
  onAction: () => void;
  pending?: boolean;
  error?: string | null;
  body?: ReactNode;
  onOpenComputers?: () => void;
}

const COPY: Record<
  SessionMoveAccessReason,
  { description: string; note: string; confirmLabel: string }
> = {
  upgrade: {
    description: "Continue on another computer is part of Compozy Pro.",
    note: "Move a session with its conversation and its code to any computer you link, then pick it up there.",
    confirmLabel: "Upgrade",
  },
  link: {
    description: "Link this computer to move sessions between computers.",
    note: "Linking adds this computer to your account, next to the computers you already use.",
    confirmLabel: "Link this computer",
  },
};

/**
 * The Pro and link prompts of "Continue on another computer" (`_uiux.md` S11). The menu item
 * stays for every eligible session. This prompt opens in place of the dialog when the account
 * is not Pro (`move_requires_pro`) or this computer is not linked (`move_requires_linked_computer`).
 */
export function SessionMoveAccessDialogView({
  open,
  onOpenChange,
  reason,
  onAction,
  pending = false,
  error,
  body,
  onOpenComputers,
}: SessionMoveAccessDialogViewProps) {
  const copy = COPY[reason];
  return (
    <ConfirmDialog
      alternateAction={
        reason === "link" && error && onOpenComputers
          ? { label: "Open Computers", onSelect: onOpenComputers }
          : undefined
      }
      body={body}
      cancelLabel="Not now"
      confirmButtonProps={{ "data-testid": "session-move-access-confirm" }}
      confirmIcon={reason === "upgrade" ? Sparkles : Link2}
      confirmLabel={copy.confirmLabel}
      contentProps={{
        initialFocus: undefined,
        "data-testid": "session-move-access-dialog",
        "data-reason": reason,
      }}
      description={copy.description}
      error={error}
      icon={reason === "upgrade" ? Sparkles : Link2}
      iconTone="brand"
      isPending={pending}
      note={copy.note}
      noteTone="neutral"
      onConfirm={onAction}
      onOpenChange={onOpenChange}
      open={open}
      title="Continue on another computer"
      tone="brand"
    />
  );
}
