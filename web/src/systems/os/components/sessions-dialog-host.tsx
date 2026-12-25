import { deferComponent } from "@/lib/defer-component";
import type { useSessionLifecycleActions } from "@/systems/session";
import { DeferredSessionLaterDialog } from "@/systems/session/components/deferred-session-later-dialog";

import { useOpenedOnce } from "../hooks/use-opened-once";
import type { OsSessionsModalProps } from "./sessions-modal";
import { ShellOverlayBoundary } from "./shell-overlay-boundary";

const DeferredSessionsCatalog = deferComponent(() =>
  import("./sessions-modal").then(module => module.OsSessionsCatalog)
);
const DeferredSessionDeleteDialog = deferComponent(() =>
  import("@/systems/session/components/session-delete-dialog").then(
    module => module.SessionDeleteDialog
  )
);
const DeferredSessionProcessChoiceDialog = deferComponent(() =>
  import("@/systems/session/components/session-process-choice-dialog").then(
    module => module.SessionProcessChoiceDialog
  )
);
const DeferredSessionRenameDialog = deferComponent(() =>
  import("@/systems/session/components/session-rename-dialog").then(
    module => module.SessionRenameDialog
  )
);

export interface OsSessionsDialogHostProps extends Pick<
  OsSessionsModalProps,
  "open" | "onOpenChange" | "disconnected" | "view" | "onNewSession"
> {
  /** The derive host's fallback workspace for a child without its own. */
  currentWorkspaceId?: string | null;
  lifecycle: ReturnType<typeof useSessionLifecycleActions>;
}

/**
 * Keeps the catalog mounted beneath its derive and lifecycle confirmation dialogs once it has
 * opened. The confirmations also serve the session rail, which asks for them while the catalog is
 * closed, so they do not depend on it.
 */
export function OsSessionsDialogHost({
  open,
  onOpenChange,
  disconnected,
  view,
  currentWorkspaceId,
  onNewSession,
  lifecycle,
}: OsSessionsDialogHostProps) {
  const opened = useOpenedOnce(open);
  const { deleteDialog, processDialog, renameDialog, laterDialog } = lifecycle;
  return (
    <>
      {opened ? (
        <ShellOverlayBoundary open={open} onClose={() => onOpenChange(false)}>
          <DeferredSessionsCatalog
            open={open}
            onOpenChange={onOpenChange}
            dismissalBlocked={
              deleteDialog.open || processDialog.open || renameDialog.open || laterDialog.open
            }
            sessions={view.catalog?.sessions ?? []}
            disconnected={disconnected}
            view={view}
            workspaceId={currentWorkspaceId ?? null}
            onNewSession={onNewSession}
            sessionActions={lifecycle.actions}
          />
        </ShellOverlayBoundary>
      ) : null}
      {deleteDialog.session ? (
        <ShellOverlayBoundary
          open={deleteDialog.open}
          onClose={() => deleteDialog.onOpenChange(false)}
        >
          <DeferredSessionDeleteDialog
            open={deleteDialog.open}
            onOpenChange={deleteDialog.onOpenChange}
            session={deleteDialog.session}
            sessions={deleteDialog.sessions}
            results={deleteDialog.results}
            onRetry={deleteDialog.onRetry}
            isDeleting={deleteDialog.isDeleting}
            processCount={deleteDialog.processCount}
            childSessions={deleteDialog.childSessions}
            sideChats={deleteDialog.sideChats}
            onConfirm={deleteDialog.onConfirm}
            subagents={deleteDialog.subagents}
          />
        </ShellOverlayBoundary>
      ) : null}
      {processDialog.open ? (
        <ShellOverlayBoundary onClose={() => processDialog.onOpenChange(false)}>
          <DeferredSessionProcessChoiceDialog {...processDialog} />
        </ShellOverlayBoundary>
      ) : null}
      {laterDialog.open ? (
        <ShellOverlayBoundary onClose={() => laterDialog.onOpenChange(false)}>
          <DeferredSessionLaterDialog {...laterDialog} />
        </ShellOverlayBoundary>
      ) : null}
      {renameDialog.session ? (
        <ShellOverlayBoundary
          open={renameDialog.open}
          onClose={() => renameDialog.onOpenChange(false)}
        >
          <DeferredSessionRenameDialog
            open={renameDialog.open}
            onOpenChange={renameDialog.onOpenChange}
            session={renameDialog.session}
            isRenaming={renameDialog.isRenaming}
            onConfirm={renameDialog.onConfirm}
          />
        </ShellOverlayBoundary>
      ) : null}
    </>
  );
}
