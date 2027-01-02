import { useLocale } from "@compozy/i18n/react";
import { NativeSelect, NativeSelectOption } from "@compozy/ui";
import type { ComponentProps } from "react";

import { describeSeconds, type DurationOption } from "../lib/duration-options";
import { parsePositiveDurationMilliseconds } from "../lib/terminal-settings-duration";

const CUSTOM_DURATION = "custom";

interface SettingsDurationSelectProps extends Omit<
  ComponentProps<typeof NativeSelect>,
  "onChange" | "size" | "value" | "children"
> {
  options: readonly DurationOption[];
  /** The duration as the daemon saves it, such as "15m0s". */
  value: string;
  onChange: (seconds: number) => void;
}

/** A duration as presets. A value that matches none stays selectable as-is. */
export function SettingsDurationSelect({
  options,
  value,
  onChange,
  ...props
}: SettingsDurationSelectProps) {
  const locale = useLocale();
  const seconds = (parsePositiveDurationMilliseconds(value.trim()) ?? 0) / 1000;
  const preset = options.find(option => option.seconds === seconds);
  return (
    <NativeSelect
      {...props}
      onChange={event => {
        const next = event.target.value;
        if (next !== CUSTOM_DURATION) onChange(Number(next));
      }}
      size="sm"
      value={preset ? String(preset.seconds) : CUSTOM_DURATION}
    >
      {options.map(option => (
        <NativeSelectOption key={option.seconds} value={String(option.seconds)}>
          {option.label}
        </NativeSelectOption>
      ))}
      {preset ? null : (
        <NativeSelectOption value={CUSTOM_DURATION}>
          {describeSeconds(seconds, locale)}
        </NativeSelectOption>
      )}
    </NativeSelect>
  );
}
