import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";

import type { ComputerId } from "@/lib/computer-scope";
import { useCurrentProfileName } from "@/systems/profiles";

import { OnePasswordConnection } from "./one-password-connection";
import { OnePasswordDevices } from "./one-password-devices";

export interface OnePasswordViewProps {
  computerId: ComputerId;
}

/** Vault → 1Password: one section for each group. */
export function OnePasswordView({ computerId }: OnePasswordViewProps) {
  const locale = useLocale();
  // The connection belongs to a profile. The devices belong to the computer.
  const profile = useCurrentProfileName();
  return (
    <div className="flex max-w-160 flex-col gap-7" data-testid="vault-one-password">
      <OnePasswordConnection computerId={computerId} profile={profile} />
      <OnePasswordDevices computerId={computerId} />
      <p className="text-form-label leading-normal text-pretty text-subtle">
        {m.credentials_vault_note({}, { locale })}
      </p>
    </div>
  );
}
