import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_account";

import type { StoreSource } from "@/data/account";
import { STORE_NAME } from "@/features/billing/subscription-model";

/** What the sign-in screen says after a deletion (US-006.AC-2). */
export function deletionNotice(storeSubscription: StoreSource | null, locale: Locale): string {
  if (!storeSubscription) return m.mobile_account_deleted({}, { locale });
  return m.mobile_account_deleted_store_continues(
    { store: STORE_NAME[storeSubscription] },
    { locale }
  );
}
