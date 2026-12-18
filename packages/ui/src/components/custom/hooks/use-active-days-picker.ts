import * as React from "react";

import { normalizeWeekdays, type Weekday } from "../../../lib/active-days";

interface UseActiveDaysPickerOptions {
  value: readonly Weekday[];
  onChange: (next: Weekday[]) => void;
  minSelected: number;
  disabled: boolean;
  onLastDayBlocked?: (day: Weekday) => void;
}

/**
 * Selection state, canonical ordering, and `minSelected` guard for `ActiveDaysPicker`.
 */
export function useActiveDaysPicker({
  value,
  onChange,
  minSelected,
  disabled,
  onLastDayBlocked,
}: UseActiveDaysPickerOptions) {
  const [blocked, setBlocked] = React.useState(false);
  const normalized = normalizeWeekdays(value);
  const selectedSet = new Set<Weekday>(normalized);
  const safeMin = Math.max(0, Math.min(7, Math.floor(minSelected)));

  return {
    blocked,
    normalized,
    selectedSet,
    toggleDay: (day: Weekday) => {
      if (disabled) return;
      if (selectedSet.has(day)) {
        if (normalized.length <= safeMin) {
          setBlocked(true);
          onLastDayBlocked?.(day);
          return;
        }
        setBlocked(false);
        onChange(normalized.filter(item => item !== day));
        return;
      }
      setBlocked(false);
      onChange(normalizeWeekdays([...normalized, day]));
    },
    applyPreset: (days: readonly Weekday[]) => {
      if (disabled) return;
      const next = normalizeWeekdays(days);
      if (next.length < safeMin) {
        setBlocked(true);
        return;
      }
      setBlocked(false);
      onChange(next);
    },
  };
}
