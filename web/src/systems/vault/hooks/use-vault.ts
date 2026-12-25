import { useWindowQuery } from "@/hooks/use-window-query";

import {
  sessionVaultSecretsOptions,
  vaultSecretDetailOptions,
  vaultSecretsListOptions,
} from "../lib/query-options";
import type { VaultListFilter } from "../types";

interface QueryEnabledOptions {
  enabled?: boolean;
}

export function useVaultSecrets(filter: VaultListFilter = {}, options: QueryEnabledOptions = {}) {
  return useWindowQuery({
    ...vaultSecretsListOptions(filter),
    enabled: options.enabled ?? true,
  });
}

export function useVaultSecret(ref: string, options: QueryEnabledOptions = {}) {
  return useWindowQuery(vaultSecretDetailOptions(ref, options.enabled ?? true));
}

export function useSessionVaultSecrets(sessionId: string, options: QueryEnabledOptions = {}) {
  return useWindowQuery(sessionVaultSecretsOptions(sessionId, options.enabled ?? true));
}
