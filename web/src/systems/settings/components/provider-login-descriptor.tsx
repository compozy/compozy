import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { Pill, type PillTone } from "@compozy/ui";

import type { SettingsProviderLoginDescriptor } from "../types";

interface ProviderLoginDescriptorViewProps {
  login: SettingsProviderLoginDescriptor | null;
  testId: string;
}

const PRESENCE_VIEW: Record<
  SettingsProviderLoginDescriptor["presence"],
  { label: string; tone: PillTone }
> = {
  present: {
    get label() {
      return m.settings_providers_available();
    },
    tone: "success",
  },
  missing: {
    get label() {
      return m.settings_providers_not_found();
    },
    tone: "warning",
  },
  unknown: {
    get label() {
      return m.settings_providers_not_checked();
    },
    tone: "neutral",
  },
};

const ACTION_LABEL: Record<
  NonNullable<SettingsProviderLoginDescriptor["recommended_action"]>,
  string
> = {
  get install_cli() {
    return m.settings_providers_install_the_provider_cli();
  },
  get login() {
    return m.settings_providers_sign_in_with_the_provider_cli();
  },
  get bind_secret() {
    return m.settings_providers_bind_the_required_credential();
  },
  get retry() {
    return m.settings_providers_retry_the_authentication_check();
  },
  get inspect() {
    return m.settings_providers_inspect_the_provider_status();
  },
  get no_retry() {
    return m.settings_providers_review_the_failure_before_retrying();
  },
};

/** Safe public projection of a write-only provider login command. */
export function ProviderLoginDescriptorView({ login, testId }: ProviderLoginDescriptorViewProps) {
  const locale = useLocale();

  if (!login?.configured) {
    return (
      <Pill data-testid={testId} size="xs" tone="neutral">
        {m.settings_providers_not_configured({}, { locale })}
      </Pill>
    );
  }

  const presence = PRESENCE_VIEW[login.presence];
  const executable =
    login.executable?.trim() || m.settings_providers_configured_cli({}, { locale });
  const action = login.recommended_action ? ACTION_LABEL[login.recommended_action] : null;

  return (
    <div className="flex min-w-0 flex-col gap-1.5" data-testid={testId}>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <code
          className="max-w-full truncate font-mono text-small-body text-fg"
          data-testid={`${testId}-executable`}
        >
          {executable}
        </code>
        <Pill size="xs" tone={presence.tone}>
          {presence.label}
        </Pill>
        {login.source === "auth_login_command" ? (
          <Pill mono size="xs" tone="neutral">
            {m.settings_providers_write_only_config({}, { locale })}
          </Pill>
        ) : null}
      </div>
      {action ? (
        <span className="text-form-hint text-muted-foreground" data-testid={`${testId}-action`}>
          {m.settings_providers_next({}, { locale })}
          {action}
        </span>
      ) : null}
    </div>
  );
}
