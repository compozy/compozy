"use client";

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

const MODE_OPTIONS: readonly { readonly value: ScheduleMode; readonly label: string }[] = [
  { value: "cron", label: "Repeats" },
  { value: "every", label: "Every" },
  { value: "at", label: "Once" },
];

const DEFAULT_ONCE_PRESETS = createDefaultOncePresets();
const DEFAULT_EXPIRES_PRESETS = createDefaultExpiresPresets();

function emptyPreviewMessage(mode: ScheduleMode): string {
  if (mode === "at") return "Pick a date to preview run time";
  if (mode === "every") return "Enter an interval to preview runs";
  return "Enter a valid schedule to preview runs";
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
    oncePresets ?? (now ? createDefaultOncePresets(() => now) : DEFAULT_ONCE_PRESETS);
  const resolvedExpiresPresets =
    expiresPresets ?? (now ? createDefaultExpiresPresets(() => now) : DEFAULT_EXPIRES_PRESETS);
  const showExpiration = showExpiresAt ?? value.expiresAt !== undefined;

  const runDates = computeNextScheduleRunDates(value, { count: previewCount, now });
  const runs = runDates.map(date => ({
    key: date.getTime(),
    label: formatScheduleRun(date, value.timezone),
  }));
  const summary = describeSchedule(value);

  const modeItems: ReadonlyArray<PillGroupItem<ScheduleMode>> = MODE_OPTIONS.map(option => ({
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
          aria-label="Schedule mode"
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
            aria-label="Time zone"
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
        emptyMessage={emptyPreviewMessage(value.mode)}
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
