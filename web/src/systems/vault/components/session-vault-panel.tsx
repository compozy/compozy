import * as m from "@compozy/i18n/messages/vault";
import { useLocale } from "@compozy/i18n/react";
import { KeyRound } from "@compozy/ui/icons";

import {
  DataSurface,
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemGroup,
  ItemMedia,
  ItemSkeleton,
  ItemTitle,
  Time,
} from "@compozy/ui";

import type { VaultSecret } from "../types";

const SESSION_VAULT_SKELETON_IDS = ["vault-skeleton-1", "vault-skeleton-2"] as const;

interface SessionVaultPanelProps {
  secrets: readonly VaultSecret[];
  isLoading?: boolean;
  error?: Error | null;
  sessionId?: string;
}

function displayVaultRef(secret: VaultSecret, sessionId?: string): string {
  const prefix = sessionId ? `vault:sessions/${sessionId}/` : "";
  if (prefix && secret.ref.startsWith(prefix)) {
    return secret.ref.slice(prefix.length);
  }
  return secret.ref;
}

export function SessionVaultPanel({
  secrets,
  isLoading = false,
  error = null,
  sessionId,
}: SessionVaultPanelProps) {
  const locale = useLocale();

  return (
    <DataSurface
      state={isLoading ? "loading" : error ? "error" : secrets.length === 0 ? "empty" : "ready"}
    >
      <DataSurface.Loading
        data-testid="session-inspector-vault-loading"
        label={m.vault_loading_session_vault_metadata({}, { locale })}
      >
        <ItemGroup>
          {SESSION_VAULT_SKELETON_IDS.map(id => (
            <ItemSkeleton count={1} key={id} />
          ))}
        </ItemGroup>
      </DataSurface.Loading>
      <DataSurface.Error
        icon={KeyRound}
        size="compact"
        title={m.vault_vault_unavailable({}, { locale })}
        description={error?.message}
        data-testid="session-inspector-vault-error"
      />
      <DataSurface.Empty
        icon={KeyRound}
        size="compact"
        title={m.vault_no_session_vault_secrets({}, { locale })}
        description={m.vault_session_scoped_vault_metadata_appears_here_when_tools({}, { locale })}
        data-testid="session-inspector-vault-empty"
      />
      <DataSurface.Content>
        <ItemGroup data-testid="session-inspector-vault-list">
          {secrets.map(secret => (
            <Item key={secret.ref} data-testid="session-inspector-vault-row">
              <ItemMedia>
                <span
                  aria-hidden="true"
                  className="inline-flex size-6 items-center justify-center rounded-sm bg-surface-2 text-muted-foreground"
                >
                  <KeyRound className="size-3" />
                </span>
              </ItemMedia>
              <ItemContent>
                <ItemTitle
                  className="text-small-body text-fg"
                  data-testid="session-inspector-vault-title"
                >
                  {m.vault_vault_secret({}, { locale })}
                </ItemTitle>
                <ItemDescription
                  className="min-w-0 line-clamp-none wrap-anywhere font-mono text-eyebrow text-faint"
                  data-testid="session-inspector-vault-ref"
                  title={secret.ref}
                >
                  {displayVaultRef(secret, sessionId)}
                </ItemDescription>
              </ItemContent>
              <ItemActions>
                <Time
                  className="shrink-0 font-mono text-badge text-subtle"
                  data-testid="session-inspector-vault-updated"
                  iso={secret.updated_at}
                />
              </ItemActions>
            </Item>
          ))}
        </ItemGroup>
      </DataSurface.Content>
    </DataSurface>
  );
}
