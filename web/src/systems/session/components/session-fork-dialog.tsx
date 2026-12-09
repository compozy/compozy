import type { SessionForkPoint } from "../contexts/session-fork-context-value";
import type { SessionDerivePlacementHandlers } from "../hooks/use-session-derive";
import { useSessionForkDialog } from "../hooks/use-session-fork-dialog";
import { useSessionTitleOf } from "../hooks/use-session-display-title";
import type { SessionPayload } from "../types";
import { SessionForkDialogView } from "./session-fork-dialog-view";

export interface SessionForkDialogProps {
  source: SessionPayload;
  /** The source's workspace: the child is created there. */
  workspaceId: string;
  /** Fork from here; `null` forks the whole session. */
  point: SessionForkPoint | null;
  open: boolean;
  onOpenChange: (open: boolean) => void;
  /** The child replaces the source in this window; a host without one opens it in its own. */
  placement: SessionDerivePlacementHandlers;
}

/**
 * Fork session: the Continue shell with nothing to choose — the agent is locked,
 * the context line carries the daemon's own decisions (what the cut carries,
 * turn settled, native clone possible), and the child opens in this window.
 * The source is never touched.
 */
export function SessionForkDialog({
  source,
  workspaceId,
  point,
  open,
  onOpenChange,
  placement,
}: SessionForkDialogProps) {
  const titleOf = useSessionTitleOf();
  const model = useSessionForkDialog({
    source,
    workspaceId,
    open,
    point,
    onClose: () => onOpenChange(false),
    placement,
  });

  // Leaving while a submit runs stops waiting on it; the dialog never traps the operator.
  const handleOpenChange = (nextOpen: boolean) => {
    if (model.isSubmitting && !nextOpen) model.cancel();
    onOpenChange(nextOpen);
  };

  return (
    <SessionForkDialogView
      agentName={model.agentName}
      canSubmit={model.canSubmit}
      committedChild={model.committedChild}
      fenceConflict={model.fenceConflict}
      isSubmitting={model.isSubmitting}
      nativeClone={model.nativeClone}
      onOpenChange={handleOpenChange}
      onRetryPreview={model.retryPreview}
      onSubmit={model.submit}
      open={open}
      previewRefusal={model.previewRefusal}
      previewView={model.previewView}
      provider={model.provider}
      sourceTitle={titleOf(source)}
      submitError={model.submitError}
      moved={model.moved}
    />
  );
}
