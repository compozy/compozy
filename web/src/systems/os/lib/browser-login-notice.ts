import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/browser";

/** The daemon names this resource in each notice of a browser login import. */
export const BROWSER_LOGINS_RESOURCE = "browser_logins";

/** The text of that notice. Without it, the bell shows the text of the daemon. */
export function browserLoginNoticeText(
  { resource, action }: { resource?: string; action?: string },
  locale: Locale
) {
  if (resource !== BROWSER_LOGINS_RESOURCE) return undefined;
  const reason = m.browser_login_import_notice_facts({}, { locale });
  switch (action) {
    case "import":
      return { title: m.browser_login_import_notice_imported({}, { locale }), reason };
    case "source_change":
      return { title: m.browser_login_import_notice_source_change({}, { locale }), reason };
    default:
      return undefined;
  }
}
