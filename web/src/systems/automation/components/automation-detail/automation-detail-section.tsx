import type { LucideIcon } from "@compozy/ui/icons";
import { ChevronDown } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Collapsible, CollapsibleContent, CollapsibleTrigger, Eyebrow, cn } from "@compozy/ui";

interface AutomationDetailSectionProps {
  icon: LucideIcon;
  label: string;
  /** Omitted at zero — a zero count is not a fact worth a chip. */
  count?: number;
  gist?: string;
  defaultOpen?: boolean;
  children: ReactNode;
  "data-testid"?: string;
}

/**
 * Main-column collapsible section: quiet uppercase label, optional count, and a
 * one-line gist so the section still says something while collapsed.
 */
export function AutomationDetailSection({
  icon: Icon,
  label,
  count,
  gist,
  defaultOpen = true,
  children,
  "data-testid": testId,
}: AutomationDetailSectionProps) {
  return (
    <Collapsible data-testid={testId} defaultOpen={defaultOpen}>
      <CollapsibleTrigger
        className={cn(
          "group/section flex w-full items-center gap-2 rounded-xs pb-2.5 text-start",
          "focus-visible:shadow-focus-ring focus-visible:outline-none"
        )}
      >
        <Icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <Eyebrow className="shrink-0 text-subtle">{label}</Eyebrow>
        {count !== undefined && count > 0 ? (
          <span className="inline-flex h-count-chip min-w-count-chip items-center justify-center rounded-mono-badge bg-surface-2 px-1.5 font-mono text-mono-id font-medium tabular-nums text-muted-foreground">
            {count}
          </span>
        ) : null}
        {gist ? (
          <span className="min-w-0 wrap-anywhere text-form-hint text-subtle">{gist}</span>
        ) : null}
        <ChevronDown
          aria-hidden="true"
          className="ms-auto size-3.5 shrink-0 -rotate-90 text-subtle app-motion-safe:transition-transform duration-base ease-out group-data-panel-open/section:rotate-0"
        />
      </CollapsibleTrigger>
      <CollapsibleContent>{children}</CollapsibleContent>
    </Collapsible>
  );
}

/**
 * A section while the page loads: the real label and icon on a non-interactive head, over the
 * placeholder body. `AutomationDetailSection` is a disclosure; a loading one has nothing to fold.
 */
export function AutomationDetailSectionSkeleton({
  icon: Icon,
  label,
  children,
}: Pick<AutomationDetailSectionProps, "icon" | "label" | "children">) {
  return (
    <div>
      <div className="flex w-full items-center gap-2 pb-2.5">
        <Icon aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
        <Eyebrow className="shrink-0 text-subtle">{label}</Eyebrow>
        <ChevronDown
          aria-hidden="true"
          className="ms-auto size-3.5 shrink-0 -rotate-90 text-subtle"
        />
      </div>
      {children}
    </div>
  );
}
