import type { Locale } from "@compozy/i18n";

// Only an omitted prop selects the default. Callers can hide optional content with null.
export function localizedLabel<T>(
  override: T | undefined,
  message: (inputs: Record<string, never>, options: { locale: Locale }) => string,
  locale: Locale
): T | string {
  return override === undefined ? message({}, { locale }) : override;
}
