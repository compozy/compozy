"use client";

import * as m from "@compozy/i18n/messages/ui";
import { useLocale } from "@compozy/i18n/react";
import { Slider as SliderPrimitive } from "@base-ui/react/slider";
import { useReducedMotionConfig } from "motion/react";
import { useId } from "react";

import { cn } from "../lib/utils";

/**
 * shadcn `base-nova` slider, repainted onto the token ramp and the house focus
 * contract, with two corrections to the upstream snippet:
 *
 * - Thumb count follows the value's own shape. Upstream fell back to
 *   `[min, max]`, which renders a range slider for anyone passing one number.
 * - The accessible name reaches the thumb. Base UI puts `role="slider"` on the
 *   thumb, so a label left on the root names a group nobody can operate.
 */
export type SliderTone = "brand" | "neutral";

type SliderProps<Value extends number | readonly number[]> = SliderPrimitive.Root.Props<Value> & {
  /** Gives each thumb an explicit name when a range needs domain-specific language. */
  getAriaLabel?: NonNullable<SliderPrimitive.Thumb.Props["getAriaLabel"]>;
  /** Gives each thumb a spoken value (`aria-valuetext`) when the number alone does not say enough. */
  getAriaValueText?: NonNullable<SliderPrimitive.Thumb.Props["getAriaValueText"]>;
  /** Neutral (the inverted primary ink) is the default fill. Accent is reserved for a range that flags attention. */
  tone?: SliderTone;
};

function Slider<Value extends number | readonly number[] = number>({
  className,
  defaultValue,
  value,
  min = 0,
  max = 100,
  tone = "neutral",
  "aria-label": ariaLabel,
  "aria-labelledby": ariaLabelledBy,
  getAriaLabel,
  getAriaValueText,
  ...props
}: SliderProps<Value>) {
  const locale = useLocale();
  const reduced = useReducedMotionConfig();
  const resolved = value ?? defaultValue;
  const thumbCount = Array.isArray(resolved) ? resolved.length : 1;
  const thumbDescriptionId = useId();
  const thumbDescriptor = (index: number) => {
    if (thumbCount === 2)
      return index === 0 ? m.ui_minimum({}, { locale }) : m.ui_maximum({}, { locale });
    return thumbCount === 1
      ? m.ui_value_2({}, { locale })
      : m.ui_value_3({ value: index + 1 }, { locale });
  };
  const resolvedGetAriaLabel =
    getAriaLabel ??
    (ariaLabelledBy
      ? undefined
      : (index: number) =>
          thumbCount === 1
            ? (ariaLabel ?? m.ui_slider({}, { locale }))
            : `${ariaLabel ?? m.ui_slider({}, { locale })}: ${thumbDescriptor(index)}`);

  return (
    <SliderPrimitive.Root
      className={cn("data-horizontal:w-full data-vertical:h-full", className)}
      data-slot="slider"
      defaultValue={defaultValue}
      max={max}
      min={min}
      thumbAlignment="edge"
      value={value}
      {...props}
    >
      <SliderPrimitive.Control className="relative flex w-full touch-none items-center select-none data-disabled:cursor-not-allowed data-disabled:opacity-50 data-vertical:h-full data-vertical:min-h-40 data-vertical:w-auto data-vertical:flex-col">
        <SliderPrimitive.Track
          className="relative grow overflow-hidden rounded-pill bg-surface-2 select-none data-horizontal:h-1 data-horizontal:w-full data-vertical:h-full data-vertical:w-1"
          data-slot="slider-track"
        >
          <SliderPrimitive.Indicator
            className={cn(
              "select-none data-horizontal:h-full data-vertical:w-full",
              tone === "neutral" ? "bg-primary" : "bg-brand"
            )}
            data-slot="slider-range"
            data-tone={tone}
          />
        </SliderPrimitive.Track>
        {Array.from({ length: thumbCount }, (_, index) => (
          <span className="contents" key={index}>
            {ariaLabelledBy && thumbCount > 1 ? (
              <span className="sr-only" id={`${thumbDescriptionId}-${index}`}>
                {thumbDescriptor(index)}
              </span>
            ) : null}
            <SliderPrimitive.Thumb
              aria-labelledby={
                ariaLabelledBy
                  ? thumbCount > 1
                    ? `${ariaLabelledBy} ${thumbDescriptionId}-${index}`
                    : ariaLabelledBy
                  : undefined
              }
              className={cn(
                "relative block size-3 shrink-0 rounded-pill border border-line-strong bg-canvas",
                "select-none after:absolute after:-inset-2",
                "has-[input:focus-visible]:shadow-focus-ring",
                "data-disabled:pointer-events-none hover:border-indicator",
                !reduced &&
                  "transition-[scale] duration-fast ease-out app-motion-safe:hover:scale-110 app-motion-safe:data-dragging:focus-within:scale-125"
              )}
              data-slot="slider-thumb"
              getAriaLabel={resolvedGetAriaLabel}
              getAriaValueText={getAriaValueText}
            />
          </span>
        ))}
      </SliderPrimitive.Control>
    </SliderPrimitive.Root>
  );
}

export { Slider };
