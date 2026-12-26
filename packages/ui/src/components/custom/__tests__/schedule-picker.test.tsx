import { LocaleProvider } from "@compozy/i18n/react";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import * as React from "react";
import { describe, expect, it, vi } from "vitest";

import { ALL_WEEKDAYS, WORK_WEEKDAYS } from "../../../lib/active-days";
import { parseCronFields } from "../../../lib/schedule-cron";
import { computeNextCronRuns } from "../../../lib/schedule-cron-runs";
import {
  buildCronExpression,
  computeNextScheduleRunDates,
  computeNextScheduleRuns,
  describeSchedule,
  formatScheduleInterval,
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
    expect(parseCronExpression("0 8 * * SUN")).toEqual({
      days: ["sun"],
      time: "08:00",
      isSimple: true,
    });
    expect(parseCronExpression("*/15 * * * *")).toBeNull();
    expect(validateCronExpression("*/15 * * * *")).toBeNull();
    expect(validateCronExpression("not a cron")).not.toBeNull();
  });

  // TestScheduleSpecCronGrammar in internal/automation/model has the same two lists.
  it.each([
    "0 8 * * MON-FRI",
    "0 8 1 JAN,jul ?",
    "0 8 ? * 1-5",
    "5/15 * * * *",
    "*/15 9-17 * * *",
    "0 8 1,,15 * *",
    "0 8 * * 0-6",
  ])("Should accept the cron form %s, as the daemon does", expr => {
    expect(parseCronFields(expr)).not.toBeNull();
    expect(validateCronExpression(expr)).toBeNull();
  });

  it.each([
    "0 8 * * 7",
    "0 8 * * 1-7",
    "0 8 * * FRI-MON",
    "0 8 * * MONDAY",
    "60 8 * * *",
    "0 24 * * *",
    "0 8 0 * *",
    "0 8 * 13 *",
    "*/0 * * * *",
    "1-2-3 * * * *",
    "1.5 * * * *",
    "0 8 * *",
    "@daily",
  ])("Should refuse the cron form %s, as the daemon does", expr => {
    expect(parseCronFields(expr)).toBeNull();
    expect(validateCronExpression(expr)).not.toBeNull();
  });

  it("Should read names, open fields, and open steps as the daemon does", () => {
    expect(parseCronFields("5/15 * * * *")?.minutes).toEqual([5, 20, 35, 50]);
    expect(parseCronExpression("0 8 ? * MON-FRI")).toEqual({
      days: [...WORK_WEEKDAYS],
      time: "08:00",
      isSimple: true,
    });
    expect(parseCronFields("0 8 ? * 1")).toMatchObject({ domWildcard: true, dowWildcard: false });
    // An open field with a step selects days, so it is not open.
    expect(parseCronFields("0 8 */2 * *")).toMatchObject({ domWildcard: false, dowWildcard: true });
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

  // Match the daemon policy for repeated hours as well as the underlying cron search.
  it.each([
    {
      name: "a fixed hour that occurs two times",
      expr: "30 1 * * *",
      timeZone: "America/New_York",
      now: "2026-11-01T04:00:00Z",
      runs: ["2026-11-01T05:30:00Z", "2026-11-02T06:30:00Z", "2026-11-03T06:30:00Z"],
    },
    {
      name: "a fixed hour when the preview starts after its first occurrence",
      expr: "30 1 * * *",
      timeZone: "America/New_York",
      now: "2026-11-01T05:45:00Z",
      runs: ["2026-11-02T06:30:00Z", "2026-11-03T06:30:00Z", "2026-11-04T06:30:00Z"],
    },
    {
      name: "a wildcard hour when the clock moves back",
      expr: "30 * * * *",
      timeZone: "America/New_York",
      now: "2026-11-01T05:00:00Z",
      runs: ["2026-11-01T05:30:00Z", "2026-11-01T06:30:00Z", "2026-11-01T07:30:00Z"],
    },
    {
      name: "a local hour that does not exist",
      expr: "30 2 * * *",
      timeZone: "America/New_York",
      now: "2026-03-07T12:00:00Z",
      runs: ["2026-03-09T06:30:00Z", "2026-03-10T06:30:00Z", "2026-03-11T06:30:00Z"],
    },
    {
      name: "a day without midnight",
      expr: "0 9 * * 5",
      timeZone: "Africa/Cairo",
      now: "2026-04-20T00:00:00Z",
      runs: ["2026-05-01T06:00:00Z", "2026-05-08T06:00:00Z", "2026-05-15T06:00:00Z"],
    },
    {
      name: "a zone with a half-hour offset",
      expr: "0 9 * * MON-FRI",
      timeZone: "Asia/Kolkata",
      now: "2026-12-18T07:00:00Z",
      runs: ["2026-12-21T03:30:00Z", "2026-12-22T03:30:00Z", "2026-12-23T03:30:00Z"],
    },
    {
      name: "a day of the month or a weekday",
      expr: "0 9 13 * 5",
      timeZone: "UTC",
      now: "2026-12-01T00:00:00Z",
      runs: ["2026-12-04T09:00:00Z", "2026-12-11T09:00:00Z", "2026-12-13T09:00:00Z"],
    },
    {
      name: "a leap day",
      expr: "0 0 29 2 *",
      timeZone: "UTC",
      now: "2026-12-01T00:00:00Z",
      runs: ["2028-02-29T00:00:00Z", "2032-02-29T00:00:00Z", "2036-02-29T00:00:00Z"],
    },
    {
      name: "a date that never occurs",
      expr: "0 0 31 2 *",
      timeZone: "UTC",
      now: "2026-12-01T00:00:00Z",
      runs: [],
    },
  ])("Should run at the times of the daemon for $name", ({ expr, timeZone, now, runs }) => {
    expect(computeNextCronRuns(expr, { count: 3, now: new Date(now), timeZone })).toEqual(
      runs.map(run => new Date(run))
    );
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

  it("Should retain a custom cron when changing the time zone until the user replaces it", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const cronExpr = "*/15 * * * *";
    render(
      <Harness
        initial={{ ...DEFAULT_VALUE, cronExpr, timezone: "US/Eastern" }}
        onChange={onChange}
      />
    );
    expect(screen.getByRole("combobox", { name: "Time zone" })).toHaveTextContent("US/Eastern");
    expect(screen.getByRole("textbox", { name: "Cron expression" })).toHaveValue(cronExpr);
    expect(screen.queryByRole("button", { name: "Weekdays" })).not.toBeInTheDocument();
    await user.click(screen.getByRole("combobox", { name: "Time zone" }));
    await user.click(await screen.findByRole("option", { name: "Pacific/Auckland" }));
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ cronExpr, timezone: "Pacific/Auckland" })
    );
    await user.click(screen.getByRole("button", { name: "Replace with weekdays at 08:00" }));
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ cronExpr: "0 8 * * 1-5", days: [...WORK_WEEKDAYS], time: "08:00" })
    );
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
