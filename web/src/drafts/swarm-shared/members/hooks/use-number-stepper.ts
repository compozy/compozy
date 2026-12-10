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

type StepDir = 1 | -1;

function animateStepRoll(el: HTMLInputElement | null, dir: StepDir, reduced: boolean) {
  if (reduced || !el || typeof el.animate !== "function") return;
  el.animate(
    [
      { transform: `translateY(${dir * 4}px)`, opacity: 0.4 },
      { transform: "translateY(0px)", opacity: 1 },
    ],
    { duration: 180, easing: "cubic-bezier(0.22, 1, 0.36, 1)" }
  );
}

/** Arrow and Page keys: direction plus whether the step is the large one. */
const NUDGE_KEYS: Readonly<Record<string, { dir: StepDir; large: boolean }>> = {
  ArrowUp: { dir: 1, large: false },
  ArrowDown: { dir: -1, large: false },
  PageUp: { dir: 1, large: true },
  PageDown: { dir: -1, large: true },
};

function finiteOrNull(value: number | null | undefined): number | null {
  return value != null && Number.isFinite(value) ? value : null;
}

function stepSizes(step: number, largeStep: number | undefined) {
  const stepSize = step > 0 && Number.isFinite(step) ? step : 1;
  const bigStep = largeStep && largeStep > 0 ? largeStep : stepSize * 10;
  return { stepSize, bigStep };
}

/** Home and End jump to a finite bound; `null` when the key has no finite target. */
function boundJump(key: string, lo: number, hi: number): { value: number; dir: StepDir } | null {
  if (key === "Home" && Number.isFinite(lo)) return { value: lo, dir: -1 };
  if (key === "End" && Number.isFinite(hi)) return { value: hi, dir: 1 };
  return null;
}

/** A repeating hold stops once it reaches the bound in its direction. */
function holdReachedBound(dir: StepDir, atMin: boolean, atMax: boolean): boolean {
  return (dir > 0 && atMax) || (dir < 0 && atMin);
}

/** 400 ms first pause, then 120 ms, accelerating by 10% down to 40 ms. */
function nextHoldDelay(delay: number): number {
  return delay >= 400 ? 120 : Math.max(40, Math.round(delay * 0.9));
}

/** The value a typed draft commits: rounded to the step, clamped unless out-of-range is allowed. */
function draftCommitValue(
  parsed: number,
  stepSize: number,
  bounds: { lo: number; hi: number; allowOutOfRange: boolean }
): number {
  const rounded = roundToStep(parsed, stepSize);
  if (bounds.allowOutOfRange) return rounded;
  return Math.min(bounds.hi, Math.max(bounds.lo, rounded));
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

  const num = finiteOrNull(value);
  const { stepSize, bigStep } = stepSizes(step, largeStep);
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
    commitValue(
      draftCommitValue(parsed, stepSize, { lo, hi, allowOutOfRange: allowOutOfRangeDraft })
    );
  };

  const nudge = (dir: 1 | -1, by = stepSize) => {
    if (disabled || readOnly) return;
    const base = finiteOrNull(draft !== null ? parseNumberDraft(draft, marks) : num);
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
    if (holdRef.current && holdReachedBound(holdRef.current.dir, atMin, atMax)) stopHold();
  }, [atMax, atMin]);

  const startHold = (dir: 1 | -1) => {
    stopHold();
    nudgeRef.current(dir);
    const schedule = (delay: number) => {
      holdRef.current = {
        dir,
        timer: window.setTimeout(() => {
          nudgeRef.current(dir);
          schedule(nextHoldDelay(delay));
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
    const nudgeKey = NUDGE_KEYS[event.key];
    if (nudgeKey) {
      event.preventDefault();
      nudge(nudgeKey.dir, nudgeKey.large ? bigStep : stepSize);
      return;
    }
    const jump = boundJump(event.key, lo, hi);
    if (jump) {
      event.preventDefault();
      setDraft(null);
      commitValue(jump.value);
      animateStepRoll(inputRef.current, jump.dir, reduced);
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
