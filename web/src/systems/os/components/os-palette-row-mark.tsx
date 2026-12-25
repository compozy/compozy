import type { ReactNode } from "react";

import { cn } from "@compozy/ui";

export interface OsPaletteRowMarkProps {
  /** A glyph of at most 20 px. It hides itself from a reader when the label says the same. */
  children: ReactNode;
  className?: string;
}

/**
 * The mark column of a palette row: a 20 px box with a centered glyph. Each row type uses it with
 * the gap of the row classes, so all labels of a list start on one edge. The box sets the ink of the
 * glyph, brighter on the current row: a `KindIcon` takes it with `text-current`.
 */
export function OsPaletteRowMark({ children, className }: OsPaletteRowMarkProps) {
  return (
    <span
      className={cn(
        "grid size-5 shrink-0 place-items-center text-muted-foreground group-aria-selected/command-item:text-fg",
        className
      )}
    >
      {children}
    </span>
  );
}
