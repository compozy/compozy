import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";

import { isSingular } from "@/lib/plural";

/** `1 needs you`, `2 need you`. */
export function needsYouCountLabel(count: number, locale: Locale): string {
  return isSingular(count, locale)
    ? m.session_status_count_needs_you_one({ count }, { locale })
    : m.session_status_count_needs_you_other({ count }, { locale });
}
