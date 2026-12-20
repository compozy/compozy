import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { Coffee } from "@compozy/ui/icons";

import {
  ActiveDaysPicker,
  FieldLabel,
  HelpTip,
  TimePicker,
  parseTimeValue,
  type Weekday,
} from "@compozy/ui";

import type { CheckInsEditorModel } from "../../hooks/use-check-ins-editor";
import {
  CHECK_IN_WEEKDAYS,
  HOW_OFTEN,
  LUNCH,
  everyLabel,
  formatClock,
  type CheckInSettings,
} from "../../lib/agent-check-in-form";
import { DayRangeSlider, EditorCard, SettingRow, StopSlider, ToggleRow } from "./rich-controls";

function halfHourFromTime(value: string, isEnd: boolean): number | null {
  const parsed = parseTimeValue(value);
  if (!parsed.valid) return null;
  const hour = Number(parsed.hour);
  const minute = Number(parsed.minute);
  if (minute !== 0 && minute !== 30) return null;
  const total = hour + (minute === 30 ? 0.5 : 0);
  if (isEnd && total === 0) return 24;
  return total;
}

export interface CheckInCadenceCardProps {
  model: CheckInsEditorModel;
  disabled: boolean;
}

/** Ambient heartbeat cadence, active weekdays, and quiet/active hours using @compozy/ui pickers. */
export function CheckInCadenceCard({ model, disabled }: CheckInCadenceCardProps) {
  const locale = useLocale();

  const { settings, limit, floor, document, nowHour } = model;
  const patch = (next: Partial<CheckInSettings>) => document.setForm({ ...document.form, ...next });
  const activeDays = [...(settings.activeDays ?? CHECK_IN_WEEKDAYS)] as Weekday[];

  const handleStartTime = (value: string) => {
    const start = halfHourFromTime(value, false);
    if (start === null) return;
    const end = settings.hours[1] <= start ? Math.min(24, start + 1) : settings.hours[1];
    patch({ hours: [start, end] });
  };

  const handleEndTime = (value: string) => {
    const end = halfHourFromTime(value, true);
    if (end === null) return;
    const start = settings.hours[0] >= end ? Math.max(0, end - 1) : settings.hours[0];
    patch({ hours: [start, end] });
  };

  return (
    <EditorCard className="gap-7">
      <SettingRow
        help={m.agent_editors_how_frequently_ambient_check_ins_look_for_changes({}, { locale })}
        helpLabel={m.agent_editors_about_how_often_check_ins_run({}, { locale })}
        title={m.agent_editors_how_often({}, { locale })}
        value={everyLabel(settings.stop, locale)}
      >
        <StopSlider
          atLimit={limit}
          disabled={disabled}
          floor={floor}
          floorWord="limit"
          label={m.agent_editors_how_often({}, { locale })}
          onChange={stop => {
            model.setLimit(false);
            patch({ stop });
          }}
          onLimit={() => model.setLimit(true)}
          stops={HOW_OFTEN.map(item => item.label(locale))}
          value={settings.stop}
        />
        {limit ? (
          <p className="text-small-body text-warning" role="status">
            {m.agent_editors_every_label_is_as_often_as_it_can(
              { every_label: String(everyLabel(floor, locale)) },
              { locale }
            )}
          </p>
        ) : null}
      </SettingRow>

      <ActiveDaysPicker
        disabled={disabled}
        headerAccessory={
          <HelpTip label={m.agent_editors_about_active_days({}, { locale })}>
            {m.agent_editors_ambient_check_ins_skip_off_days_and_advance({}, { locale })}
          </HelpTip>
        }
        label={m.agent_editors_days({}, { locale })}
        onChange={next => patch({ activeDays: next })}
        testId="check-ins-active-days-picker"
        value={activeDays}
      />

      <SettingRow
        help={m.agent_editors_evaluated_in_timezone_scheduled_deadlines_with_quiet_hours(
          { timezone: settings.timezone },
          { locale }
        )}
        helpLabel={m.agent_editors_about_active_hours({}, { locale })}
        title={m.agent_editors_when({}, { locale })}
        value={m.agent_editors_format_clock_to_format_clock_1(
          {
            format_clock: String(formatClock(settings.hours[0])),
            format_clock_1: String(formatClock(settings.hours[1])),
          },
          { locale }
        )}
      >
        <DayRangeSlider
          disabled={disabled}
          gap={settings.lunch ? LUNCH : undefined}
          label={m.agent_editors_when({}, { locale })}
          now={nowHour}
          onChange={hours => patch({ hours })}
          value={settings.hours}
        />
        <div className="flex flex-wrap items-center gap-4 pt-1">
          <div className="flex items-center gap-2">
            <FieldLabel htmlFor="check-ins-start-time">
              {m.agent_editors_from({}, { locale })}
            </FieldLabel>
            <TimePicker
              aria-label={m.agent_editors_active_hours_start({}, { locale })}
              disabled={disabled}
              id="check-ins-start-time"
              minuteStep={30}
              onChange={handleStartTime}
              testId="check-ins-start-time-picker"
              value={formatClock(settings.hours[0])}
            />
          </div>
          <div className="flex items-center gap-2">
            <FieldLabel htmlFor="check-ins-end-time">
              {m.agent_editors_to({}, { locale })}
            </FieldLabel>
            <TimePicker
              aria-label={m.agent_editors_active_hours_end({}, { locale })}
              disabled={disabled}
              id="check-ins-end-time"
              minuteStep={30}
              onChange={handleEndTime}
              testId="check-ins-end-time-picker"
              value={settings.hours[1] === 24 ? "00:00" : formatClock(settings.hours[1])}
            />
          </div>
          <span className="font-mono text-eyebrow text-subtle">{settings.timezone}</span>
        </div>
        <ToggleRow
          checked={settings.lunch}
          disabled={disabled}
          help={m.agent_editors_pauses_ambient_check_ins_during_the_midday_quiet({}, { locale })}
          helpLabel={m.agent_editors_about_skipping_lunch({}, { locale })}
          icon={Coffee}
          label={m.agent_editors_skip_lunch_format_clock_to_format_clock_1(
            {
              format_clock: String(formatClock(LUNCH[0])),
              format_clock_1: String(formatClock(LUNCH[1])),
            },
            { locale }
          )}
          onChange={lunch => patch({ lunch })}
        />
      </SettingRow>
    </EditorCard>
  );
}
