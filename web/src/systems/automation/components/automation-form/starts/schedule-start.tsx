import { CalendarCheck, Repeat, Timer } from "@compozy/ui/icons";
import { useState } from "react";

import {
  Button,
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
  DEFAULT_SCHEDULE_TIMEZONES,
  DateTimePicker,
  Field,
  FieldDescription,
  Input,
  PillGroup,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  TimePicker,
  Toggle,
  cn,
  createDefaultOncePresets,
  type PillGroupItem,
} from "@compozy/ui";

import type { AutomationFormModel } from "../../../hooks/use-automation-form";
import type { AutomationFormDraft } from "../../../lib/automation-form-draft";
import {
  CRON_PARTS_HINT,
  SCHEDULE_EVERY_PICKS,
  SCHEDULE_QUICK_PICKS,
  scheduleClock,
  scheduleDayTime,
} from "../../../lib/automation-form-schedule";
import { localInputToDate, SCHEDULE_CONSTANTS, toRfc3339 } from "../../../lib/cron-engine";
import type { AutomationScheduleMode } from "../../../types";
import { ScheduleReadout } from "./schedule-readout";

const DEFAULT_TZ_VALUE = "__default__";

const MODE_ITEMS: PillGroupItem<AutomationScheduleMode>[] = [
  { value: "cron", label: withIcon(Repeat, "Repeats"), testId: "automation-schedule-mode-cron" },
  { value: "every", label: withIcon(Timer, "Every…"), testId: "automation-schedule-mode-every" },
  { value: "at", label: withIcon(CalendarCheck, "Once"), testId: "automation-schedule-mode-at" },
];

function withIcon(Icon: typeof Repeat, label: string) {
  return (
    <span className="flex items-center gap-1.5">
      <Icon aria-hidden="true" className="size-3" />
      {label}
    </span>
  );
}

const READOUT_ID = "automation-schedule-readout";

function parseScheduleAtDate(raw: string | undefined): Date | null {
  if (!raw) return null;
  const parsed = localInputToDate(raw) ?? new Date(raw);
  return parsed && !Number.isNaN(parsed.getTime()) ? parsed : null;
}

function buildTimezoneItems(defaultZone: string | undefined, explicitZone: string | undefined) {
  const seen = new Set<string>();
  const items: { value: string; label: string }[] = [
    {
      value: DEFAULT_TZ_VALUE,
      label: defaultZone ? `Default (${defaultZone})` : "Default (UTC)",
    },
  ];
  const push = (id: string | undefined) => {
    const trimmed = id?.trim();
    if (!trimmed || seen.has(trimmed)) return;
    seen.add(trimmed);
    items.push({ value: trimmed, label: trimmed });
  };
  push(explicitZone);
  push(defaultZone);
  for (const tz of DEFAULT_SCHEDULE_TIMEZONES) push(tz.id);
  return items;
}

