import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, Section, Spinner } from "@compozy/ui";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { useApprovalDevice, type ApprovalDevice } from "../hooks/use-approval-device";
import { useDeviceConfirmations } from "../hooks/use-device-confirmations";
import { currentSystemCheck } from "../lib/current-approval-page";
import { setupReadyText } from "../lib/setup-text";
import { DeviceConfirmCard } from "./device-confirm-card";
import { DeviceSetupDialog } from "./device-setup-dialog";
import { SetupOfferNote } from "./setup-offer-note";

/** The devices that approve on this computer: this one, and those that wait for a confirmation. */
export function OnePasswordDevices({ computerId }: { computerId: ComputerId }) {
  const locale = useLocale();
  const device = useApprovalDevice(computerId, true);
  const { devices, ...confirmations } = useDeviceConfirmations(computerId, true);
  const [setupOpen, setSetupOpen] = useState(false);
  return (
    <Section
      bodyClassName="gap-3"
      data-testid="vault-one-password-devices"
      label={m.credentials_approval_devices({}, { locale })}
      note={m.credentials_approval_devices_note({}, { locale })}
    >
      <ThisDevice device={device} onSetUp={() => setSetupOpen(true)} />
      {devices.map(pending => (
        <DeviceConfirmCard
          check={currentSystemCheck()}
          confirmations={confirmations}
          device={pending}
          key={pending.keyId}
        />
      ))}
      <DeviceSetupDialog computerId={computerId} onOpenChange={setSetupOpen} open={setupOpen} />
    </Section>
  );
}

function ThisDevice({ device, onSetUp }: { device: ApprovalDevice; onSetUp: () => void }) {
  const locale = useLocale();
  if (device.key)
    return (
      <p className="text-form-input text-fg-2">{setupReadyText(currentSystemCheck(), locale)}</p>
    );
  if (device.offer?.kind === "set-up")
    return (
      <Button className="self-start" onClick={onSetUp} size="sm" type="button" variant="primary">
        {m.credentials_set_up_this_device({}, { locale })}
      </Button>
    );
  if (device.offer)
    return (
      <SetupOfferNote
        check={currentSystemCheck()}
        computer={device.context?.computer_name ?? ""}
        offer={device.offer}
      />
    );
  if (device.error)
    return (
      <p className="text-form-input text-fg-2" role="alert">
        {m.credentials_devices_read_failed({}, { locale })}
      </p>
    );
  return <Spinner aria-label={m.credentials_loading({}, { locale })} />;
}
