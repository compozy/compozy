import * as m from "@compozy/i18n/messages/session_dialogs";
import { useLocale } from "@compozy/i18n/react";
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
  const locale = useLocale();

  const model = useComponentActionApproval(scope, request, onClose);
  return (
    <ConfirmDialog
      cancelLabel={
        model.canDecide
          ? m.session_dialogs_deny({}, { locale })
          : m.session_dialogs_close({}, { locale })
      }
      confirmButtonProps={{
        disabled: !model.canDecide,
        "data-testid": "component-action-approve",
      }}
      confirmLabel={m.session_dialogs_approve({}, { locale })}
      description={m.session_dialogs_the_extensions_tool_runs_in_this_session_after({}, { locale })}
      error={model.error}
      footNote={
        scope.profile
          ? m.session_dialogs_profile_profile({ profile: scope.profile }, { locale })
          : undefined
      }
      isPending={model.isPending}
      note={
        model.loading ? (
          <SkeletonRegion label={m.session_dialogs_loading_approval({}, { locale })}>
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
      title={m.session_dialogs_run_title({ title: request.title }, { locale })}
      tone="neutral"
    />
  );
}
