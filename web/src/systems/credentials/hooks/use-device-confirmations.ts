import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { confirmCredentialApprover, removeCredentialApprover } from "../adapters/credentials-api";
import { pageKeys } from "../lib/credential-device";
import { decodeDeviceSubject } from "../lib/credential-subject";
import { signStatement, SystemCheckCanceledError } from "../lib/credential-webauthn";
import { credentialKeysFor } from "../lib/query-keys";
import { APPROVERS_REREAD_MS, credentialApproversOptions } from "../lib/query-options";
import type { CredentialApprover, CredentialProof } from "../types";
import { useApprovalDevice } from "./use-approval-device";

/** Another device that waits for this page to confirm it. */
export interface PendingDevice {
  keyId: string;
  /** Read from the bytes that this page signs, never from the row around them. */
  name: string;
  code: string;
  approver: CredentialApprover;
}

function pendingDevices(approvers: readonly CredentialApprover[], own: ReadonlySet<string>) {
  return approvers.flatMap((approver): PendingDevice[] => {
    if (approver.state !== "pending" || !approver.code || own.has(approver.key_id)) return [];
    const subject = decodeDeviceSubject(approver.subject);
    if (!subject || subject.value.key_id !== approver.key_id) return [];
    return [{ keyId: approver.key_id, name: subject.value.name, code: approver.code, approver }];
  });
}

/**
 * The devices that this page can confirm. A page confirms with its own key, or without one on the
 * computer itself while no device ever approved.
 */
export function useDeviceConfirmations(computerId: ComputerId, enabled: boolean) {
  const queryClient = useQueryClient();
  const { context, key, page } = useApprovalDevice(computerId, enabled);
  const first = context?.device_id === "local" && context.admission === "open";
  const canConfirm = enabled && (key !== null || first);
  // The interval stops while the window is hidden.
  const approvers = useQuery(
    credentialApproversOptions(computerId, {
      enabled: canConfirm,
      rereadMs: APPROVERS_REREAD_MS,
    })
  );
  const reread = () =>
    queryClient.invalidateQueries({ queryKey: credentialKeysFor(computerId).all });

  const confirm = useMutation({
    mutationFn: async ({ approver, code }: PendingDevice) => {
      const subject = decodeDeviceSubject(approver.subject);
      if (!context || !subject) throw new Error("The device has no subject to sign");
      let proof: CredentialProof | undefined;
      if (key) {
        proof = await signStatement({
          key,
          context,
          target: { purpose: "device", subjectId: subject.value.key_id },
          subject: subject.bytes,
          issuedAt: Math.floor(Date.now() / 1000),
        });
      }
      return confirmCredentialApprover(computerId, approver.key_id, code, proof);
    },
    // The list decides what shows next, also when the answer was lost.
    onSettled: reread,
  });
  const refuse = useMutation({
    mutationFn: ({ keyId }: PendingDevice) => removeCredentialApprover(computerId, keyId),
    onSettled: reread,
  });

  const own = new Set(context ? pageKeys(context, page, "pending").map(entry => entry.key_id) : []);
  const failure = confirm.error ?? refuse.error;
  const running = confirm.isPending ? confirm : refuse.isPending ? refuse : null;
  return {
    devices: canConfirm ? pendingDevices(approvers.data ?? [], own) : [],
    busyKeyId: running?.variables?.keyId ?? null,
    /** True while the system asks for the person. */
    checking: confirm.isPending && key !== null,
    error: failure instanceof SystemCheckCanceledError ? null : failure,
    failedKeyId: (confirm.error ? confirm.variables : refuse.variables)?.keyId ?? null,
    confirm: (device: PendingDevice) => {
      refuse.reset();
      confirm.mutate(device);
    },
    refuse: (device: PendingDevice) => {
      confirm.reset();
      refuse.mutate(device);
    },
  };
}

export type DeviceConfirmations = ReturnType<typeof useDeviceConfirmations>;
