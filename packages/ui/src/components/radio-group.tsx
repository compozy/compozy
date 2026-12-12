"use client";

import { Radio as RadioPrimitive } from "@base-ui/react/radio";
import { RadioGroup as RadioGroupPrimitive } from "@base-ui/react/radio-group";
import { useReducedMotionConfig } from "motion/react";

import { cn } from "../lib/utils";
import { choiceIndicatorMotion, choiceMotion, choiceStyles } from "./input-styles";

function RadioGroup({ className, ...props }: RadioGroupPrimitive.Props) {
  return (
    <RadioGroupPrimitive
      data-slot="radio-group"
      className={cn("grid w-full gap-2", className)}
      {...props}
    />
  );
}

function RadioGroupItem({ className, ...props }: RadioPrimitive.Root.Props) {
  const reduced = useReducedMotionConfig();
  return (
    <RadioPrimitive.Root
      data-slot="radio-group-item"
      className={cn(
        choiceStyles,
        reduced ? "transition-none" : choiceMotion,
        "group/radio-group-item aspect-square rounded-full",
        className
      )}
      {...props}
    >
      <RadioPrimitive.Indicator
        data-slot="radio-group-indicator"
        className={cn(
          "absolute inset-0 flex items-center justify-center",
          reduced ? "transition-none" : choiceIndicatorMotion
        )}
      >
        <span className="size-2 rounded-full bg-primary-foreground" />
      </RadioPrimitive.Indicator>
    </RadioPrimitive.Root>
  );
}

export { RadioGroup, RadioGroupItem };
