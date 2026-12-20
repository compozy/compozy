import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useState, type ComponentProps } from "react";

import { Input } from "@compozy/ui";

interface SettingsDecimalInputProps extends Omit<
  ComponentProps<typeof Input>,
  "onChange" | "type" | "value"
> {
  value: number;
  min?: number;
  max?: number;
  precision?: number;
  onValueChange: (value: number) => void;
  onValidityChange?: (message: string | null) => void;
}

function formatNumber(value: number, precision?: number): string {
  if (!Number.isFinite(value)) {
    return "0";
  }
  if (precision === undefined) {
    return String(value);
  }
  return value.toFixed(precision);
}

function validateDecimalInput(
  rawValue: string,
  min: number | undefined,
  max: number | undefined,
  locale: Locale = getLocale()
): string | null {
  const trimmed = rawValue.trim();
  if (trimmed === "") {
    return m.settings_forms_enter_a_value({}, { locale });
  }

  if (!/^-?\d+(\.\d+)?$/.test(trimmed)) {
    return m.settings_forms_enter_a_number({}, { locale });
  }

  const parsed = Number.parseFloat(trimmed);
  if (!Number.isFinite(parsed)) {
    return m.settings_forms_enter_a_number({}, { locale });
  }

  if (typeof min === "number" && parsed < min) {
    return m.settings_forms_value_must_be_min_or_greater({ min }, { locale });
  }
  if (typeof max === "number" && parsed > max) {
    return m.settings_forms_value_must_be_max_or_less({ max }, { locale });
  }

  return null;
}

function SettingsDecimalInput({
  value,
  min,
  max,
  precision,
  onValueChange,
  onValidityChange,
  ...props
}: SettingsDecimalInputProps) {
  const locale = useLocale();

  const [rawValue, setRawValue] = useState(() => formatNumber(value, precision));

  const validationMessage = validateDecimalInput(rawValue, min, max, locale);

  return (
    <Input
      {...props}
      type="text"
      inputMode="decimal"
      value={rawValue}
      aria-invalid={validationMessage ? true : undefined}
      onChange={event => {
        const nextRawValue = event.target.value;
        setRawValue(nextRawValue);

        const nextValidationMessage = validateDecimalInput(nextRawValue, min, max, locale);
        onValidityChange?.(nextValidationMessage);
        if (nextValidationMessage) {
          return;
        }

        onValueChange(Number.parseFloat(nextRawValue));
      }}
    />
  );
}

export { SettingsDecimalInput };
