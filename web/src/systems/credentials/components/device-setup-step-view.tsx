import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Spinner } from "@compozy/ui";

import { KeyFingerprint } from "@/systems/computers/components/key-fingerprint";

import type { DeviceSetup } from "../hooks/use-device-setup";
import { CredentialsApiError } from "../adapters/credentials-api";
import type { SystemCheckName } from "../lib/credential-device";
import { listText } from "../lib/locale-format";
import { setupCodeText, setupReadyText, systemCheckText } from "../lib/setup-text";
import { visibleText } from "../lib/visible-text";
import { SetupOfferNote } from "./setup-offer-note";

export interface DeviceSetupStepViewProps {
  setup: Pick<DeviceSetup, "step" | "computerName" | "approving" | "checking" | "error">;
  check: SystemCheckName;
}

const TEXT = "text-form-input leading-normal text-pretty text-fg-2";

/** What the setup dialog says at each step. The dialog owns the buttons. */
export function DeviceSetupStepView({ setup, check }: DeviceSetupStepViewProps) {
  const locale = useLocale();
  return (
    <div className="flex flex-col gap-3" data-step={setup.step.kind} data-slot="device-setup-step">
      <StepText check={check} setup={setup} />
      <ApprovingDevices devices={setup.approving} step={setup.step.kind} />
      {setup.checking ? (
        <p className="flex items-center gap-2 text-form-label text-subtle" role="status">
          <Spinner className="size-3.5" />
          {systemCheckText(check, locale)}
        </p>
      ) : null}
      {setup.error && !setup.checking ? (
        <p className="text-form-label text-destructive" role="alert">
          {setup.error instanceof CredentialsApiError
            ? setup.error.message
            : m.credentials_setup_failed({}, { locale })}
        </p>
      ) : null}
    </div>
  );
}

function StepText({ setup, check }: DeviceSetupStepViewProps) {
  const locale = useLocale();
  const { step, computerName: computer } = setup;
  switch (step.kind) {
    case "loading":
      return <Spinner aria-label={m.credentials_loading({}, { locale })} />;
    case "unavailable":
      return <p className={TEXT}>{m.credentials_devices_read_failed({}, { locale })}</p>;
    case "offer":
      return <SetupOfferNote check={check} computer={computer} offer={step.offer} />;
    case "code":
      return (
        <>
          <KeyFingerprint
            columns={3}
            copyable={false}
            label={m.credentials_code({}, { locale })}
            layout="grid"
            value={step.code}
          />
          <p className={TEXT}>{setupCodeText(step.confirm, computer, locale)}</p>
        </>
      );
    case "ready":
      return (
        <p className={TEXT} role="status">
          {setupReadyText(check, locale)}
        </p>
      );
    case "refused":
      return (
        <p className={TEXT} role="status">
          {m.credentials_setup_refused({}, { locale })}
        </p>
      );
    case "expired":
      return (
        <p className={TEXT} role="status">
          {m.credentials_setup_expired({}, { locale })}
        </p>
      );
  }
}

/** An unknown name here tells the person that another program took the first place. */
function ApprovingDevices({
  devices,
  step,
}: {
  devices: DeviceSetup["approving"];
  step: DeviceSetup["step"]["kind"];
}) {
  const locale = useLocale();
  if (step !== "offer" || devices.length === 0) return null;
  const names = listText(
    devices.map(device => visibleText(device.name)),
    locale
  );
  return (
    <p className="text-form-label text-subtle">
      {m.credentials_already_approve({ names }, { locale })}
    </p>
  );
}
