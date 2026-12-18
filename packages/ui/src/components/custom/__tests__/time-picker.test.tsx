import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import * as React from "react";
import { describe, expect, it, vi } from "vitest";

import {
  formatTimeValue,
  parseTimeValue,
  resolveNowTime,
  timePickerMinutes,
} from "../../../lib/time-picker";
import { TimePicker, type TimePickerProps } from "../time-picker";
import { UIProvider } from "../ui-provider";

function Harness(props: Partial<TimePickerProps> & { initial?: string }) {
  const [value, setValue] = React.useState(props.initial ?? "08:00");
  return (
    <UIProvider>
      <TimePicker
        aria-label="Start time"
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

describe("time-picker helpers", () => {
  it("Should parse and format valid 24-hour clock strings", () => {
    expect(parseTimeValue("08:30")).toEqual({
      hour: "08",
      minute: "30",
      hourNumber: 8,
      minuteNumber: 30,
      valid: true,
    });
    expect(parseTimeValue("9:05")).toMatchObject({ hour: "09", minute: "05", valid: true });
    expect(parseTimeValue("25:00").valid).toBe(false);
    expect(parseTimeValue("invalid").valid).toBe(false);
    expect(formatTimeValue(8, 5)).toBe("08:05");
  });

  it("Should generate minute options for custom steps and include off-step values", () => {
    expect(timePickerMinutes(5)).toHaveLength(12);
    expect(timePickerMinutes(15)).toEqual(["00", "15", "30", "45"]);
    expect(timePickerMinutes(15, "17")).toEqual(["00", "15", "17", "30", "45"]);
  });

  it("Should resolve Now rounded to the configured minuteStep including midnight wrap", () => {
    expect(resolveNowTime(5, new Date(2026, 11, 17, 17, 32))).toBe("17:30");
    expect(resolveNowTime(5, new Date(2026, 11, 17, 23, 59))).toBe("00:00");
    expect(resolveNowTime(1, new Date(2026, 11, 17, 14, 17))).toBe("14:17");
  });
});

describe("TimePicker", () => {
  it("Should render without native time inputs and pick hour and minute via popover", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const { container } = render(<Harness initial="08:00" onChange={onChange} />);

    expect(container.querySelector('input[type="time"]')).toBeNull();
    const trigger = screen.getByRole("button", { name: "Start time" });
    expect(trigger).toHaveTextContent("08:00");

    await user.click(trigger);
    const hours = await screen.findByRole("group", { name: "Hour" });
    const minutes = screen.getByRole("group", { name: "Min" });

    expect(within(hours).getByRole("button", { name: "08" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
    expect(within(minutes).getByRole("button", { name: "00" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );

    await user.click(within(hours).getByRole("button", { name: "14" }));
    expect(onChange).toHaveBeenLastCalledWith("14:00");

    await user.click(within(minutes).getByRole("button", { name: "45" }));
    expect(onChange).toHaveBeenLastCalledWith("14:45");
    expect(trigger).toHaveTextContent("14:45");

    await user.click(screen.getByRole("button", { name: "Done" }));
    await waitFor(() => expect(screen.queryByRole("group", { name: "Hour" })).toBeNull());
  });

  it("Should support custom minuteStep and include off-step values as pressed", async () => {
    const user = userEvent.setup();
    render(<Harness initial="08:17" minuteStep={15} />);

    await user.click(screen.getByRole("button", { name: "Start time" }));
    const minutes = await screen.findByRole("group", { name: "Min" });
    const buttons = within(minutes).getAllByRole("button");
    expect(buttons.map(button => button.textContent)).toEqual(["00", "15", "17", "30", "45"]);
    expect(within(minutes).getByRole("button", { name: "17" })).toHaveAttribute(
      "aria-pressed",
      "true"
    );
  });

  it("Should apply Now from getNow rounded to minuteStep", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(
      <Harness
        getNow={() => new Date(2026, 11, 17, 17, 32)}
        initial="08:00"
        minuteStep={5}
        onChange={onChange}
      />
    );

    await user.click(screen.getByRole("button", { name: "Start time" }));
    await user.click(await screen.findByRole("button", { name: "Now" }));
    expect(onChange).toHaveBeenLastCalledWith("17:30");
  });

  it("Should navigate hour column with arrow keys and close on Escape", async () => {
    const user = userEvent.setup();
    render(<Harness initial="08:00" />);

    await user.click(screen.getByRole("button", { name: "Start time" }));
    const hours = await screen.findByRole("group", { name: "Hour" });
    const zero = within(hours).getByRole("button", { name: "00" });
    zero.focus();
    expect(zero).toHaveFocus();

    await user.keyboard("{ArrowDown}");
    expect(within(hours).getByRole("button", { name: "01" })).toHaveFocus();

    await user.keyboard("{End}");
    expect(within(hours).getByRole("button", { name: "23" })).toHaveFocus();

    await user.keyboard("{Home}");
    expect(zero).toHaveFocus();

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("group", { name: "Hour" })).toBeNull());
  });

  it("Should close the popover when becoming disabled", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const { rerender } = render(
      <UIProvider>
        <TimePicker aria-label="Start time" onChange={onChange} value="08:00" />
      </UIProvider>
    );

    await user.click(screen.getByRole("button", { name: "Start time" }));
    expect(await screen.findByRole("group", { name: "Hour" })).toBeInTheDocument();

    rerender(
      <UIProvider>
        <TimePicker aria-label="Start time" disabled onChange={onChange} value="08:00" />
      </UIProvider>
    );
    await waitFor(() => expect(screen.queryByRole("group", { name: "Hour" })).toBeNull());
    expect(onChange).not.toHaveBeenCalled();
  });
});
