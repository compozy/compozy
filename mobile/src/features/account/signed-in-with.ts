import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_account";

import type { AuthProvider } from "@/data/types";
import { PROVIDER_LABEL } from "@/features/auth/sign-in-state";

/** How the account signs in. The provider is null until the first cloud read. */
export function signedInWith(provider: AuthProvider | null, locale: Locale): string {
  return provider
    ? m.mobile_account_signed_in_with({ provider: PROVIDER_LABEL[provider] }, { locale })
    : m.mobile_account_signed_in({}, { locale });
}
