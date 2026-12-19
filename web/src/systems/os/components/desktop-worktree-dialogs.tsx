import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { lazy, Suspense, type ReactNode } from "react";

import { ConfirmDialog } from "@compozy/ui";

import { normalizeComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { useWorktrees, WorktreeBulkRemoveDialog } from "@/systems/workspace";

import type { useWorktreeDialogTargets } from "../hooks/use-worktree-dialog-targets";
import type { DesktopShellModel } from "../hooks/use-desktop-shell-model";
import { useWorktreeScopeId } from "../hooks/use-worktree-scope";
import { OsWindowErrorBoundary } from "./os-window-error-boundary";

const WorktreeAdoptDialogBoundary = lazy(() =>
  import("./worktree-dialog-boundaries").then(module => ({
    default: module.WorktreeAdoptDialogBoundary,
  }))
);
const WorktreeContextDialogBoundary = lazy(() =>
  import("./worktree-dialog-boundaries").then(module => ({
    default: module.WorktreeContextDialogBoundary,
  }))
);
const WorktreeCreateDialogBoundary = lazy(() =>
  import("./worktree-dialog-boundaries").then(module => ({
    default: module.WorktreeCreateDialogBoundary,
  }))
);
const WorktreeMissingDialogBoundary = lazy(() =>
  import("./worktree-dialog-boundaries").then(module => ({
    default: module.WorktreeMissingDialogBoundary,
  }))
);
const WorktreeRemoveDialogBoundary = lazy(() =>
  import("./worktree-dialog-boundaries").then(module => ({
    default: module.WorktreeRemoveDialogBoundary,
  }))
);

interface DesktopWorktreeDialogsProps {
  model: DesktopShellModel;
  worktreeDialogs: ReturnType<typeof useWorktreeDialogTargets>;
}

function DeferredWorktreeDialog({
  children,
  onClose,
}: {
  children: ReactNode;
  onClose: () => void;
}) {
  const locale = useLocale();
  return (
    <OsWindowErrorBoundary
      title={m.shell_worktree_dialog({}, { locale })}
      fallback={
        <ConfirmDialog
          open
          title={m.shell_the_worktree_dialog_couldnt_open({}, { locale })}
          description={m.shell_reload_compozy_os_to_try_again({}, { locale })}
          cancelLabel={m.shell_close_2({}, { locale })}
          confirmLabel={m.shell_reload({}, { locale })}
          onConfirm={() => window.location.reload()}
          onOpenChange={open => {
            if (!open) onClose();
          }}
        />
      }
    >
      <Suspense fallback={null}>{children}</Suspense>
    </OsWindowErrorBoundary>
  );
}

/** Mounts each worktree dialog boundary only while its target exists. */
export function DesktopWorktreeDialogs({ model, worktreeDialogs }: DesktopWorktreeDialogsProps) {
  // A created or adopted worktree is selected for the window the shell acts on: the focused one.
  const scopeId = useWorktreeScopeId();
  const createListing = useWorktrees(model.worktreeCreateWorkspaceId, {
    enabled: model.worktreeCreateWorkspaceId !== null,
  });

  return (
    <>
      {worktreeDialogs.removalBatch ? (
        <WorktreeBulkRemoveDialog
          batch={worktreeDialogs.removalBatch}
          onClose={worktreeDialogs.closeRemoveBatch}
        />
      ) : null}
      {model.worktreeCreateWorkspaceId ? (
        <DeferredWorktreeDialog onClose={() => model.setWorktreeCreateWorkspaceId(null)}>
          <WorktreeCreateDialogBoundary
            workspaceId={model.worktreeCreateWorkspaceId}
            workspaceName={
              model.workspaces.find(workspace => workspace.id === model.worktreeCreateWorkspaceId)
                ?.name ?? "workspace"
            }
            listing={createListing.data}
            scopeId={scopeId}
            onOpenChange={open =>
              model.setWorktreeCreateWorkspaceId(open ? model.worktreeCreateWorkspaceId : null)
            }
          />
        </DeferredWorktreeDialog>
      ) : null}
      {worktreeDialogs.adoptTarget ? (
        <DeferredWorktreeDialog onClose={worktreeDialogs.closeAdopt}>
          <WorktreeAdoptDialogBoundary
            workspaceId={worktreeDialogs.adoptTarget.workspaceId}
            discovered={worktreeDialogs.adoptTarget.discovered}
            scopeId={scopeId}
            onClose={worktreeDialogs.closeAdopt}
          />
        </DeferredWorktreeDialog>
      ) : null}
      {worktreeDialogs.removeTarget ? (
        <ComputerScopeContext value={normalizeComputerId(worktreeDialogs.removeTarget.computerId)}>
          <DeferredWorktreeDialog onClose={worktreeDialogs.closeRemove}>
            <WorktreeRemoveDialogBoundary
              workspaceId={worktreeDialogs.removeTarget.workspaceId}
              worktree={worktreeDialogs.removeTarget.worktree}
              onClose={worktreeDialogs.closeRemove}
            />
          </DeferredWorktreeDialog>
        </ComputerScopeContext>
      ) : null}
      {worktreeDialogs.missingTarget ? (
        <ComputerScopeContext value={normalizeComputerId(worktreeDialogs.missingTarget.computerId)}>
          <DeferredWorktreeDialog onClose={worktreeDialogs.closeMissing}>
            <WorktreeMissingDialogBoundary
              workspaceId={worktreeDialogs.missingTarget.workspaceId}
              worktree={worktreeDialogs.missingTarget.worktree}
              onClose={worktreeDialogs.closeMissing}
            />
          </DeferredWorktreeDialog>
        </ComputerScopeContext>
      ) : null}
      {worktreeDialogs.contextTarget ? (
        <ComputerScopeContext value={normalizeComputerId(worktreeDialogs.contextTarget.computerId)}>
          <DeferredWorktreeDialog onClose={worktreeDialogs.closeContext}>
            <WorktreeContextDialogBoundary
              workspaceId={worktreeDialogs.contextTarget.workspaceId}
              worktree={worktreeDialogs.contextTarget.worktree}
              onCleanUp={worktreeDialogs.requestContextCleanup}
              onClose={worktreeDialogs.closeContext}
            />
          </DeferredWorktreeDialog>
        </ComputerScopeContext>
      ) : null}
    </>
  );
}
