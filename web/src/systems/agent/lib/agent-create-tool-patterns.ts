import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent";
export function validateToolPatternList(
  values: readonly string[],
  label: string,
  locale: Locale = getLocale()
): string | null {
  for (const value of values) {
    const trimmed = value.trim();
    if (trimmed.length === 0) return label + m.agent_entries_cannot_be_blank({}, { locale });
    if (!isValidToolPattern(trimmed)) {
      return label + m.agent_entries_must_use_canonical_ids_such_as_compozy({}, { locale });
    }
  }
  return null;
}

export function validateToolsetList(
  values: readonly string[],
  locale: Locale = getLocale()
): string | null {
  for (const value of values) {
    const trimmed = value.trim();
    if (trimmed.length === 0) return m.agent_toolset_entries_cannot_be_blank({}, { locale });
    if (!isValidCanonicalRef(trimmed) || trimmed.includes("*")) {
      return m.agent_toolset_entries_must_use_canonical_ids_such_as({}, { locale });
    }
  }
  return null;
}

function isValidToolPattern(value: string): boolean {
  if (value.includes("*")) {
    if (value.split("*").length !== 2 || !value.endsWith("*")) return false;
    const prefix = value.slice(0, -1);
    if (prefix.length === 0 || (!prefix.endsWith("_") && !prefix.endsWith("__"))) {
      return false;
    }
    return isValidCanonicalRef(prefix + "x");
  }
  return isValidCanonicalRef(value);
}

function isValidCanonicalRef(value: string): boolean {
  if (!value.includes("__")) return false;
  if (/\s/.test(value)) return false;
  if (value.includes("/") || value.includes("\\")) return false;
  return /^[A-Za-z0-9][A-Za-z0-9_.-]*__[A-Za-z0-9][A-Za-z0-9_.-]*$/.test(value);
}
