import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/automation";
import { useLocale } from "@compozy/i18n/react";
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
  ALL_DAYS,
  CRON_PARTS_HINT,
  SCHEDULE_EVERY_PICKS,
  SCHEDULE_QUICK_PICKS,
  scheduleClock,
  scheduleDayTime,
} from "../../../lib/automation-form-schedule";
import { localInputToDate, scheduleConstants, toRfc3339 } from "../../../lib/cron-engine";
import type { AutomationScheduleMode } from "../../../types";
import { ScheduleReadout } from "./schedule-readout";

const DEFAULT_TZ_VALUE = "__default__";

const modeItemsForLocale = (locale = getLocale()): PillGroupItem<AutomationScheduleMode>[] => [
  {
    value: "cron",
    label: withIcon(Repeat, m.automation_repeats({}, { locale })),
    testId: "automation-schedule-mode-cron",
  },
  {
    value: "every",
    label: withIcon(Timer, m.automation_every_2({}, { locale })),
    testId: "automation-schedule-mode-every",
  },
  {
    value: "at",
    label: withIcon(CalendarCheck, m.automation_once_2({}, { locale })),
    testId: "automation-schedule-mode-at",
  },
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

function buildTimezoneItems(
  defaultZone: string | undefined,
  explicitZone: string | undefined,
  locale = getLocale()
) {
  const seen = new Set<string>();
  const items: { value: string; label: string }[] = [
    {
      value: DEFAULT_TZ_VALUE,
      label: defaultZone
        ? m.automation_default_defaultzone({ defaultZone }, { locale })
        : m.automation_default_utc({}, { locale }),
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
  const locale = useLocale();

  const explicitZone = draft.schedule.timezone?.trim() || "";
  const items = buildTimezoneItems(form.timeZone, explicitZone, locale);
  const selectedLabel =
    items.find(item => item.value === (explicitZone || DEFAULT_TZ_VALUE))?.label ??
    explicitZone ??
    m.automation_default_utc({}, { locale });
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
          aria-label={m.automation_time_zone({}, { locale })}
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
  const locale = useLocale();

  const schedule = draft.schedule;
  const atDate = parseScheduleAtDate(schedule.time);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <PillGroup
          aria-label={m.automation_schedule_type({}, { locale })}
          items={modeItemsForLocale(locale)}
          onChange={form.onScheduleMode}
          size="sm"
          value={schedule.mode}
        />
        <ScheduleTimezonePicker draft={draft} form={form} />
      </div>
      {schedule.mode === "cron" ? <RepeatsBuilder expr={schedule.expr ?? ""} form={form} /> : null}
      {schedule.mode === "every" ? (
        <div className="flex flex-col gap-3">
          <div
            aria-label={m.automation_common_intervals({}, { locale })}
            className="flex flex-wrap gap-1.5"
            role="group"
          >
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
            aria-label={m.automation_interval({}, { locale })}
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
            {m.automation_date_and_time({}, { locale })}
          </span>
          <DateTimePicker
            aria-describedby={READOUT_ID}
            aria-invalid={form.readout?.valid === false}
            aria-labelledby="automation-once-at-label"
            clearLabel={m.automation_clear_date_and_time({}, { locale })}
            data-testid="automation-once-at-picker"
            id="automation-once-at"
            onValueChange={date => form.onAtTime(date ? toRfc3339(date) : "")}
            placeholder={m.automation_pick_a_date_and_time_2({}, { locale })}
            presets={createDefaultOncePresets(() => new Date(form.now), locale)}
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
  const locale = useLocale();

  const dayTime = scheduleDayTime(expr);
  const selectedDays = new Set(form.daysCleared ? [] : (dayTime?.days ?? []));
  // A shape the day picker can't show (every hour, a custom cron) disables it:
  // a click there would silently rewrite the schedule. Quick picks switch back.
  const builderApplies = dayTime !== null || form.daysCleared;
  const days = scheduleConstants(locale);
  const [expressionOpen, setExpressionOpen] = useState(
    !builderApplies && !isQuickPick(expr, locale)
  );

  return (
    <div className="flex flex-col gap-3">
      <div
        aria-label={m.automation_quick_picks({}, { locale })}
        className="flex flex-wrap gap-1.5"
        role="group"
      >
        {SCHEDULE_QUICK_PICKS(locale).map(pick => (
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
        <span>{m.automation_on_days({}, { locale })}</span>
        <fieldset className="flex gap-1" disabled={!builderApplies}>
          <legend className="sr-only">{m.automation_days({}, { locale })}</legend>
          {ALL_DAYS.map(day => (
            <Toggle
              aria-label={days.DOW_LONG[day]}
              disabled={!builderApplies}
              key={day}
              onPressedChange={() => form.onToggleDay(day)}
              pressed={selectedDays.has(day)}
              size="sm"
            >
              {days.DOW_SHORT[day].slice(0, 2)}
            </Toggle>
          ))}
        </fieldset>
        <span>{m.automation_at({}, { locale })}</span>
        <TimePicker
          aria-label={m.automation_time({}, { locale })}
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
              {m.automation_edit_expression({}, { locale })}
            </Button>
          }
        />
        <CollapsibleContent className="pt-2">
          <Field>
            <Input
              aria-describedby={READOUT_ID}
              aria-invalid={form.readout?.valid === false && !form.daysCleared}
              aria-label={m.automation_cron_expression({}, { locale })}
              className="max-w-64 font-mono"
              onChange={event => form.onCronExpr(event.target.value)}
              value={expr}
            />
            <FieldDescription>{CRON_PARTS_HINT(locale)}</FieldDescription>
          </Field>
        </CollapsibleContent>
      </Collapsible>
    </div>
  );
}

function isQuickPick(expr: string, locale = getLocale()): boolean {
  return SCHEDULE_QUICK_PICKS(locale).some(pick => pick.expr === expr.trim());
}
