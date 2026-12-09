/**
 * Stepper number input ported from AffectUI `number-input-clean.tsx` onto CompozyOS tokens.
 * Supports − / + buttons with hold-to-repeat, ArrowUp/Down, PageUp/Down, Home/End, and unit.
 */
import { Minus, Plus } from "@compozy/ui/icons";

import { cn } from "@compozy/ui";

import { useNumberStepper } from "./hooks/use-number-stepper";

export interface NumberStepperFieldProps {
  id: string;
  value: number;
  min?: number;
  max?: number;
  step?: number;
  unit?: string;
  invalid?: boolean;
  disabled?: boolean;
  onChange: (next: number) => void;
}

export function NumberStepperField({
  id,
  value,
  min,
  max,
  step = 1,
  unit,
  invalid = false,
  disabled = false,
  onChange,
}: NumberStepperFieldProps) {
  const stepper = useNumberStepper({ value, min, max, step, disabled, onChange });

  return (
    <div
      className={cn(
        "flex h-input items-center overflow-hidden rounded-md border bg-canvas transition-colors duration-fast ease-out focus-within:border-line-focus",
        invalid ? "border-destructive" : "border-line hover:border-line-strong",
        disabled && "bg-sunken"
      )}
    >
      <input
        aria-invalid={invalid || undefined}
        className="h-full min-w-0 flex-1 bg-transparent px-3 text-small-body text-fg tabular-nums outline-none"
        disabled={disabled}
        id={id}
        inputMode="numeric"
        onChange={event => {
          const parsed = Number(event.target.value);
          if (Number.isFinite(parsed)) onChange(parsed);
        }}
        onKeyDown={stepper.handleKeyDown}
        type="text"
        value={String(value)}
      />
      {unit ? (
        <span className="shrink-0 pr-2.5 text-micro text-subtle select-none">{unit}</span>
      ) : null}
      <div className="flex h-full shrink-0 items-center border-l border-line">
        <button
          aria-label="Decrease value"
          className="flex h-full w-7 items-center justify-center text-muted-foreground outline-none transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-inset disabled:pointer-events-none disabled:text-disabled"
          disabled={disabled || stepper.atMin}
          onPointerCancel={stepper.stopHold}
          onPointerDown={() => stepper.startHold(-1)}
          onPointerLeave={stepper.stopHold}
          onPointerUp={stepper.stopHold}
          type="button"
        >
          <Minus aria-hidden="true" className="size-3.5" />
        </button>
        <button
          aria-label="Increase value"
          className="flex h-full w-7 items-center justify-center border-l border-line text-muted-foreground outline-none transition-colors hover:bg-surface-2 hover:text-fg focus-visible:shadow-focus-inset disabled:pointer-events-none disabled:text-disabled"
          disabled={disabled || stepper.atMax}
          onPointerCancel={stepper.stopHold}
          onPointerDown={() => stepper.startHold(1)}
          onPointerLeave={stepper.stopHold}
          onPointerUp={stepper.stopHold}
          type="button"
        >
          <Plus aria-hidden="true" className="size-3.5" />
        </button>
      </div>
    </div>
  );
}
