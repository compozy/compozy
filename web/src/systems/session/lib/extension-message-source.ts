import { extensionMessageHost } from "@compozy/client-core/transcript";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";

/** The name of the extension that sent a message; `null` when no extension sent it. */
export function extensionMessageSource(
  metadata: unknown,
  locale: Locale = getLocale()
): string | null {
  return extensionSourceLabel(extensionMessageHost(metadata), locale);
}

export function extensionSourceLabel(host: string | null, locale: Locale): string | null {
  if (host === null) return null;
  if (host === "") return m.transcript_status_extension({}, { locale });
  return host === "swarm" ? m.transcript_status_swarm({}, { locale }) : host;
}
