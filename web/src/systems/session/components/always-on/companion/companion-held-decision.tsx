import { useEffect, useEffectEvent } from "react";
import { sessionWorkspacePath } from "../../../adapters/session-workspace-path";
import type { ComponentToolApprovalStatus } from "../../../adapters/session-component-api";
import type { CompanionNeeds } from "../../../hooks/use-companion-needs";
import { useHeldActionDecision, useHeldActionTurn } from "../../../hooks/use-held-actions";
import { HeldReadError } from "../../session-held-actions";
import { HeldActionDock } from "../../held-action-dock";

export function CompanionHeldDecision({
  approval,
  needs,
}: {
  approval: ComponentToolApprovalStatus;
  needs: CompanionNeeds;
}) {
  // The tool target can differ from the session that owns the transcript.
  const workspace =
    needs.session && needs.session.id === approval.session_id
      ? needs.session.workspace_id
      : approval.workspace_id;
  const scope = {
    computerId: needs.ref.computerId,
    profile: needs.ref.profile_name,
    sessionId: approval.session_id ?? "",
    workspaceId: sessionWorkspacePath(workspace?.trim() ?? ""),
  };
  const id = approval.approval_id ?? "";
  const shown = useEffectEvent(() => needs.shownHeld?.(approval));
  useEffect(() => {
    shown();
  }, [id]);
  const dismiss = () => needs.dismissHeld?.(id);
  const {
    approval: current,
    receipt,
    ...decision
  } = useHeldActionDecision(
    scope,
    id,
    needs.pendingHeld?.has(id) === false ? undefined : approval,
    dismiss,
    false,
    approval
  );
  const open = useHeldActionTurn(scope, id);
  if (!current) return null;
  return (
    <>
      <HeldActionDock
        {...decision}
        approval={current}
        announce={false}
        countLabel={null}
        onDismiss={dismiss}
        onOpenTurn={open}
      />
      {decision.checking && receipt.isError ? (
        <HeldReadError retry={() => void receipt.refetch()} dismiss={dismiss} />
      ) : null}
    </>
  );
}
