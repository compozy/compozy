import { LocaleProvider } from "@compozy/i18n/react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import * as React from "react";
import { describe, expect, it, vi } from "vitest";

import { ALL_WEEKDAYS, WORK_WEEKDAYS } from "../../../lib/active-days";
import {
  buildCronExpression,
  computeNextScheduleRunDates,
  computeNextScheduleRuns,
  describeSchedule,
  formatScheduleInterval,
  normalizeCronExpression,
  parseCronExpression,
  parseScheduleInterval,
  validateCronExpression,
  type ScheduleValue,
} from "../../../lib/schedule-picker";
import { SchedulePicker, type SchedulePickerProps } from "../schedule-picker";
import { UIProvider } from "../ui-provider";

const ANCHOR_NOW = new Date("2026-12-17T15:00:00Z");

const DEFAULT_VALUE: ScheduleValue = {
  mode: "cron",
  days: [...WORK_WEEKDAYS],
  time: "08:00",
  cronExpr: "0 8 * * 1-5",
  interval: "30m",
  onceAt: null,
  timezone: "UTC",
};

function Harness(
  props: Omit<Partial<SchedulePickerProps>, "value" | "onChange"> & {
    initial?: ScheduleValue;
    onChange?: (next: ScheduleValue) => void;
  }
) {
  const [value, setValue] = React.useState<ScheduleValue>(props.initial ?? DEFAULT_VALUE);
  return (
    <UIProvider>
      <SchedulePicker
        now={ANCHOR_NOW}
        {...props}
        onChange={next => {
          setValue(next);
          props.onChange?.(next);
        }}
        value={value}
      />
    </UIProvider>
  );
}

