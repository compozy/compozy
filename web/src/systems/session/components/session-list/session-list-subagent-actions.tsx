import type { ReactNode } from "react";

import {
  useSessionSubagentActions,
  type SessionSubagentActionsModel,
} from "../../hooks/use-session-subagent-actions";
import { SessionSubagentActionsContext } from "../../contexts/session-subagent-actions-context-value";
import { SessionRenameDialog } from "../session-rename-dialog";
import { SubagentDeleteDialog } from "../subagents/subagent-delete-dialog";

/**
 * The sessions list's one subagent-verb owner, above every thread: the branch
 * whose row opened a confirmation can leave the list (the stream drops the
 * parent's summary before the DELETE answers) without taking the dialog with
 * it. Branches read the verbs from the context and supply each row's scope.
 */
export function SessionListSubagentActionsHost({
  actions,
  children,
}: {
  /** The list's owner, shared with its bulk selection; absent, the host owns the verbs itself. */
  actions?: SessionSubagentActionsModel;
  children: ReactNode;
}) {
  return actions ? (
    <SubagentActionsDialogs actions={actions}>{children}</SubagentActionsDialogs>
  ) : (
    <OwnedSubagentActions>{children}</OwnedSubagentActions>
  );
}

function OwnedSubagentActions({ children }: { children: ReactNode }) {
  const actions = useSessionSubagentActions();
  return <SubagentActionsDialogs actions={actions}>{children}</SubagentActionsDialogs>;
}

function SubagentActionsDialogs({
  actions,
  children,
}: {
  actions: SessionSubagentActionsModel;
  children: ReactNode;
}) {
  const { renameDialog } = actions;
  return (
    <SessionSubagentActionsContext value={actions}>
      {children}
      <SubagentDeleteDialog {...actions.dialog} />
      {renameDialog.subagent ? (
        <SessionRenameDialog
          noun="subagent"
          open={renameDialog.open}
          session={{ id: renameDialog.subagent.id, name: renameDialog.subagent.title }}
          isRenaming={renameDialog.isRenaming}
          requestError={renameDialog.failure}
          onOpenChange={renameDialog.onOpenChange}
          onConfirm={renameDialog.onConfirm}
        />
      ) : null}
    </SessionSubagentActionsContext>
  );
}
