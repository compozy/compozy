"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { ALL_WEEKDAYS, WORK_WEEKDAYS, sameWeekdays, type Weekday } from "../../lib/active-days";
import {
  DEFAULT_SCHEDULE_INTERVAL_PICKS,
  buildCronExpression,
  formatScheduleInterval,
  parseCronExpression,
  parseScheduleInterval,
  validateCronExpression,
  type ScheduleIntervalUnit,
  type ScheduleValue,
} from "../../lib/schedule-picker";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { Field, FieldHeader, FieldLabel } from "../field";
import { Input } from "../input";
import { presetPillStyles } from "../input-styles";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../select";
import { ActiveDaysPicker } from "./active-days-picker";
import { DateTimePicker, type DateTimePickerPreset } from "./date-time-picker";
import { Disclosure } from "./disclosure";
import { HelpTip } from "./help-tip";
import { TimePicker } from "./time-picker";

const CRON_DAY_PRESETS: readonly {
  readonly label: typeof m.ui_controls_daily;
  readonly days: readonly Weekday[];
}[] = [
  { label: m.ui_controls_daily, days: ALL_WEEKDAYS },
  { label: m.ui_controls_weekdays, days: WORK_WEEKDAYS },
  { label: m.ui_controls_weekly, days: ["mon"] },
];

const INTERVAL_UNIT_OPTIONS: readonly {
  readonly value: ScheduleIntervalUnit;
  readonly label: typeof m.ui_controls_daily;
}[] = [
  { value: "minutes", label: m.ui_controls_minutes },
  { value: "hours", label: m.ui_controls_hours },
  { value: "days", label: m.ui_controls_days },
];

export interface ScheduleCronPanelProps {
  value: ScheduleValue;
  onChange: (next: ScheduleValue) => void;
  minuteStep: number;
  disabled: boolean;
}

export function ScheduleCronPanel({
  value,
  onChange,
  minuteStep,
  disabled,
}: ScheduleCronPanelProps) {
  const locale = useLocale();
  const custom = value.cronExpr.trim() !== "" && parseCronExpression(value.cronExpr) === null;
  const cronError = value.cronExpr.trim() ? validateCronExpression(value.cronExpr, locale) : null;

  const updateDays = (days: Weekday[]) => {
    onChange({ ...value, days, cronExpr: buildCronExpression(days, value.time) });
  };

  const handleCronChange = (rawCron: string) => {
    const parsed = parseCronExpression(rawCron);
    if (parsed) {
      onChange({ ...value, cronExpr: rawCron, days: parsed.days, time: parsed.time });
      return;
    }
    onChange({ ...value, cronExpr: rawCron });
  };

  return (
    <div className="flex flex-col gap-3 rounded-lg bg-sunken p-3.5" data-slot="schedule-cron-panel">
      {custom ? (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <code className="break-all font-mono text-small-body">{value.cronExpr}</code>
          <Button
            variant="outline"
            size="xs"
            type="button"
            disabled={disabled}
            onClick={() => handleCronChange(buildCronExpression([...WORK_WEEKDAYS], "08:00"))}
          >
            {m.ui_controls_replace_with_weekdays({}, { locale })}
          </Button>
        </div>
      ) : (
        <>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div
              aria-label={m.ui_controls_repeat_presets({}, { locale })}
              className="flex flex-wrap items-center gap-1.5"
              role="group"
            >
              {CRON_DAY_PRESETS.map(preset => {
                const active = sameWeekdays(value.days, preset.days);
                return (
                  <Button
                    aria-pressed={active}
                    className={presetPillStyles}
                    data-slot="schedule-cron-preset"
                    disabled={disabled}
                    key={preset.days.join("-")}
                    onClick={() => updateDays([...preset.days])}
                    size="xs"
                    type="button"
                    variant="outline"
                  >
                    {preset.label({}, { locale })}
                  </Button>
                );
              })}
            </div>
            <TimePicker
              aria-label={m.ui_controls_run_time({}, { locale })}
              disabled={disabled}
              minuteStep={minuteStep}
              onChange={time =>
                onChange({ ...value, time, cronExpr: buildCronExpression(value.days, time) })
              }
              value={value.time}
            />
          </div>

          <ActiveDaysPicker
            disabled={disabled}
            formatSummary={null}
            groupLabel={m.ui_controls_repeat_weekdays({}, { locale })}
            lastDayHint={null}
            onChange={updateDays}
            presets={[]}
            size="sm"
            value={value.days}
          />
        </>
      )}
      <Disclosure defaultOpen={custom} label={m.ui_controls_edit_cron_expression({}, { locale })}>
        <div className="flex flex-col gap-1.5 pt-1">
          <Input
            aria-invalid={cronError !== null || undefined}
            aria-label={m.ui_controls_cron_expression({}, { locale })}
            className="max-w-56 bg-canvas font-mono text-small-body"
            data-slot="schedule-cron-input"
            disabled={disabled}
            onChange={event => handleCronChange(event.target.value)}
            placeholder="0 8 * * 1-5"
            value={value.cronExpr}
          />
          {cronError ? (
            <p className="text-eyebrow text-destructive" role="alert">
              {cronError}
            </p>
          ) : null}
        </div>
      </Disclosure>
    </div>
  );
}

