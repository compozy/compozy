import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/web_routes";
import { InputGroup, InputGroupAddon, InputGroupInput } from "@compozy/ui";
import { Timer } from "@compozy/ui/icons";
import { SettingRow, SettingsGroup } from "@/systems/settings";
import { BrowserSettingLabel } from "./-browser-setting-label";
import {
  browserTimes,
  timeAmount,
  timeDuration,
  timeIsInvalid,
  type BrowserTimeValues,
} from "./-browser/lib/browser-times";

export interface BrowserTimePreferencesProps {
  value: BrowserTimeValues;
  saved?: BrowserTimeValues;
  update: (patch: BrowserTimeValues) => void;
  disabled?: boolean;
}

/** When tabs sleep, and when the operator's control ends. */
export function BrowserTimePreferences({
  value,
  saved = {},
  update,
  disabled,
}: BrowserTimePreferencesProps) {
  const locale = useLocale();

  const rows = browserTimes.flatMap(time => {
    const duration = value[time.key];
    return typeof duration === "string" ? [{ time, duration }] : [];
  });
  if (!rows.length) return null;
  return (
    <SettingsGroup
      title={
        <BrowserSettingLabel icon={Timer}>
          {m.web_routes_sleep_and_control({}, { locale })}
        </BrowserSettingLabel>
      }
    >
      {rows.map(({ time, duration }) => {
        const label = time.label({}, { locale });
        const invalid = timeIsInvalid(duration, time, saved[time.key]);
        const range = {
          min: time.min.toLocaleString(locale),
          max: time.max.toLocaleString(locale),
          unit: time.unit,
        };
        return (
          <SettingRow
            key={time.key}
            label={label}
            description={time.description({}, { locale })}
            error={
              invalid
                ? m.web_routes_enter_a_value_from_min_to_max_unit(range, { locale })
                : undefined
            }
            control={
              <InputGroup className="w-28">
                <InputGroupInput
                  type="number"
                  inputMode="numeric"
                  aria-label={label}
                  aria-invalid={invalid}
                  min={time.min}
                  max={time.max}
                  disabled={disabled}
                  value={timeAmount(duration, time)}
                  onChange={event =>
                    update({
                      [time.key]: timeDuration(event.target.value, time, saved[time.key]),
                    })
                  }
                />
                <InputGroupAddon align="inline-end">{time.unit}</InputGroupAddon>
              </InputGroup>
            }
          />
        );
      })}
    </SettingsGroup>
  );
}
