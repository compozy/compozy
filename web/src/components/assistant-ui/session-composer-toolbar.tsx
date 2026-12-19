import type { ReactNode } from "react";

import { cn } from "@compozy/ui";

interface SessionComposerToolbarProps {
  selectors?: ReactNode;
  children: ReactNode;
  action: ReactNode;
  testId?: string;
}

/**
 * The tools sit right after the pickers, in one row that wraps. When the
 * composer is too narrow, the tools that do not fit move to the next line.
 * Send or Stop keeps the trailing edge on the last line.
 */
export function SessionComposerToolbar({
  selectors,
  children,
  action,
  testId,
}: SessionComposerToolbarProps) {
  return (
    <div className="@container/composer min-w-0">
      <div
        className="flex min-h-(--size-button-icon-default) min-w-0 items-end justify-between gap-2"
        data-testid={testId}
      >
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1 empty:hidden">
          <div
            className={cn(
              "contents",
              "[&_[data-slot=command-select-trigger]]:min-w-7 [&_[data-slot=command-select-trigger]]:max-w-[40cqw]",
              "[&_button[data-variant=composer]]:min-w-7 [&_button[data-variant=composer]]:max-w-full",
              "@max-[320px]/composer:[&_button]:gap-1 @max-[320px]/composer:[&_button]:px-1.5",
              "@max-[320px]/composer:[&_[data-slot=intensity-meter]]:gap-px",
              "@max-[260px]/composer:[&_[data-slot=command-select-trigger]>svg]:hidden",
              "@max-[260px]/composer:[&_[data-slot=runtime-selector-chevron]]:hidden",
              "@max-[220px]/composer:[&_[data-slot=intensity-meter]]:hidden"
            )}
          >
            {selectors}
          </div>
          <div className="flex min-w-0 flex-wrap items-center gap-1 empty:hidden">{children}</div>
        </div>
        {action}
      </div>
    </div>
  );
}
