import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { KeyRound } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  DataSurface,
  ListingRowSkeleton,
  resolveDataSurfaceState,
  type ListingViewMode,
} from "@compozy/ui";

import type { VaultNamespaceFilter } from "../lib/vault-route-search";
import type { VaultSecret } from "../types";
import { VaultSecretsCard, VaultSecretsCardSkeleton } from "./vault-secrets-card";
import { VaultSecretsRow } from "./vault-secrets-row";

// The loading skeleton sits in the same containers as the loaded list.
const VAULT_CARDS_CLASS = "grid grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))] gap-3";
const VAULT_ROWS_CLASS = "overflow-hidden rounded-lg bg-card shadow-card";
// A narrow loaded row gives the location and the date a line each, so its placeholder does too.
const VAULT_ROW_SKELETON_CLASS =
  "@max-md/listing-row:[&_[data-slot=listing-row-meta]]:flex-col @max-md/listing-row:[&_[data-slot=listing-row-meta]]:items-start";

function defaultEmptyTitle(namespace: VaultNamespaceFilter | undefined, locale: Locale): string {
  return namespace === "browser"
    ? m.vault_no_browser_secrets({}, { locale })
    : m.vault_no_secrets_yet({}, { locale });
}

function defaultEmptyDescription(
  namespace: VaultNamespaceFilter | undefined,
  locale: Locale
): string {
  if (namespace === "browser") return m.vault_this_namespace_has_no_saved_secrets({}, { locale });
  return namespace
    ? m.vault_add_an_api_key_or_token_so_agents({}, { locale })
    : m.vault_secrets_you_save_show_up_here({}, { locale });
}

interface VaultSecretsListProps {
  secrets: VaultSecret[];
  view?: ListingViewMode;
  selectedRef?: string | null;
  isLoading?: boolean;
  error?: Error | null;
  onSelect?: (secret: VaultSecret) => void;
  onDelete?: (secret: VaultSecret) => void;
  namespace?: VaultNamespaceFilter;
  emptyTitle?: string;
  emptyDescription?: string;
  emptyAction?: ReactNode;
  "data-testid"?: string;
}

export function VaultSecretsList({
  secrets,
  view = "rows",
  selectedRef = null,
  isLoading = false,
  error = null,
  onSelect,
  onDelete,
  namespace,
  emptyTitle: emptyTitleProp,
  emptyDescription: emptyDescriptionProp,
  emptyAction,
  "data-testid": testId = "vault-secrets-list",
}: VaultSecretsListProps) {
  const locale = useLocale();
  const emptyDescription = emptyDescriptionProp ?? defaultEmptyDescription(namespace, locale);
  const emptyTitle = emptyTitleProp ?? defaultEmptyTitle(namespace, locale);

  return (
    <DataSurface
      className="flex min-h-0 flex-1 flex-col"
      state={resolveDataSurfaceState({ isLoading, error, isEmpty: secrets.length === 0 })}
    >
      <DataSurface.Loading
        data-testid={`${testId}-loading`}
        label={m.vault_loading_secrets({}, { locale })}
      >
        {view === "cards" ? (
          <div className={VAULT_CARDS_CLASS}>
            <VaultSecretsCardSkeleton count={6} />
          </div>
        ) : (
          <div className={VAULT_ROWS_CLASS}>
            <ListingRowSkeleton
              actions={1}
              className={VAULT_ROW_SKELETON_CLASS}
              count={5}
              trail="pill"
            />
          </div>
        )}
      </DataSurface.Loading>
      <DataSurface.Error
        description={error?.message}
        icon={KeyRound}
        title={m.vault_couldnt_load_your_secrets({}, { locale })}
        data-testid={`${testId}-error`}
      />
      <DataSurface.Empty
        action={emptyAction}
        description={emptyDescription}
        icon={KeyRound}
        title={emptyTitle}
        data-testid={`${testId}-empty`}
      />
      <DataSurface.Content className="min-w-0" data-testid={testId}>
        {view === "cards" ? (
          <div className={VAULT_CARDS_CLASS} data-testid={`${testId}-card-grid`}>
            {secrets.map(secret => (
              <VaultSecretsCard
                key={secret.ref}
                onDelete={onDelete}
                onSelect={onSelect}
                secret={secret}
                selected={selectedRef === secret.ref}
              />
            ))}
          </div>
        ) : (
          <div className={VAULT_ROWS_CLASS} data-testid={`${testId}-rows`}>
            {secrets.map(secret => (
              <VaultSecretsRow
                key={secret.ref}
                onDelete={onDelete}
                onSelect={onSelect}
                secret={secret}
                selected={selectedRef === secret.ref}
              />
            ))}
          </div>
        )}
      </DataSurface.Content>
    </DataSurface>
  );
}
