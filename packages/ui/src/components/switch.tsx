"use client";

import { Switch as SwitchPrimitive } from "@base-ui/react/switch";
import { useReducedMotionConfig } from "motion/react";

import { cn } from "../lib/utils";

function Switch({
  className,
  size = "default",
  ...props
}: SwitchPrimitive.Root.Props & {
  size?: "sm" | "default";
}) {
  const reduced = useReducedMotionConfig();
  return (
    // The focus outline sits 2px off the track: the unchecked track shares the
    // grey of the focus token, so a flush ring would read as a larger track.
    <SwitchPrimitive.Root
      data-slot="switch"
      data-size={size}
      className={cn(
        "peer group/switch relative inline-flex shrink-0 items-center rounded-full border border-transparent outline-none after:absolute after:-inset-x-3 after:-inset-y-2 focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-offset-2 focus-visible:outline-line-focus aria-invalid:border-destructive data-[size=default]:h-switch-default data-[size=default]:w-switch-default data-[size=sm]:h-switch-sm data-[size=sm]:w-switch-sm data-checked:bg-primary data-unchecked:bg-indicator data-unchecked:not-data-disabled:not-data-readonly:hover:bg-subtle data-disabled:cursor-not-allowed data-disabled:opacity-50",
        !reduced &&
          "transition-[background-color,border-color,opacity] duration-fast ease-out data-disabled:transition-none data-readonly:transition-none",
        className
      )}
      {...props}
    >
      <SwitchPrimitive.Thumb
        data-slot="switch-thumb"
        className={cn(
          "pointer-events-none block rounded-full bg-knob shadow-card ring-0 data-checked:bg-primary-foreground group-data-[size=default]/switch:size-4 group-data-[size=sm]/switch:size-3 data-unchecked:translate-x-0",
          "data-checked:origin-right data-unchecked:origin-left data-checked:translate-x-[calc(100%-var(--space-switch-thumb-inset))]",
          "rtl:data-checked:origin-left rtl:data-unchecked:origin-right rtl:data-checked:translate-x-[calc(var(--space-switch-thumb-inset)-100%)]",
          !reduced &&
            "transition-transform duration-base ease-out data-disabled:transition-none data-readonly:transition-none app-motion-safe:group-active/switch:not-data-disabled:not-data-readonly:scale-x-110"
        )}
      />
    </SwitchPrimitive.Root>
  );
}

export { Switch };
