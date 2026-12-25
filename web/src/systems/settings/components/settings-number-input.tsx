import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/settings_forms";
import { useState, type ComponentProps } from "react";

import { Input } from "@compozy/ui";

interface SettingsNumberInputProps extends Omit<
  ComponentProps<typeof Input>,
  "onChange" | "type" | "value"
> {
  value: number;
  min?: number;
  max?: number;
  resetRevision?: number;
  onValueChange: (value: number) => void;
  onValidityChange?: (message: string | null) => void;
}

function validateIntegerInput(
  rawValue: string,
  min: number,
  max: number | undefined,
  locale: Locale = getLocale()
): string | null {
  const trimmed = rawValue.trim();
  if (trimmed === "") {
    return m.settings_forms_enter_a_value({}, { locale });
  }

  const integerPattern = min < 0 ? /^-?\d+$/ : /^\d+$/;
  if (!integerPattern.test(trimmed)) {
    return m.settings_forms_enter_a_whole_number({}, { locale });
  }

  const parsed = Number.parseInt(trimmed, 10);
  if (!Number.isSafeInteger(parsed)) {
    return m.settings_forms_enter_a_safely_representable_whole_number({}, { locale });
  }
  if (parsed < min) {
    return m.settings_forms_value_must_be_min_or_greater({ min }, { locale });
  }

  if (max !== undefined && parsed > max) {
    return m.settings_forms_value_must_be_max_or_less({ max }, { locale });
  }
  return null;
}

function SettingsNumberInput({ value, ...props }: SettingsNumberInputProps) {
  return <SettingsNumberInputControl value={value} {...props} />;
}

function SettingsNumberInputControl({
  value,
  min = 0,
  max,
  resetRevision = 0,
  onValueChange,
  onValidityChange,
  ...props
}: SettingsNumberInputProps) {
  const locale = useLocale();

  const [rawValue, setRawValue] = useState(() => String(value));
  const [previous, setPrevious] = useState({ value, resetRevision });
  if (value !== previous.value || resetRevision !== previous.resetRevision) {
    setPrevious({ value, resetRevision });
    setRawValue(String(value));
  }

  const validationMessage = validateIntegerInput(rawValue, min, max, locale);

  return (
    <Input
      {...props}
      type="text"
      inputMode="numeric"
      pattern={min < 0 ? "-?[0-9]*" : "[0-9]*"}
      value={rawValue}
      aria-invalid={validationMessage ? true : undefined}
      onChange={event => {
        const nextRawValue = event.target.value;
        setRawValue(nextRawValue);

        const nextValidationMessage = validateIntegerInput(nextRawValue, min, max, locale);
        onValidityChange?.(nextValidationMessage);
        if (nextValidationMessage) {
          return;
        }

        onValueChange(Number.parseInt(nextRawValue, 10));
      }}
    />
  );
}

export { SettingsNumberInput };
