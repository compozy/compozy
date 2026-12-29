import {
  DeferredSessionLaterDialog,
  SessionDeleteDialog,
  SessionProcessChoiceDialog,
  SessionRenameDialog,
} from "@/systems/session";

import { ShellOverlayBoundary } from "../../components/shell-overlay-boundary";
import type { useSessionListLifecycleActions } from "../../hooks/use-session-list-lifecycle-actions";

/** The dialogs that the session verbs of the board and of the map raise over the window. */
export function SessionLifecycleDialogs({
  lifecycle: { deleteDialog, processDialog, renameDialog, laterDialog },
}: {
  lifecycle: ReturnType<typeof useSessionListLifecycleActions>;
}) {
  return (
    <>
      {deleteDialog.session ? (
        <SessionDeleteDialog
          isDeleting={deleteDialog.isDeleting}
          processCount={deleteDialog.processCount}
          childSessions={deleteDialog.childSessions}
          sideChats={deleteDialog.sideChats}
          onConfirm={deleteDialog.onConfirm}
          onOpenChange={deleteDialog.onOpenChange}
          onRetry={deleteDialog.onRetry}
          open={deleteDialog.open}
          results={deleteDialog.results}
          session={deleteDialog.session}
          sessions={deleteDialog.sessions}
          subagents={deleteDialog.subagents}
        />
      ) : null}
      {processDialog.open ? <SessionProcessChoiceDialog {...processDialog} /> : null}
      {laterDialog.open ? (
        <ShellOverlayBoundary onClose={() => laterDialog.onOpenChange(false)}>
          <DeferredSessionLaterDialog {...laterDialog} />
        </ShellOverlayBoundary>
      ) : null}
      {renameDialog.open && renameDialog.session ? (
        <SessionRenameDialog
          isRenaming={renameDialog.isRenaming}
          onConfirm={renameDialog.onConfirm}
          onOpenChange={renameDialog.onOpenChange}
          open
          session={renameDialog.session}
        />
      ) : null}
    </>
  );
}
