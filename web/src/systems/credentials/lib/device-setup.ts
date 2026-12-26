import type { ApprovalDevice } from "../hooks/use-approval-device";
import type { CredentialApprover } from "../types";
import type { SetupOffer } from "./credential-device";

/** The key that this page registered and waits for. */
export interface TrackedDevice {
  keyId: string;
  expiresAt: string | null;
}

export type DeviceSetupStep =
  | { kind: "loading" }
  | { kind: "unavailable" }
  | { kind: "offer"; offer: SetupOffer }
  | { kind: "code"; code: string; confirm: "computer" | "device" }
  | { kind: "ready" }
  | { kind: "refused" }
  | { kind: "expired" };

/**
 * The step of the setup dialog. The daemon owns the state of the key, so a key that another device
 * confirmed or refused changes the step at the next read.
 */
export function deviceSetupStep(
  device: Pick<ApprovalDevice, "context" | "key" | "offer" | "error">,
  tracked: TrackedDevice | null,
  approvers: { list: readonly CredentialApprover[]; readAt: number } | null
): DeviceSetupStep {
  if (tracked && approvers) {
    const row = approvers.list.find(approver => approver.key_id === tracked.keyId);
    if (row?.state === "active") return { kind: "ready" };
    if (row?.state === "pending")
      return {
        kind: "code",
        code: row.code ?? "",
        confirm: device.context?.admission === "open" ? "computer" : "device",
      };
    const ended = tracked.expiresAt !== null && Date.parse(tracked.expiresAt) <= approvers.readAt;
    return { kind: ended ? "expired" : "refused" };
  }
  if (device.key) return { kind: "ready" };
  if (device.offer) return { kind: "offer", offer: device.offer };
  return { kind: device.error ? "unavailable" : "loading" };
}