describe("schedule-picker helpers", () => {
  it("Should localize the schedule without changing its recurrence or time zone", () => {
    const before = computeNextScheduleRunDates(DEFAULT_VALUE, { now: ANCHOR_NOW });
    expect(describeSchedule(DEFAULT_VALUE, "pt-BR")).toBe("Dias úteis às 08:00");
    expect(describeSchedule({ ...DEFAULT_VALUE, mode: "every" }, "pt-BR")).toBe(
      "A cada 30 minutos"
    );
    expect(describeSchedule(DEFAULT_VALUE, "en")).toBe("Weekdays at 08:00");
    expect(computeNextScheduleRunDates(DEFAULT_VALUE, { now: ANCHOR_NOW })).toEqual(before);
  });

  it("Should round-trip structured weekly schedules and 5-field cron expressions", () => {
    expect(buildCronExpression(ALL_WEEKDAYS, "08:00")).toBe("0 8 * * *");
    expect(parseCronExpression("0 8 * * *")).toEqual({
      days: [...ALL_WEEKDAYS],
      time: "08:00",
      isSimple: true,
    });

    expect(buildCronExpression(WORK_WEEKDAYS, "08:30")).toBe("30 8 * * 1-5");
    expect(parseCronExpression("30 8 * * 1-5")).toEqual({
      days: [...WORK_WEEKDAYS],
      time: "08:30",
      isSimple: true,
    });

    expect(buildCronExpression(["tue", "wed"], "09:15")).toBe("15 9 * * 2,3");
    expect(parseCronExpression("15 9 * * 2,3")).toEqual({
      days: ["tue", "wed"],
      time: "09:15",
      isSimple: true,
    });

    expect(parseCronExpression("0 8 * * MON,WED,FRI")).toEqual({
      days: ["mon", "wed", "fri"],
      time: "08:00",
      isSimple: true,
    });
    expect(parseCronExpression("0 8 * * 7")).toEqual({
      days: ["sun"],
      time: "08:00",
      isSimple: true,
    });
    expect(parseCronExpression("*/15 * * * *")).toBeNull();
    expect(validateCronExpression("*/15 * * * *")).toBeNull();
    expect(validateCronExpression("not a cron")).not.toBeNull();
  });

  it("Should parse and format interval expressions across minutes, hours, and days", () => {
    expect(parseScheduleInterval("15m")).toEqual({ amount: 15, unit: "minutes" });
    expect(parseScheduleInterval("2 hours")).toEqual({ amount: 2, unit: "hours" });
    expect(parseScheduleInterval("3d")).toEqual({ amount: 3, unit: "days" });
    expect(parseScheduleInterval("0m")).toBeNull();
    expect(formatScheduleInterval(45, "minutes")).toBe("45m");
    expect(formatScheduleInterval(2, "hours")).toBe("2h");
    expect(formatScheduleInterval(1, "days")).toBe("1d");
  });

  it("Should compute next 3 runs in the selected IANA timezone including weekends and DST", () => {
    // Friday 07:00 UTC -> next 3 weekday 08:00 UTC runs skip Saturday & Sunday.
    const weekdayRuns = computeNextScheduleRunDates(
      { ...DEFAULT_VALUE, cronExpr: "0 8 * * 1-5", timezone: "UTC" },
      { now: new Date("2026-12-18T07:00:00Z"), count: 3 }
    );
    expect(weekdayRuns.map(date => date.toISOString())).toEqual([
      "2026-12-18T08:00:00.000Z",
      "2026-12-21T08:00:00.000Z",
      "2026-12-22T08:00:00.000Z",
    ]);

    // America/Sao_Paulo (UTC-3): 08:00 local is 11:00 UTC.
    const brtValue: ScheduleValue = {
      ...DEFAULT_VALUE,
      days: [...ALL_WEEKDAYS],
      cronExpr: "0 8 * * *",
      timezone: "America/Sao_Paulo",
    };
    const brtDates = computeNextScheduleRunDates(brtValue, {
      now: new Date("2026-12-17T10:00:00Z"),
      count: 3,
    });
    expect(brtDates.map(date => date.toISOString())).toEqual([
      "2026-12-17T11:00:00.000Z",
      "2026-12-18T11:00:00.000Z",
      "2026-12-19T11:00:00.000Z",
    ]);
    const brtLabels = computeNextScheduleRuns(brtValue, {
      now: new Date("2026-12-17T10:00:00Z"),
      count: 3,
    });
    expect(brtLabels).toHaveLength(3);
    expect(brtLabels[0]).toContain("08:00");

    // Asia/Tokyo (UTC+9): 09:00 JST on Dec 18 is 00:00 UTC on Dec 18.
    const tokyoDates = computeNextScheduleRunDates(
      {
        ...DEFAULT_VALUE,
        days: [...ALL_WEEKDAYS],
        time: "09:00",
        cronExpr: "0 9 * * *",
        timezone: "Asia/Tokyo",
      },
      { now: new Date("2026-12-17T23:00:00Z"), count: 1 }
    );
    expect(tokyoDates[0]?.toISOString()).toBe("2026-12-18T00:00:00.000Z");

    // DST spring-forward in America/New_York (2026-03-08 02:30 does not exist):
    const dstDates = computeNextScheduleRunDates(
      {
        ...DEFAULT_VALUE,
        days: [...ALL_WEEKDAYS],
        time: "02:30",
        cronExpr: "30 2 * * *",
        timezone: "America/New_York",
      },
      { now: new Date("2026-03-08T05:00:00Z"), count: 1 }
    );
    expect(dstDates[0]?.toISOString()).toBe("2026-03-09T06:30:00.000Z");
  });

  it("Should compute next runs for Every and Once modes and enforce expiresAt", () => {
    const everyRuns = computeNextScheduleRunDates(
      {
        ...DEFAULT_VALUE,
        mode: "every",
        interval: "2h",
        expiresAt: new Date("2026-12-17T19:30:00Z"),
      },
      { now: ANCHOR_NOW, count: 3 }
    );
    expect(everyRuns.map(date => date.toISOString())).toEqual([
      "2026-12-17T17:00:00.000Z",
      "2026-12-17T19:00:00.000Z",
    ]);

    const onceAt = new Date("2026-12-18T12:00:00Z");
    expect(
      computeNextScheduleRunDates({ ...DEFAULT_VALUE, mode: "at", onceAt }, { now: ANCHOR_NOW })
    ).toEqual([onceAt]);
  });

  it("Should format plain-language descriptions for every mode", () => {
    expect(describeSchedule(DEFAULT_VALUE)).toBe("Weekdays at 08:00");
    expect(describeSchedule({ ...DEFAULT_VALUE, cronExpr: "*/15 * * * *" })).toBe(
      "Cron */15 * * * *"
    );
    expect(describeSchedule({ ...DEFAULT_VALUE, cronExpr: "bad" })).toBe("Invalid cron expression");
    expect(describeSchedule({ ...DEFAULT_VALUE, mode: "every", interval: "30m" })).toBe(
      "Every 30 minutes"
    );
    expect(describeSchedule({ ...DEFAULT_VALUE, mode: "every", interval: "1h" })).toBe(
      "Every hour"
    );
    expect(describeSchedule({ ...DEFAULT_VALUE, mode: "every", interval: "2d" })).toBe(
      "Every 2 days"
    );
    expect(describeSchedule({ ...DEFAULT_VALUE, mode: "at", onceAt: null })).toBe(
      "Pick a date and time"
    );
  });
});

