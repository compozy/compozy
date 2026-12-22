import { lazy, Suspense } from "react";

import type { useSessionLifecycleActions } from "@/systems/session";

import { useOpenedOnce } from "../hooks/use-opened-once";
import type { OsSessionsModalProps } from "./sessions-modal";

const LazySessionsCatalog = lazy(() =>
  import("./sessions-modal").then(module => ({ default: module.OsSessionsCatalog }))
);
const SessionDeleteDialog = lazy(() =>
  import("@/systems/session/components/session-delete-dialog").then(module => ({
    default: module.SessionDeleteDialog,
  }))
);
const SessionLaterDialog = lazy(() =>
  import("@/systems/session/components/session-later-dialog").then(module => ({
    default: module.SessionLaterDialog,
  }))
);
const SessionProcessChoiceDialog = lazy(() =>
  import("@/systems/session/components/session-process-choice-dialog").then(module => ({
    default: module.SessionProcessChoiceDialog,
  }))
);
const SessionRenameDialog = lazy(() =>
  import("@/systems/session/components/session-rename-dialog").then(module => ({
    default: module.SessionRenameDialog,
  }))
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
        <Suspense fallback={null}>
          <LazySessionsCatalog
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
        </Suspense>
      ) : null}
      {deleteDialog.session ? (
        <Suspense fallback={null}>
          <SessionDeleteDialog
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
        </Suspense>
      ) : null}
      {processDialog.open ? (
        <Suspense fallback={null}>
          <SessionProcessChoiceDialog {...processDialog} />
        </Suspense>
      ) : null}
      {laterDialog.open ? (
        <Suspense fallback={null}>
          <SessionLaterDialog {...laterDialog} />
        </Suspense>
      ) : null}
      {renameDialog.session ? (
        <Suspense fallback={null}>
          <SessionRenameDialog
            open={renameDialog.open}
            onOpenChange={renameDialog.onOpenChange}
            session={renameDialog.session}
            isRenaming={renameDialog.isRenaming}
            onConfirm={renameDialog.onConfirm}
          />
        </Suspense>
      ) : null}
    </>
  );
}
