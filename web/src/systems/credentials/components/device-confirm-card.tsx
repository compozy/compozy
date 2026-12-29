import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, Dock, Spinner } from "@compozy/ui";

import { isRemoteComputerId } from "@/lib/computer-scope";
import { KeyFingerprint } from "@/systems/computers/components/key-fingerprint";

import { CredentialsApiError } from "../adapters/credentials-api";
import type { DeviceConfirmations, PendingDevice } from "../hooks/use-device-confirmations";
import type { SystemCheckName } from "../lib/credential-device";
import { systemCheckText } from "../lib/setup-text";
import { visibleText } from "../lib/visible-text";

export interface DeviceConfirmCardProps {
  device: PendingDevice;
  confirmations: Omit<DeviceConfirmations, "devices">;
  check: SystemCheckName;
}

/** Another device asks for the right to approve. The person compares the code on both screens. */
export function DeviceConfirmCard({ device, confirmations, check }: DeviceConfirmCardProps) {
  const locale = useLocale();
  const { busyKeyId, checking, error, failedKeyId } = confirmations;
  const mine = busyKeyId === device.keyId;
  const failed = error !== null && failedKeyId === device.keyId;
  return (
    <Dock
      className="border border-line shadow-none"
      data-testid={`credential-device-confirm-${device.keyId}`}
    >
      <Dock.Title multiline>
        {m.credentials_let_device_approve({ device: visibleText(device.name) }, { locale })}
      </Dock.Title>
      <KeyFingerprint
        columns={3}
        copyable={false}
        label={m.credentials_code({}, { locale })}
        layout="grid"
        value={device.code}
      />
      <Dock.Meta>{m.credentials_compare_code({}, { locale })}</Dock.Meta>
      {isRemoteComputerId(device.computerId) ? (
        <Dock.Meta>
          {m.credentials_device_for_computer(
            { computer: visibleText(device.computerName) },
            { locale }
          )}
        </Dock.Meta>
      ) : null}
      <Dock.Actions className="flex-wrap justify-end">
        <Button
          disabled={busyKeyId !== null}
          onClick={() => confirmations.refuse(device)}
          size="sm"
          type="button"
          variant="ghost"
        >
          {m.credentials_not_my_device({}, { locale })}
        </Button>
        <Button
          aria-busy={mine || undefined}
          disabled={busyKeyId !== null}
          onClick={() => confirmations.confirm(device)}
          size="sm"
          type="button"
          variant="primary"
        >
          {mine ? <Spinner className="size-3.5" /> : null}
          {m.credentials_codes_match({}, { locale })}
        </Button>
      </Dock.Actions>
      {mine && checking ? (
        <Dock.Status role="status">{systemCheckText(check, locale)}</Dock.Status>
      ) : null}
      {failed ? (
        <Dock.Status role="alert" tone="destructive">
          {error instanceof CredentialsApiError
            ? error.message
            : m.credentials_confirm_failed({}, { locale })}
        </Dock.Status>
      ) : null}
    </Dock>
  );
}
