import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
import { ConfirmDialog } from "@compozy/ui";

export interface SessionWorkspaceSwitchDialogProps {
  open: boolean;
  /** Name of the workspace that owns the linked session. */
  workspaceName: string;
  /** True when the session has no project — confirming focuses User. */
  isUser?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * Confirmation for a session deep link that belongs to another workspace (ADR-004).
 * Switching is a heavyweight context change — it swaps the active workspace and the windows
 * restored with it — so the operator confirms it explicitly instead of being moved silently.
 */
export function SessionWorkspaceSwitchDialog({
  open,
  workspaceName,
  isUser = false,
  onConfirm,
  onCancel,
}: SessionWorkspaceSwitchDialogProps) {
  const locale = useLocale();

  return (
    <ConfirmDialog
      open={open}
      onOpenChange={nextOpen => {
        if (!nextOpen) onCancel();
      }}
      tone="neutral"
      title={
        isUser
          ? m.session_dialogs_switch_to_user({}, { locale })
          : m.session_dialogs_switch_project({}, { locale })
      }
      description={
        isUser
          ? m.session_dialogs_this_session_runs_in_user_outside_any_project({}, { locale })
          : m.session_dialogs_this_session_belongs_to_workspace_name_switching_changes(
              { workspace_name: workspaceName },
              { locale }
            )
      }
      confirmLabel={
        isUser
          ? m.session_dialogs_switch_to_user_2({}, { locale })
          : m.session_dialogs_switch_project_2({}, { locale })
      }
      cancelLabel={m.session_dialogs_stay_here({}, { locale })}
      onConfirm={onConfirm}
      contentProps={{ "data-testid": "session-workspace-switch-dialog" }}
      confirmButtonProps={{ "data-testid": "session-workspace-switch-confirm" }}
      cancelButtonProps={{ "data-testid": "session-workspace-switch-cancel" }}
    />
  );
}
