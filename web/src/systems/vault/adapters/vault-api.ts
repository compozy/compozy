import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/vault";
import {
  apiClient,
  apiRequestFailed,
  defaultApiErrorMessage,
  requireResponseData,
} from "@/lib/api-client";

import type { PutVaultSecretRequest, VaultListFilter, VaultSecret } from "../types";

export class VaultApiError extends Error {
  constructor(
    message: string,
    public readonly status: number
  ) {
    super(message);
    this.name = "VaultApiError";
  }
}

function normalizeOptionalText(value?: string | null): string | undefined {
  if (typeof value !== "string") {
    return undefined;
  }

  const trimmed = value.trim();
  return trimmed === "" ? undefined : trimmed;
}

function normalizeListFilter(filter: VaultListFilter = {}) {
  const normalized: VaultListFilter = {};
  const namespace = normalizeOptionalText(filter.namespace);
  if (namespace) {
    normalized.namespace = namespace;
  }
  const prefix = normalizeOptionalText(filter.prefix);
  if (prefix) {
    normalized.prefix = prefix;
  }
  return normalized;
}

export async function listVaultSecrets(
  filter: VaultListFilter = {},
  signal?: AbortSignal
): Promise<VaultSecret[]> {
  const { data, error, response } = await apiClient.GET("/api/vault/secrets", {
    params: { query: normalizeListFilter(filter) },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new VaultApiError(
      defaultApiErrorMessage(
        m.vault_failed_to_list_vault_secrets({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.vault_failed_to_list_vault_secrets({}, { locale: getLocale() })
  ).secrets;
}

export async function getVaultSecret(ref: string, signal?: AbortSignal): Promise<VaultSecret> {
  const { data, error, response } = await apiClient.GET("/api/vault/secrets/metadata", {
    params: { query: { ref } },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new VaultApiError(
        m.vault_vault_secret_not_found_ref({ ref }, { locale: getLocale() }),
        404
      );
    }

    throw new VaultApiError(
      defaultApiErrorMessage(
        m.vault_failed_to_load_vault_secret_ref({ ref }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.vault_failed_to_load_vault_secret_ref({ ref }, { locale: getLocale() })
  ).secret;
}

export async function putVaultSecret(
  body: PutVaultSecretRequest,
  signal?: AbortSignal
): Promise<VaultSecret> {
  const { data, error, response } = await apiClient.PUT("/api/vault/secrets", {
    body,
    signal,
  });

  if (apiRequestFailed(response, error)) {
    throw new VaultApiError(
      defaultApiErrorMessage(
        m.vault_failed_to_store_vault_secret({}, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }

  return requireResponseData(
    data,
    response,
    m.vault_failed_to_store_vault_secret({}, { locale: getLocale() })
  ).secret;
}

export async function deleteVaultSecret(ref: string, signal?: AbortSignal): Promise<void> {
  const { error, response } = await apiClient.DELETE("/api/vault/secrets", {
    params: { query: { ref } },
    signal,
  });

  if (apiRequestFailed(response, error)) {
    if (response.status === 404) {
      throw new VaultApiError(
        m.vault_vault_secret_not_found_ref({ ref }, { locale: getLocale() }),
        404
      );
    }

    throw new VaultApiError(
      defaultApiErrorMessage(
        m.vault_failed_to_delete_vault_secret_ref({ ref }, { locale: getLocale() }),
        response,
        error
      ),
      response.status
    );
  }
}
