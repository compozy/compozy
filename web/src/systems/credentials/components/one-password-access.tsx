import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Section } from "@compozy/ui";

import type { ComputerId } from "@/lib/computer-scope";

import { ActiveAccess } from "./active-access";
import { CredentialHistory } from "./credential-history";

/** What agents of this profile can use now, and what they used. */
export function OnePasswordAccess({
  computerId,
  profile,
}: {
  computerId: ComputerId;
  profile: string;
}) {
  const locale = useLocale();
  return (
    <Section
      bodyClassName="gap-4"
      data-testid="vault-one-password-access"
      label={m.credentials_access({}, { locale })}
    >
      <ActiveAccess computerId={computerId} profile={profile} />
      <CredentialHistory computerId={computerId} profile={profile} />
    </Section>
  );
}
