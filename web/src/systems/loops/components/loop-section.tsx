import type { ComponentProps, ReactNode } from "react";
import { ChevronDown } from "@compozy/ui/icons";

import { cn, Collapsible, CollapsibleContent, CollapsibleTrigger, Eyebrow } from "@compozy/ui";

// The header's frame and icon well live here once, so `LoopSectionSkeleton` and the real section
// stay the same height and the title lands on the same line.
const SECTION_HEADER_CLASS = "flex min-h-6 flex-wrap items-center gap-2 pb-2";
const SECTION_TITLE_CLASS = "flex min-h-7 min-w-0 flex-1 basis-28 items-center gap-2 text-start";
// A gist needs more room before the action shares its line, or it breaks into a narrow column.
const SECTION_TITLE_WITH_GIST_CLASS = "basis-44";
const SECTION_ICON_CLASS = "shrink-0 text-subtle [&_svg]:size-3.5";
// The action and the chevron wrap as one, so a narrow header never leaves the chevron alone.
const SECTION_TRAIL_CLASS = "ms-auto flex shrink-0 items-center gap-2";

interface LoopSectionProps extends Omit<ComponentProps<typeof Collapsible>, "title"> {
  icon: ReactNode;
  title: string;
  /** One-line takeaway kept on the header while the section is folded. */
  gist?: ReactNode;
  right?: ReactNode;
}

/**
 * Collapsible main-column section: Lucide icon + eyebrow title + optional gist
 * + right slot + chevron. The right slot is a sibling of the triggers so it can
 * hold a link or button. Rail cards stay on `LoopRailSection`.
 */
export function LoopSection({
  icon,
  title,
  gist,
  right,
  defaultOpen = true,
  className,
  children,
  ...props
}: LoopSectionProps) {
  return (
    <Collapsible className={cn("group/sec", className)} defaultOpen={defaultOpen} {...props}>
      <div className={SECTION_HEADER_CLASS}>
        <CollapsibleTrigger
          className={cn(
            SECTION_TITLE_CLASS,
            gist ? SECTION_TITLE_WITH_GIST_CLASS : null,
            "rounded-xs focus-visible:shadow-focus-ring focus-visible:outline-none"
          )}
        >
          <span className={SECTION_ICON_CLASS}>{icon}</span>
          <Eyebrow className="text-subtle">{title}</Eyebrow>
          {gist ? (
            <span className="min-w-0 shrink wrap-anywhere text-form-hint text-subtle">{gist}</span>
          ) : null}
        </CollapsibleTrigger>
        <div className={SECTION_TRAIL_CLASS}>
          {right ? <span className="shrink-0">{right}</span> : null}
          <CollapsibleTrigger
            aria-hidden="true"
            className="grid size-7 shrink-0 place-items-center rounded-xs text-subtle hover:bg-surface-2"
            tabIndex={-1}
          >
            <ChevronDown
              aria-hidden="true"
              className={cn(
                "size-3.5 shrink-0 app-motion-safe:transition-transform -rotate-90",
                "group-data-open/sec:rotate-0"
              )}
            />
          </CollapsibleTrigger>
        </div>
      </div>
      <CollapsibleContent>{children}</CollapsibleContent>
    </Collapsible>
  );
}

interface LoopSectionSkeletonProps extends Omit<ComponentProps<"div">, "title"> {
  icon: ReactNode;
  title: string;
  /** Placeholder for the header's right slot (a button or link the loaded section carries). */
  right?: ReactNode;
  /** False draws the chevron of a section that starts folded; the body is then not shown. */
  open?: boolean;
}

/**
 * A `LoopSection` while its body is being read. The icon and title are static, so the header is
 * the real one without the fold behaviour; the body is whatever placeholder the caller passes.
 */
export function LoopSectionSkeleton({
  icon,
  title,
  right,
  open = true,
  className,
  children,
  ...props
}: LoopSectionSkeletonProps) {
  return (
    <div className={className} {...props}>
      <div className={SECTION_HEADER_CLASS}>
        <span className={SECTION_TITLE_CLASS}>
          <span className={SECTION_ICON_CLASS}>{icon}</span>
          <Eyebrow className="text-subtle">{title}</Eyebrow>
        </span>
        <div className={SECTION_TRAIL_CLASS}>
          {right ? <span className="shrink-0">{right}</span> : null}
          <ChevronDown
            aria-hidden="true"
            className={cn("mx-1.75 size-3.5 shrink-0 text-subtle", !open && "-rotate-90")}
          />
        </div>
      </div>
      {open ? children : null}
    </div>
  );
}
