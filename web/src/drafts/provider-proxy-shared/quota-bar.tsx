import { LocaleProvider } from "@compozy/i18n/react";

import {
  ProviderUsageQuotaBar,
  type ProviderUsageQuotaBarProps,
} from "@/systems/provider-usage/components/provider-usage-quota-bar";

/** The production bar, in the one language of this prototype. */
export function QuotaBar(props: ProviderUsageQuotaBarProps) {
  return (
    <LocaleProvider locale="en">
      <ProviderUsageQuotaBar {...props} />
    </LocaleProvider>
  );
}
