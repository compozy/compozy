import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Input, Switch } from "@compozy/ui";

import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";
import { INVALID_TERMINAL_SHELL, validateTerminalShell } from "./terminal-shell-validation";
import type { TerminalSettingsSectionProps } from "./terminal-settings-section-types";

export function TerminalShellSettingsSection({
  draft,
  patch,
  validationErrors,
  onValidationError,
}: TerminalSettingsSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.settings_forms_shell({}, { locale })}>
      <SettingRow
        control={
          <Input
            aria-label={m.settings_forms_default_shell({}, { locale })}
            data-testid="settings-terminal-default-shell"
            onChange={event => {
              const value = event.target.value;
              onValidationError?.("default_shell", validateTerminalShell(value));
              patch("default_shell", value);
            }}
            placeholder={m.settings_forms_your_login_shell({}, { locale })}
            value={draft.default_shell ?? ""}
          />
        }
        data-testid="settings-terminal-default-shell-row"
        error={
          validationErrors.default_shell === INVALID_TERMINAL_SHELL
            ? m.settings_forms_invalid_terminal_shell({}, { locale })
            : validationErrors.default_shell
        }
        label={m.settings_forms_default_shell({}, { locale })}
      />
      <SettingRow
        control={
          <Switch
            aria-invalid={validationErrors.shell_integration ? true : undefined}
            aria-label={m.settings_forms_mark_command_boundaries({}, { locale })}
            checked={draft.shell_integration === true}
            data-testid="settings-terminal-shell-integration"
            onCheckedChange={checked => {
              onValidationError?.("shell_integration", null);
              patch("shell_integration", checked);
            }}
          />
        }
        data-testid="settings-terminal-shell-integration-row"
        description={m.settings_forms_agents_can_tell_commands_apart_in_terminal_history(
          {},
          { locale }
        )}
        help={m.settings_forms_shell_markers_identify_where_each_command_starts_and({}, { locale })}
        helpLabel={m.settings_forms_about_command_boundaries({}, { locale })}
        error={validationErrors.shell_integration}
        label={m.settings_forms_mark_command_boundaries({}, { locale })}
      />
    </SettingsGroup>
  );
}
