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
        help="How frequently ambient check-ins look for changes during active days and hours."
        helpLabel="About how often check-ins run"
        title="How often"
        value={everyLabel(settings.stop)}
      >
        <StopSlider
          atLimit={limit}
          disabled={disabled}
          floor={floor}
          floorWord="limit"
          label="How often"
          onChange={stop => {
            model.setLimit(false);
            patch({ stop });
          }}
          onLimit={() => model.setLimit(true)}
          stops={HOW_OFTEN.map(item => item.label)}
          value={settings.stop}
        />
        {limit ? (
          <p className="text-small-body text-warning" role="status">
            {`${everyLabel(floor)} is as often as it can check in. Your settings set this limit.`}
          </p>
        ) : null}
      </SettingRow>

      <ActiveDaysPicker
        disabled={disabled}
        headerAccessory={
          <HelpTip label="About active days">
            Ambient check-ins skip off days and advance to the next active day&apos;s start hour.
          </HelpTip>
        }
        label="Days"
        onChange={next => patch({ activeDays: next })}
        testId="check-ins-active-days-picker"
        value={activeDays}
      />

      <SettingRow
        help={`Evaluated in ${settings.timezone}. Scheduled deadlines with quiet hours off still run outside this window.`}
        helpLabel="About active hours"
        title="When"
        value={`${formatClock(settings.hours[0])} to ${formatClock(settings.hours[1])}`}
      >
        <DayRangeSlider
          disabled={disabled}
          gap={settings.lunch ? LUNCH : undefined}
          label="When"
          now={nowHour}
          onChange={hours => patch({ hours })}
          value={settings.hours}
        />
        <div className="flex flex-wrap items-center gap-4 pt-1">
          <div className="flex items-center gap-2">
            <FieldLabel htmlFor="check-ins-start-time">From</FieldLabel>
            <TimePicker
              aria-label="Active hours start"
              disabled={disabled}
              id="check-ins-start-time"
              minuteStep={30}
              onChange={handleStartTime}
              testId="check-ins-start-time-picker"
              value={formatClock(settings.hours[0])}
            />
          </div>
          <div className="flex items-center gap-2">
            <FieldLabel htmlFor="check-ins-end-time">To</FieldLabel>
            <TimePicker
              aria-label="Active hours end"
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
          help="Pauses ambient check-ins during the midday quiet window."
          helpLabel="About skipping lunch"
          icon={Coffee}
          label={`Skip lunch, ${formatClock(LUNCH[0])} to ${formatClock(LUNCH[1])}`}
          onChange={lunch => patch({ lunch })}
        />
      </SettingRow>
    </EditorCard>
  );
}
