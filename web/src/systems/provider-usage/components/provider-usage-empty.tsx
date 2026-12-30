import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { CircleAlert, Gauge } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";

export type ProviderUsageEmptyReason = "off" | "no-providers" | "failed";

export interface ProviderUsageEmptyProps {
  reason: ProviderUsageEmptyReason;
  /** Why the read failed. */
  message?: string | null;
  onOpenSettings?: () => void;
  onRetry?: () => void;
}

/** Usage without a list: turned off, no provider, or a failed read. One way out of each. */
export function ProviderUsageEmpty({
  reason,
  message,
  onOpenSettings,
  onRetry,
}: ProviderUsageEmptyProps) {
  const locale = useLocale();
  const failed = reason === "failed";
  const act = failed ? onRetry : onOpenSettings;
  const title = {
    off: m.web_core_provider_usage_is_turned_off,
    "no-providers": m.web_core_no_providers_to_show,
    failed: m.web_core_couldnt_load_provider_usage,
  }[reason]({}, { locale });
  const description = {
    off: undefined,
    "no-providers": m.web_core_configure_a_provider_to_see_its_usage_here({}, { locale }),
    failed: message ?? undefined,
  }[reason];
  return (
    <div className="grid min-h-56 flex-1 place-items-center px-6 py-4">
      <Empty
        action={
          act ? (
            <Button onClick={act} size="sm" variant="outline">
              {failed
                ? m.web_core_try_again({}, { locale })
                : m.web_core_open_settings({}, { locale })}
            </Button>
          ) : undefined
        }
        description={description}
        icon={failed ? CircleAlert : Gauge}
        size="compact"
        title={title}
      />
    </div>
  );
}
