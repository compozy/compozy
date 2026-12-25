import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { normalizeComputerId } from "@/lib/computer-scope";
import { ComputerScopeContext } from "@/lib/computer-scope-context";
import { deferComponent } from "@/lib/defer-component";
import { useWorktrees, WorktreeBulkRemoveDialog } from "@/systems/workspace";

import type { useWorktreeDialogTargets } from "../hooks/use-worktree-dialog-targets";
import type { DesktopShellModel } from "../hooks/use-desktop-shell-model";
import { useWorktreeScopeId } from "../hooks/use-worktree-scope";
import { ShellOverlayBoundary } from "./shell-overlay-boundary";

const WorktreeAdoptDialogBoundary = deferComponent(() =>
  import("./worktree-dialog-boundaries").then(module => module.WorktreeAdoptDialogBoundary)
);
const WorktreeContextDialogBoundary = deferComponent(() =>
  import("./worktree-dialog-boundaries").then(module => module.WorktreeContextDialogBoundary)
);
const WorktreeCreateDialogBoundary = deferComponent(() =>
  import("./worktree-dialog-boundaries").then(module => module.WorktreeCreateDialogBoundary)
);
const WorktreeMissingDialogBoundary = deferComponent(() =>
  import("./worktree-dialog-boundaries").then(module => module.WorktreeMissingDialogBoundary)
);
const WorktreeRemoveDialogBoundary = deferComponent(() =>
  import("./worktree-dialog-boundaries").then(module => module.WorktreeRemoveDialogBoundary)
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
    <ShellOverlayBoundary
      title={m.shell_the_worktree_dialog_couldnt_open({}, { locale })}
      onClose={onClose}
    >
      {children}
    </ShellOverlayBoundary>
  );
}

type WorktreeContextTarget = NonNullable<
  DesktopWorktreeDialogsProps["worktreeDialogs"]["contextTarget"]
>;

/** Details hold the state of one worktree, so another worktree starts a new boundary. */
function worktreeContextKey({ computerId, workspaceId, worktree }: WorktreeContextTarget): string {
  return JSON.stringify([normalizeComputerId(computerId), workspaceId, worktree.id]);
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
        <ComputerScopeContext
          key={worktreeContextKey(worktreeDialogs.contextTarget)}
          value={normalizeComputerId(worktreeDialogs.contextTarget.computerId)}
        >
          <DeferredWorktreeDialog onClose={worktreeDialogs.closeContext}>
            <WorktreeContextDialogBoundary
              workspaceId={worktreeDialogs.contextTarget.workspaceId}
              worktree={worktreeDialogs.contextTarget.worktree}
              request={worktreeDialogs.contextTarget.request}
              onCleanUp={worktreeDialogs.requestContextCleanup}
              onClose={worktreeDialogs.closeContext}
            />
          </DeferredWorktreeDialog>
        </ComputerScopeContext>
      ) : null}
    </>
  );
}
