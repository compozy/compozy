import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Input, Switch } from "@compozy/ui";

import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";
import { SettingsNumberInput } from "./settings-number-input";
import type { TerminalSettingsSectionProps } from "./terminal-settings-section-types";

export function TerminalRecordingSettingsSection({
  draft,
  resetRevision,
  patch,
  validationErrors,
  onValidationError,
}: TerminalSettingsSectionProps) {
  const locale = useLocale();

  return (
    <SettingsGroup title={m.settings_forms_recording({}, { locale })}>
      <SettingRow
        control={
          <Switch
            aria-invalid={validationErrors.recording ? true : undefined}
            aria-label={m.settings_forms_record_every_terminal({}, { locale })}
            checked={draft.recording === true}
            data-testid="settings-terminal-recording"
            onCheckedChange={checked => {
              onValidationError?.("recording", null);
              patch("recording", checked);
            }}
          />
        }
        data-testid="settings-terminal-recording-row"
        error={validationErrors.recording}
        label={m.settings_forms_record_every_terminal({}, { locale })}
      />
      <SettingRow
        control={
          <span className="flex items-center gap-2">
            {draft.recording_retention_days === undefined ? (
              <Input
                aria-invalid
                aria-label={m.settings_forms_keep_recordings_for_in_days({}, { locale })}
                className="w-28 text-right font-mono"
                data-testid="settings-terminal-recording-retention"
                inputMode="numeric"
                onChange={event => {
                  const parsed = Number.parseInt(event.target.value, 10);
                  if (Number.isSafeInteger(parsed) && parsed >= 1) {
                    onValidationError?.("recording_retention_days", null);
                    patch("recording_retention_days", parsed);
                  }
                }}
                value=""
              />
            ) : (
              <SettingsNumberInput
                resetRevision={resetRevision}
                aria-label={m.settings_forms_keep_recordings_for_in_days({}, { locale })}
                className="w-28 text-right font-mono"
                data-testid="settings-terminal-recording-retention"
                min={1}
                onValidityChange={message =>
                  onValidationError?.("recording_retention_days", message)
                }
                onValueChange={value => patch("recording_retention_days", value)}
                value={draft.recording_retention_days}
              />
            )}
            <span className="text-form-label text-subtle">
              {m.settings_forms_days({}, { locale })}
            </span>
          </span>
        }
        data-testid="settings-terminal-recording-retention-row"
        error={validationErrors.recording_retention_days}
        label={m.settings_forms_keep_recordings_for({}, { locale })}
      />
    </SettingsGroup>
  );
}