function ScheduleTimezonePicker({
  draft,
  form,
}: {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
}) {
  const explicitZone = draft.schedule.timezone?.trim() || "";
  const items = buildTimezoneItems(form.timeZone, explicitZone);
  const selectedLabel =
    items.find(item => item.value === (explicitZone || DEFAULT_TZ_VALUE))?.label ??
    explicitZone ??
    "Default (UTC)";
  return (
    <div className="flex items-center gap-2">
      <Select
        onValueChange={next => {
          if (typeof next !== "string") return;
          form.onScheduleTimezone(next === DEFAULT_TZ_VALUE ? undefined : next);
        }}
        value={explicitZone || DEFAULT_TZ_VALUE}
      >
        <SelectTrigger
          aria-label="Time zone"
          className="h-8 w-48 bg-canvas text-small-body"
          data-testid="automation-schedule-timezone-select"
        >
          <SelectValue>{selectedLabel}</SelectValue>
        </SelectTrigger>
        <SelectContent>
          {items.map(item => (
            <SelectItem key={item.value} value={item.value}>
              {item.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {form.effectiveTimeZone ? (
        <span
          className="font-mono text-form-hint text-subtle"
          data-testid="automation-schedule-timezone"
        >
          · {form.effectiveTimeZone}
        </span>
      ) : null}
    </div>
  );
}

interface ScheduleStartProps {
  draft: AutomationFormDraft;
  form: AutomationFormModel;
}

/** Schedule settings: Repeats (quick picks, days, TimePicker, cron disclosure), Every…, Once (DateTimePicker), and IANA timezone. */
export function ScheduleStart({ draft, form }: ScheduleStartProps) {
  const schedule = draft.schedule;
  const atDate = parseScheduleAtDate(schedule.time);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <PillGroup
          aria-label="Schedule type"
          items={MODE_ITEMS}
          onChange={form.onScheduleMode}
          size="sm"
          value={schedule.mode}
        />
        <ScheduleTimezonePicker draft={draft} form={form} />
      </div>
      {schedule.mode === "cron" ? <RepeatsBuilder expr={schedule.expr ?? ""} form={form} /> : null}
      {schedule.mode === "every" ? (
        <div className="flex flex-col gap-3">
          <div aria-label="Common intervals" className="flex flex-wrap gap-1.5" role="group">
            {SCHEDULE_EVERY_PICKS.map(pick => (
              <Toggle
                className="font-mono"
                key={pick}
                onPressedChange={() => form.onEveryInterval(pick)}
                pressed={schedule.interval === pick}
                size="sm"
              >
                {pick}
              </Toggle>
            ))}
          </div>
          <Input
            aria-describedby={READOUT_ID}
            aria-invalid={form.readout?.valid === false}
            aria-label="Interval"
            className="max-w-48 font-mono"
            onChange={event => form.onEveryInterval(event.target.value)}
            placeholder="30m"
            value={schedule.interval ?? ""}
          />
        </div>
      ) : null}
      {schedule.mode === "at" ? (
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="sr-only" id="automation-once-at-label">
            Date and time
          </span>
          <DateTimePicker
            aria-describedby={READOUT_ID}
            aria-invalid={form.readout?.valid === false}
            aria-labelledby="automation-once-at-label"
            clearLabel="Clear date and time"
            data-testid="automation-once-at-picker"
            id="automation-once-at"
            onValueChange={date => form.onAtTime(date ? toRfc3339(date) : "")}
            placeholder="Pick a date and time"
            presets={createDefaultOncePresets(() => new Date(form.now))}
            value={atDate}
          />
        </div>
      ) : null}
      {/* Repeats places its readout above "Edit expression" (board VC-01). */}
      {form.readout && schedule.mode !== "cron" ? (
        <ScheduleReadout id={READOUT_ID} readout={form.readout} />
      ) : null}
    </div>
  );
}

function RepeatsBuilder({ expr, form }: { expr: string; form: AutomationFormModel }) {
  const dayTime = scheduleDayTime(expr);
  const selectedDays = new Set(form.daysCleared ? [] : (dayTime?.days ?? []));
  // A shape the day picker can't show (every hour, a custom cron) disables it:
  // a click there would silently rewrite the schedule. Quick picks switch back.
  const builderApplies = dayTime !== null || form.daysCleared;
  const [expressionOpen, setExpressionOpen] = useState(!builderApplies && !isQuickPick(expr));

  return (
    <div className="flex flex-col gap-3">
      <div aria-label="Quick picks" className="flex flex-wrap gap-1.5" role="group">
        {SCHEDULE_QUICK_PICKS.map(pick => (
          <Toggle
            key={pick.expr}
            onPressedChange={() => form.onQuickPick(pick.expr)}
            pressed={!form.daysCleared && pick.expr === expr.trim()}
            size="sm"
            title={pick.expr}
          >
            {pick.label}
          </Toggle>
        ))}
      </div>
      <div
        className={cn(
          "flex flex-wrap items-center gap-2.5 text-small-body text-muted-foreground",
          !builderApplies && "opacity-50"
        )}
        data-testid="automation-schedule-days-row"
      >
        <span>On</span>
        <fieldset className="flex gap-1" disabled={!builderApplies}>
          <legend className="sr-only">Days</legend>
          {SCHEDULE_CONSTANTS.DOW_LONG.map((day, index) => (
            <Toggle
              aria-label={day}
              disabled={!builderApplies}
              key={day}
              onPressedChange={() => form.onToggleDay(index)}
              pressed={selectedDays.has(index)}
              size="sm"
            >
              {SCHEDULE_CONSTANTS.DOW_SHORT[index].slice(0, 2)}
            </Toggle>
          ))}
        </fieldset>
        <span>at</span>
        <TimePicker
          aria-label="Time"
          disabled={!builderApplies}
          getNow={() => new Date(form.now)}
          minuteStep={5}
          onChange={form.onTime}
          value={scheduleClock(expr)}
        />
      </div>
      {form.readout ? <ScheduleReadout id={READOUT_ID} readout={form.readout} /> : null}
      <Collapsible onOpenChange={setExpressionOpen} open={expressionOpen}>
        <CollapsibleTrigger
          render={
            <Button className="h-auto px-0" size="sm" type="button" variant="link">
              Edit expression
            </Button>
          }
        />
        <CollapsibleContent className="pt-2">
          <Field>
            <Input
              aria-describedby={READOUT_ID}
              aria-invalid={form.readout?.valid === false && !form.daysCleared}
              aria-label="Cron expression"
              className="max-w-64 font-mono"
              onChange={event => form.onCronExpr(event.target.value)}
              value={expr}
            />
            <FieldDescription>{CRON_PARTS_HINT}</FieldDescription>
          </Field>
        </CollapsibleContent>
      </Collapsible>
    </div>
  );
}

function isQuickPick(expr: string): boolean {
  return SCHEDULE_QUICK_PICKS.some(pick => pick.expr === expr.trim());
}
