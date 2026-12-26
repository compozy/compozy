import { useMutation, useQueries, useQueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import { confirmCredentialApprover, removeCredentialApprover } from "../adapters/credentials-api";
import { pageKeys, type ApprovalPage } from "../lib/credential-device";
import { decodeDeviceSubject } from "../lib/credential-subject";
import { signStatement, SystemCheckCanceledError } from "../lib/credential-webauthn";
import { currentApprovalPage } from "../lib/current-approval-page";
import { credentialKeysFor } from "../lib/query-keys";
import {
  APPROVERS_REREAD_MS,
  credentialApproversOptions,
  credentialSigningContextOptions,
} from "../lib/query-options";
import type {
  CredentialApprover,
  CredentialProof,
  CredentialSigningContext,
  CredentialSigningKey,
} from "../types";
import { useSupportedComputers } from "./use-credential-support";

/** Another device that waits for this page to confirm it. */
export interface PendingDevice {
  /** The computer whose passwords the device wants to approve. */
  computerId: ComputerId;
  computerName: string;
  keyId: string;
  /** Read from the bytes that this page signs, never from the row around them. */
  name: string;
  code: string;
  approver: CredentialApprover;
}

/** A computer that lets this page confirm devices. */
interface ConfirmingComputer {
  computerId: ComputerId;
  context: CredentialSigningContext;
  /** Null on the computer itself while no device ever approved. No system check is necessary. */
  key: CredentialSigningKey | null;
}

function confirmingComputer(
  computerId: ComputerId,
  context: CredentialSigningContext | undefined,
  page: ApprovalPage
): ConfirmingComputer[] {
  if (!context) return [];
  const key = pageKeys(context, page, "active")[0] ?? null;
  const first = context.device_id === "local" && context.admission === "open";
  return key || first ? [{ computerId, context, key }] : [];
}

function pendingDevices(
  { computerId, context }: ConfirmingComputer,
  page: ApprovalPage,
  approvers: readonly CredentialApprover[]
): PendingDevice[] {
  const own = new Set(pageKeys(context, page, "pending").map(entry => entry.key_id));
  return approvers.flatMap((approver): PendingDevice[] => {
    if (approver.state !== "pending" || !approver.code || own.has(approver.key_id)) return [];
    const subject = decodeDeviceSubject(approver.subject);
    if (!subject || subject.value.key_id !== approver.key_id) return [];
    return [
      {
        computerId,
        computerName: context.computer_name,
        keyId: approver.key_id,
        name: subject.value.name,
        code: approver.code,
        approver,
      },
    ];
  });
}

function useConfirmations(computerIds: readonly ComputerId[]) {
  const queryClient = useQueryClient();
  const page = currentApprovalPage();
  const contexts = useQueries({
    queries: computerIds.map(id => credentialSigningContextOptions(id, true)),
  });
  const computers = computerIds.flatMap((id, index) =>
    confirmingComputer(id, contexts[index]?.data, page)
  );
  // The interval stops while the window is hidden.
  const approvers = useQueries({
    queries: computers.map(({ computerId }) =>
      credentialApproversOptions(computerId, { enabled: true, rereadMs: APPROVERS_REREAD_MS })
    ),
  });
  const computerOf = (device: PendingDevice) =>
    computers.find(({ computerId }) => computerId === device.computerId);
  const reread = ({ computerId }: PendingDevice) =>
    queryClient.invalidateQueries({ queryKey: credentialKeysFor(computerId).all });

  const confirm = useMutation({
    mutationFn: async (device: PendingDevice) => {
      const { approver, code, computerId } = device;
      const computer = computerOf(device);
      const subject = decodeDeviceSubject(approver.subject);
      if (!computer || !subject) throw new Error("The device has no subject to sign");
      const { context, key } = computer;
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
    onSettled: (_approver, _error, device) => reread(device),
  });
  const refuse = useMutation({
    mutationFn: ({ computerId, keyId }: PendingDevice) =>
      removeCredentialApprover(computerId, keyId),
    onSettled: (_removed, _error, device) => reread(device),
  });

  const failure = confirm.error ?? refuse.error;
  const running = confirm.isPending ? confirm : refuse.isPending ? refuse : null;
  const confirming = confirm.isPending ? confirm.variables : undefined;
  return {
    devices: computers.flatMap((computer, index) =>
      pendingDevices(computer, page, approvers[index]?.data ?? [])
    ),
    busyKeyId: running?.variables?.keyId ?? null,
    /** True while the system asks for the person. */
    checking: confirming !== undefined && Boolean(computerOf(confirming)?.key),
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

/**
 * The devices that this page can confirm on one computer. A page confirms with its own key, or
 * without one on the computer itself while no device ever approved.
 */
export function useDeviceConfirmations(computerId: ComputerId, enabled: boolean) {
  return useConfirmations(enabled ? [computerId] : []);
}

/** The same for each computer that this page can reach and that has the feature. */
export function useComputersDeviceConfirmations(computerIds: readonly ComputerId[]) {
  return useConfirmations(useSupportedComputers(computerIds));
}

export type DeviceConfirmations = ReturnType<typeof useConfirmations>;
