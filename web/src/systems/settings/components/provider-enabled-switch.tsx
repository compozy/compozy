import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { useId } from "react";

import { cn, HelpTip, Switch } from "@compozy/ui";

import { isProviderEnabled } from "@/systems/providers";

import { useSetProviderEnabled } from "../hooks/use-settings-mutations";
import type { SettingsProviderEntry } from "../types";

interface ProviderEnabledSwitchProps {
  provider: SettingsProviderEntry;
  /** Show the "Enabled" caption beside the switch; otherwise it is the accessible name only. */
  showLabel?: boolean;
  className?: string;
  "data-testid"?: string;
}

/**
 * The provider's on/off switch. It flips as soon as it is pressed, reverts when the save fails
 * (with the reason underneath), and stays inactive on the default provider, which the daemon
 * refuses to disable.
 */
export function ProviderEnabledSwitch({
  provider,
  showLabel = false,
  className,
  "data-testid": testId = `settings-providers-enabled-${provider.name}`,
}: ProviderEnabledSwitchProps) {
  const locale = useLocale();

  const mutation = useSetProviderEnabled();
  const errorId = useId();
  const lockId = useId();
  const saved = isProviderEnabled(provider.settings);
  const checked = mutation.isPending ? mutation.variables.enabled : saved;
  const locked = provider.default && saved;
  const toggle = (enabled: boolean) => mutation.mutate({ name: provider.name, enabled });
  const displayName = provider.settings.display_name?.trim() || provider.name;

  const control = (
    <label className="flex items-center gap-2 text-meta text-muted-foreground">
      <span className={showLabel ? undefined : "sr-only"}>
        {m.settings_providers_enabled({}, { locale })}
      </span>
      <Switch
        aria-busy={mutation.isPending || undefined}
        aria-label={m.settings_providers_display_name_enabled(
          { display_name: displayName },
          { locale }
        )}
        aria-describedby={
          [mutation.isError && errorId, locked && lockId].filter(Boolean).join(" ") || undefined
        }
        checked={checked}
        data-testid={testId}
        disabled={locked || mutation.isPending}
        onCheckedChange={toggle}
        size="sm"
      />
    </label>
  );

  return (
    <>
      <span className={cn("flex items-center gap-3", className)}>
        {locked ? (
          <>
            <HelpTip
              data-testid={`${testId}-locked`}
              label={m.settings_providers_why_display_name_stays_enabled(
                { display_name: displayName },
                { locale }
              )}
            >
              {m.settings_providers_choose_another_default_provider_before_disabling_this_one(
                {},
                { locale }
              )}
            </HelpTip>
            <span className="sr-only" id={lockId}>
              {m.settings_providers_choose_another_default_provider_before_disabling_this_one(
                {},
                { locale }
              )}
            </span>
          </>
        ) : null}
        {control}
      </span>
      {mutation.isError ? (
        <span
          className={cn(
            "text-form-hint wrap-anywhere text-destructive",
            showLabel ? "basis-full" : "px-4 pb-3"
          )}
          data-testid={`${testId}-error`}
          id={errorId}
          role="alert"
        >
          {mutation.error.message}
        </span>
      ) : null}
    </>
  );
}
