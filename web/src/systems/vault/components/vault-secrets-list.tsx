import { KeyRound } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { DataSurface, ListingRowSkeleton, type ListingViewMode } from "@compozy/ui";

import type { VaultNamespaceFilter } from "../lib/vault-route-search";
import type { VaultSecret } from "../types";
import { VaultSecretsCard, VaultSecretsCardSkeleton } from "./vault-secrets-card";
import { VaultSecretsRow } from "./vault-secrets-row";

// The loading skeleton sits in the same containers as the loaded list.
const VAULT_CARDS_CLASS = "grid grid-cols-[repeat(auto-fill,minmax(min(100%,16rem),1fr))] gap-3";
const VAULT_ROWS_CLASS = "overflow-hidden rounded-lg bg-card shadow-card";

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
  emptyTitle = namespace === "browser" ? "No browser secrets" : "No secrets yet",
  emptyDescription = namespace === "browser"
    ? "This namespace has no saved secrets."
    : namespace
      ? "Add an API key or token so agents and extensions can use it."
      : "Secrets you save show up here.",
  emptyAction,
  "data-testid": testId = "vault-secrets-list",
}: VaultSecretsListProps) {
  return (
    <DataSurface
      className="flex min-h-0 flex-1 flex-col"
      state={isLoading ? "loading" : error ? "error" : secrets.length === 0 ? "empty" : "ready"}
    >
      <DataSurface.Loading data-testid={`${testId}-loading`} label="Loading secrets">
        {view === "cards" ? (
          <div className={VAULT_CARDS_CLASS}>
            <VaultSecretsCardSkeleton count={6} />
          </div>
        ) : (
          <div className={VAULT_ROWS_CLASS}>
            <ListingRowSkeleton count={5} trail="pill" />
          </div>
        )}
      </DataSurface.Loading>
      <DataSurface.Error
        description={error?.message}
        icon={KeyRound}
        title="Couldn't load your secrets"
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
