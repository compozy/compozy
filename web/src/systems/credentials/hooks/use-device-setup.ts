import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { addCredentialApprover, createCredentialChallenge } from "../adapters/credentials-api";
import { pageKeys } from "../lib/credential-device";
import { createDeviceKey, SystemCheckCanceledError } from "../lib/credential-webauthn";
import { currentDeviceName } from "../lib/current-approval-page";
import { deviceSetupStep, type TrackedDevice } from "../lib/device-setup";
import { credentialKeysFor } from "../lib/query-keys";
import { credentialApproversOptions, SETUP_REREAD_MS } from "../lib/query-options";
import type { CredentialApprover } from "../types";
import { useApprovalDevice } from "./use-approval-device";

/** Makes this page an approval device of one computer, from the first press to the confirmation. */
export function useDeviceSetup(computerId: ComputerId) {
  const queryClient = useQueryClient();
  const keys = credentialKeysFor(computerId);
  const device = useApprovalDevice(computerId, true);
  const approversQuery = useQuery(
    credentialApproversOptions(computerId, { enabled: true, rereadMs: SETUP_REREAD_MS })
  );
  const [tracked, setTracked] = useState<TrackedDevice | null>(null);

  // A setup that began before a reload continues with its code.
  const pending = device.context ? pageKeys(device.context, device.page, "pending")[0] : undefined;
  const pendingRow = approversQuery.data?.find(approver => approver.key_id === pending?.key_id);
  if (tracked === null && pendingRow?.state === "pending")
    setTracked({ keyId: pendingRow.key_id, expiresAt: pendingRow.expires_at ?? null });

  const setup = useMutation({
    mutationFn: async (): Promise<CredentialApprover> => {
      const { context, page } = device;
      const { rpId } = page.address;
      if (!context || rpId === null) throw new Error("This page can't hold a key");
      const registration = await createCredentialChallenge(computerId, page.kind);
      const name = currentDeviceName(page.kind);
      const webauthn = await createDeviceKey({
        registration,
        rpId,
        deviceName: name,
        existing: pageKeys(context, page, "active"),
      });
      return addCredentialApprover(computerId, { name, registration, webauthn });
    },
    onSuccess: async approver => {
      // A read that began before the registration does not have this key, and would look refused.
      await queryClient.cancelQueries({ queryKey: keys.approvers() });
      queryClient.setQueryData(keys.approvers(), (list: CredentialApprover[] | undefined) => [
        ...(list ?? []).filter(row => row.key_id !== approver.key_id),
        approver,
      ]);
      setTracked({ keyId: approver.key_id, expiresAt: approver.expires_at ?? null });
      await queryClient.invalidateQueries({ queryKey: keys.approvers() });
    },
    // The daemon can have saved a key whose answer was lost, so its own list decides what shows.
    onSettled: () => queryClient.invalidateQueries({ queryKey: keys.all }),
  });

  const approvers = approversQuery.data
    ? { list: approversQuery.data, readAt: approversQuery.dataUpdatedAt }
    : null;
  return {
    step: deviceSetupStep(device, tracked, approvers),
    computerName: device.context?.computer_name ?? "",
    /** Devices that already approve, so a stranger's key does not stay hidden. */
    approving: approvers?.list.filter(approver => approver.state === "active") ?? [],
    checking: setup.isPending,
    error: setup.error instanceof SystemCheckCanceledError ? null : setup.error,
    begin: () => setup.mutate(),
    /** After a refusal or the end of the time, the person starts again. */
    restart: () => {
      setTracked(null);
      setup.reset();
    },
  };
}

export type DeviceSetup = ReturnType<typeof useDeviceSetup>;
