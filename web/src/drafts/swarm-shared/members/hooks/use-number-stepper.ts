/**
 * Interaction hook for `NumberStepper` ported from AffectUI `number-input-clean.tsx`:
 * - Hold `-` / `+` to repeat (400 ms pause, accelerating down to 40 ms, stops at bounds)
 * - Keyboard spinbutton navigation: ArrowUp, ArrowDown, PageUp, PageDown, Home, End, Enter, Escape
 * - Transform + opacity roll animation on step (honors reduced motion; no `filter: blur`)
 */
import { useReducedMotionConfig } from "motion/react";
import { useEffect, useRef, useState, type KeyboardEvent } from "react";

import {
  computeNudgedValue,
  formatStepNumber,
  parseNumberDraft,
  readSeparators,
  roundToStep,
  sanitizeNumberDraft,
} from "../number-stepper-model";

export interface UseNumberStepperOptions {
  value: number | null;
  onValueChange?: (next: number | null) => void;
  min?: number;
  max?: number;
  step?: number;
  largeStep?: number;
  formatOptions?: Intl.NumberFormatOptions;
  disabled?: boolean;
  readOnly?: boolean;
  /** When true, typing out-of-range numbers commits raw value so range errors can display. */
  allowOutOfRangeDraft?: boolean;
}

function animateStepRoll(el: HTMLInputElement | null, dir: 1 | -1, reduced: boolean) {
  if (reduced || !el || typeof el.animate !== "function") return;
  el.animate(
    [
      { transform: `translateY(${dir * 4}px)`, opacity: 0.4 },
      { transform: "translateY(0px)", opacity: 1 },
    ],
    { duration: 180, easing: "cubic-bezier(0.22, 1, 0.36, 1)" }
  );
}

export function useNumberStepper({
  value,
  onValueChange,
  min,
  max,
  step = 1,
  largeStep,
  formatOptions,
  disabled = false,
  readOnly = false,
  allowOutOfRangeDraft = false,
}: UseNumberStepperOptions) {
  const reduced = useReducedMotionConfig() ?? false;
  const inputRef = useRef<HTMLInputElement | null>(null);
  const holdRef = useRef<{ timer: number; dir: 1 | -1 } | null>(null);
  const nudgeRef = useRef<(dir: 1 | -1, by?: number) => void>(() => undefined);

  const [draft, setDraft] = useState<string | null>(null);

  const num = value != null && Number.isFinite(value) ? value : null;
  const stepSize = step > 0 && Number.isFinite(step) ? step : 1;
  const bigStep = largeStep && largeStep > 0 ? largeStep : stepSize * 10;
  const lo = min ?? Number.NEGATIVE_INFINITY;
  const hi = max ?? Number.POSITIVE_INFINITY;
  const marks = readSeparators(formatOptions);

  const shown = draft ?? (num === null ? "" : formatStepNumber(num, formatOptions));
  const atMin = num !== null && num <= lo;
  const atMax = num !== null && num >= hi;

  const stopHold = () => {
    if (holdRef.current) {
      window.clearTimeout(holdRef.current.timer);
      holdRef.current = null;
    }
  };

  const commitValue = (next: number | null) => {
    if (next !== num) onValueChange?.(next);
  };

  const commitDraft = () => {
    if (draft === null) return;
    const parsed = parseNumberDraft(draft, marks);
    setDraft(null);
    if (parsed === null) {
      commitValue(null);
      return;
    }
    if (!Number.isFinite(parsed)) return;
    const rounded = roundToStep(parsed, stepSize);
    if (allowOutOfRangeDraft) {
      commitValue(rounded);
      return;
    }
    commitValue(Math.min(hi, Math.max(lo, rounded)));
  };

  const nudge = (dir: 1 | -1, by = stepSize) => {
    if (disabled || readOnly) return;
    const typed = draft !== null ? parseNumberDraft(draft, marks) : num;
    const base = typed !== null && Number.isFinite(typed) ? typed : null;
    const next = computeNudgedValue({ current: base, dir, by, step: stepSize, min, max });
    setDraft(null);
    if (next === base) {
      if (draft !== null) commitValue(next);
      return;
    }
    commitValue(next);
    animateStepRoll(inputRef.current, dir, reduced);
  };

  useEffect(() => {
    nudgeRef.current = nudge;
  });

  useEffect(() => stopHold, []);

  useEffect(() => {
    if (holdRef.current && ((holdRef.current.dir > 0 && atMax) || (holdRef.current.dir < 0 && atMin))) {
      stopHold();
    }
  }, [atMax, atMin]);

  const startHold = (dir: 1 | -1) => {
    stopHold();
    nudgeRef.current(dir);
    const schedule = (delay: number) => {
      holdRef.current = {
        dir,
        timer: window.setTimeout(() => {
          nudgeRef.current(dir);
          schedule(delay >= 400 ? 120 : Math.max(40, Math.round(delay * 0.9)));
        }, delay),
      };
    };
    schedule(400);
  };

  const handleInputChange = (raw: string) => {
    setDraft(sanitizeNumberDraft(raw));
  };

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.defaultPrevented || event.nativeEvent.isComposing || readOnly) return;
    if (event.key === "ArrowUp") {
      event.preventDefault();
      nudge(1);
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      nudge(-1);
    } else if (event.key === "PageUp") {
      event.preventDefault();
      nudge(1, bigStep);
    } else if (event.key === "PageDown") {
      event.preventDefault();
      nudge(-1, bigStep);
    } else if (event.key === "Home" && Number.isFinite(lo)) {
      event.preventDefault();
      setDraft(null);
      commitValue(lo);
      animateStepRoll(inputRef.current, -1, reduced);
    } else if (event.key === "End" && Number.isFinite(hi)) {
      event.preventDefault();
      setDraft(null);
      commitValue(hi);
      animateStepRoll(inputRef.current, 1, reduced);
    } else if (event.key === "Enter") {
      commitDraft();
    } else if (event.key === "Escape" && draft !== null) {
      event.preventDefault();
      setDraft(null);
    }
  };

  return {
    inputRef,
    num,
    shown,
    atMin,
    atMax,
    marks,
    stepSize,
    lo,
    hi,
    startHold,
    stopHold,
    nudge,
    commitDraft,
    handleInputChange,
    handleKeyDown,
  };
}
