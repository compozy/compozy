/**
 * Number stepper input ported from AffectUI `number-input-clean.tsx` onto CompozyOS tokens
 * and `@compozy/ui/icons`. Supports unit labels, hold-to-repeat `-` / `+`, Arrow/Page/Home/End
 * spinbutton keyboard controls, locale formatting, and inline error-in-place without layout shift.
 */
import { Minus, Plus } from "@compozy/ui/icons";
import { useId, type ReactNode } from "react";

import { cn } from "@compozy/ui";

import { useNumberStepper } from "./hooks/use-number-stepper";

export interface NumberStepperProps {
  id?: string;
  label: ReactNode;
  value: number | null;
  onValueChange: (next: number | null) => void;
  min?: number;
  max?: number;
  step?: number;
  largeStep?: number;
  unit?: string;
  placeholder?: string;
  hint?: ReactNode;
  error?: ReactNode;
  optionalLabel?: string;
  allowOutOfRangeDraft?: boolean;
  testId?: string;
  className?: string;
}

function StepButton({
  dir,
  inputId,
  blocked,
  onStartHold,
  onStopHold,
  onKeyboardStep,
}: {
  dir: 1 | -1;
  inputId: string;
  blocked: boolean;
  onStartHold: (dir: 1 | -1) => void;
  onStopHold: () => void;
  onKeyboardStep: (dir: 1 | -1) => void;
}) {
  return (
    <button
      aria-controls={inputId}
      aria-disabled={blocked || undefined}
      aria-label={dir > 0 ? "Increase" : "Decrease"}
      className={cn(
        "grid size-6 shrink-0 place-items-center rounded-xxs text-muted-foreground outline-none",
        "transition-colors duration-fast ease-out motion-reduce:transition-none",
        "focus-visible:shadow-focus-ring",
        blocked
          ? "cursor-default opacity-35"
          : "hover:bg-surface-2 hover:text-fg-strong active:scale-95"
      )}
      onClick={event => {
        if (event.detail === 0 && !blocked) onKeyboardStep(dir);
      }}
      onContextMenu={event => event.preventDefault()}
      onPointerCancel={onStopHold}
      onPointerDown={event => {
        if (event.button !== 0) return;
        event.preventDefault();
        if (!blocked) onStartHold(dir);
      }}
      onPointerLeave={onStopHold}
      onPointerUp={onStopHold}
      tabIndex={-1}
      type="button"
    >
      {dir > 0 ? (
        <Plus aria-hidden="true" className="size-3.5" />
      ) : (
        <Minus aria-hidden="true" className="size-3.5" />
      )}
    </button>
  );
}

/** Mobile keyboard hint: negatives need text, fractions need decimals, else digits only. */
function inputModeFor(
  lo: number,
  stepSize: number,
  hasDecimals: boolean
): "text" | "decimal" | "numeric" {
  if (lo < 0) return "text";
  if (!Number.isInteger(stepSize) || hasDecimals) return "decimal";
  return "numeric";
}

function finiteOrUndefined(value: number): number | undefined {
  return Number.isFinite(value) ? value : undefined;
}

/** Spinbutton value attributes; unbounded limits and an empty draft stay unset. */
function spinbuttonAria(num: number | null, shown: string, lo: number, hi: number, unit?: string) {
  const unitSuffix = unit ? ` ${unit}` : "";
  return {
    "aria-valuemax": finiteOrUndefined(hi),
    "aria-valuemin": finiteOrUndefined(lo),
    "aria-valuenow": num ?? undefined,
    "aria-valuetext": num === null ? undefined : `${shown}${unitSuffix}`,
  };
}

/** Field label with the optional marker on the right. */
function StepperLabel({
  inputId,
  label,
  optionalLabel,
}: {
  inputId: string;
  label: ReactNode;
  optionalLabel?: string;
}) {
  return (
    <div className="flex items-baseline justify-between gap-2">
      <label className="text-form-label font-medium text-fg-strong" htmlFor={inputId}>
        {label}
      </label>
      {optionalLabel ? <span className="text-micro text-subtle">{optionalLabel}</span> : null}
    </div>
  );
}

