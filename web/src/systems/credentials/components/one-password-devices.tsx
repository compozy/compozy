import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, Section, Spinner } from "@compozy/ui";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import type { ApprovalDevice } from "../hooks/use-approval-device";
import { useDeviceConfirmations } from "../hooks/use-device-confirmations";
import { currentSystemCheck } from "../lib/current-approval-page";
import type { SourceChange } from "../lib/source-change";

import { ApprovalDeviceList } from "./approval-device-list";
import { DeviceConfirmCard } from "./device-confirm-card";
import { DeviceSetupDialog } from "./device-setup-dialog";
import { SetupOfferNote } from "./setup-offer-note";
import { StartAgain } from "./start-again";

export interface OnePasswordDevicesProps {
  computerId: ComputerId;
  device: ApprovalDevice;
  /** Connects again with a token and removes every device. Only the computer itself can do it. */
  startAgain: (token: string) => Promise<SourceChange>;
}

/** The devices that approve on this computer, and those that wait for a confirmation. */
export function OnePasswordDevices({ computerId, device, startAgain }: OnePasswordDevicesProps) {
  const locale = useLocale();
  const { devices, ...confirmations } = useDeviceConfirmations(computerId, true);
  const [setupOpen, setSetupOpen] = useState(false);
  return (
    <Section
      bodyClassName="gap-3"
      data-testid="vault-one-password-devices"
      label={m.credentials_approval_devices({}, { locale })}
      note={m.credentials_approval_devices_note({}, { locale })}
    >
      <ThisDevice device={device} onSetUp={() => setSetupOpen(true)} startAgain={startAgain} />
      {devices.map(pending => (
        <DeviceConfirmCard
          check={currentSystemCheck()}
          confirmations={confirmations}
          device={pending}
          key={pending.keyId}
        />
      ))}
      <ApprovalDeviceList
        computerId={computerId}
        device={device}
        waiting={devices.map(pending => pending.keyId)}
      />
      <DeviceSetupDialog computerId={computerId} onOpenChange={setSetupOpen} open={setupOpen} />
    </Section>
  );
}

/** What this page can do while it can't approve. The list shows it after that. */
function ThisDevice({
  device,
  onSetUp,
  startAgain,
}: {
  device: ApprovalDevice;
  onSetUp: () => void;
  startAgain: OnePasswordDevicesProps["startAgain"];
}) {
  const locale = useLocale();
  if (device.key) return null;
  if (device.offer?.kind === "set-up")
    return (
      <Button className="self-start" onClick={onSetUp} size="sm" type="button" variant="primary">
        {m.credentials_set_up_this_device({}, { locale })}
      </Button>
    );
  if (device.offer?.kind === "start-again" && device.offer.ownComputer)
    return <StartAgain startAgain={startAgain} />;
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
