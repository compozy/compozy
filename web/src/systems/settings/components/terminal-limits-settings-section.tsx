import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";
import { OptionalLimitInput } from "./terminal-settings-field-helpers";
import type { TerminalSettingsSectionProps } from "./terminal-settings-section-types";

export function TerminalLimitsSettingsSection({
  draft,
  resetRevision,
  patch,
  validationErrors,
  onValidationError,
}: TerminalSettingsSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.settings_forms_limits({}, { locale })}>
      <SettingRow
        control={
          <OptionalLimitInput
            key={resetRevision}
            ariaLabel={m.settings_forms_terminals_per_project({}, { locale })}
            testId="settings-terminal-max-per-workspace"
            value={draft.max_per_workspace}
            onValueChange={value => {
              onValidationError?.("max_per_workspace", null);
              patch("max_per_workspace", value);
            }}
            onValidityChange={message => onValidationError?.("max_per_workspace", message)}
          />
        }
        data-testid="settings-terminal-max-per-workspace-row"
        error={validationErrors.max_per_workspace}
        label={m.settings_forms_terminals_per_project({}, { locale })}
      />
      <SettingRow
        control={
          <OptionalLimitInput
            key={resetRevision}
            ariaLabel={m.settings_forms_terminals_per_installation({}, { locale })}
            testId="settings-terminal-max-per-daemon"
            value={draft.max_per_daemon}
            onValueChange={value => {
              onValidationError?.("max_per_daemon", null);
              patch("max_per_daemon", value);
            }}
            onValidityChange={message => onValidationError?.("max_per_daemon", message)}
          />
        }
        data-testid="settings-terminal-max-per-daemon-row"
        error={validationErrors.max_per_daemon}
        label={m.settings_forms_terminals_per_installation({}, { locale })}
      />
      <SettingRow
        control={
          <OptionalLimitInput
            key={resetRevision}
            ariaLabel={m.settings_forms_viewers_per_terminal({}, { locale })}
            testId="settings-terminal-max-subscribers"
            value={draft.max_subscribers}
            onValueChange={value => {
              onValidationError?.("max_subscribers", null);
              patch("max_subscribers", value);
            }}
            onValidityChange={message => onValidationError?.("max_subscribers", message)}
          />
        }
        data-testid="settings-terminal-max-subscribers-row"
        error={validationErrors.max_subscribers}
        label={m.settings_forms_viewers_per_terminal({}, { locale })}
      />
    </SettingsGroup>
  );
}
