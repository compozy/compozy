"use client";
import type { Locale } from "@compozy/i18n";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";

import * as React from "react";

import {
  DEFAULT_SCHEDULE_TIMEZONES,
  computeNextScheduleRunDates,
  createDefaultExpiresPresets,
  createDefaultOncePresets,
  describeSchedule,
  formatScheduleRun,
  type ScheduleMode,
  type ScheduleTimezoneOption,
  type ScheduleValue,
} from "../../lib/schedule-picker";
import { cn } from "../../lib/utils";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../select";
import type { DateTimePickerPreset } from "./date-time-picker";
import { PillGroup, type PillGroupItem } from "./pill-group";
import {
  ScheduleCronPanel,
  ScheduleEveryPanel,
  ScheduleOncePanel,
  ScheduleSummaryFooter,
} from "./schedule-picker-panels";

export interface SchedulePickerProps {
  /** Controlled schedule value covering `Repeats` (`cron`), `Every` (`every`), and `Once` (`at`). */
  value: ScheduleValue;
  onChange: (next: ScheduleValue) => void;
  /** Timezone options listed in the timezone selector (defaults to common IANA zones). */
  timezones?: readonly ScheduleTimezoneOption[];
  /** Presets for the `Once` `DateTimePicker` (defaults to `In 1 hour`, `Today 17:00`, `Tomorrow 09:00`). */
  oncePresets?: readonly DateTimePickerPreset[];
  /** Presets for the optional `Expires at` `DateTimePicker`. */
  expiresPresets?: readonly DateTimePickerPreset[];
  /** Show the optional `Expires at` picker beside `Next runs` (defaults to `value.expiresAt !== undefined`). */
  showExpiresAt?: boolean;
  /** Earliest selectable instant for `Once` and `Expires at` pickers. */
  minDate?: Date;
  /** Number of upcoming run timestamps displayed in the preview (default `3`). */
  previewCount?: number;
  /** Minute step for the embedded `TimePicker` (default `5`). */
  minuteStep?: number;
  /** Reference instant for computing `Next runs` and default presets (defaults to current time). */
  now?: Date;
  /** Optional `HelpTip` content for the `Expires at` field label. */
  expiresHelpTip?: React.ReactNode;
  disabled?: boolean;
  id?: string;
  className?: string;
  testId?: string;
  "data-testid"?: string;
}

function modeOptions(
  locale: Locale
): readonly { readonly value: ScheduleMode; readonly label: string }[] {
  return [
    { value: "cron", label: m.ui_controls_repeats({}, { locale }) },
    { value: "every", label: m.ui_controls_every({}, { locale }) },
    { value: "at", label: m.ui_controls_once({}, { locale }) },
  ];
}

function emptyPreviewMessage(mode: ScheduleMode, locale: Locale): string {
  if (mode === "at") return m.ui_controls_pick_a_date_to_preview_run_time({}, { locale });
  if (mode === "every") return m.ui_controls_enter_an_interval_to_preview_runs({}, { locale });
  return m.ui_controls_enter_a_valid_schedule_to_preview_runs({}, { locale });
}

function buildTimezoneOptions(
  timezones: readonly ScheduleTimezoneOption[],
  currentTimezone: string
): readonly ScheduleTimezoneOption[] {
  const trimmed = currentTimezone.trim();
  if (!trimmed || timezones.some(tz => tz.id === trimmed)) return timezones;
  return [{ id: trimmed, label: trimmed }, ...timezones];
}

/**
 * Generic recurring & one-time schedule picker supporting `Repeats` (cron with
 * weekday selector, `TimePicker`, IANA timezone, and raw cron disclosure),
 * `Every` (interval value + unit), and `Once` (`DateTimePicker` with quick presets),
 * with a live plain-language summary and Next-N-runs preview.
 */
export function SchedulePicker({
  value,
  onChange,
  timezones = DEFAULT_SCHEDULE_TIMEZONES,
  oncePresets,
  expiresPresets,
  showExpiresAt,
  minDate,
  previewCount = 3,
  minuteStep = 5,
  now,
  expiresHelpTip,
  disabled = false,
  id,
  className,
  testId,
  "data-testid": dataTestId,
}: SchedulePickerProps) {
  const locale = useLocale();
  const generatedId = React.useId();
  const baseId = id ?? generatedId;
  const resolvedTestId = testId ?? dataTestId;
  const timezoneOptions = buildTimezoneOptions(timezones, value.timezone);
  const selectedTz = timezoneOptions.find(tz => tz.id === value.timezone) ??
    timezoneOptions[0] ?? {
      id: "UTC",
      label: "UTC",
    };

  const resolvedOncePresets =
    oncePresets ?? createDefaultOncePresets(now ? () => now : undefined, locale);
  const resolvedExpiresPresets =
    expiresPresets ?? createDefaultExpiresPresets(now ? () => now : undefined, locale);
  const showExpiration = showExpiresAt ?? value.expiresAt !== undefined;

  const runDates = computeNextScheduleRunDates(value, { count: previewCount, now });
  const runs = runDates.map(date => ({
    key: date.getTime(),
    label: formatScheduleRun(date, value.timezone, locale),
  }));
  const summary = describeSchedule(value, locale);

  const modeItems: ReadonlyArray<PillGroupItem<ScheduleMode>> = modeOptions(locale).map(option => ({
    value: option.value,
    label: option.label,
    disabled,
  }));

  return (
    <div
      className={cn("flex flex-col gap-4", className)}
      data-slot="schedule-picker"
      data-testid={resolvedTestId}
      id={id}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <PillGroup
          aria-label={m.ui_controls_schedule_mode({}, { locale })}
          items={modeItems}
          onChange={mode => onChange({ ...value, mode })}
          size="sm"
          value={value.mode}
        />
        <Select
          disabled={disabled}
          onValueChange={timezone => {
            if (typeof timezone === "string" && timezone) onChange({ ...value, timezone });
          }}
          value={selectedTz.id}
        >
          <SelectTrigger
            aria-label={m.ui_controls_time_zone({}, { locale })}
            className="h-8 w-52 bg-canvas text-small-body"
            data-slot="schedule-timezone-trigger"
          >
            <SelectValue>{selectedTz.label}</SelectValue>
          </SelectTrigger>
          <SelectContent>
            {timezoneOptions.map(tz => (
              <SelectItem key={tz.id} value={tz.id}>
                {tz.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {value.mode === "cron" ? (
        <ScheduleCronPanel
          disabled={disabled}
          minuteStep={minuteStep}
          onChange={onChange}
          value={value}
        />
      ) : null}

      {value.mode === "every" ? (
        <ScheduleEveryPanel disabled={disabled} onChange={onChange} value={value} />
      ) : null}

      {value.mode === "at" ? (
        <ScheduleOncePanel
          disabled={disabled}
          minDate={minDate}
          onChange={onChange}
          onceId={`${baseId}-once-at`}
          presets={resolvedOncePresets}
          value={value}
        />
      ) : null}

      <ScheduleSummaryFooter
        disabled={disabled}
        emptyMessage={emptyPreviewMessage(value.mode, locale)}
        expiresAt={value.expiresAt ?? null}
        expiresHelpTip={expiresHelpTip}
        expiresId={`${baseId}-expires-at`}
        expiresPresets={resolvedExpiresPresets}
        minDate={minDate}
        onExpiresAtChange={expiresAt => onChange({ ...value, expiresAt })}
        runs={runs}
        showExpiration={showExpiration}
        summary={summary}
      />
    </div>
  );
}
