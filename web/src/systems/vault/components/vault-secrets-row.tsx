import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { KeyRound, Trash2 } from "@compozy/ui/icons";

import { Button, ListingRow, Pill, Time } from "@compozy/ui";

import { vaultSecretLocation, vaultSecretTitle } from "../lib/vault-secret-title";
import type { VaultSecret } from "../types";

export interface VaultSecretsRowProps {
  secret: VaultSecret;
  selected?: boolean;
  onSelect?: (secret: VaultSecret) => void;
  onDelete?: (secret: VaultSecret) => void;
}

export function VaultSecretsRow({
  secret,
  selected = false,
  onSelect,
  onDelete,
}: VaultSecretsRowProps) {
  const locale = useLocale();

  const trimmedKind = secret.kind?.trim();
  const selectable = onSelect !== undefined;
  const title = vaultSecretTitle(secret.ref);

  return (
    <ListingRow
      data-testid="vault-secrets-row"
      data-ref={secret.ref}
      interactive={selectable}
      selected={selected}
    >
      {selectable ? (
        <ListingRow.Link
          className="text-start @max-md/listing-row:col-span-full"
          render={
            <button
              aria-description={secret.ref}
              aria-label={m.vault_open_title({ title }, { locale })}
              data-testid={`vault-secrets-select-${secret.ref}`}
              onClick={() => onSelect(secret)}
              title={secret.ref}
              type="button"
            />
          }
        >
          <VaultSecretsRowBody secret={secret} />
        </ListingRow.Link>
      ) : (
        <VaultSecretsRowBody secret={secret} />
      )}
      <ListingRow.Trail className="min-w-0 empty:hidden @max-md/listing-row:col-span-full @max-md/listing-row:justify-end">
        {trimmedKind ? (
          <Pill
            className="h-auto min-h-pill-sm max-w-[min(100%,10rem)] rounded-md py-0.5 whitespace-normal wrap-anywhere leading-tight"
            mono
            data-testid={`vault-secrets-kind-${secret.ref}`}
            size="sm"
            tone="neutral"
          >
            {trimmedKind}
          </Pill>
        ) : null}
        {onDelete ? (
          <Button
            aria-description={secret.ref}
            aria-label={m.vault_delete_title({ title }, { locale })}
            data-testid={`vault-secrets-delete-${secret.ref}`}
            onClick={event => {
              event.stopPropagation();
              onDelete(secret);
            }}
            size="icon-sm"
            type="button"
            variant="quiet"
          >
            <Trash2 aria-hidden="true" />
          </Button>
        ) : null}
      </ListingRow.Trail>
    </ListingRow>
  );
}

function VaultSecretsRowBody({ secret }: { secret: VaultSecret }) {
  const locale = useLocale();

  return (
    <>
      <ListingRow.Icon>
        <KeyRound aria-hidden="true" className="size-4" />
      </ListingRow.Icon>
      <ListingRow.Main className="@max-md/listing-row:col-[2/-1]">
        <ListingRow.Name>
          <ListingRow.Title className="whitespace-normal wrap-anywhere">
            {vaultSecretTitle(secret.ref)}
          </ListingRow.Title>
        </ListingRow.Name>
        <ListingRow.Meta>
          <span>{vaultSecretLocation(secret.ref) || secret.namespace}</span>
          {/* A narrow row gives each fact its own line, so there is nothing for a dot to divide. */}
          <ListingRow.MetaDot className="@max-md/listing-row:hidden" />
          <span className="@max-md/listing-row:basis-full">
            {m.vault_updated_9({}, { locale })}{" "}
            <Time data-testid={`vault-secrets-updated-${secret.ref}`} iso={secret.updated_at} />
          </span>
        </ListingRow.Meta>
      </ListingRow.Main>
    </>
  );
}
