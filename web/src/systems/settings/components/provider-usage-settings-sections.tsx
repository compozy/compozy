import { AlertCircle } from "@compozy/ui/icons";

import { Button, Empty, NativeSelect, NativeSelectOption, Switch } from "@compozy/ui";

import {
  PROVIDER_USAGE_INTERVAL_OPTIONS,
  PROVIDER_USAGE_KEYCHAIN_PROVIDERS,
  providerUsageIntervalValue,
  providerUsageKeychainAccess,
  providerUsageProviderEnabled,
  withProviderUsageKeychainAccess,
  withProviderUsageProviderEnabled,
  type ProviderUsageSettingsConfig,
} from "../lib/provider-usage-settings";
import type { ProviderUsageSettingsProvider } from "../hooks/use-settings-provider-usage-page";
import { ProviderLogo } from "./provider-logo";
import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";

interface DraftProps {
  draft: ProviderUsageSettingsConfig;
  onChange: (next: ProviderUsageSettingsConfig) => void;
  disabled?: boolean;
}

function intervalOptions(current: string) {
  const known = PROVIDER_USAGE_INTERVAL_OPTIONS.some(option => option.value === current);
  return known
    ? PROVIDER_USAGE_INTERVAL_OPTIONS
    : [...PROVIDER_USAGE_INTERVAL_OPTIONS, { value: current, label: current }];
}

/** Master switch and background cadence. */
export function ProviderUsageCollectionSection({ draft, onChange, disabled }: DraftProps) {
  const interval = providerUsageIntervalValue(draft.refresh_interval);
  return (
    <SettingsGroup title="Collection">
      <SettingRow
        data-testid="settings-provider-usage-enabled-row"
        label="Show provider usage"
        description="Off hides the topbar meter and stops contacting providers for usage."
        control={
          <Switch
            aria-label="Show provider usage"
            checked={draft.enabled}
            data-testid="settings-provider-usage-enabled"
            disabled={disabled}
            onCheckedChange={enabled => onChange({ ...draft, enabled })}
          />
        }
      />
      {draft.enabled ? (
        <SettingRow
          data-testid="settings-provider-usage-interval-row"
          label="Refresh in the background"
          description="Opening the usage popover also checks for stale data."
          help="Select Refresh in the popover to request an update now."
          helpLabel="About background refresh"
          control={
            <NativeSelect
              aria-label="Refresh in the background"
              data-testid="settings-provider-usage-interval"
              disabled={disabled}
              onChange={event => onChange({ ...draft, refresh_interval: event.target.value })}
              size="sm"
              value={interval}
            >
              {intervalOptions(interval).map(option => (
                <NativeSelectOption key={option.value} value={option.value}>
                  {option.label}
                </NativeSelectOption>
              ))}
            </NativeSelect>
          }
        />
      ) : null}
    </SettingsGroup>
  );
}

/**
 * One switch per configured provider that has a usage collector. Stays
 * editable while collection is off so providers can be chosen before it starts.
 * A failed provider list is reported here, so the rest of the page stays usable.
 */
export function ProviderUsageProvidersSection({
  draft,
  onChange,
  disabled,
  providers,
  error,
  onRetry,
}: DraftProps & {
  providers: readonly ProviderUsageSettingsProvider[];
  error?: Error | null;
  onRetry?: () => void;
}) {
  if (providers.length === 0 && !error) return null;
  return (
    <SettingsGroup title="Providers" data-testid="settings-provider-usage-providers">
      {error ? (
        <Empty
          action={
            onRetry ? (
              <Button onClick={onRetry} size="sm" type="button" variant="secondary">
                Try again
              </Button>
            ) : undefined
          }
          cause={error.message}
          data-testid="settings-provider-usage-providers-error"
          description="Check that CompozyOS is running, then try again."
          framed
          icon={AlertCircle}
          title="Couldn't load providers"
          titleAs="h3"
        />
      ) : null}
      {providers.map(provider => (
        <SettingRow
          key={provider.id}
          data-testid={`settings-provider-usage-provider-${provider.id}-row`}
          label={
            <span className="flex items-center gap-2">
              <ProviderLogo aria-hidden="true" provider={provider.logo} />
              {provider.name}
            </span>
          }
          control={
            provider.disabled ? (
              // The stored opt-in stays as it is; it applies again once the provider is back on.
              <span
                className="text-small-body text-muted-foreground"
                data-testid={`settings-provider-usage-provider-${provider.id}-disabled`}
              >
                Provider disabled
              </span>
            ) : (
              <Switch
                aria-label={`Collect ${provider.name} usage`}
                checked={providerUsageProviderEnabled(draft, provider.id)}
                data-testid={`settings-provider-usage-provider-${provider.id}`}
                disabled={disabled}
                onCheckedChange={enabled =>
                  onChange(withProviderUsageProviderEnabled(draft, provider.id, enabled))
                }
              />
            )
          }
        />
      ))}
    </SettingsGroup>
  );
}

const KEYCHAIN_PROVIDER_COPY: Record<string, { label: string; description: string }> = {
  claude: {
    label: "Claude Keychain access",
    description:
      "Reads Claude Code's login from your Keychain only when you refresh; macOS asks first.",
  },
  agy: {
    label: "Antigravity credential access",
    description: "Reads the Antigravity CLI login from the system credential store to show quota.",
  },
};

/**
 * Consent to read a stored CLI login. Claude uses the macOS Keychain.
 * Show saved consent on any host so the operator can withdraw it.
 */
export function ProviderUsageKeychainSection({
  draft,
  onChange,
  disabled,
  keychainSupported,
}: DraftProps & { keychainSupported: boolean }) {
  if (!draft.enabled) return null;
  const rows = PROVIDER_USAGE_KEYCHAIN_PROVIDERS.filter(
    id => id === "agy" || keychainSupported || providerUsageKeychainAccess(draft, id)
  );
  if (rows.length === 0) return null;
  return (
    <SettingsGroup title="Privacy" data-testid="settings-provider-usage-privacy">
      {rows.map(id => {
        const copy = KEYCHAIN_PROVIDER_COPY[id] ?? {
          label: `${id} Keychain access`,
          description: "",
        };
        return (
          <SettingRow
            data-testid={`settings-provider-usage-keychain-${id}-row`}
            description={copy.description}
            key={id}
            label={copy.label}
            control={
              <Switch
                aria-label={copy.label}
                checked={providerUsageKeychainAccess(draft, id)}
                data-testid={`settings-provider-usage-keychain-${id}`}
                disabled={disabled}
                onCheckedChange={checked =>
                  onChange(withProviderUsageKeychainAccess(draft, id, checked))
                }
              />
            }
          />
        );
      })}
    </SettingsGroup>
  );
}
