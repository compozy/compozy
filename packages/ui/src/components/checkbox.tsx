"use client";

import { Checkbox as CheckboxPrimitive } from "@base-ui/react/checkbox";
import { useReducedMotionConfig } from "motion/react";

import { CheckIcon, MinusIcon } from "../icons";
import { cn } from "../lib/utils";
import { choiceIndicatorMotion, choiceMotion, choiceStyles } from "./input-styles";

/** Render checked and mixed states through Base UI while preserving native checkbox props. */
function Checkbox({ className, indeterminate, ...props }: CheckboxPrimitive.Root.Props) {
  const reduced = useReducedMotionConfig();
  return (
    <CheckboxPrimitive.Root
      data-slot="checkbox"
      indeterminate={indeterminate}
      className={cn(
        choiceStyles,
        reduced ? "transition-none" : choiceMotion,
        "rounded-xs group-has-disabled/field:opacity-50 data-checked:text-primary-foreground",
        "aria-invalid:data-indeterminate:border-destructive data-invalid:data-indeterminate:border-destructive data-indeterminate:border-primary data-indeterminate:bg-primary data-indeterminate:text-primary-foreground",
        className
      )}
      {...props}
    >
      <CheckboxPrimitive.Indicator
        data-slot="checkbox-indicator"
        className={cn(
          "grid place-content-center text-current [&>svg]:size-3.5",
          reduced ? "transition-none" : choiceIndicatorMotion
        )}
      >
        {indeterminate ? <MinusIcon data-slot="checkbox-indeterminate-icon" /> : <CheckIcon />}
      </CheckboxPrimitive.Indicator>
    </CheckboxPrimitive.Root>
  );
}

export { Checkbox };
