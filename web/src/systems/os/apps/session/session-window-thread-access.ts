import { sessionMoveIsSealed, type SessionPayload } from "@/systems/session";

export function sessionWindowThreadAccess(input: {
  session: SessionPayload;
  liveDataEnabled: boolean;
  successorId: string | null;
  offlineComputerName: string | null;
  entitlementPausedComputerName: string | null;
  canPrompt: boolean;
}) {
  const remoteBlocked =
    input.offlineComputerName !== null || input.entitlementPausedComputerName !== null;
  const readOnly =
    input.successorId !== null || remoteBlocked || sessionMoveIsSealed(input.session.computer_move);
  return {
    liveDataEnabled: input.liveDataEnabled && !remoteBlocked,
    readOnly,
    canPrompt: input.canPrompt && !readOnly,
  };
}
