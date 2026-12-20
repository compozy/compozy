import type { Locale } from "@compozy/i18n";
import { docsSource, portugueseSource } from "./source";

// Both trees keep the same logical URLs. Apply the locale only at the public URL boundary.
export function docsFor(locale: Locale) {
  return locale === "pt-BR" ? portugueseSource : docsSource;
}
