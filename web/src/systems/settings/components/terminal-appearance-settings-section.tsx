import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { NativeSelect, NativeSelectOption, Switch } from "@compozy/ui";
import type { ComponentProps } from "react";

import { SettingRow } from "./setting-row";
import { SettingsGroup } from "./settings-group";
import { SettingsNumberInput } from "./settings-number-input";
import type { TerminalSettingsSectionProps } from "./terminal-settings-section-types";

const ratios = [0, 1, 3, 4.5, 7, 21];

type ContrastSelectProps = Pick<
  ComponentProps<typeof NativeSelect>,
  "id" | "aria-labelledby" | "aria-describedby" | "aria-invalid"
> & { ratio: number; onChange: (value: number) => void };

function ContrastSelect({ ratio, onChange, ...association }: ContrastSelectProps) {
  const locale = useLocale();
  const choices = ratios.includes(ratio) ? ratios : [...ratios, ratio].sort((a, b) => a - b);
  function label(value: number) {
    if (value === 0) return m.settings_forms_terminal_contrast_auto({}, { locale });
    if (value === 1) return m.settings_forms_terminal_contrast_off({}, { locale });
    return m.settings_forms_terminal_ratio({ value: value.toLocaleString(locale) }, { locale });
  }
  return (
    <NativeSelect
      {...association}
      onChange={event => onChange(Number(event.target.value))}
      size="sm"
      value={String(ratio)}
    >
      {choices.map(choice => (
        <NativeSelectOption key={choice} value={String(choice)}>
          {label(choice)}
        </NativeSelectOption>
      ))}
    </NativeSelect>
  );
}

export function TerminalAppearanceSettingsSection({
  draft,
  resetRevision,
  patch,
  validationErrors,
  onValidationError,
}: TerminalSettingsSectionProps) {
  const locale = useLocale();
  const appearance = draft.appearance;
  const error = validationErrors.appearance;
  if (!appearance) {
    return error ? (
      <p role="alert" className="text-destructive">
        {error}
      </p>
    ) : null;
  }
  const change = (values: Partial<typeof appearance>) =>
    patch("appearance", { ...appearance, ...values });
  const cursor = m.settings_forms_terminal_cursor({}, { locale });
  const blink = m.settings_forms_terminal_blink({}, { locale });
  const lines = m.settings_forms_terminal_scrollback_lines({}, { locale });
  return (
    <SettingsGroup title={m.settings_forms_terminal_appearance({}, { locale })}>
      <SettingRow
        label={cursor}
        control={
          <NativeSelect
            aria-label={cursor}
            onChange={event => change({ cursor_style: event.target.value })}
            size="sm"
            value={appearance.cursor_style}
          >
            <NativeSelectOption value="block">
              {m.settings_forms_terminal_block({}, { locale })}
            </NativeSelectOption>
            <NativeSelectOption value="bar">
              {m.settings_forms_terminal_bar({}, { locale })}
            </NativeSelectOption>
            <NativeSelectOption value="underline">
              {m.settings_forms_terminal_underline({}, { locale })}
            </NativeSelectOption>
          </NativeSelect>
        }
      />
      <SettingRow
        label={blink}
        control={
          <Switch
            aria-label={blink}
            checked={appearance.cursor_blink}
            onCheckedChange={value => change({ cursor_blink: value })}
          />
        }
      />
      <SettingRow
        label={m.settings_forms_terminal_contrast({}, { locale })}
        description={m.settings_forms_terminal_contrast_help({}, { locale })}
        control={
          <ContrastSelect
            ratio={appearance.minimum_contrast_ratio}
            onChange={value => change({ minimum_contrast_ratio: value })}
          />
        }
      />
      <SettingRow
        label={lines}
        description={m.settings_forms_terminal_scrollback_help({}, { locale })}
        error={error}
        control={
          <SettingsNumberInput
            aria-label={lines}
            className="w-28 text-right font-mono"
            resetRevision={resetRevision}
            min={1000}
            max={50000}
            value={appearance.scrollback_lines}
            onValidityChange={message =>
              onValidationError?.(
                "appearance",
                message ? m.settings_forms_terminal_scrollback_invalid({}, { locale }) : null
              )
            }
            onValueChange={value => change({ scrollback_lines: value })}
          />
        }
      />
    </SettingsGroup>
  );
}
