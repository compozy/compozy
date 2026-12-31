import { LocaleProvider } from "@compozy/i18n/react";

import { ProviderUsageEmpty } from "@/systems/provider-usage/components/provider-usage-empty";

import type { EmptyReason } from "./hooks/use-usage-accounts";

/** The prototype opens nothing and reads nothing, but the view shows a button only with an action. */
const stay = () => undefined;

/** The production view of Usage without a list, in the one language of this prototype. */
export function UsageEmpty({ reason }: { reason: EmptyReason }) {
  return (
    <LocaleProvider locale="en">
      <ProviderUsageEmpty onOpenSettings={stay} onRetry={stay} reason={reason} />
    </LocaleProvider>
  );
}
