import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { Input, Switch } from "@compozy/ui";

import { SettingRow } from "./setting-row";
import { SettingsByteField } from "./settings-byte-field";
import { SettingsGroup } from "./settings-group";
import type { TerminalSettingsSectionProps } from "./terminal-settings-section-types";
import {
  validateDurationOrZero,
  validatePositiveDuration,
} from "../lib/terminal-settings-duration";

export function TerminalRetentionSettingsSection({
  draft,
  resetRevision,
  patch,
  validationErrors,
  onValidationError,
}: TerminalSettingsSectionProps) {
  const locale = useLocale();
  // An older daemon omits the key, so there is nothing to set. A cleared field is not absent.
  const showAgentIdle =
    draft.agent_idle_ttl !== undefined || Boolean(validationErrors.agent_idle_ttl);
  const showSaveOutput = draft.save_output !== undefined || Boolean(validationErrors.save_output);
  const showRelaunch = draft.relaunch !== undefined || Boolean(validationErrors.relaunch);

  return (
    <SettingsGroup title={m.settings_forms_retention({}, { locale })}>
      <SettingRow
        control={
          <SettingsByteField
            key={resetRevision}
            data-testid="settings-terminal-scrollback"
            label={m.settings_forms_scrollback_kept_per_terminal({}, { locale })}
            minBytes={1}
            onChange={value => {
              onValidationError?.("scrollback_bytes", null);
              patch("scrollback_bytes", value);
            }}
            onValidityChange={message => onValidationError?.("scrollback_bytes", message)}
            value={draft.scrollback_bytes ?? 0}
          />
        }
        data-testid="settings-terminal-scrollback-row"
        error={validationErrors.scrollback_bytes}
        label={m.settings_forms_scrollback_kept_per_terminal({}, { locale })}
      />
      <SettingRow
        control={
          <Input
            aria-label={m.settings_forms_reclaim_idle_terminals_after({}, { locale })}
            data-testid="settings-terminal-detached-ttl"
            onChange={event => {
              const value = event.target.value;
              onValidationError?.("detached_ttl", validatePositiveDuration(value, locale));
              patch("detached_ttl", value);
            }}
            placeholder={m.settings_forms_e_g_24h({}, { locale })}
            value={draft.detached_ttl ?? ""}
          />
        }
        data-testid="settings-terminal-detached-ttl-row"
        error={validationErrors.detached_ttl}
        label={m.settings_forms_reclaim_idle_terminals_after({}, { locale })}
      />
      {showAgentIdle ? (
        <SettingRow
          control={
            <Input
              aria-label={m.settings_forms_close_idle_agent_terminals_after({}, { locale })}
              data-testid="settings-terminal-agent-idle-ttl"
              onChange={event => {
                const value = event.target.value;
                onValidationError?.("agent_idle_ttl", validateDurationOrZero(value, locale));
                patch("agent_idle_ttl", value);
              }}
              placeholder={m.settings_forms_e_g_10m({}, { locale })}
              value={draft.agent_idle_ttl ?? ""}
            />
          }
          data-testid="settings-terminal-agent-idle-ttl-row"
          description={m.settings_forms_close_idle_agent_terminals_never({}, { locale })}
          error={validationErrors.agent_idle_ttl}
          label={m.settings_forms_close_idle_agent_terminals_after({}, { locale })}
        />
      ) : null}
      <SettingRow
        control={
          <Input
            aria-label={m.settings_forms_keep_exited_terminals_readable_for({}, { locale })}
            data-testid="settings-terminal-exit-retention"
            onChange={event => {
              const value = event.target.value;
              onValidationError?.("exit_retention", validatePositiveDuration(value, locale));
              patch("exit_retention", value);
            }}
            placeholder={m.settings_forms_e_g_15m({}, { locale })}
            value={draft.exit_retention ?? ""}
          />
        }
        data-testid="settings-terminal-exit-retention-row"
        error={validationErrors.exit_retention}
        label={m.settings_forms_keep_exited_terminals_readable_for({}, { locale })}
      />
      {showSaveOutput ? (
        <SettingRow
          control={
            <Switch
              aria-invalid={validationErrors.save_output ? true : undefined}
              aria-label={m.settings_forms_save_output_when_a_restart_ends_a_terminal(
                {},
                { locale }
              )}
              checked={draft.save_output === true}
              data-testid="settings-terminal-save-output"
              onCheckedChange={checked => {
                onValidationError?.("save_output", null);
                patch("save_output", checked);
              }}
            />
          }
          data-testid="settings-terminal-save-output-row"
          description={m.settings_forms_keeps_the_last_64_kib_for_7_days({}, { locale })}
          error={validationErrors.save_output}
          label={m.settings_forms_save_output_when_a_restart_ends_a_terminal({}, { locale })}
        />
      ) : null}
      {showRelaunch ? (
        <SettingRow
          control={
            <Switch
              aria-invalid={validationErrors.relaunch ? true : undefined}
              aria-label={m.settings_forms_start_marked_commands_again({}, { locale })}
              checked={draft.relaunch === true}
              data-testid="settings-terminal-relaunch"
              onCheckedChange={checked => {
                onValidationError?.("relaunch", null);
                patch("relaunch", checked);
              }}
            />
          }
          data-testid="settings-terminal-relaunch-row"
          description={m.settings_forms_only_commands_an_agent_marked({}, { locale })}
          error={validationErrors.relaunch}
          label={m.settings_forms_start_marked_commands_again({}, { locale })}
        />
      ) : null}
    </SettingsGroup>
  );
}
