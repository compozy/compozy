import { ConfirmDialog, SkeletonRegion, SkeletonText } from "@compozy/ui";

import {
  useComponentActionApproval,
  type ComponentActionApprovalRequest,
} from "../hooks/use-component-action-approval";
import type { SessionComponentScope } from "../hooks/use-session-component-scope";

export interface ComponentActionApprovalDialogProps {
  scope: SessionComponentScope;
  request: ComponentActionApprovalRequest;
  onClose: () => void;
}

/**
 * The approval prompt of a card's `tool` action when the session's tool policy asks first
 * (US-006.AC-1). Approve runs the tool and reports the outcome as a toast. Deny, Escape, and
 * the close button deny the pending approval.
 */
export function ComponentActionApprovalDialog({
  scope,
  request,
  onClose,
}: ComponentActionApprovalDialogProps) {
  const model = useComponentActionApproval(scope, request, onClose);
  return (
    <ConfirmDialog
      cancelLabel={model.canDecide ? "Deny" : "Close"}
      confirmButtonProps={{
        disabled: !model.canDecide,
        "data-testid": "component-action-approve",
      }}
      confirmLabel="Approve"
      description="The extension's tool runs in this session after you approve it."
      error={model.error}
      footNote={scope.profile ? `Profile: ${scope.profile}` : undefined}
      isPending={model.isPending}
      note={
        model.loading ? (
          <SkeletonRegion label="Loading approval">
            <SkeletonText className="w-52" />
          </SkeletonRegion>
        ) : (
          model.note
        )
      }
      onConfirm={() => model.decide("approved")}
      onOpenChange={nextOpen => {
        if (nextOpen || model.isPending) return;
        if (model.canDecide) model.decide("denied");
        else onClose();
      }}
      open
      title={`Run "${request.title}"?`}
      tone="neutral"
    />
  );
}
