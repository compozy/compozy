import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import * as React from "react";
import { describe, expect, it, vi } from "vitest";

import {
  ALL_WEEKDAYS,
  WEEKEND_DAYS,
  WORK_WEEKDAYS,
  formatActiveDaysSummary,
  normalizeWeekdays,
  sameWeekdays,
  type Weekday,
} from "../../../lib/active-days";
import { ActiveDaysPicker, type ActiveDaysPickerProps } from "../active-days-picker";

function Harness(
  props: Omit<Partial<ActiveDaysPickerProps>, "value" | "onChange"> & {
    initial?: Weekday[];
    onChange?: (next: Weekday[]) => void;
  }
) {
  const [days, setDays] = React.useState<Weekday[]>(props.initial ?? [...WORK_WEEKDAYS]);
  return (
    <ActiveDaysPicker
      label="Days"
      {...props}
      onChange={next => {
        setDays(next);
        props.onChange?.(next);
      }}
      value={days}
    />
  );
}

describe("active-days helpers", () => {
  it("Should format canonical weekday combinations into natural summaries", () => {
    expect(formatActiveDaysSummary(ALL_WEEKDAYS)).toBe("Every day");
    expect(formatActiveDaysSummary(WORK_WEEKDAYS)).toBe("Weekdays");
    expect(formatActiveDaysSummary(WEEKEND_DAYS)).toBe("Weekends");
    expect(formatActiveDaysSummary(["mon"])).toBe("Monday");
    expect(formatActiveDaysSummary(["wed", "tue"])).toBe("Tue & Wed");
    expect(formatActiveDaysSummary(["fri", "mon", "wed"])).toBe("Mon, Wed, Fri");
    expect(formatActiveDaysSummary([])).toBe("No days");
  });

  it("Should normalize duplicates in mon..sun order and compare sets order-insensitively", () => {
    expect(normalizeWeekdays(["sun", "mon", "wed", "mon"])).toEqual(["mon", "wed", "sun"]);
    expect(sameWeekdays(["fri", "mon"], ["mon", "fri"])).toBe(true);
    expect(sameWeekdays(["mon", "tue"], ["mon", "wed"])).toBe(false);
  });
});

describe("ActiveDaysPicker", () => {
  it("Should preserve selected weekday tokens and custom labels when the language changes", () => {
    const original = getLocalePreference();
    const change = vi.fn();
    try {
      setLocalePreference("en");
      render(<Harness initial={["mon", "wed"]} onChange={change} />);
      const monday = screen.getByRole("button", { name: "Monday" });
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByRole("button", { name: "Segunda-feira" })).toBe(monday);
      expect(monday).toHaveAttribute("aria-pressed", "true");
      expect(screen.getByText("Seg e Qua")).toBeInTheDocument();
      expect(screen.getByText("Days")).toBeInTheDocument();
      expect(change).not.toHaveBeenCalled();
    } finally {
      act(() => {
        setLocalePreference(original);
      });
    }
  });

  it("Should toggle days in canonical mon..sun order with accurate aria-pressed state", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness initial={["tue", "wed"]} onChange={onChange} />);

    const mon = screen.getByRole("button", { name: "Monday" });
    const tue = screen.getByRole("button", { name: "Tuesday" });
    const wed = screen.getByRole("button", { name: "Wednesday" });
    expect(mon).toHaveAttribute("aria-pressed", "false");
    expect(tue).toHaveAttribute("aria-pressed", "true");
    expect(wed).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByText("Tue & Wed")).toBeInTheDocument();

    await user.click(mon);
    expect(onChange).toHaveBeenLastCalledWith(["mon", "tue", "wed"]);
    expect(mon).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByText("Mon, Tue, Wed")).toBeInTheDocument();

    await user.click(tue);
    expect(onChange).toHaveBeenLastCalledWith(["mon", "wed"]);
  });

  it("Should apply Every day, Weekdays, and Weekends presets", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness initial={["tue"]} onChange={onChange} />);

    const everyDay = screen.getByRole("button", { name: "Every day" });
    const weekdays = screen.getByRole("button", { name: "Weekdays" });
    const weekends = screen.getByRole("button", { name: "Weekends" });

    await user.click(weekends);
    expect(onChange).toHaveBeenLastCalledWith(["sat", "sun"]);
    expect(weekends).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("button", { name: "Saturday" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(screen.getByRole("button", { name: "Monday" })).toHaveAttribute("aria-pressed", "false");

    await user.click(weekdays);
    expect(onChange).toHaveBeenLastCalledWith(["mon", "tue", "wed", "thu", "fri"]);
    expect(weekdays).toHaveAttribute("aria-pressed", "true");

    await user.click(everyDay);
    expect(onChange).toHaveBeenLastCalledWith(["mon", "tue", "wed", "thu", "fri", "sat", "sun"]);
    expect(everyDay).toHaveAttribute("aria-pressed", "true");
  });

  it("Should enforce minSelected last-day guard, invoke callback, and show lastDayHint", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const onLastDayBlocked = vi.fn();
    render(
      <Harness
        initial={["wed"]}
        lastDayHint="Turn check-ins off above to pause all days."
        onChange={onChange}
        onLastDayBlocked={onLastDayBlocked}
      />
    );

    const wed = screen.getByRole("button", { name: "Wednesday" });
    await user.click(wed);

    expect(onChange).not.toHaveBeenCalled();
    expect(onLastDayBlocked).toHaveBeenCalledWith("wed");
    expect(wed).toHaveAttribute("aria-pressed", "true");
    expect(screen.getByRole("status")).toHaveTextContent(
      "Turn check-ins off above to pause all days."
    );

    await user.click(screen.getByRole("button", { name: "Friday" }));
    expect(onChange).toHaveBeenLastCalledWith(["wed", "fri"]);
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("Should allow clearing all days when minSelected is 0", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness initial={["mon"]} minSelected={0} onChange={onChange} />);

    await user.click(screen.getByRole("button", { name: "Monday" }));
    expect(onChange).toHaveBeenLastCalledWith([]);
    expect(screen.getByText("No days")).toBeInTheDocument();
  });

  it("Should ignore interactions when disabled", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Harness disabled initial={["mon", "wed"]} onChange={onChange} />);

    await user.click(screen.getByRole("button", { name: "Monday" }));
    await user.click(screen.getByRole("button", { name: "Every day" }));
    expect(onChange).not.toHaveBeenCalled();
  });
});
