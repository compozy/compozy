import * as React from "react";

import { hasKeyModifier } from "../../../lib/key-modifier";
import { parseTimeValue, resolveNowTime } from "../../../lib/time-picker";

interface UseTimePickerOptions {
  value: string;
  onChange: (next: string) => void;
  minuteStep: number;
  getNow: () => Date;
  disabled: boolean;
}

/**
 * Popover lifecycle, scroll-to-selection, and keyboard navigation for `TimePicker`.
 */
export function useTimePicker({
  value,
  onChange,
  minuteStep,
  getNow,
  disabled,
}: UseTimePickerOptions) {
  const [open, setOpen] = React.useState(false);
  if (disabled && open) setOpen(false);
  const selectedHourRef = React.useRef<HTMLButtonElement | null>(null);
  const selectedMinuteRef = React.useRef<HTMLButtonElement | null>(null);

  React.useEffect(() => {
    if (!open) return;
    const frame = requestAnimationFrame(() => {
      selectedHourRef.current?.scrollIntoView?.({ block: "center" });
      selectedMinuteRef.current?.scrollIntoView?.({ block: "center" });
    });
    return () => cancelAnimationFrame(frame);
  }, [open, value]);

  const parsed = parseTimeValue(value);

  return {
    open,
    parsed,
    selectedHourRef,
    selectedMinuteRef,
    openChange: (next: boolean) => {
      if (next && disabled) return;
      setOpen(next);
    },
    close: () => setOpen(false),
    pickHour: (hour: string) => {
      if (disabled) return;
      onChange(`${hour}:${parsed.minute}`);
    },
    pickMinute: (minute: string) => {
      if (disabled) return;
      onChange(`${parsed.hour}:${minute}`);
    },
    pickNow: () => {
      if (disabled) return;
      onChange(resolveNowTime(minuteStep, getNow()));
    },
    handleColumnKeyDown: (event: React.KeyboardEvent<HTMLDivElement>) => {
      if (hasKeyModifier(event)) return;
      if (
        event.key !== "ArrowDown" &&
        event.key !== "ArrowUp" &&
        event.key !== "Home" &&
        event.key !== "End"
      ) {
        return;
      }
      const buttons = Array.from(
        event.currentTarget.querySelectorAll<HTMLButtonElement>("button:not(:disabled)")
      );
      if (buttons.length === 0) return;
      const currentIndex = buttons.indexOf(document.activeElement as HTMLButtonElement);
      let nextIndex = 0;
      if (event.key === "Home") {
        nextIndex = 0;
      } else if (event.key === "End") {
        nextIndex = buttons.length - 1;
      } else if (event.key === "ArrowDown") {
        nextIndex = currentIndex < 0 ? 0 : (currentIndex + 1) % buttons.length;
      } else {
        nextIndex =
          currentIndex < 0
            ? buttons.length - 1
            : (currentIndex - 1 + buttons.length) % buttons.length;
      }
      event.preventDefault();
      buttons[nextIndex]?.focus();
    },
  };
}