describe("SchedulePicker", () => {
  it("Should edit weekdays, time, and raw cron with round-trip sync in Repeats mode", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    expect(screen.getByText("Weekdays at 08:00 · Next runs")).toBeInTheDocument();
    const nextRunsList = screen.getByRole("list");
    expect(within(nextRunsList).getAllByRole("listitem")).toHaveLength(3);

    await user.click(screen.getByRole("button", { name: "Daily" }));
    expect(screen.getByText("Every day at 08:00 · Next runs")).toBeInTheDocument();
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ cronExpr: "0 8 * * *", days: [...ALL_WEEKDAYS] })
    );

    await user.click(screen.getByRole("button", { name: "Edit cron expression" }));
    const cronInput = screen.getByRole("textbox", { name: "Cron expression" });
    await user.clear(cronInput);
    await user.type(cronInput, "30 9 * * 2,3");

    expect(screen.getByText("Tue & Wed at 09:30 · Next runs")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Tuesday" })).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Wednesday" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(screen.getByRole("button", { name: "Monday" })).toHaveAttribute("aria-pressed", "false");

    await user.clear(cronInput);
    await user.type(cronInput, "invalid");
    expect(screen.getByRole("alert")).toHaveTextContent(/Expected 5 valid cron fields/);
  });

  it("Should update interval value and unit in Every mode", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    await user.click(screen.getByRole("button", { name: "Every" }));
    expect(screen.getByText("Every 30 minutes · Next runs")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "2h" }));
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ interval: "2h" }));
    expect(screen.getByText("Every 2 hours · Next runs")).toBeInTheDocument();

    await user.click(screen.getByRole("combobox", { name: "Interval unit" }));
    await user.click(await screen.findByRole("option", { name: "days" }));
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ interval: "2d" }));
    expect(screen.getByText("Every 2 days · Next runs")).toBeInTheDocument();
  });

  it("Should name the chosen interval unit in the interface language", () => {
    render(
      <LocaleProvider locale="pt-BR">
        <Harness initial={{ ...DEFAULT_VALUE, mode: "every", interval: "2h" }} />
      </LocaleProvider>
    );

    expect(screen.getByRole("combobox", { name: "Unidade do intervalo" })).toHaveTextContent(
      "horas"
    );
  });

  it("Should pick and clear a one-time schedule preset in Once mode", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    await user.click(screen.getByRole("button", { name: "Once" }));
    expect(screen.getByText("Pick a date to preview run time")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /Pick a date and time/ }));
    expect(await screen.findByRole("button", { name: "In 1 hour" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Today 17:00" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Tomorrow 09:00" }));

    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ mode: "at", onceAt: expect.any(Date) })
    );
    await user.click(screen.getByRole("button", { name: "Clear date and time" }));
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ onceAt: null }));
  });

  it("Should recompute Next 3 runs when switching IANA timezone", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness onChange={onChange} />);

    await user.click(screen.getByRole("combobox", { name: "Time zone" }));
    await user.click(await screen.findByRole("option", { name: "America/Sao_Paulo" }));

    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ timezone: "America/Sao_Paulo" })
    );
    const items = within(screen.getByRole("list")).getAllByRole("listitem");
    expect(items).toHaveLength(3);
    expect(items[0]?.textContent).toContain("08:00");
  });

  it("Should expand numeric cron weekday ranges before mapping Sunday 7 to 0", () => {
    expect(parseCronExpression("0 8 * * 0-7")?.days).toEqual(ALL_WEEKDAYS);
    expect(parseCronExpression("0 8 * * 1-7")?.days).toEqual(ALL_WEEKDAYS);
    expect(parseCronExpression("0 8 * * 5-7")?.days).toEqual(["fri", "sat", "sun"]);
    expect(parseCronExpression("0 8 * * 7")?.days).toEqual(["sun"]);
    expect(parseCronExpression("0 8 * * 7-7")?.days).toEqual(["sun"]);
  });

  it("Should rewrite only the weekdays that a strict cron parser refuses", () => {
    expect(normalizeCronExpression("0 9 * * 5-7")).toBe("0 9 * * 0,5,6");
    expect(normalizeCronExpression("0 9 * * fri-sun")).toBe("0 9 * * 0,5,6");
    expect(normalizeCronExpression("0 9 * * FRI-MON")).toBe("0 9 * * 0,1,5,6");
    expect(normalizeCronExpression("0 9 1 * 7")).toBe("0 9 1 * 0");
    expect(normalizeCronExpression("0 9 * * 2,7/3")).toBe("0 9 * * 0,2,3,6");
    for (const expr of ["0 9 * * 1-5", "0 9 * * sun-sat", "0 9 * * *", "*/7 7 7 7 *", "7-5"]) {
      expect(normalizeCronExpression(expr)).toBe(expr);
    }
    expect(normalizeCronExpression("0 9 * * 8-7")).toBe("0 9 * * 8-7");
  });

  it("Should read ? as any day in the day fields", () => {
    expect(parseCronExpression("0 8 ? * 1-5")?.days).toEqual([...WORK_WEEKDAYS]);
    expect(parseCronExpression("0 8 * * ?")?.days).toEqual([...ALL_WEEKDAYS]);
    // A `?` weekday restricts nothing, so only the day of the month decides the run.
    const runs = computeNextScheduleRunDates(
      { ...DEFAULT_VALUE, cronExpr: "0 8 20 * ?" },
      { now: ANCHOR_NOW, count: 2 }
    );
    expect(runs.map(date => date.toISOString())).toEqual([
      "2026-12-20T08:00:00.000Z",
      "2027-01-20T08:00:00.000Z",
    ]);
  });
});
