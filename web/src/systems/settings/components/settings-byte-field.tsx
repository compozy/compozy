import * as m from "@compozy/i18n/messages/settings_forms";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import { Input, NativeSelect, NativeSelectOption } from "@compozy/ui";

export type SettingsByteUnit = "GB" | "MB" | "KB";

const UNIT_FACTOR: Record<SettingsByteUnit, number> = {
  GB: 1024 ** 3,
  MB: 1024 ** 2,
  KB: 1024,
};

const UNITS: readonly SettingsByteUnit[] = ["GB", "MB", "KB"];

function preferredUnit(bytes: number): SettingsByteUnit {
  for (const unit of UNITS) {
    if (bytes > 0 && bytes % UNIT_FACTOR[unit] === 0) return unit;
  }
  return "MB";
}

function displayValue(bytes: number, unit: SettingsByteUnit, locale: string): string {
  if (bytes <= 0) return "";
  const scaled = bytes / UNIT_FACTOR[unit];
  return scaled.toLocaleString(locale, { useGrouping: false, maximumFractionDigits: 12 });
}

export interface SettingsByteFieldProps {
  /** Canonical value in bytes (what the config stores). */
  value: number;
  onChange: (bytes: number) => void;
  /** Accessible label, e.g. "Global storage cap". */
  label: string;
  disabled?: boolean;
  minBytes?: number;
  onValidityChange?: (message: string | null) => void;
  "data-testid"?: string;
}

/**
 * Byte-size input (prototype `.bytefield`): number + unit select with a live
 * byte equivalence so nobody types 1073741824 by hand.
 */
export function SettingsByteField({
  value,
  onChange,
  label,
  disabled = false,
  minBytes = 0,
  onValidityChange,
  "data-testid": testId,
}: SettingsByteFieldProps) {
  const locale = useLocale();

  const [unit, setUnit] = useState<SettingsByteUnit>(() => preferredUnit(value));
  const [input, setInput] = useState<string | null>(null);
  const draft = input ?? displayValue(value, unit, locale);
  const [invalid, setInvalid] = useState(false);

  const commit = (nextDraft: string, nextUnit: SettingsByteUnit) => {
    const normalized = locale === "pt-BR" ? nextDraft.trim().replace(",", ".") : nextDraft.trim();
    const scaled = /^(?:\d+|\d*\.\d+)$/u.test(normalized) ? Number(normalized) : Number.NaN;
    const bytes = Math.round(scaled * UNIT_FACTOR[nextUnit]);
    const message = !Number.isSafeInteger(bytes)
      ? m.settings_forms_enter_a_byte_size({}, { locale })
      : bytes < minBytes
        ? (minBytes === 1 ? m.settings_forms_min_byte_one : m.settings_forms_min_byte_many)(
            { count: minBytes.toLocaleString(locale) },
            { locale }
          )
        : null;
    setInvalid(message !== null);
    onValidityChange?.(message);
    if (message) return;
    onChange(bytes);
  };

  return (
    <div className="flex flex-col items-end gap-1" data-testid={testId ?? "settings-byte-field"}>
      <div className="flex items-center gap-1.5">
        <Input
          aria-label={label}
          aria-invalid={invalid || undefined}
          className="h-control-compact w-24 text-right font-mono text-form-input tabular-nums"
          disabled={disabled}
          inputMode="decimal"
          onChange={event => {
            setInput(event.target.value);
            commit(event.target.value, unit);
          }}
          value={draft}
        />
        <NativeSelect
          aria-label={m.settings_forms_label_unit({ label }, { locale })}
          className="w-20"
          disabled={disabled}
          onChange={event => {
            const nextUnit = event.target.value as SettingsByteUnit;
            setUnit(nextUnit);
            commit(draft, nextUnit);
          }}
          size="sm"
          value={unit}
        >
          {UNITS.map(option => (
            <NativeSelectOption key={option} value={option}>
              {option}
            </NativeSelectOption>
          ))}
        </NativeSelect>
      </div>
      <span
        className="font-mono text-mono-id tabular-nums text-faint"
        data-slot="settings-byte-equivalence"
      >
        = {value.toLocaleString(locale)}
        {m.settings_forms_bytes({}, { locale })}
      </span>
    </div>
  );
}
