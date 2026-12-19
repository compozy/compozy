import type { OperationQuery, OperationRequestBody, OperationResponse } from "@/lib/api-contract";

export type VaultSecretsResponse = OperationResponse<"listVaultSecrets", 200>;
export type VaultSecret = VaultSecretsResponse["secrets"][number];
export type VaultSecretResponse = OperationResponse<"getVaultSecretMetadata", 200>;
export type VaultSecretDetail = VaultSecretResponse["secret"];
export type PutVaultSecretRequest = OperationRequestBody<"putVaultSecret">;
export type VaultListFilter = NonNullable<OperationQuery<"listVaultSecrets">>;

// Mirrors supportedNamespaces in internal/vault/types.go; update both together.
export const VAULT_NAMESPACES = [
  "automation",
  "browser",
  "extensions",
  "hooks",
  "mcp",
  "observability",
  "profiles",
  "providers",
  "sessions",
] as const;

export type VaultNamespace = (typeof VAULT_NAMESPACES)[number];
