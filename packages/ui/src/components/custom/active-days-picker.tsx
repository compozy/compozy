"use client";
import { localizedLabel } from "../../lib/localized-label";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";

import type * as React from "react";

import {
  activeDaysPresets,
  weekdayItems,
  formatActiveDaysSummary,
  sameWeekdays,
  type ActiveDaysPreset,
  type Weekday,
} from "../../lib/active-days";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { FieldHeader, FieldLabel } from "../field";
import { useActiveDaysPicker } from "./hooks/use-active-days-picker";

export interface ActiveDaysPickerProps {
  /** Selected canonical weekday tokens (`"mon"`..`"sun"`). */
  value: readonly Weekday[];
  onChange: (next: Weekday[]) => void;
  /** Minimum number of days that must remain selected (default `1`). Set `0` to allow clearing all days. */
  minSelected?: number;
  /** Optional header label (e.g. `"Days"`). */
  label?: React.ReactNode;
  /** Optional accessory (such as a `HelpTip`) rendered beside `label` inside `FieldHeader`. */
  headerAccessory?: React.ReactNode;
  /** Preset pills shown above the 7-day bar; defaults to `Every day`, `Weekdays`, `Weekends`. Pass `[]` to hide. */
  presets?: readonly ActiveDaysPreset[];
  /** Status message displayed when unchecking a day is blocked by `minSelected`. Pass `null` to suppress. */
  lastDayHint?: React.ReactNode;
  /** Invoked when the user attempts to deselect a day below `minSelected`. */
  onLastDayBlocked?: (day: Weekday) => void;
  /** Formatter for the summary text; defaults to `formatActiveDaysSummary`. Pass `null` to hide. */
  formatSummary?: ((days: readonly Weekday[]) => string) | null;
  /** Accessible name of the 7-day toggle group (default `"Active weekdays"`). */
  groupLabel?: string;
  /** Accessible name of the preset pills group (default `"Day presets"`). */
  presetsLabel?: string;
  /** Height density of the 7-day toggle bar (`"default"` = `h-9`, `"sm"` = `h-8`). */
  size?: "default" | "sm";
  disabled?: boolean;
  className?: string;
  testId?: string;
  "data-testid"?: string;
}

function ActiveDaysSummary({ text }: { text: string | null }) {
  if (!text) return null;
  return (
    <span
      className="text-small-body font-medium text-fg tabular-nums"
      data-slot="active-days-summary"
    >
      {text}
    </span>
  );
}

function ActiveDaysPresets({
  presets,
  presetsLabel,
  normalized,
  disabled,
  onApplyPreset,
}: {
  presets: readonly ActiveDaysPreset[];
  presetsLabel: string;
  normalized: readonly Weekday[];
  disabled: boolean;
  onApplyPreset: (days: readonly Weekday[]) => void;
}) {
  if (presets.length === 0) return null;
  return (
    <div aria-label={presetsLabel} className="flex flex-wrap items-center gap-1.5" role="group">
      {presets.map(preset => {
        const active = sameWeekdays(normalized, preset.days);
        return (
          <Button
            aria-pressed={active}
            className={cn(
              "rounded-pill border border-line bg-canvas text-muted-foreground hover:bg-surface-2 hover:text-fg",
              active && "border-line-strong bg-selected font-medium text-fg-strong"
            )}
            data-slot="active-days-preset"
            disabled={disabled}
            key={preset.days.join("-")}
            onClick={() => onApplyPreset(preset.days)}
            size="xs"
            type="button"
            variant="quiet"
          >
            {preset.label}
          </Button>
        );
      })}
    </div>
  );
}

