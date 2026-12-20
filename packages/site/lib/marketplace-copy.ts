import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/site_meta";

export function marketplaceDescription(locale: Locale) {
  return m.site_meta_marketplace({}, { locale });
}

export function bundledExtensionDescription(description: string, locale: Locale = "en"): string {
  return m.site_meta_bundled({ description }, { locale });
}
