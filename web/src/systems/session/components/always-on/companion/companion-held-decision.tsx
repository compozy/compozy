import type { ComponentToolApprovalStatus } from "../../../adapters/session-component-api";
import type { CompanionNeeds } from "../../../hooks/use-companion-needs";
import { useHeldActionDecision, useHeldActionTurn } from "../../../hooks/use-held-actions";
import { HeldActionDock } from "../../held-action-dock";

export function CompanionHeldDecision({
  approval,
  needs,
}: {
  approval: ComponentToolApprovalStatus;
  needs: CompanionNeeds;
}) {
  const scope = {
    computerId: needs.ref.computerId,
    profile: needs.ref.profile_name,
    sessionId: approval.session_id ?? "",
    workspaceId: approval.workspace_id ?? "",
  };
  const id = approval.approval_id ?? "";
  const { approval: current, ...decision } = useHeldActionDecision(
    scope,
    id,
    approval,
    needs.onRetry
  );
  const open = useHeldActionTurn(scope, id);
  if (!current) return null;
  return (
    <HeldActionDock
      {...decision}
      approval={current}
      announce={false}
      countLabel={null}
      onDismiss={needs.onRetry}
      onOpenTurn={open}
    />
  );
}
