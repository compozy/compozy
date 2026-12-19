import type { ReactNode } from "react";

import { cn } from "@compozy/ui";

interface SessionComposerToolbarProps {
  selectors?: ReactNode;
  children: ReactNode;
  action: ReactNode;
  testId?: string;
}

/**
 * The tools keep their hit targets. Size the two pickers from the space left
 * after live counts, optional tools and Send or Stop have taken their share.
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
        className="flex min-h-(--size-button-icon-default) min-w-0 flex-nowrap items-center justify-between gap-1.5"
        data-testid={testId}
      >
        <div className="flex min-w-0 flex-1 flex-nowrap items-center gap-1.5 overflow-x-auto overscroll-x-contain [scrollbar-width:none]">
          <div
            className={cn(
              "@container/pickers min-w-16 flex-1 overflow-x-auto [scrollbar-width:none]",
              "@max-[640px]/composer:[&:has(+div_[data-slot=dictation])]:hidden"
            )}
          >
            <div
              className={cn(
                "flex min-w-0 flex-nowrap items-center gap-1 [&_.flex-wrap]:flex-nowrap [&_p[role=status]]:min-w-max [&_p[role=status]]:whitespace-nowrap",
                "[&_[data-slot=command-select-trigger]]:min-w-7 [&_[data-slot=command-select-trigger]]:max-w-[40cqw]",
                "[&_button[data-variant=composer]]:min-w-7 [&_button[data-variant=composer]]:max-w-full",
                "@max-[320px]/pickers:[&_button]:gap-1 @max-[320px]/pickers:[&_button]:px-1.5",
                "@max-[320px]/pickers:[&_[data-slot=intensity-meter]]:gap-px",
                "@max-[260px]/pickers:[&_[data-slot=command-select-trigger]>svg]:hidden",
                "@max-[260px]/pickers:[&_[data-slot=runtime-selector-chevron]]:hidden",
                "@max-[220px]/pickers:[&_[data-slot=intensity-meter]]:hidden",
                "@max-[192px]/pickers:[&_[data-slot=command-select-trigger]>span_.truncate]:sr-only",
                "@max-[112px]/pickers:[&_button[data-variant=composer]_.truncate]:sr-only"
              )}
            >
              {selectors}
            </div>
          </div>
          <div
            className={cn(
              "flex shrink-0 flex-nowrap items-center gap-0 empty:hidden @[400px]/composer:gap-0.5 @[540px]/composer:gap-1 @[720px]/composer:gap-1.5",
              "@max-[540px]/composer:[&>[data-size=tool]]:gap-1 @max-[540px]/composer:[&>[data-size=tool]]:px-1.5",
              "@max-[400px]/composer:[&>[data-size=tool]]:w-7 @max-[400px]/composer:[&>[data-size=tool]]:px-0 @max-[400px]/composer:[&>[data-size=tool]>.font-mono]:sr-only",
              // The live button wraps the voice view in a display:contents anchor.
              "@max-[640px]/composer:[&:has([data-slot=dictation])>*:not([data-slot=dictation],:has([data-slot=dictation]))]:hidden"
            )}
          >
            {children}
          </div>
        </div>
        {action}
      </div>
    </div>
  );
}
