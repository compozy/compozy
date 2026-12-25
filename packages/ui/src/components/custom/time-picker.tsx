"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import * as React from "react";

import { Clock3 } from "../../icons";
import { TIME_PICKER_HOURS, timePickerMinutes } from "../../lib/time-picker";
import { cn } from "../../lib/utils";
import { Button } from "../button";
import { Popover, PopoverContent, PopoverTrigger } from "../popover";
import { ScrollArea } from "../scroll-area";
import { useTimePicker } from "./hooks/use-time-picker";

export interface TimePickerProps {
  /** Controlled 24-hour time value formatted as `"HH:MM"`. */
  value: string;
  onChange: (next: string) => void;
  /** Interval between minute options, in minutes (default `5`). */
  minuteStep?: number;
  /** Optional clock provider for the `Now` action (defaults to `() => new Date()`). */
  getNow?: () => Date;
  placeholder?: string;
  hourLabel?: string;
  minuteLabel?: string;
  nowLabel?: string;
  doneLabel?: string;
  disabled?: boolean;
  id?: string;
  className?: string;
  testId?: string;
  "aria-label"?: string;
  "aria-labelledby"?: string;
  "aria-describedby"?: string;
  "aria-invalid"?: boolean;
  "data-testid"?: string;
}

function defaultGetNow(): Date {
  return new Date();
}

/**
 * Popover-based 24-hour time selector with scrollable Hour (`00`–`23`) and
 * Minute columns plus `Now` and `Done` footer actions. Replaces native
 * `<input type="time">` with consistent cross-browser keyboard interaction.
 */
export function TimePicker({
  value,
  onChange,
  minuteStep = 5,
  getNow = defaultGetNow,
  placeholder = "--:--",
  hourLabel: providedHourLabel,
  minuteLabel: providedMinuteLabel,
  nowLabel: providedNowLabel,
  doneLabel: providedDoneLabel,
  disabled = false,
  id,
  className,
  testId,
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  "aria-describedby": ariaDescribedBy,
  "aria-invalid": ariaInvalid,
  "data-testid": dataTestId,
}: TimePickerProps) {
  const locale = useLocale();
  const hourLabel =
    providedHourLabel === undefined ? m.ui_controls_hour({}, { locale }) : providedHourLabel;
  const minuteLabel =
    providedMinuteLabel === undefined ? m.ui_controls_min({}, { locale }) : providedMinuteLabel;
  const nowLabel =
    providedNowLabel === undefined ? m.ui_controls_now({}, { locale }) : providedNowLabel;
  const doneLabel =
    providedDoneLabel === undefined ? m.ui_controls_done({}, { locale }) : providedDoneLabel;
  const generatedId = React.useId();
  const triggerId = id ?? generatedId;
  const valueId = `${triggerId}-value`;
  // A label alone would hide the time, so the name is the field and then its value.
  const fieldId = ariaLabel ? triggerId : ariaLabelledBy;
  const resolvedTestId = testId ?? dataTestId;
  const {
    open,
    parsed,
    selectedHourRef,
    selectedMinuteRef,
    openChange,
    close,
    pickHour,
    pickMinute,
    pickNow,
    handleColumnKeyDown,
  } = useTimePicker({ value, onChange, minuteStep, getNow, disabled });

  const minutes = timePickerMinutes(minuteStep, parsed.valid ? parsed.minute : undefined);
  const displayValue = parsed.valid ? `${parsed.hour}:${parsed.minute}` : placeholder;

  return (
    <Popover onOpenChange={openChange} open={open}>
      <PopoverTrigger
        render={
          <Button
            aria-describedby={ariaDescribedBy}
            aria-invalid={ariaInvalid}
            aria-label={ariaLabel}
            aria-labelledby={fieldId ? `${fieldId} ${valueId}` : undefined}
            className={cn(
              "w-32 justify-start rounded-md border-line bg-canvas px-3 font-mono font-normal tabular-nums hover:border-line-strong hover:bg-canvas",
              className
            )}
            data-slot="time-picker-trigger"
            data-testid={resolvedTestId}
            disabled={disabled}
            id={triggerId}
            size="sm"
            type="button"
            variant="outline"
          />
        }
      >
        <Clock3 aria-hidden="true" className="size-3.5 text-subtle" />
        <span className={cn(parsed.valid ? "text-fg" : "text-subtle")} id={valueId}>
          {displayValue}
        </span>
      </PopoverTrigger>
      <PopoverContent align="start" className="w-48 p-0" data-slot="time-picker-popover">
        <div className="grid grid-cols-2 divide-x divide-line-soft">
          <div className="flex flex-col">
            <span className="border-b border-line-soft px-2.5 py-1.5 text-center text-eyebrow text-subtle">
              {hourLabel}
            </span>
            <ScrollArea className="h-44" viewportClassName="p-1.5">
              <div
                aria-label={hourLabel}
                className="flex flex-col gap-0.5"
                onKeyDown={handleColumnKeyDown}
                role="group"
              >
                {TIME_PICKER_HOURS.map(hour => {
                  const selected = parsed.valid && hour === parsed.hour;
                  return (
                    <Button
                      aria-pressed={selected}
                      className="w-full justify-center font-mono font-normal text-muted-foreground tabular-nums hover:text-fg aria-pressed:bg-selected aria-pressed:font-medium aria-pressed:text-fg-strong"
                      data-slot="time-picker-hour"
                      key={hour}
                      onClick={() => pickHour(hour)}
                      ref={selected ? selectedHourRef : undefined}
                      size="xs"
                      type="button"
                      variant="ghost"
                    >
                      {hour}
                    </Button>
                  );
                })}
              </div>
            </ScrollArea>
          </div>
          <div className="flex flex-col">
            <span className="border-b border-line-soft px-2.5 py-1.5 text-center text-eyebrow text-subtle">
              {minuteLabel}
            </span>
            <ScrollArea className="h-44" viewportClassName="p-1.5">
              <div
                aria-label={minuteLabel}
                className="flex flex-col gap-0.5"
                onKeyDown={handleColumnKeyDown}
                role="group"
              >
                {minutes.map(minute => {
                  const selected = parsed.valid && minute === parsed.minute;
                  return (
                    <Button
                      aria-pressed={selected}
                      className="w-full justify-center font-mono font-normal text-muted-foreground tabular-nums hover:text-fg aria-pressed:bg-selected aria-pressed:font-medium aria-pressed:text-fg-strong"
                      data-slot="time-picker-minute"
                      key={minute}
                      onClick={() => pickMinute(minute)}
                      ref={selected ? selectedMinuteRef : undefined}
                      size="xs"
                      type="button"
                      variant="ghost"
                    >
                      {minute}
                    </Button>
                  );
                })}
              </div>
            </ScrollArea>
          </div>
        </div>
        <div className="flex items-center justify-between border-t border-line-soft px-2 py-1.5">
          <Button
            data-slot="time-picker-now"
            onClick={pickNow}
            size="xs"
            type="button"
            variant="quiet"
          >
            {nowLabel}
          </Button>
          <Button
            data-slot="time-picker-done"
            onClick={close}
            size="xs"
            type="button"
            variant="secondary"
          >
            {doneLabel}
          </Button>
        </div>
      </PopoverContent>
    </Popover>
  );
}
