import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Eyebrow } from "@compozy/ui";

import type { DeviceConfirmations } from "../hooks/use-device-confirmations";
import { currentSystemCheck } from "../lib/current-approval-page";
import { DeviceConfirmCard } from "./device-confirm-card";

/** The bell's group of devices that wait for a confirmation, above Needs you. */
export function DeviceConfirmationsBellSection({ devices, ...confirmations }: DeviceConfirmations) {
  const locale = useLocale();
  if (devices.length === 0) return null;
  return (
    <section
      className="flex flex-col gap-1.5 border-line px-1 pt-1.5 pb-1.5 first:pt-0 [&+&]:mt-1 [&+&]:border-t"
      data-testid="os-bell-credential-devices"
    >
      <Eyebrow className="flex items-center gap-1.5 px-1.5 pt-1.5 text-subtle">
        {m.credentials_devices_to_confirm({}, { locale })}
        <span className="font-mono text-micro text-faint">
          {devices.length.toLocaleString(locale)}
        </span>
      </Eyebrow>
      {devices.map(device => (
        <DeviceConfirmCard
          check={currentSystemCheck()}
          confirmations={confirmations}
          device={device}
          key={device.keyId}
        />
      ))}
    </section>
  );
}
