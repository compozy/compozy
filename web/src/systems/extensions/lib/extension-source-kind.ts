import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/extensions";
/** Distribution source kinds the daemon records in provenance (`installed_from`). */
const sourceKindLabelForLocale = (locale = getLocale()): Record<string, string> => ({
  git_url: m.extensions_git_url({}, { locale }),
  github: m.extensions_github_release({}, { locale }),
  local_path: m.extensions_local_path({}, { locale }),
  marketplace_registry: m.extensions_curated_catalog({}, { locale }),
});

export function extensionSourceKindLabel(
  installedFrom: string | null | undefined,
  locale = getLocale()
): string {
  const kind = installedFrom?.trim() ?? "";
  if (kind === "") return "—";
  return sourceKindLabelForLocale(locale)[kind.toLowerCase()] ?? kind;
}
