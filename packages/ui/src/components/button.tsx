"use client";

import { Button as ButtonPrimitive } from "@base-ui/react/button";
import { useReducedMotionConfig } from "motion/react";
import type { VariantProps } from "class-variance-authority";
import type * as React from "react";

import { cn } from "../lib/utils";
import { buttonVariants } from "./button-variants";
import { Kbd } from "./kbd";

type ButtonProps = ButtonPrimitive.Props &
  VariantProps<typeof buttonVariants> & {
    /**
     * Trailing key hint (e.g. `↵` on "Allow once"). Decorative: it renders in the
     * button's own ink and stays out of the accessible name; pair it with
     * `aria-keyshortcuts` when the chord is live.
     */
    kbd?: React.ReactNode;
  };

function Button({ className, variant = "default", size = "default", kbd, ...props }: ButtonProps) {
  const reduced = useReducedMotionConfig();
  return (
    <ButtonPrimitive
      data-slot="button"
      className={cn(
        buttonVariants({ variant, size }),
        reduced
          ? "transition-none"
          : "transition-[color,background-color,border-color,opacity,translate] app-motion-safe:active:not-disabled:not-aria-disabled:not-aria-[haspopup]:translate-y-px",
        className
      )}
      {...props}
      {...(kbd == null
        ? null
        : {
            children: (
              <>
                {props.children as React.ReactNode}
                {/* The plate reset is direct here: a host such as TooltipTrigger replaces
                    `data-slot`, so the slot selectors of Kbd do not always match. */}
                <Kbd
                  aria-hidden="true"
                  className="min-w-0 bg-transparent px-0 text-current opacity-80 inset-ring-0"
                >
                  {kbd}
                </Kbd>
              </>
            ),
          })}
    />
  );
}

export { Button };