export interface ScheduleEveryPanelProps {
  value: ScheduleValue;
  onChange: (next: ScheduleValue) => void;
  disabled: boolean;
}

export function ScheduleEveryPanel({ value, onChange, disabled }: ScheduleEveryPanelProps) {
  const locale = useLocale();
  const [fallbackUnit, setFallbackUnit] = React.useState<ScheduleIntervalUnit>("hours");
  const parsed = parseScheduleInterval(value.interval);
  const activeUnit = parsed?.unit ?? fallbackUnit;
  const activeUnitLabel = INTERVAL_UNIT_OPTIONS.find(option => option.value === activeUnit)?.label;
  const amountText = parsed ? String(parsed.amount) : "";

  const handleAmountChange = (raw: string) => {
    setFallbackUnit(activeUnit);
    const trimmed = raw.trim();
    if (!trimmed) {
      onChange({ ...value, interval: "" });
      return;
    }
    const nextAmount = Number(trimmed);
    if (!Number.isInteger(nextAmount) || nextAmount < 1) return;
    onChange({ ...value, interval: formatScheduleInterval(nextAmount, activeUnit) });
  };

  const handleUnitChange = (nextUnit: ScheduleIntervalUnit) => {
    setFallbackUnit(nextUnit);
    const amount = parsed?.amount ?? 1;
    onChange({ ...value, interval: formatScheduleInterval(amount, nextUnit) });
  };

  return (
    <div
      className="flex flex-col gap-3 rounded-lg bg-sunken p-3.5"
      data-slot="schedule-every-panel"
    >
      <div
        aria-label={m.ui_controls_interval_presets({}, { locale })}
        className="flex flex-wrap items-center gap-1.5"
        role="group"
      >
        {DEFAULT_SCHEDULE_INTERVAL_PICKS.map(pick => {
          const active = value.interval.trim().toLowerCase() === pick;
          return (
            <Button
              aria-pressed={active}
              className={cn(
                "font-mono",
                active && "bg-selected text-fg-strong shadow-inset-strong"
              )}
              data-slot="schedule-every-preset"
              disabled={disabled}
              key={pick}
              onClick={() => onChange({ ...value, interval: pick })}
              size="xs"
              type="button"
              variant="secondary"
            >
              {pick}
            </Button>
          );
        })}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Input
          aria-label={m.ui_controls_interval_value({}, { locale })}
          className="w-24 bg-canvas font-mono text-small-body tabular-nums"
          data-slot="schedule-interval-amount"
          disabled={disabled}
          inputMode="numeric"
          min={1}
          onChange={event => handleAmountChange(event.target.value)}
          placeholder="1"
          step={1}
          type="number"
          value={amountText}
        />
        <Select
          disabled={disabled}
          onValueChange={next => {
            if (next === "minutes" || next === "hours" || next === "days") {
              handleUnitChange(next);
            }
          }}
          value={activeUnit}
        >
          <SelectTrigger
            aria-label={m.ui_controls_interval_unit({}, { locale })}
            className="w-32 bg-canvas text-small-body"
            data-slot="schedule-interval-unit"
          >
            <SelectValue>{activeUnitLabel?.({}, { locale })}</SelectValue>
          </SelectTrigger>
          <SelectContent>
            {INTERVAL_UNIT_OPTIONS.map(option => (
              <SelectItem key={option.value} value={option.value}>
                {option.label({}, { locale })}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
    </div>
  );
}

export interface ScheduleOncePanelProps {
  value: ScheduleValue;
  onChange: (next: ScheduleValue) => void;
  onceId: string;
  minDate?: Date;
  presets: readonly DateTimePickerPreset[];
  disabled: boolean;
}

export function ScheduleOncePanel({
  value,
  onChange,
  onceId,
  minDate,
  presets,
  disabled,
}: ScheduleOncePanelProps) {
  const locale = useLocale();
  const labelId = `${onceId}-label`;
  return (
    <div className="flex flex-col gap-2 rounded-lg bg-sunken p-3.5" data-slot="schedule-once-panel">
      <Field>
        <FieldHeader>
          <FieldLabel id={labelId}>{m.ui_controls_run_once_at({}, { locale })}</FieldLabel>
        </FieldHeader>
        <DateTimePicker
          aria-labelledby={labelId}
          clearLabel={m.ui_controls_clear_date_and_time({}, { locale })}
          disabled={disabled}
          id={onceId}
          min={minDate}
          onValueChange={onceAt => onChange({ ...value, onceAt })}
          placeholder={m.ui_controls_pick_a_date_and_time({}, { locale })}
          presets={presets}
          value={value.onceAt}
        />
      </Field>
    </div>
  );
}

export interface ScheduleRunEntry {
  readonly key: number;
  readonly label: string;
}

export interface ScheduleSummaryFooterProps {
  summary: string;
  runs: readonly ScheduleRunEntry[];
  emptyMessage: string;
  showExpiration: boolean;
  expiresId: string;
  expiresAt: Date | null;
  onExpiresAtChange: (expiresAt: Date | null) => void;
  minDate?: Date;
  expiresPresets: readonly DateTimePickerPreset[];
  expiresHelpTip?: React.ReactNode;
  disabled: boolean;
}

export function ScheduleSummaryFooter({
  summary,
  runs,
  emptyMessage,
  showExpiration,
  expiresId,
  expiresAt,
  onExpiresAtChange,
  minDate,
  expiresPresets,
  expiresHelpTip,
  disabled,
}: ScheduleSummaryFooterProps) {
  const locale = useLocale();
  return (
    <div
      className={cn(
        showExpiration ? "grid grid-cols-1 items-start gap-3 sm:grid-cols-2" : "flex flex-col"
      )}
    >
      <div
        className="flex flex-col gap-1 rounded-md border border-line-soft px-3 py-2"
        data-slot="schedule-picker-preview"
      >
        <span className="text-eyebrow text-subtle" data-slot="schedule-picker-summary">
          {summary} {m.ui_controls_next_runs({}, { locale })}
        </span>
        <ul
          className="flex flex-col gap-0.5 text-eyebrow text-fg-2 tabular-nums"
          data-slot="schedule-picker-next-runs"
        >
          {runs.length > 0 ? (
            runs.map(run => <li key={run.key}>{run.label}</li>)
          ) : (
            <li className="text-subtle">{emptyMessage}</li>
          )}
        </ul>
      </div>

      {showExpiration ? (
        <Field>
          <FieldHeader>
            <FieldLabel id={`${expiresId}-label`}>
              {m.ui_controls_expires_at_optional({}, { locale })}
            </FieldLabel>
            <HelpTip label={m.ui_controls_about_schedule_expiration({}, { locale })}>
              {expiresHelpTip ??
                m.ui_controls_stops_firing_automatically_after_this_time_and_never({}, { locale })}
            </HelpTip>
          </FieldHeader>
          <DateTimePicker
            aria-labelledby={`${expiresId}-label`}
            clearLabel={m.ui_controls_clear_expiration({}, { locale })}
            disabled={disabled}
            id={expiresId}
            min={minDate}
            onValueChange={onExpiresAtChange}
            placeholder={m.ui_controls_never_expires({}, { locale })}
            presets={expiresPresets}
            value={expiresAt}
          />
        </Field>
      ) : null}
    </div>
  );
}
