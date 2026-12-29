import type { ReactNode } from "react";
import { View } from "react-native";

import type { QueueCard } from "@/features/needs-you/needs-you-list";

import { ConfirmDeviceCard } from "./confirm-device-card";
import type { ApprovalScope, PasswordRequest } from "./credential-store";
import { useCredentialSnapshot, usePasswordActions } from "./credentials-context";
import { PasswordCard } from "./password-card";
import { useWaitingDevices } from "./use-waiting-devices";

/** The password requests as cards of the "Needs you" queue. */
export function usePasswordCards({
  onSetUp,
  onOpenSession,
}: {
  onSetUp(): void;
  onOpenSession(entry: PasswordRequest): void;
}): QueueCard[] {
  const { requests, phones } = useCredentialSnapshot();
  const { approve, deny, revoke } = usePasswordActions();
  return requests.map(entry => ({
    key: entry.key,
    createdAt: entry.request.created_at,
    content: (
      <PasswordCard
        entry={entry}
        phone={phones.get(entry.computerId)}
        onApprove={(scope: ApprovalScope) => void approve(entry, scope)}
        onDeny={() => void deny(entry)}
        onRevoke={() => revoke(entry)}
        onSetUp={onSetUp}
        onOpenSession={() => onOpenSession(entry)}
      />
    ),
  }));
}

/** The devices that wait for a confirmation on this phone. Undefined when there is none. */
export function useWaitingDeviceCards(): ReactNode {
  const { devices, confirm, refuse } = useWaitingDevices();
  if (devices.length === 0) return undefined;
  return (
    <View className="gap-3">
      {devices.map(waiting => (
        <ConfirmDeviceCard
          key={waiting.key}
          waiting={waiting}
          onConfirm={() => void confirm(waiting)}
          onRefuse={() => void refuse(waiting)}
        />
      ))}
    </View>
  );
}