function ActiveDaysGrid({
  groupLabel,
  size,
  selectedSet,
  disabled,
  onToggleDay,
}: {
  groupLabel: string;
  size: "default" | "sm";
  selectedSet: ReadonlySet<Weekday>;
  disabled: boolean;
  onToggleDay: (day: Weekday) => void;
}) {
  const locale = useLocale();
  return (
    <div
      aria-label={groupLabel}
      className={cn("grid grid-cols-7", size === "sm" ? "gap-1" : "gap-1.5")}
      role="group"
    >
      {weekdayItems(locale).map(day => {
        const active = selectedSet.has(day.key);
        return (
          <button
            aria-label={day.full}
            aria-pressed={active}
            className={cn(
              "flex cursor-pointer items-center justify-center rounded-md border font-medium transition-colors duration-fast outline-none focus-visible:outline-none focus-visible:shadow-focus-ring",
              size === "sm" ? "h-8 text-eyebrow" : "h-9 text-small-body",
              active
                ? "border-line-strong bg-selected text-fg-strong shadow-inset-strong"
                : "border-line-soft bg-sunken text-subtle hover:border-line hover:bg-surface-2 hover:text-fg",
              disabled && "cursor-not-allowed opacity-50"
            )}
            data-day={day.key}
            data-slot="active-days-day"
            disabled={disabled}
            key={day.key}
            onClick={() => onToggleDay(day.key)}
            type="button"
          >
            {day.short}
          </button>
        );
      })}
    </div>
  );
}

function ActiveDaysHeader({
  label,
  headerAccessory,
  summaryText,
  children,
}: Pick<ActiveDaysPickerProps, "label" | "headerAccessory"> & {
  summaryText: string | null;
  children: React.ReactNode;
}) {
  if (label !== undefined || headerAccessory !== undefined) {
    return (
      <>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <FieldHeader>
            {label !== undefined ? <FieldLabel>{label}</FieldLabel> : null}
            {headerAccessory}
          </FieldHeader>
          <ActiveDaysSummary text={summaryText} />
        </div>
        {children}
      </>
    );
  }
  if (!children && !summaryText) return null;
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      {children ?? <span />}
      <ActiveDaysSummary text={summaryText} />
    </div>
  );
}

/**
 * Tactile 7-day weekday selector (`Mon`–`Sun`) with optional 1-click presets,
 * plain-language summary, and a configurable `minSelected` guard.
 */
export function ActiveDaysPicker({
  value,
  onChange,
  minSelected = 1,
  label,
  headerAccessory,
  presets: overridePresets,
  lastDayHint: providedLastDayHint,
  onLastDayBlocked,
  formatSummary,
  groupLabel: providedGroupLabel,
  presetsLabel: providedPresetsLabel,
  size = "default",
  disabled = false,
  className,
  testId,
  "data-testid": dataTestId,
}: ActiveDaysPickerProps) {
  const locale = useLocale();
  const lastDayHint = localizedLabel(
    providedLastDayHint,
    m.ui_controls_at_least_one_day_must_stay_selected,
    locale
  );
  const groupLabel = localizedLabel(providedGroupLabel, m.ui_controls_active_weekdays, locale);
  const presetsLabel = localizedLabel(providedPresetsLabel, m.ui_controls_day_presets, locale);
  const presets = overridePresets ?? activeDaysPresets(locale);
  const { blocked, normalized, selectedSet, toggleDay, applyPreset } = useActiveDaysPicker({
    value,
    onChange,
    minSelected,
    disabled,
    onLastDayBlocked,
  });

  const summaryText =
    formatSummary === undefined
      ? formatActiveDaysSummary(normalized, locale)
      : (formatSummary?.(normalized) ?? null);
  return (
    <div
      className={cn("flex flex-col gap-3", className)}
      data-slot="active-days-picker"
      data-testid={testId ?? dataTestId}
    >
      <ActiveDaysHeader label={label} headerAccessory={headerAccessory} summaryText={summaryText}>
        {presets.length > 0 ? (
          <ActiveDaysPresets
            disabled={disabled}
            normalized={normalized}
            onApplyPreset={applyPreset}
            presets={presets}
            presetsLabel={presetsLabel}
          />
        ) : null}
      </ActiveDaysHeader>

      <ActiveDaysGrid
        disabled={disabled}
        groupLabel={groupLabel}
        onToggleDay={toggleDay}
        selectedSet={selectedSet}
        size={size}
      />

      {blocked && lastDayHint !== null ? (
        <p className="text-eyebrow text-subtle" data-slot="active-days-hint" role="status">
          {lastDayHint}
        </p>
      ) : null}
    </div>
  );
}
