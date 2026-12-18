const VAULT_REF_PREFIX = "vault:";

/**
 * Mirrors `vault.NormalizeRef` (trim only) and adds the `vault:` prefix when
 * the user typed a bare name, so the submitted ref keeps its wire shape.
 */
export function normalizeVaultRef(ref: string): string {
  const trimmed = ref.trim();
  if (trimmed === "" || trimmed.startsWith(VAULT_REF_PREFIX)) return trimmed;
  return `${VAULT_REF_PREFIX}${trimmed}`;
}
