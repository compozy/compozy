import type { ComponentProps } from "react";

import { cn } from "@/lib/utils";

export interface SessionShimmerLabelProps extends Omit<ComponentProps<"span">, "children"> {
  children: string;
  /** No motion: plain subtle text, the words carry the state. */
  still?: boolean;
}

/** The label of work in progress: subtle text that a bright band crosses. */
export function SessionShimmerLabel({
  children,
  still = false,
  className,
  ...props
}: SessionShimmerLabelProps) {
  return (
    <span {...props} className={cn(still ? "text-subtle" : "session-shimmer", className)}>
      {children}
      {still ? null : (
        <span aria-hidden="true" className="session-shimmer-band" data-label={children} />
      )}
    </span>
  );
}
