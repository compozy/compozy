import { cn } from "@compozy/ui";
import { useRef, type ReactNode } from "react";

import { useStickyHeight } from "../../../hooks/use-sticky-height";

export interface SideColumnProps {
  label: string;
  className?: string;
  children: ReactNode;
}

/**
 * The second column of a wide panel, from 56rem of the `team-panel` container. It stays in view and
 * scrolls on its own. In a narrow panel it follows the main column.
 */
export function SideColumn({ label, className, children }: SideColumnProps) {
  const ref = useRef<HTMLElement>(null);
  const height = useStickyHeight(ref);
  return (
    <aside
      aria-label={label}
      className={cn(
        "min-w-0 @min-[56rem]/team-panel:sticky @min-[56rem]/team-panel:top-0 @min-[56rem]/team-panel:self-start @min-[56rem]/team-panel:overflow-y-auto @min-[56rem]/team-panel:border-l @min-[56rem]/team-panel:border-line-soft",
        className
      )}
      ref={ref}
      style={{ height }}
    >
      {children}
    </aside>
  );
}
