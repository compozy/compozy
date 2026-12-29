import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { Button, ListingRow } from "@compozy/ui";
import { KeyRound } from "@compozy/ui/icons";
import { useQuery } from "@tanstack/react-query";

import { useSecondClock } from "@/hooks/use-second-clock";
import type { ComputerId } from "@/lib/computer-scope";

import { useAccessRevoke } from "../hooks/use-credential-removals";
import { useSessionName } from "../hooks/use-session-name";
import { accessGroupState } from "../lib/access-group-state";
import { accessFieldsText, accessItemsText, usesText } from "../lib/credential-access";
import { failureText } from "../lib/credential-failure";
import { credentialExpiryText } from "../lib/credential-request-text";
import { credentialGrantsOptions } from "../lib/query-options";
import { visibleText } from "../lib/visible-text";
import type { CredentialGrant } from "../types";

import { AccessGroup } from "./access-group";

/** Every approval that an agent can still use. */
export function ActiveAccess({ computerId, profile }: { computerId: ComputerId; profile: string }) {
  const locale = useLocale();
  const { data, error, refetch } = useQuery(credentialGrantsOptions(computerId, profile));
  const now = useSecondClock((data?.length ?? 0) > 0);
  const revoke = useAccessRevoke(computerId);
  // An access ends at its exact time, also between two reads.
  const open = data?.filter(grant => Date.parse(grant.expires_at) > now);
  return (
    <>
      <AccessGroup
        count={open?.length ? open.length.toLocaleString(locale) : undefined}
        emptyText={m.credentials_access_none({}, { locale })}
        failedText={m.credentials_access_read_failed({}, { locale })}
        label={m.credentials_access_active({}, { locale })}
        onRetry={() => void refetch()}
        state={accessGroupState(open?.length, error !== null)}
      >
        {open?.map(grant => (
          <ActiveAccessRow
            busy={revoke.isPending}
            computerId={computerId}
            grant={grant}
            key={grant.grant_id}
            now={now}
            onRevoke={() => revoke.mutate(grant.grant_id)}
          />
        ))}
      </AccessGroup>
      {revoke.error ? (
        <p className="text-form-input text-destructive" role="alert">
          {failureText(revoke.error, m.credentials_revoke_failed({}, { locale }))}
        </p>
      ) : null}
    </>
  );
}

function ActiveAccessRow({
  grant,
  computerId,
  now,
  busy,
  onRevoke,
}: {
  grant: CredentialGrant;
  computerId: ComputerId;
  now: number;
  busy: boolean;
  onRevoke: () => void;
}) {
  const locale = useLocale();
  const session = useSessionName(computerId, grant.profile, grant.session_id);
  const items = accessItemsText(grant.fields, locale);
  return (
    <ListingRow data-testid={`credential-access-${grant.grant_id}`} interactive={false}>
      <ListingRow.Icon>
        <KeyRound className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main>
        <ListingRow.Name>
          <ListingRow.Title>{items}</ListingRow.Title>
        </ListingRow.Name>
        <ListingRow.Description>{accessFieldsText(grant.fields, locale)}</ListingRow.Description>
        <ListingRow.Meta>
          <span>{visibleText(session)}</span>
          <ListingRow.MetaDot />
          <span>
            {grant.scope === "once"
              ? m.credentials_once({}, { locale })
              : usesText(grant.uses, locale)}
          </span>
          <ListingRow.MetaDot />
          <span>{credentialExpiryText(grant.expires_at, now, locale)}</span>
        </ListingRow.Meta>
      </ListingRow.Main>
      <ListingRow.Trail>
        <Button
          aria-label={m.credentials_revoke_item({ what: items }, { locale })}
          disabled={busy}
          onClick={onRevoke}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.credentials_revoke({}, { locale })}
        </Button>
      </ListingRow.Trail>
    </ListingRow>
  );
}
