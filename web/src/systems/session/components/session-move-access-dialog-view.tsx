import { type Locale } from "@compozy/i18n";
import * as agentMoves from "@compozy/i18n/messages/agent_moves";
import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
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
  /** What the person wants to move. The prompt names it. */
  subject?: SessionMoveAccessSubject;
}

export type SessionMoveAccessSubject = "session" | "agent";

const AGENT_COPY = (
  locale: Locale
): Record<SessionMoveAccessReason, { description: string; note: string }> => ({
  upgrade: {
    description: agentMoves.agent_moves_refuse_pro({}, { locale }),
    note: agentMoves.agent_moves_pro_note({}, { locale }),
  },
  link: {
    description: agentMoves.agent_moves_refuse_link({}, { locale }),
    note: agentMoves.agent_moves_link_note({}, { locale }),
  },
});

const COPY = (
  locale: Locale
): Record<
  SessionMoveAccessReason,
  { description: string; note: string; confirmLabel: string }
> => ({
  upgrade: {
    get description() {
      return m.session_moves_continue_on_another_computer_is_part_of_compozy({}, { locale });
    },
    get note() {
      return m.session_moves_move_a_session_with_its_conversation_and_its({}, { locale });
    },
    get confirmLabel() {
      return m.session_moves_upgrade({}, { locale });
    },
  },
  link: {
    get description() {
      return m.session_moves_link_this_computer_to_move_sessions_between_computers({}, { locale });
    },
    get note() {
      return m.session_moves_linking_adds_this_computer_to_your_account_and({}, { locale });
    },
    get confirmLabel() {
      return m.session_moves_link_this_computer({}, { locale });
    },
  },
});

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
  subject = "session",
}: SessionMoveAccessDialogViewProps) {
  const locale = useLocale();

  const session = COPY(locale)[reason];
  const words = subject === "agent" ? AGENT_COPY(locale)[reason] : session;
  return (
    <ConfirmDialog
      alternateAction={
        reason === "link" && error && onOpenComputers
          ? { label: m.session_moves_open_computers({}, { locale }), onSelect: onOpenComputers }
          : undefined
      }
      body={body}
      cancelLabel={m.session_moves_not_now({}, { locale })}
      confirmButtonProps={{ "data-testid": "session-move-access-confirm" }}
      confirmIcon={reason === "upgrade" ? Sparkles : Link2}
      confirmLabel={session.confirmLabel}
      contentProps={{
        initialFocus: undefined,
        "data-testid": "session-move-access-dialog",
        "data-reason": reason,
      }}
      description={words.description}
      error={error}
      icon={reason === "upgrade" ? Sparkles : Link2}
      iconTone="brand"
      isPending={pending}
      note={words.note}
      noteTone="neutral"
      onConfirm={onAction}
      onOpenChange={onOpenChange}
      open={open}
      title={
        subject === "agent"
          ? agentMoves.agent_moves_entry({}, { locale })
          : m.session_moves_continue_on_another_computer({}, { locale })
      }
      tone="brand"
    />
  );
}
