"use client";

import { Toggle as TogglePrimitive } from "@base-ui/react/toggle";
import { useReducedMotionConfig } from "motion/react";
import type { VariantProps } from "class-variance-authority";

import { cn } from "../lib/utils";
import { toggleVariants } from "./toggle-variants";

function Toggle({
  className,
  variant = "default",
  size = "default",
  ...props
}: TogglePrimitive.Props & VariantProps<typeof toggleVariants>) {
  const reduced = useReducedMotionConfig();
  return (
    <TogglePrimitive
      data-slot="toggle"
      className={cn(
        toggleVariants({ variant, size }),
        reduced
          ? "transition-none"
          : "transition-[color,background-color,border-color,opacity,translate] app-motion-safe:active:not-disabled:not-aria-disabled:translate-y-px",
        className
      )}
      {...props}
    />
  );
}

export { Toggle };
