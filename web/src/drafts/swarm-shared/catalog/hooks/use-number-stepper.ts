/**
 * Number stepper keyboard and clamping helper ported from AffectUI `number-input-clean.tsx`.
 * Supports ArrowUp/Down, PageUp/PageDown (10× step), Home/End limits, and hold-to-repeat.
 */
import { useEffect, useRef, type KeyboardEvent } from "react";

export interface UseNumberStepperOptions {
  value: number;
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  onChange: (next: number) => void;
}

export function useNumberStepper({
  value,
  min = -Infinity,
  max = Infinity,
  step = 1,
  disabled = false,
  onChange,
}: UseNumberStepperOptions) {
  const holdRef = useRef<{ timer: number } | null>(null);
  const safeStep = step > 0 ? step : 1;

  const clamp = (raw: number) => Math.max(min, Math.min(max, raw));

  const nudge = (dir: 1 | -1, multiplier = 1) => {
    if (disabled) return;
    const next = clamp(value + dir * safeStep * multiplier);
    if (next !== value) onChange(next);
  };

  const stopHold = () => {
    if (holdRef.current) {
      window.clearTimeout(holdRef.current.timer);
      holdRef.current = null;
    }
  };

  const startHold = (dir: 1 | -1) => {
    if (disabled) return;
    nudge(dir);
    stopHold();
    let current = clamp(value + dir * safeStep);
    const tick = (delay: number) => {
      holdRef.current = {
        timer: window.setTimeout(() => {
          const next = clamp(current + dir * safeStep);
          if (next === current) {
            stopHold();
            return;
          }
          current = next;
          onChange(next);
          tick(75);
        }, delay),
      };
    };
    tick(340);
  };

  useEffect(() => stopHold, []);

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (disabled) return;
    if (event.key === "ArrowUp") {
      event.preventDefault();
      nudge(1);
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      nudge(-1);
    } else if (event.key === "PageUp") {
      event.preventDefault();
      nudge(1, 10);
    } else if (event.key === "PageDown") {
      event.preventDefault();
      nudge(-1, 10);
    } else if (event.key === "Home" && Number.isFinite(min)) {
      event.preventDefault();
      onChange(min);
    } else if (event.key === "End" && Number.isFinite(max)) {
      event.preventDefault();
      onChange(max);
    }
  };

  return {
    atMin: value <= min,
    atMax: value >= max,
    nudge,
    startHold,
    stopHold,
    handleKeyDown,
  };
}
