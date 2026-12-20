import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { NativeSelect, NativeSelectOption } from "@compozy/ui";
import type { ComponentProps } from "react";

import { parsePositiveDurationMilliseconds } from "@/systems/settings";

function parseDurationSeconds(raw: string): number {
  return (parsePositiveDurationMilliseconds(raw.trim()) ?? 0) / 1000;
}

const IDLE_RELEASE_PRESETS = (
  locale: Locale
): ReadonlyArray<{ seconds: number; label: string }> => [
  {
    seconds: 0,
    get label() {
      return m.web_routes_never({}, { locale });
    },
  },
  {
    seconds: 15 * 60,
    get label() {
      return m.web_routes_15_minutes({}, { locale });
    },
  },
  {
    seconds: 30 * 60,
    get label() {
      return m.web_routes_30_minutes({}, { locale });
    },
  },
  {
    seconds: 60 * 60,
    get label() {
      return m.web_routes_1_hour({}, { locale });
    },
  },
  {
    seconds: 4 * 60 * 60,
    get label() {
      return m.web_routes_4_hours({}, { locale });
    },
  },
  {
    seconds: 24 * 60 * 60,
    get label() {
      return m.web_routes_1_day({}, { locale });
    },
  },
];

const CUSTOM_DURATION = "custom";

/** Duration in plain words for a value that matches no preset ("90 minutes"). */
function describeSeconds(seconds: number, locale: Locale): string {
  const [amount, unit]: [number, string] =
    seconds % 3600 === 0
      ? [seconds / 3600, "hour"]
      : seconds % 60 === 0
        ? [seconds / 60, "minute"]
        : [seconds, "second"];
  return new Intl.NumberFormat(locale, {
    style: "unit",
    unit,
    unitDisplay: "long",
    useGrouping: false,
  }).format(amount);
}

/** Idle-agent release delay as presets; a value that matches none stays selectable as-is. */
export function IdleReleaseSelect({
  disabled,
  onChange,
  value,
  ...association
}: Pick<
  ComponentProps<typeof NativeSelect>,
  "id" | "aria-labelledby" | "aria-describedby" | "aria-invalid"
> & {
  disabled: boolean;
  onChange: (seconds: number) => void;
  value: string;
}) {
  const locale = useLocale();

  const seconds = parseDurationSeconds(value);
  const preset = IDLE_RELEASE_PRESETS(locale).find(option => option.seconds === seconds);
  return (
    <NativeSelect
      {...association}
      aria-label={m.web_routes_pause_idle_agents_after({}, { locale })}
      data-testid="settings-page-general-idle-release-input"
      disabled={disabled}
      onChange={event => {
        const next = event.target.value;
        if (next !== CUSTOM_DURATION) onChange(Number(next));
      }}
      size="sm"
      value={preset ? String(preset.seconds) : CUSTOM_DURATION}
    >
      {IDLE_RELEASE_PRESETS(locale).map(option => (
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
