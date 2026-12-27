import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";

import type { ComputerId } from "@/lib/computer-scope";
import { useCurrentProfileName } from "@/systems/profiles";

import { useApprovalDevice } from "../hooks/use-approval-device";
import { useSourceConnection } from "../hooks/use-source-connection";

import { OnePasswordAccess } from "./one-password-access";
import { OnePasswordConnection } from "./one-password-connection";
import { OnePasswordDevices } from "./one-password-devices";

export interface OnePasswordViewProps {
  computerId: ComputerId;
}

/** Vault → 1Password: one section for each group. */
export function OnePasswordView({ computerId }: OnePasswordViewProps) {
  const locale = useLocale();
  const profile = useCurrentProfileName();
  return (
    <div className="flex max-w-160 flex-col gap-7" data-testid="vault-one-password">
      {/* A token that is typed for one profile must not go to another one. */}
      <OnePasswordSections computerId={computerId} key={profile} profile={profile} />
      <p className="text-form-label leading-normal text-pretty text-subtle">
        {m.credentials_vault_note({}, { locale })}
      </p>
    </div>
  );
}

/** The connection and the access belong to a profile. The devices belong to the computer. */
function OnePasswordSections({
  computerId,
  profile,
}: OnePasswordViewProps & {
  profile: string;
}) {
  const connection = useSourceConnection(computerId, profile);
  const device = useApprovalDevice(computerId, true);
  return (
    <>
      <OnePasswordConnection
        computer={device.context?.computer_name ?? ""}
        connection={connection}
      />
      <OnePasswordDevices
        computerId={computerId}
        device={device}
        startAgain={token => connection.connect(token, true)}
      />
      <OnePasswordAccess computerId={computerId} profile={profile} />
    </>
  );
}
