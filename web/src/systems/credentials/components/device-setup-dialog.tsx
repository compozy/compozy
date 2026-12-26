import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";

import { useDeviceSetup } from "../hooks/use-device-setup";
import { currentSystemCheck } from "../lib/current-approval-page";
import { setupTitle } from "../lib/setup-text";
import { DeviceSetupStepView } from "./device-setup-step-view";

export interface DeviceSetupDialogProps {
  /** The computer that asks for approvals. */
  computerId: ComputerId;
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

/** Makes this device an approval device. The same dialog opens from a request and from Vault. */
export function DeviceSetupDialog({ computerId, open, onOpenChange }: DeviceSetupDialogProps) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent data-testid="credential-device-setup">
        <DeviceSetupSteps computerId={computerId} onClose={() => onOpenChange(false)} />
      </DialogContent>
    </Dialog>
  );
}

/** Mounts with the open dialog, so its reads stop when the dialog closes. */
function DeviceSetupSteps({
  computerId,
  onClose,
}: {
  computerId: ComputerId;
  onClose: () => void;
}) {
  const locale = useLocale();
  const setup = useDeviceSetup(computerId);
  const check = currentSystemCheck();
  const { step } = setup;
  const continues = step.kind === "offer" && step.offer.kind === "set-up";
  const restarts = step.kind === "refused" || step.kind === "expired";
  return (
    <>
      <DialogHeader>
        <DialogTitle>{setupTitle(check, locale)}</DialogTitle>
        <DialogDescription>{m.credentials_setup_description({}, { locale })}</DialogDescription>
      </DialogHeader>
      <DeviceSetupStepView check={check} setup={setup} />
      <DialogFooter>
        <Button disabled={setup.checking} onClick={onClose} type="button" variant="ghost">
          {continues ? m.credentials_cancel({}, { locale }) : m.credentials_close({}, { locale })}
        </Button>
        {continues ? (
          <Button disabled={setup.checking} onClick={setup.begin} type="button" variant="primary">
            {m.credentials_continue({}, { locale })}
          </Button>
        ) : null}
        {restarts ? (
          <Button onClick={setup.restart} type="button" variant="primary">
            {m.credentials_try_again({}, { locale })}
          </Button>
        ) : null}
      </DialogFooter>
    </>
  );
}
