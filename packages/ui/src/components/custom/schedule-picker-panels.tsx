"use client";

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
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "../select";
import { ActiveDaysPicker } from "./active-days-picker";
import { DateTimePicker, type DateTimePickerPreset } from "./date-time-picker";
import { Disclosure } from "./disclosure";
import { HelpTip } from "./help-tip";
import { TimePicker } from "./time-picker";

const CRON_DAY_PRESETS: readonly { readonly label: string; readonly days: readonly Weekday[] }[] = [
  { label: "Daily", days: ALL_WEEKDAYS },
  { label: "Weekdays", days: WORK_WEEKDAYS },
  { label: "Weekly", days: ["mon"] },
];

const INTERVAL_UNIT_OPTIONS: readonly {
  readonly value: ScheduleIntervalUnit;
  readonly label: string;
}[] = [
  { value: "minutes", label: "minutes" },
  { value: "hours", label: "hours" },
  { value: "days", label: "days" },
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
  const cronError = value.cronExpr.trim() ? validateCronExpression(value.cronExpr) : null;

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
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div
          aria-label="Repeat presets"
          className="flex flex-wrap items-center gap-1.5"
          role="group"
        >
          {CRON_DAY_PRESETS.map(preset => {
            const active = sameWeekdays(value.days, preset.days);
            return (
              <Button
                aria-pressed={active}
                className={cn(
                  "rounded-pill border border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg",
                  active && "border-line-strong bg-selected font-medium text-fg-strong"
                )}
                data-slot="schedule-cron-preset"
                disabled={disabled}
                key={preset.label}
                onClick={() => updateDays([...preset.days])}
                size="xs"
                type="button"
                variant="quiet"
              >
                {preset.label}
              </Button>
            );
          })}
        </div>
        <TimePicker
          aria-label="Run time"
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
        groupLabel="Repeat weekdays"
        lastDayHint={null}
        onChange={updateDays}
        presets={[]}
        size="sm"
        value={value.days}
      />

      <Disclosure label="Edit cron expression">
        <div className="flex flex-col gap-1.5 pt-1">
          <Input
            aria-invalid={cronError !== null || undefined}
            aria-label="Cron expression"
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
  const [fallbackUnit, setFallbackUnit] = React.useState<ScheduleIntervalUnit>("hours");
  const parsed = parseScheduleInterval(value.interval);
  const activeUnit = parsed?.unit ?? fallbackUnit;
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
        aria-label="Interval presets"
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
          aria-label="Interval value"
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
            aria-label="Interval unit"
            className="w-32 bg-canvas text-small-body"
            data-slot="schedule-interval-unit"
          >
            <SelectValue>{activeUnit}</SelectValue>
          </SelectTrigger>
          <SelectContent>
            {INTERVAL_UNIT_OPTIONS.map(option => (
              <SelectItem key={option.value} value={option.value}>
                {option.label}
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
  const labelId = `${onceId}-label`;
  return (
    <div className="flex flex-col gap-2 rounded-lg bg-sunken p-3.5" data-slot="schedule-once-panel">
      <Field>
        <FieldHeader>
          <FieldLabel id={labelId}>Run once at</FieldLabel>
        </FieldHeader>
        <DateTimePicker
          aria-labelledby={labelId}
          clearLabel="Clear date and time"
          disabled={disabled}
          id={onceId}
          min={minDate}
          onValueChange={onceAt => onChange({ ...value, onceAt })}
          placeholder="Pick a date and time"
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
          {summary} · Next runs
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
            <FieldLabel id={`${expiresId}-label`}>Expires at (optional)</FieldLabel>
            <HelpTip label="About schedule expiration">
              {expiresHelpTip ?? "Stops firing automatically after this time and never runs late."}
            </HelpTip>
          </FieldHeader>
          <DateTimePicker
            aria-labelledby={`${expiresId}-label`}
            clearLabel="Clear expiration"
            disabled={disabled}
            id={expiresId}
            min={minDate}
            onValueChange={onExpiresAtChange}
            placeholder="Never expires"
            presets={expiresPresets}
            value={expiresAt}
          />
        </Field>
      ) : null}
    </div>
  );
}
