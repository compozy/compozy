import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/vault";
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

/** Browser origin policies accept exactly one name after the namespace. */
export function browserSecretNameError(
  ref: string,
  locale: Locale = getLocale()
): string | undefined {
  if (!ref.startsWith("vault:browser/") || ref === "vault:browser/") return undefined;
  return /^vault:browser\/[a-z0-9][a-z0-9_.-]*$/.test(ref)
    ? undefined
    : m.vault_use_one_lowercase_name_after_browser_for_example({}, { locale });
}
