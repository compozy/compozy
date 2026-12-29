import type { ComponentProps } from "react";

import { cn } from "@compozy/ui";

/**
 * The frame of a line that sits on the composer's top edge. A labeled region holds the controls,
 * so no live region wraps them.
 */
export function ComposerEdgeBanner({ className, ...props }: ComponentProps<"section">) {
  return (
    <section
      className={cn(
        "relative mx-2.5 -mb-px rounded-t-lg border border-b-0 border-line bg-canvas-soft",
        className
      )}
      {...props}
    />
  );
}