function StepperMessage({
  id,
  invalid,
  testId,
  children,
}: {
  id: string;
  invalid: boolean;
  testId?: string;
  children: ReactNode;
}) {
  return (
    <p
      aria-live={invalid ? "polite" : undefined}
      className={cn(
        "m-0 text-form-hint leading-snug whitespace-normal",
        invalid ? "text-destructive" : "text-muted-foreground"
      )}
      data-testid={testId ? `${testId}-message` : undefined}
      id={id}
    >
      {children}
    </p>
  );
}

export function NumberStepper({
  id,
  label,
  value,
  onValueChange,
  min,
  max,
  step = 1,
  largeStep,
  unit,
  placeholder = "",
  hint,
  error,
  optionalLabel,
  allowOutOfRangeDraft = false,
  testId,
  className,
}: NumberStepperProps) {
  const autoId = useId();
  const inputId = id ?? `${autoId}-input`;
  const messageId = `${autoId}-message`;

  const {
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
  } = useNumberStepper({
    value,
    onValueChange,
    min,
    max,
    step,
    largeStep,
    allowOutOfRangeDraft,
  });

  const invalid = Boolean(error);
  const message = error ?? hint ?? null;
  const displayWidthCh = Math.max(2, (shown || placeholder).length);

  return (
    <div
      className={cn("flex min-w-0 flex-col gap-1.5", className)}
      data-invalid={invalid || undefined}
      data-slot="swarm-number-stepper"
    >
      <StepperLabel inputId={inputId} label={label} optionalLabel={optionalLabel} />

      <div
        className={cn(
          "flex h-9 min-w-0 cursor-text items-center gap-1.5 rounded-md border bg-canvas px-2.5 pr-1.5",
          "transition-colors duration-fast ease-out motion-reduce:transition-none",
          invalid
            ? "border-destructive focus-within:shadow-destructive-inset"
            : "border-line hover:border-line-strong focus-within:border-line-strong focus-within:shadow-focus-ring"
        )}
        onPointerDown={event => {
          const target = event.target as HTMLElement;
          if (target === inputRef.current || target.closest("button")) return;
          event.preventDefault();
          inputRef.current?.focus();
        }}
      >
        <input
          aria-describedby={message ? messageId : undefined}
          aria-invalid={invalid || undefined}
          {...spinbuttonAria(num, shown, lo, hi, unit)}
          autoComplete="off"
          autoCorrect="off"
          className="h-full min-w-4 max-w-full bg-transparent text-form-input font-medium text-fg-strong tabular-nums outline-none placeholder:font-normal placeholder:text-subtle"
          data-testid={testId}
          id={inputId}
          inputMode={inputModeFor(lo, stepSize, marks.decimals)}
          onBlur={commitDraft}
          onChange={event => handleInputChange(event.target.value)}
          onKeyDown={handleKeyDown}
          placeholder={placeholder || undefined}
          ref={inputRef}
          role="spinbutton"
          spellCheck={false}
          style={{ width: `calc(${displayWidthCh}ch + 4px)` }}
          type="text"
          value={shown}
        />

        {unit ? (
          <span className="truncate text-form-input text-muted-foreground select-none">{unit}</span>
        ) : null}

        <span className="ml-auto flex shrink-0 items-center gap-0.5 pl-1">
          <StepButton
            blocked={atMin}
            dir={-1}
            inputId={inputId}
            onKeyboardStep={nudge}
            onStartHold={startHold}
            onStopHold={stopHold}
          />
          <StepButton
            blocked={atMax}
            dir={1}
            inputId={inputId}
            onKeyboardStep={nudge}
            onStartHold={startHold}
            onStopHold={stopHold}
          />
        </span>
      </div>

      {message ? (
        <StepperMessage id={messageId} invalid={invalid} testId={testId}>
          {message}
        </StepperMessage>
      ) : null}
    </div>
  );
}
